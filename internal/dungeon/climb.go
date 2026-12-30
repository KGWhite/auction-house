// Package dungeon lets a player's slaves fight their way up, floor by floor.
package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/wallet"
)

var (
	// ErrInvalidTeam means the team is empty, too large or names a slave twice.
	ErrInvalidTeam = errors.New("dungeon: a team is 1 to 3 different slaves")
	// ErrSlaveNotFound means a member of the team is not the player's slave.
	ErrSlaveNotFound = gear.ErrSlaveNotFound
	// ErrWrongFloor means the floor is not the one above the highest beaten.
	ErrWrongFloor = errors.New("dungeon: not the next floor")
	// ErrNoTriesLeft means the player has lost too often today.
	ErrNoTriesLeft = errors.New("dungeon: no tries left today")
	// ErrKeyReused means the key belongs to a fight on another floor or with another team.
	ErrKeyReused = errors.New("dungeon: idempotency key reused")
	// ErrNotBeaten means an expedition to a floor the player has not beaten yet.
	ErrNotBeaten = errors.New("dungeon: floor not beaten yet")
	// ErrNoExpeditions means the player has to wait for the next expedition.
	ErrNoExpeditions = errors.New("dungeon: no expeditions left")
	// ErrStarterTaken means the player already got their free slave.
	ErrStarterTaken = errors.New("dungeon: starter already taken")
	// ErrUserNotFound is returned when the player does not exist.
	ErrUserNotFound = wallet.ErrUserNotFound
)

// Rules decide what a floor pays and how often a player may lose.
type Rules struct {
	GoldBase     int64
	GoldPerFloor int64
	LossesPerDay int
	TimeZone     string // days change at midnight here
	Unlimited    bool   // for test players: neither losses nor expeditions use up tries

	Expedition ExpeditionRules
}

// ExpeditionRules decide what fighting on a beaten floor again pays, and how often.
type ExpeditionRules struct {
	Interval     time.Duration // one try comes back this often
	Max          int           // the most tries a player can have
	GoldBase     int64
	GoldPerFloor int64
}

// Reward is the gold for winning on the given floor again. A boss pays no
// extra: that would make the last boss the only floor worth visiting.
func (r ExpeditionRules) Reward(floor int) int64 { return r.GoldBase + r.GoldPerFloor*int64(floor) }

// tries turns the time until a player has all tries into how many they have
// now and when the next one comes back (0 when none is missing).
func (r ExpeditionRules) tries(untilFull time.Duration) (left int, next time.Duration) {
	if untilFull <= 0 {
		return r.Max, 0
	}
	missing := min(int((untilFull+r.Interval-1)/r.Interval), r.Max)
	return r.Max - missing, untilFull - time.Duration(missing-1)*r.Interval
}

// RulesFromConfig extracts the dungeon rules from the configuration.
func RulesFromConfig(c config.Config) Rules {
	return Rules{GoldBase: c.DungeonGoldBase, GoldPerFloor: c.DungeonGoldPerFloor, LossesPerDay: c.DungeonLossesPerDay, TimeZone: c.DungeonTimeZone,
		Expedition: ExpeditionRules{Interval: c.ExpeditionInterval, Max: c.ExpeditionMax, GoldBase: c.ExpeditionGoldBase, GoldPerFloor: c.ExpeditionGoldPerFloor}}
}

// Reward is the gold for beating a floor for the first time.
func (r Rules) Reward(f Floor) int64 {
	gold := r.GoldBase + r.GoldPerFloor*int64(f.Number)
	if f.Boss {
		gold *= 2
	}
	return gold
}

// Slave is a slave that can be sent into the dungeon.
type Slave struct {
	gear.Slave
	Kind Kind
}

// State is how far a player has come.
type State struct {
	Floor        int   // the highest beaten
	TriesLeft    int   // how many fights may still be lost today
	ResetSeconds int64 // until all tries are back
	StarterTaken bool
	Team         []int64 // the one chosen last, front to back; may name slaves the player no longer has
	Slaves       []Slave

	Expeditions    int           // how many can be started now
	NextExpedition time.Duration // until one more; 0 when none is missing
}

