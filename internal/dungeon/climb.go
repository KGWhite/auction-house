// Package dungeon lets a player's slaves fight their way up, floor by floor.
package dungeon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"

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
	Unlimited    bool   // for test players: losses are counted, but never use up the tries
}

// RulesFromConfig extracts the dungeon rules from the configuration.
func RulesFromConfig(c config.Config) Rules {
	return Rules{GoldBase: c.DungeonGoldBase, GoldPerFloor: c.DungeonGoldPerFloor, LossesPerDay: c.DungeonLossesPerDay, TimeZone: c.DungeonTimeZone}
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
	Team         []int64 // the last one, front to back
	Slaves       []Slave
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
	if r.Unlimited {
		st.TriesLeft = r.LossesPerDay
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
	Floor    int         `json:"floor"`
	Gold     int64       `json:"gold"` // received for a win
	Team     []Combatant `json:"team"`
	Monsters []Combatant `json:"monsters"`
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
	if len(team) < 1 || len(team) > TeamSize {
		return Result{}, ErrInvalidTeam
	}
	for i, id := range team {
		if slices.Contains(team[:i], id) {
			return Result{}, ErrInvalidTeam
		}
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
			if res.Floor != floor || !slices.Equal(res.teamIDs(), team) {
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
		if floor != st.Floor+1 || floor > Floors {
			return ErrWrongFloor
		}
		if st.TriesLeft == 0 {
			return ErrNoTriesLeft
		}
		if res, err = fight(FloorAt(floor), st.Slaves, team); err != nil {
			return err
		}
		if res.Won {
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
