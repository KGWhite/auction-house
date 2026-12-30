package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/dungeon"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/notify"
)

type dungeonJSON struct {
	Floor            int                `json:"floor"` // the highest beaten
	Floors           int                `json:"floors"`
	Next             *floorJSON         `json:"next"` // null at the top
	TriesLeft        int                `json:"tries_left"`
	TriesPerDay      int                `json:"tries_per_day"`
	Unlimited        bool               `json:"unlimited"` // a test player: neither losses nor expeditions use up tries
	ResetSeconds     int64              `json:"reset_seconds"`
	StarterAvailable bool               `json:"starter_available"`
	Team             []int64            `json:"team"` // the one chosen last, front to back; empty before the first
	Slaves           []dungeonSlaveJSON `json:"slaves"`
	Expedition       expeditionJSON     `json:"expedition"`
}

// expeditionJSON is about fighting on beaten floors again.
type expeditionJSON struct {
	Tries           int     `json:"tries"` // that can be used now
	Max             int     `json:"max"`
	NextSeconds     int64   `json:"next_seconds"` // until one more; 0 when none is missing
	IntervalSeconds int64   `json:"interval_seconds"`
	Gold            []int64 `json:"gold"` // for a win on each beaten floor, from floor 1
}

type floorJSON struct {
	Number   int           `json:"number"`
	Region   string        `json:"region"`
	Boss     bool          `json:"boss"`
	Gold     int64         `json:"gold"`
	Monsters []monsterJSON `json:"monsters"`
}

type monsterJSON struct {
	Name  string     `json:"name"`
	Art   string     `json:"art"`
	Level int        `json:"level"`
	Stats gear.Stats `json:"stats"`
	HP    int        `json:"hp"`
}

type dungeonSlaveJSON struct {
	ID    int64        `json:"id"`
	Name  string       `json:"name"`
	Level int          `json:"level"`
	Kind  dungeon.Kind `json:"kind"`
	Stats gear.Stats   `json:"stats"` // with equipment
	HP    int          `json:"hp"`
}

func toDungeonJSON(st dungeon.State, rules dungeon.Rules) dungeonJSON {
	out := dungeonJSON{
		Floor: st.Floor, Floors: dungeon.Floors, TriesLeft: st.TriesLeft, TriesPerDay: rules.LossesPerDay, Unlimited: rules.Unlimited, ResetSeconds: st.ResetSeconds,
		StarterAvailable: !st.StarterTaken, Team: append([]int64{}, st.Team...), Slaves: make([]dungeonSlaveJSON, 0, len(st.Slaves)),
	}
	exp := rules.Expedition
	out.Expedition = expeditionJSON{
		Tries: st.Expeditions, Max: exp.Max, NextSeconds: ceilSeconds(st.NextExpedition), IntervalSeconds: ceilSeconds(exp.Interval), Gold: []int64{},
	}
	for n := 1; n <= min(st.Floor, dungeon.Floors); n++ {
		out.Expedition.Gold = append(out.Expedition.Gold, exp.Reward(n))
	}
	if st.Floor < dungeon.Floors {
		f := dungeon.FloorAt(st.Floor + 1)
		out.Next = &floorJSON{Number: f.Number, Region: f.Region, Boss: f.Boss, Gold: rules.Reward(f)}
		for _, m := range f.Monsters {
			out.Next.Monsters = append(out.Next.Monsters, monsterJSON{Name: m.Name, Art: m.Art, Level: m.Level, Stats: m.Stats, HP: dungeon.HP(m.Stats)})
		}
	}
	for _, s := range st.Slaves {
		out.Slaves = append(out.Slaves, dungeonSlaveJSON{ID: s.ID, Name: s.Name, Level: s.Level, Kind: s.Kind, Stats: s.Total, HP: dungeon.HP(s.Total)})
	}
	return out
}

func ceilSeconds(d time.Duration) int64 { return int64((d + time.Second - 1) / time.Second) }

func (s *Server) dungeonRules(uid int64) dungeon.Rules {
	rules := dungeon.RulesFromConfig(s.cfg)
	rules.Unlimited = s.cfg.IsTester(uid)
	return rules
}

func (s *Server) getDungeon(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	s.writeDungeon(w, r, uid)
}

