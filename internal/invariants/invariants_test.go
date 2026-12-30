package invariants_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/db"
	"auctionhouse/internal/invariants"
	"auctionhouse/internal/testutil"
	"auctionhouse/internal/wallet"
)

func TestMain(m *testing.M) { os.Exit(testutil.Run(m)) }

func codes(t *testing.T, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	vs, err := invariants.CheckInvariants(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, v := range vs {
		out[v.Code]++
	}
	return out
}

func requireOnly(t *testing.T, got map[string]int, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("violations %v, want exactly codes %v", got, want)
	}
	for _, c := range want {
		if got[c] == 0 {
			t.Fatalf("violations %v, missing %s", got, c)
		}
	}
}

// placeBidDirect records a bid the way PlaceBid would (insert, freeze, unfreeze
// the previous top bidder, update the auction) without any validation.
func placeBidDirect(t *testing.T, pool *pgxpool.Pool, auctionID, userID, amount int64, key string) {
	t.Helper()
	if err := tryBidDirect(pool, auctionID, userID, amount, key); err != nil {
		t.Fatal(err)
	}
}

func tryBidDirect(pool *pgxpool.Pool, auctionID, userID, amount int64, key string) error {
	ctx := context.Background()
	return db.InTx(ctx, pool, func(q *db.Queries) error {
		a, err := q.LockAuctionForBid(ctx, auctionID)
		if err != nil {
			return err
		}
		var prev *db.Bid
		if a.TopBidderID != nil {
			b, err := q.GetLatestBid(ctx, auctionID)
			if err != nil {
				return err
			}
			prev = &b
		}
		bid, err := q.InsertBid(ctx, db.InsertBidParams{AuctionID: auctionID, UserID: userID, Amount: amount, IdempotencyKey: key, CreatedAt: a.CheckedAt})
		if err != nil {
			return err
		}
		if err := wallet.Freeze(ctx, q, userID, amount, bid.ID); err != nil {
			return err
		}
		if prev != nil {
			if err := wallet.Unfreeze(ctx, q, prev.UserID, prev.Amount, prev.ID); err != nil {
				return err
			}
		}
		return q.UpdateAuctionTopBid(ctx, db.UpdateAuctionTopBidParams{ID: auctionID, CurrentPrice: amount, TopBidderID: &userID})
	})
}

func TestEmptyDatabaseHolds(t *testing.T) {
	pool := testutil.Pool(t)
	requireOnly(t, codes(t, pool))
}

func TestHealthyStateHolds(t *testing.T) {
	pool := testutil.Pool(t)
	a := testutil.NewUser(t, pool, 15, 5000)
	b := testutil.NewUser(t, pool, 16, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	placeBidDirect(t, pool, auction, a, 1000, "k1")
	placeBidDirect(t, pool, auction, b, 1050, "k2")
	placeBidDirect(t, pool, auction, a, 1103, "k3")
	requireOnly(t, codes(t, pool))
}

func TestDetectsBalanceLedgerMismatchAndBrokenConservation(t *testing.T) {
	pool := testutil.Pool(t)
	uid := testutil.NewUser(t, pool, 15, 1000)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET gold_available = gold_available + 1 WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeBalanceMismatch, invariants.CodeConservation)
}