// Load returns the player's state.
func Load(ctx context.Context, q *db.Queries, r Rules, userID int64) (State, error) {
	row, err := q.GetDungeon(ctx, db.GetDungeonParams{UserID: userID, TimeZone: r.TimeZone})
	if err != nil {
		return State{}, fmt.Errorf("load dungeon progress: %w", err)
	}
	roster, err := gear.Load(ctx, q, userID)
	if err != nil {
		return State{}, err
	}
	st := State{
		Floor: int(row.Floor), TriesLeft: max(0, r.LossesPerDay-int(row.LossesToday)), ResetSeconds: row.ResetSeconds,
		StarterTaken: row.StarterTaken, Team: row.Team,
	}
	st.Expeditions, st.NextExpedition = r.Expedition.tries(time.Duration(row.ExpeditionFullMs) * time.Millisecond)
	if r.Unlimited {
		st.TriesLeft = r.LossesPerDay
		st.Expeditions, st.NextExpedition = r.Expedition.Max, 0
	}
	for _, s := range roster.Slaves {
		st.Slaves = append(st.Slaves, Slave{Slave: s, Kind: KindOf(s.Base)})
	}
	return st, nil
}

// Combatant is a participant in the report of a fight.
type Combatant struct {
	SlaveID int64      `json:"slave_id,omitempty"` // 0 for a monster
	Name    string     `json:"name"`
	Art     string     `json:"art,omitempty"` // of a monster
	Level   int        `json:"level"`
	Stats   gear.Stats `json:"stats"`
	HP      int        `json:"hp"`
}

// Result is the full report of a fight. It is stored, so fields must stay
// readable by later versions.
type Result struct {
	Floor      int         `json:"floor"`
	Expedition bool        `json:"expedition,omitempty"`
	Gold       int64       `json:"gold"` // received for a win
	Team       []Combatant `json:"team"`
	Monsters   []Combatant `json:"monsters"`
	Battle
}

func (r Result) teamIDs() []int64 {
	var ids []int64
	for _, c := range r.Team {
		ids = append(ids, c.SlaveID)
	}
	return ids
}

// Climb sends the team, front to back, to the given floor, which must be the
// player's next one. A win opens the floor above and pays the reward; a loss
// uses up one of today's tries and nothing else. Repeating the last fight with
// the same key returns its result without fighting again.
//
// The player's row is locked first, so all of this happens once however many
// requests arrive, and no equipment changes during a fight. Nothing here waits
// for an auction, so it cannot deadlock with bids and settlements.
func Climb(ctx context.Context, pool *pgxpool.Pool, r Rules, userID int64, floor int, team []int64, key string) (Result, error) {
	return enter(ctx, pool, r, userID, floor, team, key, false)
}

// Expedition sends the team to a floor the player has already beaten. Won or
// lost it uses one try, and a win pays gold every time. It changes neither the
// highest floor nor today's losses. Otherwise it works like Climb.
func Expedition(ctx context.Context, pool *pgxpool.Pool, r Rules, userID int64, floor int, team []int64, key string) (Result, error) {
	return enter(ctx, pool, r, userID, floor, team, key, true)
}

func checkTeam(team []int64) error {
	if len(team) < 1 || len(team) > TeamSize {
		return ErrInvalidTeam
	}
	for i, id := range team {
		if slices.Contains(team[:i], id) {
			return ErrInvalidTeam
		}
	}
	return nil
}

// SaveTeam remembers the team, front to back, that the player wants to send
// next. Repeating a call changes nothing. Every fight saves its team as well.
func SaveTeam(ctx context.Context, pool *pgxpool.Pool, userID int64, team []int64) error {
	if err := checkTeam(team); err != nil {
		return err
	}
	return db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		roster, err := gear.Load(ctx, q, userID)
		if err != nil {
			return err
		}
		for _, id := range team {
			if !slices.ContainsFunc(roster.Slaves, func(s gear.Slave) bool { return s.ID == id }) {
				return ErrSlaveNotFound
			}
		}
		if err := q.EnterDungeon(ctx, userID); err != nil {
			return fmt.Errorf("enter dungeon: %w", err)
		}
		if err := q.SaveDungeonTeam(ctx, db.SaveDungeonTeamParams{UserID: userID, Team: team}); err != nil {
			return fmt.Errorf("save team: %w", err)
		}
		return nil
	})
}

