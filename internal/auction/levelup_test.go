package auction_test

import (
	"context"
	"errors"
	"testing"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/testutil"
)

type lvl struct {
	level        int
	xp, progress int64
}

func (e env) level(t *testing.T, uid int64) lvl {
	t.Helper()
	var l lvl
	if err := e.pool.QueryRow(context.Background(), `SELECT level, xp, xp - level_xp FROM users WHERE id=$1`, uid).Scan(&l.level, &l.xp, &l.progress); err != nil {
		t.Fatal(err)
	}
	return l
}

func (e env) settle(t *testing.T, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		endAuction(t, e, id)
	}
	if _, err := e.svc.SettleDue(context.Background(), 50); err != nil {
		t.Fatal(err)
	}
}

func TestWinningGivesExperienceOnce(t *testing.T) {
	e := newEnv(t)
	alice := testutil.NewUser(t, e.pool, 1, 5000)
	bob := testutil.NewUser(t, e.pool, 1, 5000)
	a := testutil.NewAuction(t, e.pool, testutil.AuctionOpts{ItemLevel: 5, StartPrice: 700})
	bid(t, e, alice, a, 700, "a1")
	bid(t, e, bob, a, 800, "b1")
	if got := e.level(t, bob); got != (lvl{1, 0, 0}) {
		t.Fatalf("a bid alone must not give experience: %+v", got)
	}
	for range 3 {
		e.settle(t, a)
	}
	if got := e.level(t, bob); got != (lvl{2, 800, 50}) {
		t.Fatalf("winner %+v", got)
	}
	if got := e.level(t, alice); got != (lvl{1, 0, 0}) {
		t.Fatalf("loser %+v", got)
	}
	testutil.RequireInvariants(t, e.pool)
}

// Alice levels up from bracket 0 into bracket 1 while she takes part in other
// auctions of bracket 0.
func TestLevellingIntoTheNextBracket(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	alice := testutil.NewUser(t, e.pool, 9, 20_000)
	bob := testutil.NewUser(t, e.pool, 9, 20_000)
	low := testutil.AuctionOpts{ItemLevel: 9, StartPrice: 1000}
	won, contested, leading, other := testutil.NewAuction(t, e.pool, low), testutil.NewAuction(t, e.pool, low),
		testutil.NewAuction(t, e.pool, low), testutil.NewAuction(t, e.pool, low)
	next := testutil.NewAuction(t, e.pool, testutil.AuctionOpts{ItemLevel: 10, StartPrice: 1000})

	bid(t, e, alice, won, 3000, "won")
	bid(t, e, alice, contested, 1000, "contested")
	bid(t, e, alice, leading, 1000, "leading")
	if _, err := e.svc.PlaceBid(ctx, alice, next, 1000, "early"); !errors.Is(err, auction.ErrLevelBracketMismatch) {
		t.Fatalf("bid above the bracket: %v", err)
	}
	e.settle(t, won)
	if got := e.level(t, alice); got != (lvl{10, 3000, 250}) {
		t.Fatalf("alice %+v", got)
	}

	// A bid from before the level-up is refunded as usual, and she may answer.
	bid(t, e, bob, contested, 1100, "b1")
	if got := e.balance(t, alice); got != (bal{16_000, 1000}) {
		t.Fatalf("after the refund: %+v", got)
	}
	bid(t, e, alice, contested, 1200, "contested-2")
	if r := bid(t, e, alice, contested, 1200, "contested-2"); !r.Replayed {
		t.Fatal("a retried bid must be replayed after the level-up")
	}
	// Auctions of the old bracket that she had not joined are closed to her,
	// those of the new one are open.
	if _, err := e.svc.PlaceBid(ctx, alice, other, 1000, "other"); !errors.Is(err, auction.ErrLevelBracketMismatch) {
		t.Fatalf("new auction of the old bracket: %v", err)
	}
	bid(t, e, alice, next, 1000, "next")
	testutil.RequireInvariants(t, e.pool)

	e.settle(t, contested, leading, next)
	if got := e.level(t, alice); got != (lvl{11, 6200, 450}) {
		t.Fatalf("alice %+v", got)
	}
	if got := e.balance(t, alice); got != (bal{13_800, 0}) {
		t.Fatalf("balance %+v", got)
	}
	testutil.RequireInvariants(t, e.pool)
}

func TestLastLevelStillHasAuctions(t *testing.T) {
	e := newEnv(t)
	alice := testutil.NewUser(t, e.pool, 58, 1_000_000)
	top := testutil.AuctionOpts{ItemLevel: 55}
	a, b := testutil.NewAuction(t, e.pool, top), testutil.NewAuction(t, e.pool, top)
	bid(t, e, alice, a, 500_000, "a")
	e.settle(t, a)
	if got := e.level(t, alice); got != (lvl{59, 500_000, 0}) {
		t.Fatalf("alice %+v", got)
	}
	bid(t, e, alice, b, 1000, "b")
	e.settle(t, b)
	if got := e.level(t, alice); got != (lvl{59, 501_000, 0}) {
		t.Fatalf("alice %+v", got)
	}
	testutil.RequireInvariants(t, e.pool)
}
