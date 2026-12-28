package httpapi_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"auctionhouse/internal/config"
	"auctionhouse/internal/testutil"
)

func supplyRules(c *config.Config) {
	c.SupplyInterval, c.SupplyGoldBase, c.SupplyGoldPerLevel = time.Hour, 500, 100
}

// lastSupplied moves the player's previous supply to the given time ago.
func (h *harness) lastSupplied(user int64, ago time.Duration) {
	h.t.Helper()
	if _, err := h.pool.Exec(context.Background(),
		`UPDATE users SET supplied_at = now() - $2::bigint * interval '1 millisecond' WHERE id = $1`, user, ago.Milliseconds()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) supplyState(user int64) (gold, amount, wait float64) {
	h.t.Helper()
	me := h.do("GET", "/api/me", user, "").json()
	s := me["supply"].(map[string]any)
	return me["gold_available"].(float64), s["amount"].(float64), s["wait_seconds"].(float64)
}

func TestSupplyClaim(t *testing.T) {
	h := newHarness(t, supplyRules)
	u := testutil.NewUser(t, h.pool, 15, 1000)

	// A new player waits a full interval first.
	if _, amount, wait := h.supplyState(u); amount != 2000 || wait < 3590 || wait > 3600 {
		t.Fatalf("new player: amount=%v wait=%v", amount, wait)
	}
	if r := h.do("POST", "/api/me/supply", u, ""); r.status != 409 || r.errorField("code") != "supply_not_ready" {
		t.Fatalf("early claim: %d %s", r.status, r.raw)
	}

	// Many missed intervals still pay a single supply.
	for i := 1; i <= 2; i++ {
		h.lastSupplied(u, 100*time.Hour)
		if _, _, wait := h.supplyState(u); wait != 0 {
			t.Fatalf("wait=%v, want 0", wait)
		}
		if r := h.do("POST", "/api/me/supply", u, ""); r.status != 200 || r.json()["amount"] != 2000.0 {
			t.Fatalf("claim %d: %d %s", i, r.status, r.raw)
		}
		if r := h.do("POST", "/api/me/supply", u, ""); r.status != 409 {
			t.Fatalf("repeated claim %d: %d %s", i, r.status, r.raw)
		}
		if gold, _, wait := h.supplyState(u); gold != float64(1000+2000*i) || wait == 0 {
			t.Fatalf("after claim %d: gold=%v wait=%v", i, gold, wait)
		}
	}
	e := h.do("GET", "/api/me/ledger?limit=1", u, "").json()["entries"].([]any)[0].(map[string]any)
	if e["entry_type"] != "grant" || e["ref_type"] != "supply" || e["ref_id"] != 2.0 || e["delta_available"] != 2000.0 {
		t.Fatalf("ledger entry %v", e)
	}
	testutil.RequireInvariants(t, h.pool)
}

func TestSupplyReadyExactlyAfterInterval(t *testing.T) {
	h := newHarness(t, supplyRules)
	u := testutil.NewUser(t, h.pool, 1, 0)
	h.lastSupplied(u, time.Hour-30*time.Second)
	if _, _, wait := h.supplyState(u); wait < 1 || wait > 30 {
		t.Fatalf("wait=%v", wait)
	}
	if r := h.do("POST", "/api/me/supply", u, ""); r.status != 409 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	h.lastSupplied(u, time.Hour)
	if r := h.do("POST", "/api/me/supply", u, ""); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
}

func TestSupplyNeedsLogin(t *testing.T) {
	h := newHarness(t, prod)
	if r := h.do("POST", "/api/me/supply", 1, ""); r.status != 401 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
}

// Simultaneous claims pay once per player, also while the same players bid.
func TestConcurrentSupplyClaimsPayOnce(t *testing.T) {
	h := newHarness(t, supplyRules)
	auctions := []int64{
		testutil.NewAuction(t, h.pool, testutil.AuctionOpts{}),
		testutil.NewAuction(t, h.pool, testutil.AuctionOpts{}),
	}
	var users []int64
	for range 4 {
		u := testutil.NewUser(t, h.pool, 15, 1_000_000)
		h.lastSupplied(u, 2*time.Hour)
		users = append(users, u)
	}

	paid := make([]atomic.Int64, len(users))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, u := range users {
		for n := range 20 {
			wg.Go(func() {
				<-start
				switch r := h.do("POST", "/api/me/supply", u, ""); r.status {
				case 200:
					paid[i].Add(1)
				case 409:
				default:
					t.Errorf("claim: %d %s", r.status, r.raw)
				}
			})
			wg.Go(func() {
				<-start
				r := h.bid(u, auctions[n%2], int64(1000+200*n+37*i), fmt.Sprintf("k%d", n))
				if r.status != 200 && r.status != 409 {
					t.Errorf("bid: %d %s", r.status, r.raw)
				}
			})
		}
	}
	close(start)
	wg.Wait()
	for i := range users {
		if got := paid[i].Load(); got != 1 {
			t.Errorf("player %d was paid %d times, want 1", i, got)
		}
	}
	testutil.RequireInvariants(t, h.pool)
}
