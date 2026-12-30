package gear_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/db"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Run(m)) }

func TestStatsGrowWithLevel(t *testing.T) {
	base := gear.Stats{Attack: 60, Defense: 35, Agility: 0}
	for level, want := range map[int]gear.Stats{
		0:  base,
		1:  {Attack: 63, Defense: 36},
		20: {Attack: 120, Defense: 70},
		59: {Attack: 237, Defense: 138},
	} {
		if got := base.At(level); got != want {
			t.Errorf("level %d: %+v, want %+v", level, got, want)
		}
	}
}

// worn returns which slave wears each item, after checking that the totals add up.
func worn(t *testing.T, r gear.Roster) map[int64]int64 {
	t.Helper()
	out := map[int64]int64{}
	totals := map[int64]gear.Stats{}
	for _, s := range r.Slaves {
		totals[s.ID] = s.Base
	}
	for _, e := range r.Equipment {
		if e.WornBy != nil {
			out[e.ID] = *e.WornBy
			totals[*e.WornBy] = totals[*e.WornBy].Add(e.Stats)
		}
	}
	for _, s := range r.Slaves {
		if s.Total != totals[s.ID] {
			t.Errorf("slave %d: total %+v, want %+v", s.ID, s.Total, totals[s.ID])
		}
	}
	return out
}

func TestWear(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 15, 0)
	s1, s2 := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 0), testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 20)
	sword, axe := testutil.NewOwnedItem(t, pool, u, "weapon", 10), testutil.NewOwnedItem(t, pool, u, "weapon", 20)
	ring := testutil.NewOwnedItem(t, pool, u, "ring", 0)

	steps := []struct {
		name  string
		item  int64
		slave *int64
		want  map[int64]int64
	}{
		{"put on", sword, &s1, map[int64]int64{sword: s1}},
		{"repeat", sword, &s1, map[int64]int64{sword: s1}},
		{"other slot", ring, &s1, map[int64]int64{sword: s1, ring: s1}},
		{"replace", axe, &s1, map[int64]int64{axe: s1, ring: s1}},
		{"second slave", sword, &s2, map[int64]int64{axe: s1, ring: s1, sword: s2}},
		{"move and replace", axe, &s2, map[int64]int64{ring: s1, axe: s2}},
		{"take off", axe, nil, map[int64]int64{ring: s1}},
		{"repeat take off", axe, nil, map[int64]int64{ring: s1}},
	}
	for _, st := range steps {
		r, err := gear.Wear(ctx, pool, u, st.item, st.slave)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		got := worn(t, r)
		if len(got) != len(st.want) {
			t.Fatalf("%s: worn %v, want %v", st.name, got, st.want)
		}
		for item, slave := range st.want {
			if got[item] != slave {
				t.Fatalf("%s: worn %v, want %v", st.name, got, st.want)
			}
		}
	}

	r, err := gear.Load(ctx, db.New(pool), u)
	if err != nil {
		t.Fatal(err)
	}
	// Highest level first; the ring adds 100 to the level 0 slave's 100.
	if len(r.Slaves) != 2 || r.Slaves[0].ID != s2 || r.Slaves[1].Total != (gear.Stats{Attack: 200, Defense: 200, Agility: 200}) {
		t.Fatalf("slaves %+v", r.Slaves)
	}
	testutil.RequireInvariants(t, pool)
}

