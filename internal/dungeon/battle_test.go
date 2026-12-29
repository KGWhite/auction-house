package dungeon

import (
	"math/rand/v2"
	"testing"

	"auctionhouse/internal/gear"
	"auctionhouse/internal/item"
)

// slave returns a slave from the auctions as a fighter: b(lade), g(uard) or
// n(et), of the best tier for its level, with or without a full set of
// equipment of that level.
func slave(t testing.TB, kind rune, level int, equipped bool) Fighter {
	t.Helper()
	want := map[rune]Kind{'b': KindBlade, 'g': KindGuard, 'n': KindNet}[kind]
	best := map[string]item.Template{}
	for _, tm := range item.DefaultTemplates() {
		if tm.MinLevel > level || tm.Type == gear.TypeSlave && KindOf(tm.Stats) != want {
			continue
		}
		if tm.MinLevel > best[tm.Type].MinLevel {
			best[tm.Type] = tm
		}
	}
	f := Fighter{Stats: best[gear.TypeSlave].Stats.At(level), Kind: want}
	if equipped {
		for _, slot := range gear.Slots {
			f.Stats = f.Stats.Add(best[slot].Stats.At(level))
		}
	}
	return f
}

func team(t testing.TB, kinds string, level int, equipped bool) []Fighter {
	var out []Fighter
	for _, k := range kinds {
		out = append(out, slave(t, k, level, equipped))
	}
	return out
}

func winRate(f []Fighter, floor int) float64 {
	const n = 3000
	rng := rand.New(rand.NewPCG(1, uint64(floor)))
	m := FloorAt(floor).fighters()
	wins := 0
	for range n {
		if Fight(f, m, rng).Won {
			wins++
		}
	}
	return float64(wins) / n
}

// The numbers are tuned so that a full team in the best equipment of a bracket
// beats its boss more often than not, but only when it stands in a sensible
// order and mixes the kinds. If this fails after changing item stats, the
// strengths in floors.go have to follow.
func TestDifficulty(t *testing.T) {
	for level := 9; level <= 59; level += 10 {
		rate := map[string]float64{}
		for _, kinds := range []string{"gnb", "bng", "bbb", "ggg", "nnn"} {
			rate[kinds] = winRate(team(t, kinds, level, true), level+1)
		}
		t.Logf("level %d against floor %d: %v", level, level+1, rate)
		if r := rate["gnb"]; r < 0.6 || r > 0.8 {
			t.Errorf("level %d: the best team wins %.0f%%", level, 100*r)
		}
		if rate["bng"] > 0.35 {
			t.Errorf("level %d: the wrong order still wins %.0f%%", level, 100*rate["bng"])
		}
		for _, same := range []string{"bbb", "ggg", "nnn"} {
			if rate[same] > rate["gnb"]-0.15 {
				t.Errorf("level %d: %s wins %.0f%%, too close to a mixed team", level, same, 100*rate[same])
			}
		}
	}
}

// A new player only has the starter: it must win something, but not go far.
func TestFirstFloorsForTheStarter(t *testing.T) {
	starter := team(t, "b", 1, false)
	for floor, want := range map[int][2]float64{1: {0.9, 1}, 2: {0.6, 1}, 3: {0.3, 1}, 5: {0, 0.05}} {
		if r := winRate(starter, floor); r < want[0] || r > want[1] {
			t.Errorf("floor %d: the starter wins %.0f%%", floor, 100*r)
		}
	}
}

func TestFloors(t *testing.T) {
	names := map[string]bool{}
	previous := 0
	for n := 1; n <= Floors; n++ {
		f := FloorAt(n)
		total := 0
		for _, m := range f.Monsters {
			if m.Name == "" || m.Art == "" || m.Stats.Attack < 1 || m.Stats.Defense < 1 || m.Stats.Agility < 1 {
				t.Errorf("floor %d: %+v", n, m)
			}
			names[m.Name] = true
			total = max(total, m.Stats.Attack+m.Stats.Defense+m.Stats.Agility)
		}
		if f.Boss != (n%10 == 0) || f.Boss != (len(f.Monsters) == 1 && n > 3) || len(f.Monsters) > TeamSize {
			t.Errorf("floor %d: boss=%v with %d monsters", n, f.Boss, len(f.Monsters))
		}
		if !f.Boss {
			if total <= previous {
				t.Errorf("floor %d is not stronger than the one before", n)
			}
			previous = total
		}
	}
	if len(names) != 6*4 {
		t.Errorf("%d names", len(names))
	}
}

