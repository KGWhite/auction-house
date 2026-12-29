package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/auth"
	"auctionhouse/internal/notify"
	"auctionhouse/internal/ratelimit"
)

// GET /api/events is a stream of server-sent events:
//
//	ready          {"player_id": 7}  first event; null when not logged in. The
//	               client now loads the state, and later changes arrive here.
//	auctions       {"auctions": [...], "added": false}  changed auctions, the same
//	               for every viewer; added means that new auctions have appeared.
//	me             the body of GET /api/me, sent only to that player
//	session_ended  {}  logged out or expired; the stream closes
//	ping           {}  lets the client notice a dead connection
//
// One goroutine (runLive) reads the changes and fans them out, so the database
// load depends on how much changes and not on how many people are watching. It
// always sends the current committed state, never deltas, so merged or lost
// notifications cannot leave a client with wrong data.
const (
	liveInterval = 500 * time.Millisecond // minimum time between two rounds of changes; most of the CPU time goes into sending them
	liveSweep    = 2 * time.Second        // re-read all active auctions: time bands, new rounds, lost notifications
	livePing     = 15 * time.Second
	liveTimeout  = 10 * time.Second // for one write to a client, and for one round of queries

	liveBuffer     = 32     // events a client may lag behind before it is disconnected
	maxLiveClients = 10_000 // per process; further clients fall back to polling
)

type liveClient struct {
	events  chan []byte // closed by the hub to end the stream
	ip      netip.Addr  // ratelimit.Key of the client
	session string      // auth.SessionKey, "" without a session
	userID  int64       // 0 when not logged in
}

// liveHub tracks the connected clients and what has to be sent to them.
type liveHub struct {
	wake chan struct{}

	// checkPlayers is how often players' states are sent again and sessions are
	// checked, in case a notification was lost or a session expired.
	checkPlayers time.Duration

	perIP int // streams one address may have open; 0 means no limit

	mu       sync.Mutex
	closed   bool
	clients  map[*liveClient]struct{}
	byIP     map[netip.Addr]int
	auctions map[int64]struct{} // changed since the last round
	users    map[int64]struct{}
	resync   bool // notifications may have been missed

	known map[int64]auction.State // active auctions as last sent; used by runLive only
}

func newLiveHub(perIP int) *liveHub {
	return &liveHub{
		wake:         make(chan struct{}, 1),
		checkPlayers: 30 * time.Second,
		perIP:        perIP,
		clients:      map[*liveClient]struct{}{},
		byIP:         map[netip.Addr]int{},
		auctions:     map[int64]struct{}{},
		users:        map[int64]struct{}{},
		known:        map[int64]auction.State{},
	}
}

func (h *liveHub) signal() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// add registers a client, or returns nil when no more are accepted.
func (h *liveHub) add(ip netip.Addr, session string) *liveClient {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.clients) >= maxLiveClients || (h.perIP > 0 && h.byIP[ip] >= h.perIP) {
		return nil
	}
	c := &liveClient{events: make(chan []byte, liveBuffer), ip: ip, session: session}
	h.byIP[ip]++
	h.clients[c] = struct{}{}
	return c
}

// identify starts sending the private state of userID to c.
func (h *liveHub) identify(c *liveClient, userID int64) {
	h.mu.Lock()
	c.userID = userID
	h.users[userID] = struct{}{}
	h.mu.Unlock()
	h.signal()
}

func (h *liveHub) remove(c *liveClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop(c)
}

// drop ends the stream of c. The caller holds mu.
func (h *liveHub) drop(c *liveClient) {
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		if h.byIP[c.ip]--; h.byIP[c.ip] == 0 {
			delete(h.byIP, c.ip)
		}
		close(c.events)
	}
}

// send queues an event without ever waiting: a client that is too far behind is
// disconnected, and gets the current state when it reconnects. The caller holds mu.
func (h *liveHub) send(c *liveClient, event []byte) {
	select {
	case c.events <- event:
	default:
		h.drop(c)
	}
}