func TestTakeOffAll(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u, other := testutil.NewUser(t, pool, 15, 0), testutil.NewUser(t, pool, 15, 0)
	s1, s2 := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 0), testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 0)
	theirSlave, theirRing := testutil.NewOwnedItem(t, pool, other, gear.TypeSlave, 0), testutil.NewOwnedItem(t, pool, other, "ring", 0)
	if _, err := gear.Wear(ctx, pool, other, theirRing, &theirSlave); err != nil {
		t.Fatal(err)
	}
	for _, slot := range gear.Slots {
		if _, err := gear.Wear(ctx, pool, u, testutil.NewOwnedItem(t, pool, u, slot, 0), &s1); err != nil {
			t.Fatal(err)
		}
	}
	boots := testutil.NewOwnedItem(t, pool, u, "boots", 0)
	if _, err := gear.Wear(ctx, pool, u, boots, &s2); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		user, slave int64
		want        error
	}{
		"someone else's slave": {u, theirSlave, gear.ErrSlaveNotFound},
		"equipment":            {u, boots, gear.ErrSlaveNotFound},
		"missing slave":        {u, 1 << 40, gear.ErrSlaveNotFound},
		"missing player":       {1 << 40, s1, gear.ErrUserNotFound},
	} {
		if _, err := gear.TakeOffAll(ctx, pool, c.user, c.slave); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want %v", name, err, c.want)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM slave_equipment`); n != len(gear.Slots)+2 {
		t.Fatalf("%d items worn after rejected requests", n)
	}

	for range 2 { // repeating it changes nothing
		r, err := gear.TakeOffAll(ctx, pool, u, s1)
		if err != nil {
			t.Fatal(err)
		}
		if got := worn(t, r); len(got) != 1 || got[boots] != s2 || len(r.Equipment) != len(gear.Slots)+1 {
			t.Fatalf("worn %v of %d items, want only the boots of the other slave", got, len(r.Equipment))
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM slave_equipment WHERE owner_id = $1`, other); n != 1 {
		t.Error("another player's slave was changed")
	}
	testutil.RequireInvariants(t, pool)
}

func TestWearOnlyOwnThings(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u, other := testutil.NewUser(t, pool, 15, 0), testutil.NewUser(t, pool, 15, 0)
	slave, helmet := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 5), testutil.NewOwnedItem(t, pool, u, "helmet", 5)
	theirSlave, theirHelmet := testutil.NewOwnedItem(t, pool, other, gear.TypeSlave, 5), testutil.NewOwnedItem(t, pool, other, "helmet", 5)
	auctionID := testutil.NewAuction(t, pool, testutil.AuctionOpts{})
	var unsold int64
	if err := pool.QueryRow(ctx, `SELECT item_id FROM auctions WHERE id = $1`, auctionID).Scan(&unsold); err != nil {
		t.Fatal(err)
	}
	missing := int64(1 << 40)

	for name, c := range map[string]struct {
		user, item int64
		slave      *int64
		want       error
	}{
		"someone else's item":      {u, theirHelmet, &slave, gear.ErrItemNotFound},
		"take off someone's item":  {u, theirHelmet, nil, gear.ErrItemNotFound},
		"an item still on auction": {u, unsold, &slave, gear.ErrItemNotFound},
		"a slave as equipment":     {u, slave, &slave, gear.ErrItemNotFound},
		"missing item":             {u, missing, &slave, gear.ErrItemNotFound},
		"someone else's slave":     {u, helmet, &theirSlave, gear.ErrSlaveNotFound},
		"equipment as the wearer":  {u, helmet, &helmet, gear.ErrSlaveNotFound},
		"missing slave":            {u, helmet, &missing, gear.ErrSlaveNotFound},
		"missing player":           {missing, helmet, &slave, gear.ErrUserNotFound},
	} {
		if _, err := gear.Wear(ctx, pool, c.user, c.item, c.slave); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want %v", name, err, c.want)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM slave_equipment`); n != 0 {
		t.Fatalf("%d items worn after rejected requests", n)
	}

	// The database refuses it too, and keeps a worn item with its owner.
	if _, err := pool.Exec(ctx, `INSERT INTO slave_equipment (item_id, slave_id, owner_id, slot) VALUES ($1, $2, $3, 'helmet')`, theirHelmet, slave, u); err == nil {
		t.Error("a slave must not wear another player's item")
	}
	if _, err := gear.Wear(ctx, pool, u, helmet, &slave); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE items SET owner_id = $2 WHERE id = $1`, helmet, other); err == nil {
		t.Error("a worn item must not change hands")
	}
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Many requests of one player move a few items between a few slaves at once.
// None may fail (a deadlock or a broken key would), every answer must be a
// consistent roster, and the last word belongs to the constraints.
func TestConcurrentWear(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 15, 0)
	var slaves, items []int64
	for range 3 {
		slaves = append(slaves, testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 5))
		items = append(items, testutil.NewOwnedItem(t, pool, u, "weapon", 5), testutil.NewOwnedItem(t, pool, u, "helmet", 5))
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 25 {
				var slave *int64
				if i := rand.IntN(len(slaves) + 1); i < len(slaves) {
					slave = &slaves[i]
				}
				item := items[rand.IntN(len(items))]
				r, err := gear.Wear(ctx, pool, u, item, slave)
				if err != nil {
					t.Errorf("wear: %v", err)
					return
				}
				if by, ok := worn(t, r)[item]; ok != (slave != nil) || ok && by != *slave {
					t.Errorf("item %d is worn by %d (%v) right after the request", item, by, ok)
				}
			}
		})
	}
	wg.Wait()
	testutil.RequireInvariants(t, pool)
}
