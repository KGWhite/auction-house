package dungeon_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"auctionhouse/internal/dungeon"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/testutil"
)

func TestExpedition(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 1, 0)
	hero, weak := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong), testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 0)
	reach(t, pool, u, 50)
	start := gold(t, pool, u)
	send := func(floor int, slave int64, key string) (dungeon.Result, error) {
		return dungeon.Expedition(ctx, pool, rules, u, floor, []int64{slave}, key)
	}

	for _, floor := range []int{-1, 0, 51} {
		if _, err := send(floor, hero, "x"); !errors.Is(err, dungeon.ErrNotBeaten) {
			t.Errorf("floor %d: %v", floor, err)
		}
	}
	first, err := send(50, hero, "k1")
	if err != nil || !first.Won || !first.Expedition || first.Gold != 800 {
		t.Fatalf("first: %+v, %v", first, err)
	}
	if again, err := send(50, hero, "k1"); err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("repeated: %+v, %v", again, err)
	}
	// The same key cannot turn an expedition into a climb.
	if _, err := dungeon.Climb(ctx, pool, rules, u, 50, []int64{hero}, "k1"); !errors.Is(err, dungeon.ErrKeyReused) {
		t.Errorf("climb with the key of an expedition: %v", err)
	}
	if res, err := send(1, hero, "k2"); err != nil || res.Gold != 65 {
		t.Fatalf("floor 1: %+v, %v", res, err)
	}
	// A loss uses a try, but none of today's losses.
	if res, err := send(50, weak, "k3"); err != nil || res.Won || res.Gold != 0 {
		t.Fatalf("weak: %+v, %v", res, err)
	}
	st := load(t, pool, u)
	if st.Expeditions != 3 || st.Floor != 50 || st.TriesLeft != 3 || st.NextExpedition <= 119*time.Minute || st.NextExpedition > 2*time.Hour {
		t.Fatalf("after three: %+v", st)
	}
	for i := range 3 {
		if _, err := send(50, hero, fmt.Sprint("m", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := send(50, hero, "n"); !errors.Is(err, dungeon.ErrNoExpeditions) {
		t.Fatalf("seventh: %v", err)
	}
	if got := gold(t, pool, u) - start; got != 4*800+65 {
		t.Errorf("earned %d", got)
	}

	// Tries come back one by one, and no more than six are saved up.
	for hours, want := range map[int]int{1: 0, 2: 1, 5: 2, 12: 6, 100: 6} {
		if _, err := pool.Exec(ctx, `UPDATE dungeon_progress SET expedition_full_at = clock_timestamp() + interval '12 hours' - make_interval(hours => $1)`, hours); err != nil {
			t.Fatal(err)
		}
		if st := load(t, pool, u); st.Expeditions != want {
			t.Errorf("after %d hours: %d tries", hours, st.Expeditions)
		}
	}
	testutil.RequireInvariants(t, pool)
}

func TestConcurrentExpeditions(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 1, 0)
	hero := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong)
	reach(t, pool, u, 10)
	start := gold(t, pool, u)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := dungeon.Expedition(ctx, pool, rules, u, 10, []int64{hero}, fmt.Sprint("k", i)); err != nil && !errors.Is(err, dungeon.ErrNoExpeditions) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := gold(t, pool, u) - start; got != 6*200 {
		t.Errorf("earned %d", got)
	}
	testutil.RequireInvariants(t, pool)
}