func (h *liveHub) broadcast(event []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		h.send(c, event)
	}
}

// changed handles a notification.
func (h *liveHub) changed(n notify.Change) {
	if len(n.Sessions) > 0 {
		h.endSessions(n.Sessions)
	}
	h.mu.Lock()
	for _, id := range n.Auctions {
		h.auctions[id] = struct{}{}
	}
	for _, id := range n.Users {
		h.users[id] = struct{}{}
	}
	h.mu.Unlock()
	h.signal()
}

func (h *liveHub) missedChanges() {
	h.mu.Lock()
	h.resync = true
	h.mu.Unlock()
	h.signal()
}

func (h *liveHub) endSessions(keys []string) {
	event := sseEvent("session_ended", struct{}{})
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.session != "" && slices.Contains(keys, c.session) {
			h.send(c, event)
			h.drop(c)
		}
	}
}

func (h *liveHub) sessions() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := map[string]struct{}{}
	for c := range h.clients {
		if c.session != "" {
			set[c.session] = struct{}{}
		}
	}
	return slices.Collect(maps.Keys(set))
}

func (h *liveHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.clients {
		h.drop(c)
	}
}

// Run delivers live updates until ctx ends, and then closes all event streams
// so that they do not hold up a graceful shutdown.
func (s *Server) Run(ctx context.Context) {
	defer s.live.close()
	go notify.Listen(ctx, s.pool.Config().ConnConfig, s.logger, s.live.missedChanges, s.live.changed)

	sweep := time.NewTicker(liveSweep)
	defer sweep.Stop()
	check := time.NewTicker(s.live.checkPlayers)
	defer check.Stop()
	for {
		allAuctions, allPlayers := false, false
		select {
		case <-ctx.Done():
			return
		case <-s.live.wake:
		case <-sweep.C:
			allAuctions = true
		case <-check.C:
			allPlayers = true
		}
		if err := s.liveRound(ctx, allAuctions, allPlayers); err != nil && ctx.Err() == nil {
			s.logger.Printf("live updates: %v", err)
			s.live.mu.Lock()
			s.live.resync = true // the next round, at the latest the next sweep, catches up
			s.live.mu.Unlock()
		}
		select {
		case <-ctx.Done():
		case <-time.After(liveInterval):
		}
	}
}

// liveRound reads what has changed since the last round and sends it.
func (s *Server) liveRound(ctx context.Context, allAuctions, allPlayers bool) error {
	ctx, cancel := context.WithTimeout(ctx, liveTimeout)
	defer cancel()
	h := s.live

	h.mu.Lock()
	allAuctions, allPlayers = allAuctions || h.resync, allPlayers || h.resync
	h.resync = false
	auctionIDs := slices.Collect(maps.Keys(h.auctions))
	players := map[int64]struct{}{} // connected players whose state is due
	for c := range h.clients {
		if _, changed := h.users[c.userID]; c.userID != 0 && (changed || allPlayers) {
			players[c.userID] = struct{}{}
		}
	}
	h.auctions, h.users = map[int64]struct{}{}, map[int64]struct{}{}
	h.mu.Unlock()

	if allPlayers {
		if err := s.endInvalidSessions(ctx); err != nil {
			return err
		}
	}
	if allAuctions {
		// Includes the known ones, to learn how those that are no longer active ended.
		auctionIDs = slices.AppendSeq(auctionIDs, maps.Keys(h.known))
	}
	if allAuctions || len(auctionIDs) > 0 {
		states, err := s.auction.ListStates(ctx, auctionIDs, allAuctions)
		if err != nil {
			return err
		}
		h.sendAuctions(states)
	}
	if len(players) > 0 {
		states, err := s.loadPlayers(ctx, slices.Collect(maps.Keys(players)))
		if err != nil {
			return err
		}
		h.sendPlayers(states)
	}
	return nil
}