func (s *Server) writeDungeon(w http.ResponseWriter, r *http.Request, uid int64) {
	rules := s.dungeonRules(uid)
	st, err := dungeon.Load(r.Context(), s.queries, rules, uid)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDungeonJSON(st, rules))
}

// fightFloor sends a team to the player's next floor and answers with the
// whole course of the fight.
func (s *Server) fightFloor(w http.ResponseWriter, r *http.Request) { s.fight(w, r, dungeon.Climb) }

// startExpedition does the same on a floor that is already beaten.
func (s *Server) startExpedition(w http.ResponseWriter, r *http.Request) {
	s.fight(w, r, dungeon.Expedition)
}

type fightFunc func(ctx context.Context, pool *pgxpool.Pool, r dungeon.Rules, userID int64, floor int, team []int64, key string) (dungeon.Result, error)

func (s *Server) fight(w http.ResponseWriter, r *http.Request, enter fightFunc) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var req struct {
		Floor int     `json:"floor"`
		Team  []int64 `json:"team"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", `body must be {"floor": <integer>, "team": [<slave id>, ...]}`)
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unexpected data after the JSON body")
		return
	}

	res, err := enter(r.Context(), s.pool, s.dungeonRules(uid), uid, req.Floor, req.Team, key)
	switch {
	case errors.Is(err, dungeon.ErrInvalidTeam):
		writeError(w, http.StatusBadRequest, "invalid_team", "a team is 1 to 3 different slaves")
	case errors.Is(err, dungeon.ErrSlaveNotFound):
		writeError(w, http.StatusNotFound, "slave_not_found", "you do not own this slave")
	case errors.Is(err, dungeon.ErrWrongFloor):
		writeError(w, http.StatusConflict, "wrong_floor", "this is not your next floor")
	case errors.Is(err, dungeon.ErrNoTriesLeft):
		writeError(w, http.StatusConflict, "no_tries_left", "no tries left today")
	case errors.Is(err, dungeon.ErrNotBeaten):
		writeError(w, http.StatusConflict, "floor_not_beaten", "you have not beaten this floor yet")
	case errors.Is(err, dungeon.ErrNoExpeditions):
		writeError(w, http.StatusConflict, "no_expeditions_left", "no expeditions left for now")
	case errors.Is(err, dungeon.ErrKeyReused):
		writeError(w, http.StatusUnprocessableEntity, "idempotency_key_reused", "this Idempotency-Key was already used for a different fight")
	case errors.Is(err, dungeon.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
	case err != nil:
		s.internalError(w, err)
	default:
		if res.Won {
			s.pub.Publish(notify.Change{Users: []int64{uid}})
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// saveTeam remembers the team between visits, and answers with the whole state.
// It says what the team should be, so it can be repeated without an Idempotency-Key.
func (s *Server) saveTeam(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Team []int64 `json:"team"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", `body must be {"team": [<slave id>, ...]}`)
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unexpected data after the JSON body")
		return
	}

	err := dungeon.SaveTeam(r.Context(), s.pool, uid, req.Team)
	switch {
	case errors.Is(err, dungeon.ErrInvalidTeam):
		writeError(w, http.StatusBadRequest, "invalid_team", "a team is 1 to 3 different slaves")
	case errors.Is(err, dungeon.ErrSlaveNotFound):
		writeError(w, http.StatusNotFound, "slave_not_found", "you do not own this slave")
	case errors.Is(err, dungeon.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
	case err != nil:
		s.internalError(w, err)
	default:
		s.writeDungeon(w, r, uid)
	}
}

// takeStarter needs no Idempotency-Key: repeating it answers starter_taken.
func (s *Server) takeStarter(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	err := dungeon.TakeStarter(r.Context(), s.pool, dungeon.RulesFromConfig(s.cfg), uid)
	switch {
	case errors.Is(err, dungeon.ErrStarterTaken):
		writeError(w, http.StatusConflict, "starter_taken", "you already got your free slave")
	case errors.Is(err, dungeon.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
	case err != nil:
		s.internalError(w, err)
	default:
		s.pub.Publish(notify.Change{Users: []int64{uid}})
		s.writeDungeon(w, r, uid)
	}
}