func TestDetectsNegativeBalance(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	uid := testutil.NewUser(t, pool, 15, 1000)
	if _, err := pool.Exec(ctx, `ALTER TABLE users DROP CONSTRAINT users_non_negative_gold`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Restore the constraint for later tests (data is truncated by the next Pool call).
		_, _ = pool.Exec(ctx, `TRUNCATE users CASCADE`)
		_, _ = pool.Exec(ctx, `ALTER TABLE users ADD CONSTRAINT users_non_negative_gold CHECK (gold_available >= 0 AND gold_frozen >= 0)`)
	})
	if _, err := pool.Exec(ctx, `UPDATE users SET gold_available = -5 WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	got := codes(t, pool)
	if got[invariants.CodeNegativeBalance] != 1 {
		t.Fatalf("expected negative balance violation, got %v", got)
	}
}

func TestDetectsActiveAuctionFreezeProblems(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	a := testutil.NewUser(t, pool, 15, 5000)
	b := testutil.NewUser(t, pool, 16, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	placeBidDirect(t, pool, auction, a, 1000, "k1")
	requireOnly(t, codes(t, pool))

	t.Run("top bidder frozen amount differs from current_price", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE auctions SET current_price = 1500 WHERE id = $1`, auction); err != nil {
			t.Fatal(err)
		}
		requireOnly(t, codes(t, pool), invariants.CodeActiveTopFrozen, invariants.CodeUnbackedFrozen)
		if _, err := pool.Exec(ctx, `UPDATE auctions SET current_price = 1000 WHERE id = $1`, auction); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("outbid user keeps frozen gold", func(t *testing.T) {
		// b bids and gets frozen, but the previous top bidder (a) is never refunded.
		err := db.InTx(ctx, pool, func(q *db.Queries) error {
			l, err := q.LockAuctionForBid(ctx, auction)
			if err != nil {
				return err
			}
			bid, err := q.InsertBid(ctx, db.InsertBidParams{AuctionID: auction, UserID: b, Amount: 1050, IdempotencyKey: "k2", CreatedAt: l.CheckedAt})
			if err != nil {
				return err
			}
			if err := wallet.Freeze(ctx, q, b, 1050, bid.ID); err != nil {
				return err
			}
			return q.UpdateAuctionTopBid(ctx, db.UpdateAuctionTopBidParams{ID: auction, CurrentPrice: 1050, TopBidderID: &b})
		})
		if err != nil {
			t.Fatal(err)
		}
		requireOnly(t, codes(t, pool), invariants.CodeActiveNonTop, invariants.CodeUnbackedFrozen)
	})
}

func TestDetectsActiveAuctionWithoutBidderAtWrongPrice(t *testing.T) {
	pool := testutil.Pool(t)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{StartPrice: 1000})
	if _, err := pool.Exec(context.Background(), `UPDATE auctions SET current_price = 1200 WHERE id = $1`, auction); err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeActiveNoBidder)
}

func TestDetectsBrokenSettledAuction(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	a := testutil.NewUser(t, pool, 15, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{Duration: -time.Minute})
	placeBidDirect(t, pool, auction, a, 1000, "k1")

	// Marked settled but no item owner and no spend entry.
	if _, err := pool.Exec(ctx, `UPDATE auctions SET status = 'settled' WHERE id = $1`, auction); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, pool); got[invariants.CodeSettledAuction] != 1 {
		t.Fatalf("got %v", got)
	}

	// Add the owner and the spend (balances consistent): everything holds.
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		var itemID int64
		if err := pool.QueryRow(ctx, `SELECT item_id FROM auctions WHERE id = $1`, auction).Scan(&itemID); err != nil {
			return err
		}
		if _, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: itemID, OwnerID: &a}); err != nil {
			return err
		}
		return wallet.Spend(ctx, q, a, 1000, auction)
	})
	if err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool))

	// A second spend for the same auction cannot be written (unique ledger key),
	// but an amount different from the price is detected.
	if _, err := pool.Exec(ctx, `UPDATE auctions SET current_price = 1100 WHERE id = $1`, auction); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, pool); got[invariants.CodeSettledAuction] != 1 {
		t.Fatalf("price mismatch not detected: %v", got)
	}
}

func TestDetectsOrphanSpend(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	a := testutil.NewUser(t, pool, 15, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	placeBidDirect(t, pool, auction, a, 1000, "k1")
	// Spend although the auction is still active.
	if err := db.InTx(ctx, pool, func(q *db.Queries) error { return wallet.Spend(ctx, q, a, 1000, auction) }); err != nil {
		t.Fatal(err)
	}
	got := codes(t, pool)
	if got[invariants.CodeOrphanSpend] != 1 {
		t.Fatalf("got %v", got)
	}
}

// Balances and ledger agree and gold is conserved, but the frozen gold belongs
// to no bid.
func TestDetectsFrozenGoldWithoutBid(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	a := testutil.NewUser(t, pool, 15, 5000)
	const noSuchBid = 999
	if err := db.InTx(ctx, pool, func(q *db.Queries) error { return wallet.Freeze(ctx, q, a, 700, noSuchBid) }); err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeOrphanFreeze, invariants.CodeUnbackedFrozen)
}

