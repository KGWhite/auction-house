package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"auctionhouse/internal/gear"
	"auctionhouse/internal/httpapi"
)

type bidKey struct{ auction, amount int64 }

type change struct {
	ID         int64  `json:"id"`
	Price      int64  `json:"current_price"`
	MinNextBid int64  `json:"min_next_bid"`
	Status     string `json:"status"`
}

// frame is a parsed "auctions" event. All players get the same bytes, so each
// one is parsed only once.
type frame struct {
	Auctions []change `json:"auctions"`
	Added    bool     `json:"added"`
	sent     []time.Time
}

// run holds what all players share.
type run struct {
	o         options
	tls       *tls.Config
	measuring atomic.Bool
	online    atomic.Int64 // event streams that are up
	bytes     atomic.Int64 // received while measuring

	list, bid, other, connect, update, lag histogram

	requests, accepted, tooLow, refused atomic.Int64 // while measuring; the last three are bids
	events, dropped, noStream           atomic.Int64
	failed                              counter

	mu     sync.Mutex
	frames map[string]*frame
	bids   map[bidKey]time.Time // when each bid was sent
}

func (r *run) frame(data string) *frame {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.frames[data]
	if f == nil {
		f = &frame{}
		if err := json.Unmarshal([]byte(data), f); err != nil {
			r.failed.add("bad event")
		}
		for _, c := range f.Auctions {
			if t, ok := r.bids[bidKey{c.ID, c.Price}]; ok && c.Status == "active" {
				f.sent = append(f.sent, t)
				delete(r.bids, bidKey{c.ID, c.Price}) // a later change of the time band is not this bid
			}
		}
		if len(r.frames) > 5000 {
			clear(r.frames)
		}
		r.frames[data] = f
	}
	return f
}

type player struct {
	*run
	client  *http.Client
	token   string
	bracket int
	bidder  bool

	mu       sync.Mutex
	auctions map[int64]int64 // of the own bracket: minimum next bid, 0 when leading; bidders only
	inbox    int64
}

type countingConn struct {
	net.Conn
	r *run
}

func (c countingConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if c.r.measuring.Load() {
		c.r.bytes.Add(int64(n))
	}
	return n, err
}

func (r *run) newClient(i int) *http.Client {
	i += 256
	dialer := &net.Dialer{Timeout: 10 * time.Second, LocalAddr: &net.TCPAddr{IP: net.IPv4(127, byte(1+i>>16), byte(i>>8), byte(i))}}
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dialer.DialContext(ctx, "tcp4", addr)
			if err != nil {
				return nil, err
			}
			return countingConn{c, r}, nil
		},
		TLSClientConfig:   r.tls.Clone(),
		ForceAttemptHTTP2: true, // as browsers do: one connection for everything
		ReadBufferSize:    2048,
		WriteBufferSize:   2048,
	}}
}

func (r *run) newPlayer(i int, token string, bracket int, bidder bool) *player {
	return &player{run: r, client: r.newClient(i), token: token, bracket: bracket, bidder: bidder, auctions: map[int64]int64{}}
}

func (p *player) request(ctx context.Context, method, path, body string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.o.url+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if p.token != "" {
		req.Header.Set("Cookie", httpapi.SessionCookie+"="+p.token)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", rand.Text())
	}
	return req, nil
}

// call returns the status, or 0 without an answer, and decodes a JSON body into out.
func (p *player) call(ctx context.Context, h *histogram, method, path, body string, out any) int {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	measured := p.measuring.Load()
	start := time.Now()
	req, err := p.request(reqCtx, method, path, body)
	if err != nil {
		panic(err)
	}
	status := 0
	res, err := p.client.Do(req)
	if err == nil {
		var data []byte
		data, err = io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err == nil {
			status = res.StatusCode
			if out != nil {
				_ = json.Unmarshal(data, out)
			}
		}
	}
	if ctx.Err() != nil || !measured {
		return status
	}
	p.requests.Add(1)
	h.add(time.Since(start))
	switch {
	case status == 0:
		p.failed.add("no answer")
	case status == http.StatusTooManyRequests || status >= 500 || status == http.StatusUnauthorized || status == http.StatusNotFound:
		p.failed.add(fmt.Sprintf("status %d", status))
	}
	return status
}

