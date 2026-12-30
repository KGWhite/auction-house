package gear_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/db"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/testutil"
)

func gold(t *testing.T, pool *pgxpool.Pool, u int64) int64 {
	t.Helper()
	return int64(count(t, pool, `SELECT gold_available FROM users WHERE id = $1`, u))
}

func TestSell(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u, other := testutil.NewUser(t, pool, 15, 1000), testutil.NewUser(t, pool, 15, 0)
	slave, second := testutil.NewWonItem(t, pool, u, gear.TypeSlave, 10, 585, 900), testutil.NewWonItem(t, pool, u, gear.TypeSlave, 10, 585, 585)
	sword, ring := testutil.NewWonItem(t, pool, u, "weapon", 10, 390, 390), testutil.NewWonItem(t, pool, u, "ring", 10, 300, 300)
	starter := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 1)
	unsold := int64(count(t, pool, `SELECT item_id FROM auctions WHERE id = $1`, testutil.NewAuction(t, pool, testutil.AuctionOpts{})))
	for item, wearer := range map[int64]int64{sword: slave, ring: second} {
		if _, err := gear.Wear(ctx, pool, u, item, &wearer); err != nil {
			t.Fatal(err)
		}
	}

	for name, c := range map[string]struct {
		percent, user, item int64
		want                error
	}{
		"someone else's item":      {25, other, slave, gear.ErrItemNotFound},
		"an item still on auction": {25, u, unsold, gear.ErrItemNotFound},
		"missing item":             {25, u, 1 << 40, gear.ErrItemNotFound},
		"missing player":           {25, 1 << 40, slave, gear.ErrUserNotFound},
		"the free slave":           {25, u, starter, gear.ErrNotSellable},
		"worn equipment":           {25, u, sword, gear.ErrWorn},
		"selling turned off":       {0, u, slave, gear.ErrNotSellable},
	} {
		if _, err := gear.Sell(ctx, pool, c.percent, c.user, c.item); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want %v", name, err, c.want)
		}
	}
	if g := gold(t, pool, u); g != 1000 {
		t.Fatalf("%d gold after rejected requests", g)
	}
	testutil.RequireInvariants(t, pool)

	// The slave's sword stays with the player and can be sold afterwards. A quarter
	// of the start price, not of what was paid; a repeat pays nothing more, even
	// after the percentage has changed.
	for _, percent := range []int64{25, 25, 50} {
		if got, err := gear.Sell(ctx, pool, percent, u, slave); err != nil || got != 146 {
			t.Fatalf("sell slave: %d %v, want 146", got, err)
		}
	}
	r, err := gear.Load(ctx, db.New(pool), u)
	if err != nil {
		t.Fatal(err)
	}
	if got := worn(t, r); len(r.Slaves) != 2 || len(r.Equipment) != 2 || len(got) != 1 || got[ring] != second {
		t.Fatalf("after selling: %+v", r)
	}
	if got, err := gear.Sell(ctx, pool, 25, u, sword); err != nil || got != 97 {
		t.Fatalf("sell sword: %d %v, want 97", got, err)
	}
	if _, err := gear.Wear(ctx, pool, u, sword, &second); !errors.Is(err, gear.ErrItemNotFound) {
		t.Errorf("wearing a sold item: %v", err)
	}
	if g := gold(t, pool, u); g != 1000+146+97 {
		t.Errorf("%d gold", g)
	}
	testutil.RequireInvariants(t, pool)
}

// Every item is sold several times at once while the slaves keep changing
// clothes: each is paid once, and a sale never leaves a sold item worn.
func TestSellConcurrently(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 15, 0)
	var items, slaves []int64
	for range 4 {
		slaves = append(slaves, testutil.NewWonItem(t, pool, u, gear.TypeSlave, 0, 100, 100))
		items = append(items, testutil.NewWonItem(t, pool, u, "boots", 0, 100, 100))
	}
	var wg sync.WaitGroup
	for range 5 {
		for i := range items {
			wg.Go(func() {
				if _, err := gear.Wear(ctx, pool, u, items[i], &slaves[i]); err != nil && !errors.Is(err, gear.ErrItemNotFound) && !errors.Is(err, gear.ErrSlaveNotFound) {
					t.Error(err)
				}
			})
			wg.Go(func() {
				if got, err := gear.Sell(ctx, pool, 25, u, slaves[i]); err != nil || got != 25 {
					t.Errorf("slave: %d %v", got, err)
				}
			})
			wg.Go(func() {
				if got, err := gear.Sell(ctx, pool, 25, u, items[i]); !errors.Is(err, gear.ErrWorn) && (err != nil || got != 25) {
					t.Errorf("boots: %d %v", got, err)
				}
			})
		}
	}
	wg.Wait()
	// All slaves are gone, so no boots are worn any more.
	for _, item := range items {
		if _, err := gear.Sell(ctx, pool, 25, u, item); err != nil {
			t.Error(err)
		}
	}
	if g := gold(t, pool, u); g != 8*25 {
		t.Errorf("%d gold for 8 items, want 200", g)
	}
	testutil.RequireInvariants(t, pool)
}
