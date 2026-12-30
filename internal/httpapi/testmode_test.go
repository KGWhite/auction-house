package httpapi_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/item"
	"auctionhouse/internal/testutil"
)

func TestSettleNowIsForTestersOnly(t *testing.T) {
	h := newHarness(t)
	tester := testutil.NewUser(t, h.pool, 15, 50_000)
	second := testutil.NewUser(t, h.pool, 15, 50_000)
	player := testutil.NewUser(t, h.pool, 15, 50_000)
	h = newHarnessOn(t, h.pool, func(c *config.Config) { c.TestPlayers = []int64{tester, second} })
	auctionOf := func() int64 {
		return testutil.NewAuction(t, h.pool, testutil.AuctionOpts{ItemLevel: 15, StartPrice: 1000, Duration: time.Hour})
	}
	settle := func(user, id int64) response {
		t.Helper()
		return h.do("POST", fmt.Sprintf("/api/auctions/%d/settle", id), user, "")
	}
	bid := func(user, id, amount int64) {
		t.Helper()
		if r := h.bid(user, id, amount, fmt.Sprint(id, "-", amount)); r.status != 200 {
			t.Fatalf("bid: %d %s", r.status, r.raw)
		}
	}
	status := func(id int64) any { return h.do("GET", fmt.Sprintf("/api/auctions/%d", id), 0, "").json()["status"] }
	refused := func(r response, status int, code string) {
		t.Helper()
		if r.status != status || r.errorField("code") != code {
			t.Errorf("got %d %s, want %d %s", r.status, r.raw, status, code)
		}
	}

	if me := h.do("GET", "/api/me", tester, "").json(); me["tester"] != true {
		t.Errorf("tester: %v", me["tester"])
	}
	if me := h.do("GET", "/api/me", player, "").json(); me["tester"] != false {
		t.Errorf("player: %v", me["tester"])
	}

	// For everyone else the endpoint looks like one that does not exist.
	a := auctionOf()
	refused(settle(tester, a), 409, "no_bids")
	bid(tester, a, 1000)
	unknown := h.do("POST", fmt.Sprintf("/api/auctions/%d/nothing", a), player, "")
	for _, user := range []int64{0, player} {
		if r := settle(user, a); r.status != 404 || !reflect.DeepEqual(r.raw, unknown.raw) {
			t.Errorf("user %d: %d %s", user, r.status, r.raw)
		}
	}
	if status(a) != "active" {
		t.Fatal("ended by somebody who is no tester")
	}
	refused(settle(tester, 999_999), 404, "auction_not_found")

	if r := settle(tester, a); r.status != 204 {
		t.Fatalf("settle: %d %s", r.status, r.raw)
	}
	me := h.do("GET", "/api/me", tester, "").json()
	if status(a) != "settled" || me["gold_available"] != 49_000.0 || me["gold_frozen"] != 0.0 || me["inbox_count"] != 1.0 || me["xp"].(map[string]any)["current"] != 1000.0 {
		t.Errorf("status %v, me %v", status(a), me)
	}
	refused(settle(tester, a), 410, "auction_ended")
	refused(h.bid(second, a, 5000, "late"), 410, "auction_ended")

	// Another player keeps their chance, even after being outbid.
	b := auctionOf()
	bid(player, b, 1000)
	refused(settle(tester, b), 409, "auction_contested")
	bid(tester, b, 2000)
	refused(settle(tester, b), 409, "auction_contested")
	if status(b) != "active" {
		t.Error("contested auction ended")
	}

	// Among testers the top bidder wins, whoever presses the button.
	c := auctionOf()
	bid(tester, c, 1000)
	bid(second, c, 2000)
	if r := settle(tester, c); r.status != 204 {
		t.Fatalf("settle: %d %s", r.status, r.raw)
	}
	if n := h.do("GET", "/api/me", second, "").json()["inbox_count"]; n != 1.0 {
		t.Errorf("winner's inbox %v", n)
	}
	testutil.RequireInvariants(t, h.pool)
}