func enter(ctx context.Context, pool *pgxpool.Pool, r Rules, userID int64, floor int, team []int64, key string, expedition bool) (Result, error) {
	if err := checkTeam(team); err != nil {
		return Result{}, err
	}
	var res Result
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		stored, err := q.GetDungeonReplay(ctx, db.GetDungeonReplayParams{UserID: userID, Key: key})
		if err == nil {
			if err := json.Unmarshal(stored, &res); err != nil {
				return fmt.Errorf("read stored fight: %w", err)
			}
			if res.Floor != floor || res.Expedition != expedition || !slices.Equal(res.teamIDs(), team) {
				return ErrKeyReused
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find stored fight: %w", err)
		}

		st, err := Load(ctx, q, r, userID)
		if err != nil {
			return err
		}
		switch {
		case expedition && (floor < 1 || floor > min(st.Floor, Floors)):
			return ErrNotBeaten
		case expedition && st.Expeditions == 0:
			return ErrNoExpeditions
		case !expedition && (floor != st.Floor+1 || floor > Floors):
			return ErrWrongFloor
		case !expedition && st.TriesLeft == 0:
			return ErrNoTriesLeft
		}
		if res, err = fight(FloorAt(floor), st.Slaves, team); err != nil {
			return err
		}
		res.Expedition = expedition
		if res.Won && expedition {
			res.Gold = r.Expedition.Reward(floor)
		} else if res.Won {
			res.Gold = r.Reward(FloorAt(floor))
		}
		return save(ctx, q, r, userID, res, key)
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

func fight(f Floor, slaves []Slave, team []int64) (Result, error) {
	res := Result{Floor: f.Number}
	var us []Fighter
	for _, id := range team {
		i := slices.IndexFunc(slaves, func(s Slave) bool { return s.ID == id })
		if i < 0 {
			return Result{}, ErrSlaveNotFound
		}
		s := slaves[i]
		us = append(us, Fighter{Stats: s.Total, Kind: s.Kind})
		res.Team = append(res.Team, Combatant{SlaveID: s.ID, Name: s.Name, Level: s.Level, Stats: s.Total, HP: HP(s.Total)})
	}
	for _, m := range f.Monsters {
		res.Monsters = append(res.Monsters, Combatant{Name: m.Name, Art: m.Art, Level: m.Level, Stats: m.Stats, HP: HP(m.Stats)})
	}
	res.Battle = Fight(us, f.fighters(), rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))
	return res, nil
}

func save(ctx context.Context, q *db.Queries, r Rules, userID int64, res Result, key string) error {
	report, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("write fight: %w", err)
	}
	if err := q.EnterDungeon(ctx, userID); err != nil {
		return fmt.Errorf("enter dungeon: %w", err)
	}
	if res.Expedition {
		cost := r.Expedition.Interval
		if r.Unlimited {
			cost = 0
		}
		count, err := q.SaveExpedition(ctx, db.SaveExpeditionParams{
			UserID: userID, IntervalMs: cost.Milliseconds(), Won: res.Won, Team: res.teamIDs(), LastKey: &key, LastResult: report,
		})
		if err != nil {
			return fmt.Errorf("save expedition: %w", err)
		}
		if !res.Won {
			return nil
		}
		return wallet.GrantExpedition(ctx, q, userID, res.Gold, count)
	}
	if !res.Won {
		err := q.SaveDungeonLoss(ctx, db.SaveDungeonLossParams{UserID: userID, TimeZone: r.TimeZone, Team: res.teamIDs(), LastKey: &key, LastResult: report})
		if err != nil {
			return fmt.Errorf("save loss: %w", err)
		}
		return nil
	}
	if err := q.SaveDungeonWin(ctx, db.SaveDungeonWinParams{UserID: userID, Floor: int32(res.Floor), Team: res.teamIDs(), LastKey: &key, LastResult: report}); err != nil {
		return fmt.Errorf("save win: %w", err)
	}
	return wallet.GrantDungeon(ctx, q, userID, res.Gold, int64(res.Floor))
}

// TakeStarter gives the player their one free slave, so that nobody has to win
// an auction before the first fight.
func TakeStarter(ctx context.Context, pool *pgxpool.Pool, r Rules, userID int64) error {
	return db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		row, err := q.GetDungeon(ctx, db.GetDungeonParams{UserID: userID, TimeZone: r.TimeZone})
		if err != nil {
			return fmt.Errorf("load dungeon progress: %w", err)
		}
		if row.StarterTaken {
			return ErrStarterTaken
		}
		id, err := q.CreateStarterSlave(ctx, userID)
		if err != nil {
			return fmt.Errorf("create starter: %w", err)
		}
		if err := q.EnterDungeon(ctx, userID); err != nil {
			return fmt.Errorf("enter dungeon: %w", err)
		}
		if err := q.SetDungeonStarter(ctx, db.SetDungeonStarterParams{UserID: userID, StarterItemID: &id}); err != nil {
			return fmt.Errorf("record starter: %w", err)
		}
		if _, err := q.InsertInbox(ctx, db.InsertInboxParams{UserID: userID, ItemID: &id, Message: "地下城新手奴隸"}); err != nil {
			return fmt.Errorf("insert inbox: %w", err)
		}
		return nil
	})
}
