package dungeon

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"

	"auctionhouse/internal/gear"
)

const (
	// MaxRounds is how long the team has to win; after that it has lost.
	MaxRounds = 30

	// Agility gives a chance to dodge a hit and one to strike twice. Each is
	// this times the fighter's share of both fighters' agility.
	agilityChance = 0.4
	// Every hit is up to this much stronger or weaker.
	damageSpread = 0.1
	// A guard takes this much less damage while someone stands behind it.
	guardReduction = 0.2
	// Whoever is hit by a net fighter strikes this much weaker the next time.
	netWeakening = 0.3
)

// Kind is the fighting style of a slave.
type Kind string

const (
	KindBlade Kind = "blade" // no special rule, but the highest attack
	KindGuard Kind = "guard" // see guardReduction
	KindNet   Kind = "net"   // see netWeakening
)

// KindOf returns the style that a slave's own stats, without equipment, stand for.
func KindOf(base gear.Stats) Kind {
	switch {
	case base.Defense > base.Attack && base.Defense > base.Agility:
		return KindGuard
	case base.Agility > base.Attack && base.Agility > base.Defense:
		return KindNet
	}
	return KindBlade
}

// HP is how much damage a fighter with the given stats can take.
func HP(s gear.Stats) int { return max(1, s.Attack+2*s.Defense+s.Agility) }

// Fighter is one participant of a battle. Monsters have no kind.
type Fighter struct {
	Stats gear.Stats
	Kind  Kind
}

// Strike is one attack. Fighters are numbered through both sides: first the
// team from front to back, then the monsters.
type Strike struct {
	Round  int  `json:"round"`
	By     int  `json:"by"`
	At     int  `json:"at"`
	Again  bool `json:"again,omitempty"`  // the second strike in one turn
	Dodged bool `json:"dodged,omitempty"` // no damage
	Netted bool `json:"netted,omitempty"` // the target's next strike is weaker
	Damage int  `json:"damage"`
	HPLeft int  `json:"hp_left"` // of the target
}

// Battle is the course of a fight.
type Battle struct {
	Won     bool     `json:"won"`
	Strikes []Strike `json:"strikes"`
}

// Fight lets the team fight the monsters. Whoever has more agility strikes
// first in each round, always at the front-most opponent still standing.
func Fight(team, monsters []Fighter, rng *rand.Rand) Battle {
	type state struct {
		Fighter
		id, hp int
		netted bool
	}
	all := make([]*state, 0, len(team)+len(monsters))
	for _, f := range slices.Concat(team, monsters) {
		all = append(all, &state{Fighter: f, id: len(all), hp: HP(f.Stats)})
	}
	sides := [2][]*state{all[:len(team)], all[len(team):]}
	side := func(s *state) int {
		if s.id < len(team) {
			return 0
		}
		return 1
	}
	standing := func(side int) (front *state, n int) {
		for _, s := range sides[side] {
			if s.hp > 0 {
				if n++; front == nil {
					front = s
				}
			}
		}
		return front, n
	}
	order := slices.Clone(all)
	slices.SortStableFunc(order, func(a, b *state) int { return cmp.Compare(b.Stats.Agility, a.Stats.Agility) })

	var b Battle
	for round := 1; round <= MaxRounds; round++ {
		for _, by := range order {
			for again := false; by.hp > 0; again = true {
				at, n := standing(1 - side(by))
				share := 0.5
				if sum := by.Stats.Agility + at.Stats.Agility; sum > 0 {
					share = float64(by.Stats.Agility) / float64(sum)
				}
				twice := !again && rng.Float64() < agilityChance*share

				st := Strike{Round: round, By: by.id, At: at.id, Again: again}
				if rng.Float64() < agilityChance*(1-share) {
					st.Dodged = true
				} else {
					attack := float64(by.Stats.Attack)
					damage := attack * attack / max(1, attack+float64(at.Stats.Defense))
					damage *= 1 + damageSpread*(2*rng.Float64()-1)
					if by.netted {
						damage *= 1 - netWeakening
					}
					if at.Kind == KindGuard && n > 1 {
						damage *= 1 - guardReduction
					}
					st.Damage = min(at.hp, max(1, int(math.Round(damage))))
					at.hp -= st.Damage
					if by.Kind == KindNet && at.hp > 0 {
						at.netted, st.Netted = true, true
					}
				}
				by.netted = false
				st.HPLeft = at.hp
				b.Strikes = append(b.Strikes, st)
				if front, _ := standing(1 - side(by)); front == nil {
					b.Won = side(by) == 0
					return b
				}
				if !twice {
					break
				}
			}
		}
	}
	return b
}