func (s *Server) endInvalidSessions(ctx context.Context) error {
	keys := s.live.sessions()
	if len(keys) == 0 {
		return nil
	}
	ended, err := s.auth.EndedSessions(ctx, keys)
	if err != nil {
		return err
	}
	if len(ended) > 0 {
		s.live.endSessions(ended)
	}
	return nil
}

// liveAuctionJSON has the fields of auctionJSON that can change and are the
// same for every viewer.
type liveAuctionJSON struct {
	ID            int64   `json:"id"`
	CurrentPrice  int64   `json:"current_price"`
	MinNextBid    int64   `json:"min_next_bid"`
	TopBidderName *string `json:"top_bidder_name"`
	TimeBand      string  `json:"time_band"`
	Status        string  `json:"status"`
}

// sendAuctions sends those states that differ from what was sent last.
func (h *liveHub) sendAuctions(states []auction.State) {
	var out struct {
		Auctions []liveAuctionJSON `json:"auctions"`
		Added    bool              `json:"added"`
	}
	for _, st := range states {
		prev, known := h.known[st.ID]
		if st.Status == "active" {
			h.known[st.ID] = st
			out.Added = out.Added || !known
		} else {
			delete(h.known, st.ID)
			if !known {
				continue
			}
		}
		if known && prev == st {
			continue
		}
		a := liveAuctionJSON{
			ID: st.ID, CurrentPrice: st.CurrentPrice, MinNextBid: st.MinNextBid,
			TimeBand: string(st.TimeBand), Status: st.Status,
		}
		if st.TopBidderName != "" {
			a.TopBidderName = &st.TopBidderName
		}
		out.Auctions = append(out.Auctions, a)
	}
	if len(out.Auctions) > 0 {
		h.broadcast(sseEvent("auctions", out))
	}
}

// sendPlayers sends each player's private state to that player's own streams.
func (h *liveHub) sendPlayers(states []meJSON) {
	events := make(map[int64][]byte, len(states))
	for _, me := range states {
		events[me.ID] = sseEvent("me", me)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if event, ok := events[c.userID]; ok {
			h.send(c, event)
		}
	}
}

func sseEvent(name string, data any) []byte {
	b, err := json.Marshal(data)
	if err != nil {
		panic(err) // only plain structs are sent
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", name, b)
}

func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	// EventSource cannot set headers.
	if id := r.URL.Query().Get("dev_user_id"); id != "" && s.cfg.IsDev() {
		r.Header.Set(DevUserHeader, id)
	}
	session := ""
	if ck, err := r.Cookie(s.sessionCookieName()); err == nil && !s.impersonating(r) {
		session = auth.SessionKey(ck.Value)
	}
	// Register before checking the session: a logout after the check then finds
	// this stream.
	c := s.live.add(ratelimit.Key(s.clientIP(r)), session)
	if c == nil {
		writeError(w, http.StatusServiceUnavailable, "server_busy", "too many live connections, try again")
		return
	}
	defer s.live.remove(c)
	uid, err := s.viewerID(r)
	if err != nil {
		s.internalError(w, err)
		return
	}
	var ready struct {
		PlayerID *int64 `json:"player_id"`
	}
	if uid != 0 {
		ready.PlayerID = &uid
		s.live.identify(c, uid)
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // tells nginx to pass events on at once
	rc := http.NewResponseController(w)
	// The server's timeouts are for ordinary requests. Each write gets its own.
	_ = rc.SetReadDeadline(time.Time{})
	write := func(event []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(liveTimeout))
		if _, err := w.Write(event); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	if !write(sseEvent("ready", ready)) {
		return
	}
	ping := time.NewTicker(livePing)
	defer ping.Stop()
	for {
		event := []byte("event: ping\ndata: {}\n\n")
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-c.events:
			if !ok {
				return
			}
			event = e
		case <-ping.C:
		}
		if !write(event) {
			return
		}
	}
}
