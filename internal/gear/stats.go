// Package gear owns what players do with the items they have won: slaves, the
// equipment they wear and the combat stats that result.
package gear

// TypeSlave is the type of the items that wear the others.
const TypeSlave = "slave"

// Slots are the places where a slave can wear equipment, one item in each. An
// item fits the slot that is named like its type.
var Slots = []string{"weapon", "shield", "armor", "helmet", "gloves", "boots", "ring", "amulet"}

// Stats are the combat values of a slave or a piece of equipment.
type Stats struct {
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Agility int `json:"agility"`
}

// At returns the stats of an item of the given level whose template has the
// stats s: 5% more per level, rounded down, the same growth as its price.
func (s Stats) At(level int) Stats {
	grow := func(v int) int { return v * (20 + level) / 20 }
	return Stats{Attack: grow(s.Attack), Defense: grow(s.Defense), Agility: grow(s.Agility)}
}

// Add returns the sum of both stats.
func (s Stats) Add(o Stats) Stats {
	return Stats{Attack: s.Attack + o.Attack, Defense: s.Defense + o.Defense, Agility: s.Agility + o.Agility}
}

// ItemStats is At for the columns of a database row.
func ItemStats(attack, defense, agility, level int32) Stats {
	return Stats{Attack: int(attack), Defense: int(defense), Agility: int(agility)}.At(int(level))
}