func TestKindOf(t *testing.T) {
	kinds := map[Kind]int{}
	for _, tm := range item.DefaultTemplates() {
		if tm.Type != gear.TypeSlave {
			continue
		}
		kinds[KindOf(tm.Stats)]++
		// Rounding must not change what a slave is.
		for level := range 60 {
			if KindOf(tm.Stats.At(level)) != KindOf(tm.Stats) {
				t.Errorf("%s changes its kind at level %d", tm.Name, level)
			}
		}
	}
	if kinds[KindBlade] != 4 || kinds[KindGuard] != 4 || kinds[KindNet] != 4 {
		t.Errorf("kinds %v", kinds)
	}
}

// Replays every strike and checks it against the rules.
func TestFightFollowsTheRules(t *testing.T) {
	us := team(t, "gnb", 19, true)
	for seed := range uint64(300) {
		floor := FloorAt(17 + int(seed%5))
		them := floor.fighters()
		b := Fight(us, them, rand.New(rand.NewPCG(seed, 0)))
		all := append(append([]Fighter{}, us...), them...)
		hp := make([]int, len(all))
		for i, f := range all {
			hp[i] = HP(f.Stats)
		}
		front := func(from, to int) int {
			for i := from; i < to; i++ {
				if hp[i] > 0 {
					return i
				}
			}
			return -1
		}
		last := Strike{Round: 1}
		for i, st := range b.Strikes {
			target := front(0, len(us))
			if st.By < len(us) {
				target = front(len(us), len(all))
			}
			if hp[st.By] <= 0 || st.At != target {
				t.Fatalf("seed %d strike %d: %+v, front is %d, hp %v", seed, i, st, target, hp)
			}
			if st.Again && (last.By != st.By || last.Again) || st.Round < last.Round || st.Round > MaxRounds {
				t.Fatalf("seed %d strike %d: %+v after %+v", seed, i, st, last)
			}
			if st.Dodged != (st.Damage == 0) || st.HPLeft != hp[st.At]-st.Damage || st.HPLeft < 0 {
				t.Fatalf("seed %d strike %d: %+v with %d hp", seed, i, st, hp[st.At])
			}
			hp[st.At], last = st.HPLeft, st
		}
		weWon, theyWon := front(len(us), len(all)) < 0, front(0, len(us)) < 0
		if b.Won != weWon || weWon && theyWon || !weWon && !theyWon && last.Round != MaxRounds {
			t.Fatalf("seed %d: won=%v, hp %v, last %+v", seed, b.Won, hp, last)
		}
	}
}

func TestFightTimesOut(t *testing.T) {
	wall := Fighter{Stats: gear.Stats{Attack: 1, Defense: 100000, Agility: 1}}
	b := Fight([]Fighter{wall}, []Fighter{wall}, rand.New(rand.NewPCG(1, 1)))
	if b.Won || b.Strikes[len(b.Strikes)-1].Round != MaxRounds {
		t.Fatalf("won=%v after round %d", b.Won, b.Strikes[len(b.Strikes)-1].Round)
	}
	// Nothing in the stats may break the arithmetic.
	Fight([]Fighter{{}}, []Fighter{{}}, rand.New(rand.NewPCG(1, 1)))
}

func BenchmarkFight(b *testing.B) {
	us, them := team(b, "gnb", 29, true), FloorAt(29).fighters()
	rng := rand.New(rand.NewPCG(1, 1))
	for b.Loop() {
		Fight(us, them, rng)
	}
}
