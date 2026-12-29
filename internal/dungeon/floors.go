package dungeon

import (
	"fmt"
	"math"

	"auctionhouse/internal/gear"
)

const (
	// Floors is the height of the dungeon. Ten floors belong to each level
	// bracket that has auctions (0-59).
	Floors = 60
	// FloorsPerRegion is the number of floors that share a scene and end with a boss.
	FloorsPerRegion = 10
	// TeamSize is the most slaves that can fight together.
	TeamSize = 3

	// Strength of a boss and of each member of a full group, compared to one
	// well equipped slave of that floor. See TestDifficulty for what they lead to.
	bossStrength  = 1.8
	groupStrength = 1.05
)

// Monster is an opponent on a floor.
type Monster struct {
	Name  string
	Art   string // which picture shows it: "<region>" or "<region>-boss"
	Level int
	Stats gear.Stats
}

// Floor is one level of the dungeon.
type Floor struct {
	Number   int
	Region   string
	Boss     bool
	Monsters []Monster // front to back
}

type region struct{ name, monster, boss string }

var regions = [Floors / FloorsPerRegion]region{
	{"地下獸欄", "巨鼠", "獸欄之王"},
	{"廢棄水道", "沼澤鱷", "水道巨蟒"},
	{"骸骨墓道", "骸骨兵", "骸骨統帥"},
	{"熔火鍛坊", "熔岩獵犬", "鑄鐵巨人"},
	{"迷宮深處", "石像鬼", "迷宮牛頭人"},
	{"冥府之門", "幽影鬥士", "三頭冥犬"},
}

// How the strength of a monster is divided over attack, defense and agility.
var (
	thick  = monsterKind{"厚皮的", 0.31, 0.44, 0.25}
	fierce = monsterKind{"兇猛的", 0.40, 0.33, 0.27}
	swift  = monsterKind{"迅捷的", 0.33, 0.31, 0.36}
	boss   = monsterKind{"", 0.36, 0.36, 0.28}

	groups = [3][TeamSize]monsterKind{{thick, fierce, swift}, {thick, swift, fierce}, {thick, fierce, fierce}}
)

type monsterKind struct {
	prefix                   string
	attack, defense, agility float64
}

// The sum of all stats of one well equipped slave at the time a player is
// expected to reach a floor: the best equipment of the matching auctions. In
// between it grows by the same factor from floor to floor. The first floors are
// for a single slave without equipment.
var strengths = [][2]float64{{1, 100}, {10, 587}, {15, 740}, {20, 1394}, {30, 1752}, {40, 3510}, {50, 4105}, {60, 7545}}

func strength(floor int) float64 {
	f := float64(floor)
	for i := 1; i < len(strengths); i++ {
		if from, to := strengths[i-1], strengths[i]; f <= to[0] {
			return from[1] * math.Pow(to[1]/from[1], (f-from[0])/(to[0]-from[0]))
		}
	}
	return strengths[len(strengths)-1][1]
}

// FloorAt returns floor n, from 1 to Floors.
func FloorAt(n int) Floor {
	if n < 1 || n > Floors {
		panic(fmt.Sprintf("dungeon: no floor %d", n))
	}
	r := (n - 1) / FloorsPerRegion
	f := Floor{Number: n, Region: regions[r].name, Boss: n%FloorsPerRegion == 0}
	add := func(k monsterKind, name, art string, scale float64) {
		total := strength(n) * scale
		f.Monsters = append(f.Monsters, Monster{Name: k.prefix + name, Art: art, Level: n, Stats: gear.Stats{
			Attack: int(total * k.attack), Defense: int(total * k.defense), Agility: int(total * k.agility),
		}})
	}
	art := fmt.Sprint(r + 1)
	if f.Boss {
		add(boss, regions[r].boss, art+"-boss", bossStrength)
		return f
	}
	group := groups[n%len(groups)]
	switch {
	case n <= 3:
		add(group[n%TeamSize], regions[r].monster, art, 1)
	case n <= 6:
		add(group[0], regions[r].monster, art, groupStrength)
		add(group[1], regions[r].monster, art, groupStrength)
	default:
		for _, k := range group {
			add(k, regions[r].monster, art, groupStrength)
		}
	}
	return f
}

func (f Floor) fighters() []Fighter {
	out := make([]Fighter, 0, len(f.Monsters))
	for _, m := range f.Monsters {
		out = append(out, Fighter{Stats: m.Stats})
	}
	return out
}