func TestDungeonHasNoLimitForTesters(t *testing.T) {
	h := newHarness(t)
	if _, err := item.SeedTemplates(context.Background(), db.New(h.pool)); err != nil {
		t.Fatal(err)
	}
	tester := testutil.NewUser(t, h.pool, 1, 0)
	player := testutil.NewUser(t, h.pool, 1, 0)
	h = newHarnessOn(t, h.pool, func(c *config.Config) { c.TestPlayers = []int64{tester} })
	for _, u := range []int64{tester, player} {
		if r := h.do("POST", "/api/me/dungeon/starter", u, ""); r.status != 200 {
			t.Fatalf("starter: %d %s", r.status, r.raw)
		}
		// Floor 50 has a boss that a lone starter slave cannot beat.
		if _, err := h.pool.Exec(context.Background(), `UPDATE dungeon_progress SET floor = 49 WHERE user_id = $1`, u); err != nil {
			t.Fatal(err)
		}
	}
	lose := func(u int64, n int) response {
		slave := h.do("GET", "/api/me/dungeon", u, "").json()["slaves"].([]any)[0].(map[string]any)["id"].(float64)
		return h.do("POST", "/api/me/dungeon/fights", u, fmt.Sprintf(`{"floor": 50, "team": [%.0f]}`, slave), "Idempotency-Key", fmt.Sprint(n))
	}
	for i := range 5 {
		if r := lose(tester, i); r.status != 200 || r.json()["won"] != false {
			t.Fatalf("fight %d: %d %s", i, r.status, r.raw)
		}
		r := lose(player, i)
		if want := map[bool]int{true: 200, false: 409}[i < 3]; r.status != want {
			t.Fatalf("player's fight %d: %d %s", i, r.status, r.raw)
		}
	}
	if d := h.do("GET", "/api/me/dungeon", tester, "").json(); d["unlimited"] != true || d["tries_left"] != 3.0 {
		t.Errorf("tester %v %v", d["unlimited"], d["tries_left"])
	}
	if d := h.do("GET", "/api/me/dungeon", player, "").json(); d["unlimited"] != false || d["tries_left"] != 0.0 {
		t.Errorf("player %v %v", d["unlimited"], d["tries_left"])
	}
}

func TestExpeditionsHaveNoLimitForTesters(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := item.SeedTemplates(ctx, db.New(h.pool)); err != nil {
		t.Fatal(err)
	}
	tester := testutil.NewUser(t, h.pool, 1, 0)
	h = newHarnessOn(t, h.pool, func(c *config.Config) { c.TestPlayers = []int64{tester} })
	r := h.do("POST", "/api/me/dungeon/starter", tester, "")
	slave := r.json()["slaves"].([]any)[0].(map[string]any)["id"].(float64)
	body := fmt.Sprintf(`{"floor": 1, "team": [%.0f]}`, slave)
	for i := 0; h.do("GET", "/api/me/dungeon", tester, "").json()["floor"] == 0.0; i++ {
		if r := h.do("POST", "/api/me/dungeon/fights", tester, body, "Idempotency-Key", fmt.Sprint("climb", i)); r.status != 200 || i > 100 {
			t.Fatalf("climb %d: %d %s", i, r.status, r.raw)
		}
	}
	// Six are the most a player can have. Every win is paid.
	want := h.do("GET", "/api/me", tester, "").json()["gold_available"].(float64)
	for i := range 10 {
		r := h.do("POST", "/api/me/dungeon/expeditions", tester, body, "Idempotency-Key", fmt.Sprint("exp", i))
		if r.status != 200 {
			t.Fatalf("expedition %d: %d %s", i, r.status, r.raw)
		}
		want += r.json()["gold"].(float64)
	}
	if got := h.do("GET", "/api/me", tester, "").json()["gold_available"]; got != want {
		t.Errorf("gold %v, want %v", got, want)
	}
	// Nothing was charged, so that the tries are all there when test mode ends.
	h = newHarnessOn(t, h.pool)
	if e := h.do("GET", "/api/me/dungeon", tester, "").json()["expedition"].(map[string]any); e["tries"] != 6.0 || e["next_seconds"] != 0.0 {
		t.Errorf("afterwards %v", e)
	}
	testutil.RequireInvariants(t, h.pool)
}