// The totals cancel out, so only the reference check can see it.
func TestDetectsFreezeForAnotherUsersBid(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	a := testutil.NewUser(t, pool, 15, 5000)
	b := testutil.NewUser(t, pool, 16, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	placeBidDirect(t, pool, auction, a, 1000, "k1")
	bidID := int64(1) // identities restart for every test
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.Freeze(ctx, q, b, 700, bidID); err != nil {
			return err
		}
		return wallet.Unfreeze(ctx, q, b, 700, bidID)
	})
	if err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeOrphanFreeze)
}

// A closed auction must not leave gold frozen.
func TestDetectsFrozenGoldLeftOnClosedAuction(t *testing.T) {
	pool := testutil.Pool(t)
	a := testutil.NewUser(t, pool, 15, 5000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	placeBidDirect(t, pool, auction, a, 1000, "k1")
	if _, err := pool.Exec(context.Background(), `UPDATE auctions SET status = 'cancelled' WHERE id = $1`, auction); err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeUnbackedFrozen)
}

func TestDetectsSupplyMismatch(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	grant := func(uid, claim int64) {
		t.Helper()
		if err := db.InTx(ctx, pool, func(q *db.Queries) error { return wallet.GrantSupply(ctx, q, uid, 100, claim) }); err != nil {
			t.Fatal(err)
		}
	}
	// Gold granted without a claim, a claim that paid nothing, a misnumbered entry.
	unclaimed := testutil.NewUser(t, pool, 1, 1000)
	grant(unclaimed, 1)
	unpaid := testutil.NewUser(t, pool, 1, 1000)
	misnumbered := testutil.NewUser(t, pool, 1, 1000)
	grant(misnumbered, 2)
	if _, err := pool.Exec(ctx, `UPDATE users SET supply_count = 1 WHERE id IN ($1, $2)`, unpaid, misnumbered); err != nil {
		t.Fatal(err)
	}
	got := codes(t, pool)
	requireOnly(t, got, invariants.CodeSupplyMismatch)
	if got[invariants.CodeSupplyMismatch] != 3 {
		t.Fatalf("got %v, want 3 supply violations", got)
	}
}