func (p *player) loadMe(ctx context.Context) {
	p.call(ctx, &p.other, "GET", "/api/me", "", nil)
}
func (p *player) loadInbox(ctx context.Context) {
	p.call(ctx, &p.other, "GET", "/api/me/inbox", "", nil)
}

func (p *player) loadAuctions(ctx context.Context) {
	var out struct {
		Auctions []struct {
			ID         int64 `json:"id"`
			MinNextBid int64 `json:"min_next_bid"`
			IsMine     bool  `json:"is_mine"`
		} `json:"auctions"`
	}
	var dst any
	if p.bidder {
		dst = &out
	}
	if p.call(ctx, &p.list, "GET", fmt.Sprintf("/api/auctions?bracket=%d&sort=ending", p.bracket), "", dst) != 200 || !p.bidder {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.auctions)
	for _, a := range out.Auctions {
		if p.auctions[a.ID] = a.MinNextBid; a.IsMine {
			p.auctions[a.ID] = 0
		}
	}
}

func parallel(fs ...func()) {
	var wg sync.WaitGroup
	for _, f := range fs {
		wg.Go(f)
	}
	wg.Wait()
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func about(mean time.Duration) time.Duration {
	return time.Duration(mrand.ExpFloat64() * float64(mean))
}

// play opens the page and keeps using it until ctx ends.
func (p *player) play(ctx context.Context) {
	defer p.client.CloseIdleConnections()
	p.call(ctx, &p.other, "GET", "/", "", nil)
	p.call(ctx, &p.other, "GET", "/api/session", "", nil)
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { p.loadMe(ctx) })
	wg.Go(func() { p.watch(ctx) })
	wg.Go(func() {
		for sleep(ctx, about(p.o.browse)) {
			path := fmt.Sprintf("/api/auctions?bracket=%d&sort=price_asc", mrand.IntN(6))
			if mrand.IntN(2) == 0 {
				path = "/api/auctions?sort=ending&type=" + gear.Slots[mrand.IntN(len(gear.Slots))]
			}
			p.call(ctx, &p.list, "GET", path, "", nil)
		}
	})
	if p.bidder {
		wg.Go(func() {
			for sleep(ctx, about(p.o.bidEvery)) {
				p.placeBid(ctx)
			}
		})
	}
}

// placeBid offers the minimum for a random auction that someone else leads, and
// tries once more when another player was faster.
func (p *player) placeBid(ctx context.Context) {
	p.mu.Lock()
	var id, amount int64
	n := 0
	for a, m := range p.auctions {
		if m > 0 {
			if n++; mrand.IntN(n) == 0 {
				id, amount = a, m
			}
		}
	}
	p.mu.Unlock()
	for try := 0; try < 2 && amount > 0; try++ {
		p.run.mu.Lock()
		if _, ok := p.bids[bidKey{id, amount}]; !ok {
			p.bids[bidKey{id, amount}] = time.Now()
		}
		p.run.mu.Unlock()
		var out struct {
			Error struct {
				MinNextBid int64 `json:"min_next_bid"`
			} `json:"error"`
		}
		measured := p.measuring.Load()
		status := p.call(ctx, &p.bid, "POST", fmt.Sprintf("/api/auctions/%d/bids", id), fmt.Sprintf(`{"amount":%d}`, amount), &out)
		if measured {
			switch status {
			case 200:
				p.accepted.Add(1)
			case 409:
				p.tooLow.Add(1)
			case 410, 422:
				p.refused.Add(1)
			}
		}
		if status == 200 {
			p.mu.Lock()
			p.auctions[id] = 0
			p.mu.Unlock()
		}
		if amount = out.Error.MinNextBid; status != 409 || !sleep(ctx, about(2*time.Second)) {
			return
		}
	}
}

