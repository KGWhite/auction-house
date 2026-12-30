package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/db"
	"auctionhouse/internal/gear"
	"auctionhouse/internal/item"
	"auctionhouse/internal/notify"
	"auctionhouse/internal/supply"
)

type meJSON struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Level         int    `json:"level"`
	LevelBracket  int    `json:"level_bracket"`
	GoldAvailable int64  `json:"gold_available"`
	GoldFrozen    int64  `json:"gold_frozen"`
	InboxCount    int64  `json:"inbox_count"`
	Tester        bool   `json:"tester"` // see config.Config.TestPlayers
	XP            struct {
		Current int64  `json:"current"` // progress since the last level-up
		Needed  *int64 `json:"needed"`  // for the next level; null at the last level
	} `json:"xp"`
	Supply struct {
		Amount          int64 `json:"amount"`
		WaitSeconds     int64 `json:"wait_seconds"` // 0 when it can be claimed
		IntervalSeconds int64 `json:"interval_seconds"`
	} `json:"supply"`
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	players, err := s.loadPlayers(r.Context(), []int64{uid})
	if err != nil {
		s.internalError(w, err)
		return
	}
	if len(players) == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
		return
	}
	writeJSON(w, http.StatusOK, players[0])
}

// loadPlayers returns the private state of the given players, in no particular
// order and without unknown ids.
func (s *Server) loadPlayers(ctx context.Context, ids []int64) ([]meJSON, error) {
	rules := supply.RulesFromConfig(s.cfg)
	rows, err := s.queries.ListPlayerStates(ctx, db.ListPlayerStatesParams{Ids: ids, IntervalMs: rules.Interval.Milliseconds()})
	if err != nil {
		return nil, fmt.Errorf("load players: %w", err)
	}
	out := make([]meJSON, 0, len(rows))
	for _, row := range rows {
		u := row.User
		me := meJSON{
			ID: u.ID, Name: u.Name, Level: int(u.Level), LevelBracket: auction.Bracket(int(u.Level)),
			GoldAvailable: u.GoldAvailable, GoldFrozen: u.GoldFrozen, InboxCount: row.InboxCount,
			Tester: s.cfg.IsTester(u.ID),
		}
		if need := s.auction.Rules().Levels.XPToNext(int(u.Level)); need > 0 {
			// More than needed only after the settings changed; the next win uses it up.
			me.XP.Current, me.XP.Needed = min(u.Xp-u.LevelXp, need), &need
		}
		me.Supply.Amount = rules.Amount(int(u.Level))
		me.Supply.WaitSeconds = row.SupplyWaitSeconds
		me.Supply.IntervalSeconds = ceilSeconds(rules.Interval)
		out = append(out, me)
	}
	return out, nil
}

// claimSupply needs no Idempotency-Key: repeating a claim that went through
// answers supply_not_ready and pays nothing.
func (s *Server) claimSupply(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	amount, err := supply.Claim(r.Context(), s.pool, supply.RulesFromConfig(s.cfg), uid)
	if errors.Is(err, supply.ErrNotReady) {
		writeError(w, http.StatusConflict, "supply_not_ready", "the next supply is not ready yet")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.pub.Publish(notify.Change{Users: []int64{uid}})
	writeJSON(w, http.StatusOK, map[string]any{"amount": amount})
}

type ownedItemJSON struct {
	ID int64 `json:"id"`
	itemJSON
}

type inboxJSON struct {
	ID        int64          `json:"id"`
	Message   string         `json:"message"`
	CreatedAt time.Time      `json:"created_at"`
	AuctionID *int64         `json:"auction_id"`
	Item      *ownedItemJSON `json:"item"`
	PricePaid *int64         `json:"price_paid"`
	SellPrice *int64         `json:"sell_price"` // null when it cannot be sold
}

func (s *Server) getInbox(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.queries.ListInbox(r.Context(), uid)
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]inboxJSON, 0, len(rows))
	for _, row := range rows {
		e := inboxJSON{ID: row.ID, Message: row.Message, CreatedAt: row.CreatedAt, AuctionID: row.AuctionID, PricePaid: row.PricePaid}
		if row.StartPrice != nil {
			e.SellPrice = s.sellPrice(*row.StartPrice)
		}
		if row.ItemID != nil && row.ItemName != nil && row.ItemType != nil && row.ItemLevel != nil {
			e.Item = &ownedItemJSON{ID: *row.ItemID, itemJSON: itemJSON{
				Name: *row.ItemName, Type: *row.ItemType, Level: int(*row.ItemLevel),
				Stats: gear.ItemStats(*row.Attack, *row.Defense, *row.Agility, *row.ItemLevel),
			}}
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type ledgerEntryJSON struct {
	ID             int64     `json:"id"`
	EntryType      string    `json:"entry_type"`
	DeltaAvailable int64     `json:"delta_available"`
	DeltaFrozen    int64     `json:"delta_frozen"`
	RefType        string    `json:"ref_type"`
	RefID          int64     `json:"ref_id"`
	CreatedAt      time.Time `json:"created_at"`
}

const (
	defaultLedgerLimit = 50
	maxLedgerLimit     = 200
)

// getLedger lists the player's ledger newest first. Pagination is keyset-based:
// pass the previous response's next_before_id as before_id for the next page.
func (s *Server) getLedger(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	limit, beforeID := defaultLedgerLimit, int64(0)
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLedgerLimit {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	if v := r.URL.Query().Get("before_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "before_id must be a non-negative integer")
			return
		}
		beforeID = n
	}
	rows, err := s.queries.ListLedger(r.Context(), db.ListLedgerParams{UserID: uid, BeforeID: beforeID, RowLimit: int32(limit + 1)})
	if err != nil {
		s.internalError(w, err)
		return
	}
	var next *int64
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1].ID
		next = &last
	}
	entries := make([]ledgerEntryJSON, 0, len(rows))
	for _, e := range rows {
		entries = append(entries, ledgerEntryJSON{
			ID: e.ID, EntryType: e.EntryType, DeltaAvailable: e.DeltaAvailable, DeltaFrozen: e.DeltaFrozen,
			RefType: e.RefType, RefID: e.RefID, CreatedAt: e.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "next_before_id": next})
}

// --- development-only endpoints ---

type userJSON struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Level        int    `json:"level"`
	LevelBracket int    `json:"level_bracket"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.queries.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]userJSON, 0, len(users))
	for _, u := range users {
		out = append(out, toUserJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) devRefresh(w http.ResponseWriter, r *http.Request) {
	res, err := item.Refresh(r.Context(), s.pool, s.cfg, nil)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"round_id": res.RoundID, "auctions": res.Auctions})
}