// CheckInvariants reads one REPEATABLE READ snapshot, so it must never report
// a violation while correct bids are being committed concurrently.
func TestSnapshotIsConsistentUnderConcurrentWrites(t *testing.T) {
	pool := testutil.Pool(t)
	a := testutil.NewUser(t, pool, 15, 1_000_000)
	b := testutil.NewUser(t, pool, 16, 1_000_000)
	auction := testutil.NewAuction(t, pool, testutil.AuctionOpts{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		amount := int64(1000)
		for i := 0; i < 150; i++ {
			user := a
			if i%2 == 1 {
				user = b
			}
			if err := tryBidDirect(pool, auction, user, amount, fmt.Sprintf("k%d", i)); err != nil {
				t.Errorf("bid %d: %v", i, err)
				return
			}
			amount += 60
		}
	}()
	for {
		select {
		case <-done:
			requireOnly(t, codes(t, pool))
			return
		default:
			requireOnly(t, codes(t, pool))
		}
	}
}

func TestDetectsExperienceWithoutSpending(t *testing.T) {
	pool := testutil.Pool(t)
	uid := testutil.NewUser(t, pool, 15, 1000)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET xp = 500 WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	requireOnly(t, codes(t, pool), invariants.CodeXPMismatch)
}

func TestDetectsItemWornInTheWrongPlace(t *testing.T) {
	pool := testutil.Pool(t)
	uid := testutil.NewUser(t, pool, 15, 0)
	helmet := testutil.NewOwnedItem(t, pool, uid, "helmet", 5)
	ring := testutil.NewOwnedItem(t, pool, uid, "ring", 5)
	slave := testutil.NewOwnedItem(t, pool, uid, "slave", 5)
	wear := func(item, slave int64, slot string) {
		t.Helper()
		if _, err := pool.Exec(context.Background(),
			`INSERT INTO slave_equipment (item_id, slave_id, owner_id, slot) VALUES ($1, $2, $3, $4)`, item, slave, uid, slot); err != nil {
			t.Fatal(err)
		}
	}
	wear(helmet, slave, "helmet")
	requireOnly(t, codes(t, pool))
	wear(ring, helmet, "ring") // worn by a helmet
	requireOnly(t, codes(t, pool), invariants.CodeWornItem)
}

func TestDetectsExpeditionMismatch(t *testing.T) {
	pool := testutil.Pool(t)
	player := func(count int, refs ...int) {
		t.Helper()
		uid := testutil.NewUser(t, pool, 1, 0)
		run := func(sql string, args ...any) {
			t.Helper()
			if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		run(`INSERT INTO dungeon_progress (user_id, expedition_count) VALUES ($1, $2)`, uid, count)
		for _, ref := range refs {
			run(`INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) VALUES ($1, 'grant', 65, 0, 'expedition', $2)`, uid, ref)
			run(`UPDATE users SET gold_available = gold_available + 65 WHERE id = $1`, uid)
		}
	}
	player(2, 1, 2)
	requireOnly(t, codes(t, pool))
	player(0, 1) // paid without a win
	player(1)    // not paid
	player(1, 2) // misnumbered
	got := codes(t, pool)
	requireOnly(t, got, invariants.CodeExpedition)
	if got[invariants.CodeExpedition] != 3 {
		t.Fatalf("got %v, want 3 expedition violations", got)
	}
}

func TestDetectsDungeonMismatch(t *testing.T) {
	pool := testutil.Pool(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	reward := func(uid int64, floor int) {
		t.Helper()
		exec(`INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) VALUES ($1, 'grant', 100, 0, 'dungeon', $2)`, uid, floor)
		exec(`UPDATE users SET gold_available = gold_available + 100 WHERE id = $1`, uid)
	}
	fine := testutil.NewUser(t, pool, 1, 0)
	exec(`INSERT INTO dungeon_progress (user_id, floor) VALUES ($1, 2)`, fine)
	reward(fine, 1)
	reward(fine, 2)
	requireOnly(t, codes(t, pool))

	reward(testutil.NewUser(t, pool, 1, 0), 1) // never entered
	unpaid := testutil.NewUser(t, pool, 1, 0)
	exec(`INSERT INTO dungeon_progress (user_id, floor) VALUES ($1, 1)`, unpaid)
	skipped := testutil.NewUser(t, pool, 1, 0)
	exec(`INSERT INTO dungeon_progress (user_id, floor) VALUES ($1, 1)`, skipped)
	reward(skipped, 2)
	got := codes(t, pool)
	requireOnly(t, got, invariants.CodeDungeonMismatch)
	if got[invariants.CodeDungeonMismatch] != 3 {
		t.Fatalf("got %v, want 3 dungeon violations", got)
	}
}

func TestDetectsBrokenSales(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		sell func(q *db.Queries, seller, other, item int64) error
		want []string
	}{
		"sold": {func(q *db.Queries, seller, _, item int64) error {
			if _, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: item}); err != nil {
				return err
			}
			return wallet.GrantSale(ctx, q, seller, 100, item)
		}, nil},
		"paid, but the item stayed": {func(q *db.Queries, seller, _, item int64) error {
			return wallet.GrantSale(ctx, q, seller, 100, item)
		}, []string{invariants.CodeSettledAuction}},
		"gone without a sale": {func(q *db.Queries, _, _, item int64) error {
			_, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: item})
			return err
		}, []string{invariants.CodeSettledAuction}},
		"paid to somebody else": {func(q *db.Queries, _, other, item int64) error {
			return wallet.GrantSale(ctx, q, other, 100, item)
		}, []string{invariants.CodeSale}},
		"as much as it cost": {func(q *db.Queries, seller, _, item int64) error {
			if _, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: item}); err != nil {
				return err
			}
			return wallet.GrantSale(ctx, q, seller, 500, item)
		}, []string{invariants.CodeSale}},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testutil.Pool(t)
			seller, other := testutil.NewUser(t, pool, 15, 0), testutil.NewUser(t, pool, 15, 0)
			item := testutil.NewWonItem(t, pool, seller, "ring", 10, 400, 500)
			if err := db.InTx(ctx, pool, func(q *db.Queries) error { return c.sell(q, seller, other, item) }); err != nil {
				t.Fatal(err)
			}
			requireOnly(t, codes(t, pool), c.want...)
		})
	}
}