// watch keeps the event stream open like web/src/live.ts: it reconnects with
// growing delays, polls in the meantime, and closes the stream of a hidden tab.
func (p *player) watch(ctx context.Context) {
	for attempt := 0; ctx.Err() == nil; {
		visible, hide := context.WithTimeout(ctx, about(p.o.hide))
		ready, err := p.stream(visible)
		hidden := visible.Err() != nil
		hide()
		switch {
		case ctx.Err() != nil:
			return
		case hidden:
			attempt = 0
			if !sleep(ctx, about(10*time.Second)) {
				return
			}
			go p.loadMe(ctx) // React Query re-reads when the tab gets the focus
			continue
		}
		if ready {
			attempt = 0
		}
		if p.measuring.Load() {
			if p.dropped.Add(1); err != nil && !errors.Is(err, io.EOF) {
				p.failed.add("stream: " + strings.TrimSpace(lastPart(err.Error())))
			}
		}
		wait := min(30*time.Second, time.Second<<min(attempt, 5))
		attempt++
		wait = time.Duration(float64(wait) * (0.5 + mrand.Float64()/2))
		for wait > 5*time.Second {
			parallel(func() { p.loadMe(ctx) }, func() { p.loadAuctions(ctx) }, func() { p.loadInbox(ctx) })
			if !sleep(ctx, 5*time.Second) {
				return
			}
			wait -= 5 * time.Second
		}
		if !sleep(ctx, wait) {
			return
		}
	}
}

func lastPart(s string) string { return s[strings.LastIndex(s, ":")+1:] }

// stream reads events until the connection ends, and reports whether it got as
// far as the first event.
func (p *player) stream(ctx context.Context) (ready bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	silence := time.AfterFunc(40*time.Second, cancel)
	defer silence.Stop()
	start := time.Now()
	req, err := p.request(ctx, "GET", "/api/events", "")
	if err != nil {
		return false, err
	}
	res, err := p.client.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		if p.measuring.Load() {
			p.noStream.Add(1)
		}
		return false, fmt.Errorf("refused with status %d", res.StatusCode)
	}
	defer func() {
		if ready {
			p.online.Add(-1)
		}
	}()
	in := bufio.NewReaderSize(res.Body, 2048)
	name := ""
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return ready, err
		}
		now := time.Now()
		if s, ok := strings.CutPrefix(line, "event: "); ok {
			name = strings.TrimSpace(s)
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		silence.Reset(40 * time.Second)
		measured := p.measuring.Load()
		if measured {
			p.events.Add(1)
		}
		switch name {
		case "ready":
			ready = true
			p.online.Add(1)
			if measured {
				p.connect.add(now.Sub(start))
			}
			go p.loadAuctions(ctx)
			go p.loadInbox(ctx)
		case "auctions":
			f := p.frame(data)
			if measured {
				for _, t := range f.sent {
					p.update.add(now.Sub(t))
				}
			}
			if f.Added {
				time.AfterFunc(time.Duration(mrand.Int64N(int64(2*time.Second))), func() { p.loadAuctions(ctx) })
			}
			if p.bidder {
				p.apply(f)
			}
		case "me":
			var me struct {
				InboxCount int64 `json:"inbox_count"`
			}
			_ = json.Unmarshal([]byte(data), &me)
			if me.InboxCount != p.inbox {
				p.inbox = me.InboxCount
				go p.loadInbox(ctx)
			}
		case "session_ended":
			p.failed.add("session ended")
		}
	}
}

func (p *player) apply(f *frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range f.Auctions {
		m, ok := p.auctions[c.ID]
		switch {
		case !ok:
		case c.Status != "active":
			delete(p.auctions, c.ID)
		case c.MinNextBid > m && m > 0:
			p.auctions[c.ID] = c.MinNextBid
		}
	}
}

// measureLogins logs different players in, each from an own address.
func (r *run) measureLogins(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, r.o.measure)
	defer cancel()
	r.measuring.Store(true)
	var next, ok atomic.Int64
	before := sample(r.o.gameCPUs)
	var wg sync.WaitGroup
	for range r.o.logins {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1))
				if i > r.o.players {
					return
				}
				p := r.newPlayer(i, "", 0, false)
				if p.call(ctx, &r.other, "POST", "/api/login", fmt.Sprintf(`{"name":"%s%d","password":"%s"}`, namePrefix, i, password), nil) == 200 {
					ok.Add(1)
				}
				p.client.CloseIdleConnections()
			}
		})
	}
	wg.Wait()
	after := sample(r.o.gameCPUs)
	fmt.Printf("logins: %.0f/s  %s  failed: %s\n", float64(ok.Load())/after.at.Sub(before.at).Seconds(), &r.other, &r.failed)
	printCPU(before, after)
}
