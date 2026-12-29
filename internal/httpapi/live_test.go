package httpapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/config"
	"auctionhouse/internal/notify"
	"auctionhouse/internal/testutil"
)

// startLive serves h on a real port with live updates running, and returns the
// base URL and a function that stops the updates.
func (h *harness) startLive() (string, context.CancelFunc) {
	h.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	go func() { h.pub.Run(ctx); done <- struct{}{} }()
	go func() { h.handler.Run(ctx); done <- struct{}{} }()
	srv := httptest.NewUnstartedServer(h.handler)
	srv.Config.ReadTimeout = 300 * time.Millisecond // streams must outlive both
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	h.t.Cleanup(func() {
		cancel()
		srv.Close()
		<-done
		<-done
	})
	return srv.URL, cancel
}

type event struct {
	name string
	data map[string]any
}

// stream is a client that keeps the latest state it has received.
type stream struct {
	t                *testing.T
	events           chan event // closed when the stream ends
	seen             []event
	ready            map[string]any
	me               map[string]any
	auctions         map[int64]map[string]any
	added            bool
	loggedOut, ended bool
}

// openStream connects and consumes the ready event, whose player id must be wantPlayer.
func openStream(t *testing.T, url string, wantPlayer int64, cookie *http.Cookie) *stream {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %v", res.StatusCode, res.Header)
	}
	s := &stream{t: t, events: make(chan event, 1000), auctions: map[int64]map[string]any{}}
	go func() {
		defer close(s.events)
		var e event
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if name, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				e.name = name
			} else if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				e.data = nil
				_ = json.Unmarshal([]byte(data), &e.data)
				s.events <- e
			}
		}
	}()
	s.until("ready", func() bool { return s.ready != nil })
	if got, _ := s.ready["player_id"].(float64); int64(got) != wantPlayer {
		t.Fatalf("ready %v, want player %d", s.ready, wantPlayer)
	}
	return s
}

// until receives events until the state satisfies cond.
func (s *stream) until(what string, cond func() bool) {
	s.t.Helper()
	timeout := time.After(8 * time.Second)
	for !cond() {
		if s.ended {
			s.t.Fatalf("%s: the stream has ended; seen %v", what, s.seen)
		}
		select {
		case e, ok := <-s.events:
			if !ok {
				s.ended = true
				continue
			}
			s.seen = append(s.seen, e)
			switch e.name {
			case "ready":
				s.ready = e.data
			case "me":
				s.me = e.data
			case "auctions":
				s.added = s.added || e.data["added"] == true
				for _, a := range e.data["auctions"].([]any) {
					a := a.(map[string]any)
					s.auctions[int64(a["id"].(float64))] = a
				}
			case "session_ended":
				s.loggedOut = true
			}
		case <-timeout:
			s.t.Fatalf("%s: timed out; seen %v", what, s.seen)
		}
	}
}

func (s *stream) untilGold(available, frozen float64) {
	s.t.Helper()
	s.until(fmt.Sprintf("gold %v/%v", available, frozen), func() bool {
		return s.me["gold_available"] == available && s.me["gold_frozen"] == frozen
	})
}

func (s *stream) untilAuction(id int64, field string, want any) {
	s.t.Helper()
	s.until(fmt.Sprintf("auction %d %s=%v", id, field, want), func() bool { return s.auctions[id][field] == want })
}

func (s *stream) untilLoggedOut() {
	s.t.Helper()
	s.until("logged out and closed", func() bool { return s.loggedOut && s.ended })
}

func TestLiveBidReachesEveryoneAndGoldOnlyItsOwner(t *testing.T) {
	h := newHarness(t)
	alice, bob := testutil.NewUser(t, h.pool, 15, 5000), testutil.NewUser(t, h.pool, 15, 5000)
	a := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{StartPrice: 1000, Duration: time.Hour})
	url, _ := h.startLive()
	forAlice := openStream(t, fmt.Sprintf("%s/api/events?dev_user_id=%d", url, alice), alice, nil)
	forBob := openStream(t, fmt.Sprintf("%s/api/events?dev_user_id=%d", url, bob), bob, nil)
	anonymous := openStream(t, url+"/api/events", 0, nil)
	forAlice.untilGold(5000, 0) // the initial state

	time.Sleep(time.Second) // longer than the server's read and write timeouts
	if r := h.bid(alice, a, 1000, "k1"); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	forAlice.untilGold(4000, 1000)
	for _, s := range []*stream{forAlice, forBob, anonymous} {
		s.untilAuction(a, "min_next_bid", 1050.0)
		if got := s.auctions[a]; got["current_price"] != 1000.0 || got["top_bidder_name"] == nil || got["status"] != "active" {
			t.Fatalf("auction event %v", got)
		}
	}
	if r := h.bid(bob, a, 2000, "k2"); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	forAlice.untilGold(5000, 0)
	forBob.untilGold(3000, 2000)
	anonymous.untilAuction(a, "current_price", 2000.0)

	for s, own := range map[*stream]int64{forAlice: alice, forBob: bob, anonymous: 0} {
		for _, e := range s.seen {
			if e.name == "me" && e.data["id"] != float64(own) {
				t.Errorf("player %d received the state of player %v", own, e.data["id"])
			}
			if raw := fmt.Sprint(e.data); strings.Contains(raw, "end_at") || strings.Contains(raw, "remaining") {
				t.Errorf("event leaks the end time: %v", raw)
			}
		}
	}
}

