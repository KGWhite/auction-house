package dungeon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/dungeon"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/item"
	"auctionhouse/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Run(m)) }

var rules = dungeon.RulesFromConfig(config.Default())

const strong = 2000 // level of a slave that beats any floor

// reach puts the player at a floor as if they had beaten everything below.
func reach(t *testing.T, pool *pgxpool.Pool, user int64, floor int) {
	t.Helper()
	ctx := context.Background()
	for _, sql := range []string{
		`INSERT INTO dungeon_progress (user_id, floor) VALUES ($1, $2)`,
		`INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) SELECT $1, 'grant', 1, 0, 'dungeon', generate_series(1, $2::int)`,
		`UPDATE users SET gold_available = gold_available + $2 WHERE id = $1`,
	} {
		if _, err := pool.Exec(ctx, sql, user, floor); err != nil {
			t.Fatal(err)
		}
	}
}

func load(t *testing.T, pool *pgxpool.Pool, user int64) dungeon.State {
	t.Helper()
	st, err := dungeon.Load(context.Background(), db.New(pool), rules, user)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func gold(t *testing.T, pool *pgxpool.Pool, user int64) (n int64) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT gold_available FROM users WHERE id = $1`, user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestClimb(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 1, 0)
	a, b := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong), testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong)

	if st := load(t, pool, u); st.Floor != 0 || st.TriesLeft != 3 || st.StarterTaken || len(st.Slaves) != 2 || st.ResetSeconds < 1 || st.ResetSeconds > 86400 {
		t.Fatalf("new player: %+v", st)
	}
	var want int64
	for floor := 1; floor <= dungeon.Floors; floor++ {
		res, err := dungeon.Climb(ctx, pool, rules, u, floor, []int64{b, a}, fmt.Sprint("k", floor))
		if err != nil {
			t.Fatal(err)
		}
		pay := int64(100 + 20*floor)
		if floor%10 == 0 {
			pay *= 2
		}
		if want += pay; !res.Won || res.Gold != pay || gold(t, pool, u) != want {
			t.Fatalf("floor %d: won=%v gold=%d, balance %d, want %d and %d", floor, res.Won, res.Gold, gold(t, pool, u), pay, want)
		}
	}
	if want != 47_400 {
		t.Errorf("the whole dungeon pays %d", want)
	}
	if st := load(t, pool, u); st.Floor != 60 || st.TriesLeft != 3 || !reflect.DeepEqual(st.Team, []int64{b, a}) {
		t.Fatalf("at the top: %+v", st)
	}
	for _, floor := range []int{61, 60, 1} {
		if _, err := dungeon.Climb(ctx, pool, rules, u, floor, []int64{a}, "again"); !errors.Is(err, dungeon.ErrWrongFloor) {
			t.Errorf("floor %d after the top: %v", floor, err)
		}
	}
	testutil.RequireInvariants(t, pool)
}

func TestLosing(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 1, 0)
	weak := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, 0)
	reach(t, pool, u, 49)
	for i := range 3 {
		res, err := dungeon.Climb(ctx, pool, rules, u, 50, []int64{weak}, fmt.Sprint("k", i))
		if err != nil || res.Won || res.Gold != 0 {
			t.Fatalf("fight %d: %+v, %v", i, res, err)
		}
		if st := load(t, pool, u); st.TriesLeft != 2-i || st.Floor != 49 || len(st.Slaves) != 1 {
			t.Fatalf("after %d losses: %+v", i+1, st)
		}
	}
	climb := func(key string) error {
		_, err := dungeon.Climb(ctx, pool, rules, u, 50, []int64{weak}, key)
		return err
	}
	if err := climb("k3"); !errors.Is(err, dungeon.ErrNoTriesLeft) {
		t.Fatalf("fourth fight: %v", err)
	}
	if err := climb("k2"); err != nil {
		t.Fatalf("repeating the last loss: %v", err)
	}

	// The next day brings all tries back, and counting starts again.
	if _, err := pool.Exec(ctx, `UPDATE dungeon_progress SET loss_day = loss_day - 1`); err != nil {
		t.Fatal(err)
	}
	if st := load(t, pool, u); st.TriesLeft != 3 {
		t.Fatalf("next day: %+v", st)
	}
	if err := climb("k4"); err != nil {
		t.Fatal(err)
	}
	if st := load(t, pool, u); st.TriesLeft != 2 {
		t.Fatalf("first loss of the next day: %+v", st)
	}
	testutil.RequireInvariants(t, pool)
}

func TestClimbRefusals(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u, other := testutil.NewUser(t, pool, 1, 0), testutil.NewUser(t, pool, 1, 0)
	slave, sword := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong), testutil.NewOwnedItem(t, pool, u, "weapon", 1)
	theirs := testutil.NewOwnedItem(t, pool, other, gear.TypeSlave, strong)
	for name, c := range map[string]struct {
		user  int64
		floor int
		team  []int64
		want  error
	}{
		"nobody":               {u, 1, nil, dungeon.ErrInvalidTeam},
		"too many":             {u, 1, []int64{1, 2, 3, 4}, dungeon.ErrInvalidTeam},
		"the same slave twice": {u, 1, []int64{slave, slave}, dungeon.ErrInvalidTeam},
		"someone else's slave": {u, 1, []int64{slave, theirs}, dungeon.ErrSlaveNotFound},
		"a sword":              {u, 1, []int64{sword}, dungeon.ErrSlaveNotFound},
		"skipping a floor":     {u, 2, []int64{slave}, dungeon.ErrWrongFloor},
		"floor 0":              {u, 0, []int64{slave}, dungeon.ErrWrongFloor},
		"unknown player":       {1 << 40, 1, []int64{slave}, dungeon.ErrUserNotFound},
	} {
		if _, err := dungeon.Climb(ctx, pool, rules, c.user, c.floor, c.team, "k"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if st := load(t, pool, u); st.TriesLeft != 3 || st.Floor != 0 {
		t.Errorf("refusals changed the state: %+v", st)
	}
}

func TestRepeatedFight(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	u := testutil.NewUser(t, pool, 1, 0)
	a, b := testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong), testutil.NewOwnedItem(t, pool, u, gear.TypeSlave, strong)
	first, err := dungeon.Climb(ctx, pool, rules, u, 1, []int64{a, b}, "k")
	if err != nil {
		t.Fatal(err)
	}
	again, err := dungeon.Climb(ctx, pool, rules, u, 1, []int64{a, b}, "k")
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("repeated: %+v, %v\nfirst: %+v", again, err, first)
	}
	if _, err := dungeon.Climb(ctx, pool, rules, u, 1, []int64{b, a}, "k"); !errors.Is(err, dungeon.ErrKeyReused) {
		t.Errorf("same key, other order: %v", err)
	}
	if _, err := dungeon.Climb(ctx, pool, rules, u, 2, []int64{a, b}, "k"); !errors.Is(err, dungeon.ErrKeyReused) {
		t.Errorf("same key, other floor: %v", err)
	}
	if g := gold(t, pool, u); g != 120 {
		t.Errorf("gold %d", g)
	}
}

// Many requests at once: a floor is beaten and paid once, only three losses
// are possible, and equipment can be changed meanwhile without a deadlock.
func TestConcurrentClimbs(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	winner, loser := testutil.NewUser(t, pool, 1, 0), testutil.NewUser(t, pool, 1, 0)
	s, w := testutil.NewOwnedItem(t, pool, winner, gear.TypeSlave, strong), testutil.NewOwnedItem(t, pool, loser, gear.TypeSlave, 0)
	sword := testutil.NewOwnedItem(t, pool, winner, "weapon", 1)
	reach(t, pool, loser, 49)

	var mu sync.Mutex
	wins, losses := 0, 0
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			res, err := dungeon.Climb(ctx, pool, rules, winner, 1, []int64{s}, fmt.Sprint("w", i))
			if err != nil && !errors.Is(err, dungeon.ErrWrongFloor) {
				t.Errorf("winner: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil && res.Won {
				wins++
			}
		})
		wg.Go(func() {
			_, err := dungeon.Climb(ctx, pool, rules, loser, 50, []int64{w}, fmt.Sprint("l", i))
			if err != nil && !errors.Is(err, dungeon.ErrNoTriesLeft) {
				t.Errorf("loser: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				losses++
			}
		})
		wg.Go(func() {
			if _, err := gear.Wear(ctx, pool, winner, sword, &s); err != nil {
				t.Errorf("wear: %v", err)
			}
		})
	}
	wg.Wait()
	if wins != 1 || losses != 3 || gold(t, pool, winner) != 120 {
		t.Errorf("%d wins, %d losses, %d gold", wins, losses, gold(t, pool, winner))
	}
	testutil.RequireInvariants(t, pool)
}

func TestStarter(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	if _, err := item.SeedTemplates(ctx, db.New(pool)); err != nil {
		t.Fatal(err)
	}
	u := testutil.NewUser(t, pool, 1, 0)
	var mu sync.Mutex
	taken := 0
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			err := dungeon.TakeStarter(ctx, pool, rules, u)
			if err != nil && !errors.Is(err, dungeon.ErrStarterTaken) {
				t.Errorf("take starter: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				taken++
			}
		})
	}
	wg.Wait()
	st := load(t, pool, u)
	if taken != 1 || !st.StarterTaken || len(st.Slaves) != 1 || st.Slaves[0].Name != "見習劍鬥士" || st.Slaves[0].Level != 1 || st.Slaves[0].Kind != dungeon.KindBlade {
		t.Fatalf("taken %d times: %+v", taken, st)
	}
	if _, err := dungeon.Climb(ctx, pool, rules, u, 1, []int64{st.Slaves[0].ID}, "k"); err != nil {
		t.Fatal(err)
	}
	testutil.RequireInvariants(t, pool)
}