// Winning takes the player from level 9 to 10: the stream delivers the new level,
// and the API then lets them into the next bracket.
func TestLiveLevelUp(t *testing.T) {
	h := newHarness(t)
	u := testutil.NewUser(t, h.pool, 9, 10_000)
	won := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{ItemLevel: 9})
	next := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{ItemLevel: 10})
	url, _ := h.startLive()
	s := openStream(t, fmt.Sprintf("%s/api/events?dev_user_id=%d", url, u), u, nil)
	s.until("initial state", func() bool { return s.me["level"] == 9.0 })
	if xp := s.me["xp"].(map[string]any); xp["current"] != 0.0 || xp["needed"] != 2750.0 {
		t.Fatalf("xp %v", xp)
	}
	h.bid(u, won, 3000, "won")
	if r := h.bid(u, next, 1000, "early"); r.errorField("code") != "level_bracket_mismatch" {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	testutil.SetEndIn(t, h.pool, won, -time.Second)
	if _, err := h.svc.SettleDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	s.until("level 10", func() bool { return s.me["level"] == 10.0 })
	xp, supply := s.me["xp"].(map[string]any), s.me["supply"].(map[string]any)
	if s.me["level_bracket"] != 1.0 || xp["current"] != 250.0 || xp["needed"] != 3000.0 || supply["amount"] != 1500.0 {
		t.Fatalf("me %v", s.me)
	}
	if r := h.bid(u, next, 1000, "next"); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	testutil.RequireInvariants(t, h.pool)
}

// The worker is another process: its own service and publisher.
func TestLiveSettlementByWorker(t *testing.T) {
	for _, notified := range []bool{true, false} {
		t.Run(fmt.Sprintf("notified=%v", notified), func(t *testing.T) {
			h := newHarness(t)
			h.handler.SetCheckPlayers(time.Second)
			u := testutil.NewUser(t, h.pool, 15, 5000)
			won := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{StartPrice: 1000})
			unsold := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{StartPrice: 1000})
			url, _ := h.startLive()
			s := openStream(t, fmt.Sprintf("%s/api/events?dev_user_id=%d", url, u), u, nil)
			h.bid(u, won, 1000, "k")
			s.untilAuction(won, "min_next_bid", 1050.0)
			testutil.SetEndIn(t, h.pool, won, -time.Second)
			testutil.SetEndIn(t, h.pool, unsold, -time.Second)

			var pub *notify.Publisher // without one, the periodic re-read has to find the changes
			if notified {
				pub = notify.NewPublisher(h.pool, log.New(io.Discard, "", 0))
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go pub.Run(ctx)
			}
			worker := auction.NewService(h.pool, auction.RulesFromConfig(config.Default()), pub)
			if st, err := worker.SettleDue(context.Background(), 10); err != nil || st.Settled != 1 || st.Expired != 1 {
				t.Fatalf("%+v %v", st, err)
			}
			s.untilAuction(won, "status", "settled")
			s.untilAuction(unsold, "status", "expired")
			s.untilGold(4000, 0)
			if s.me["inbox_count"] != 1.0 {
				t.Fatalf("me %v", s.me)
			}
		})
	}
}

func TestLiveNewRoundIsAnnounced(t *testing.T) {
	h := newHarness(t)
	url, _ := h.startLive()
	s := openStream(t, url+"/api/events", 0, nil)
	a := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{})
	s.until("new auction", func() bool { return s.auctions[a] != nil && s.added })
}

func TestLiveStreamEndsWithItsSession(t *testing.T) {
	h := newHarness(t, prod)
	h.handler.SetCheckPlayers(time.Second)
	first := h.mustRegister("Alice", "password-1")
	_, second := h.send("POST", "/api/login", creds("Alice", "password-1"), nil)
	url, _ := h.startLive()
	a, b := openStream(t, url+"/api/events", 1, first), openStream(t, url+"/api/events", 1, second)

	h.send("POST", "/api/logout", "", first)
	a.untilLoggedOut()
	b.untilGold(10000, 0) // the other login is unaffected

	if _, err := h.pool.Exec(context.Background(), `UPDATE sessions SET expires_at = now()`); err != nil {
		t.Fatal(err)
	}
	b.untilLoggedOut()

	// Neither an ended session nor the development parameter gives access outside dev.
	openStream(t, url+"/api/events?dev_user_id=1", 0, second)
}

func TestLiveRecoversWhenTheListenConnectionDrops(t *testing.T) {
	h := newHarness(t)
	u := testutil.NewUser(t, h.pool, 15, 5000)
	a := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{StartPrice: 1000})
	url, _ := h.startLive()
	s := openStream(t, fmt.Sprintf("%s/api/events?dev_user_id=%d", url, u), u, nil)
	s.untilGold(5000, 0)
	for killed := 0; killed == 0; { // listening starts in the background
		if err := h.pool.QueryRow(context.Background(), `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
			WHERE datname = current_database() AND query LIKE 'LISTEN%'`).Scan(&killed); err != nil {
			t.Fatal(err)
		}
	}
	h.bid(u, a, 1000, "k")
	s.untilGold(4000, 1000)
}

func TestLiveStreamsEndOnShutdown(t *testing.T) {
	h := newHarness(t)
	url, stop := h.startLive()
	s := openStream(t, url+"/api/events", 0, nil)
	stop()
	s.until("end", func() bool { return s.ended })
	res, err := http.Get(url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 503 {
		t.Fatalf("status %d", res.StatusCode)
	}
}
