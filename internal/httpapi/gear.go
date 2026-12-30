package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"auctionhouse/internal/gear"
	"auctionhouse/internal/notify"
)

type slaveJSON struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Level int        `json:"level"`
	Base  gear.Stats `json:"base"`
	Total gear.Stats `json:"total"` // with equipment

	SellPrice *int64 `json:"sell_price"` // null when it cannot be sold
}

type equipmentJSON struct {
	ownedItemJSON
	SlaveID   *int64 `json:"slave_id"`   // who wears it, or null
	SellPrice *int64 `json:"sell_price"` // null when it cannot be sold
}

type rosterJSON struct {
	Slaves    []slaveJSON     `json:"slaves"`
	Equipment []equipmentJSON `json:"equipment"`
}

// sellPrice returns what the player gets for an item, or nil when it cannot be sold.
func (s *Server) sellPrice(startPrice int64) *int64 {
	if p := gear.SellPrice(startPrice, s.cfg.SellPercent); p > 0 {
		return &p
	}
	return nil
}

func (s *Server) toRosterJSON(r gear.Roster) rosterJSON {
	out := rosterJSON{Slaves: make([]slaveJSON, 0, len(r.Slaves)), Equipment: make([]equipmentJSON, 0, len(r.Equipment))}
	for _, sl := range r.Slaves {
		out.Slaves = append(out.Slaves, slaveJSON{ID: sl.ID, Name: sl.Name, Level: sl.Level, Base: sl.Base, Total: sl.Total, SellPrice: s.sellPrice(sl.StartPrice)})
	}
	for _, e := range r.Equipment {
		out.Equipment = append(out.Equipment, equipmentJSON{
			ownedItemJSON: ownedItemJSON{ID: e.ID, itemJSON: itemJSON{Name: e.Name, Type: e.Type, Level: e.Level, Stats: e.Stats}},
			SlaveID:       e.WornBy,
			SellPrice:     s.sellPrice(e.StartPrice),
		})
	}
	return out
}

func (s *Server) getRoster(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	roster, err := gear.Load(r.Context(), s.queries, uid)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toRosterJSON(roster))
}

// wearEquipment sets which slave wears an item and answers with the whole
// roster, because another slave or item may have changed as well. It says where
// the item should be, so it can be repeated without an Idempotency-Key.
func (s *Server) wearEquipment(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	itemID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "item_not_found", "you do not own this equipment")
		return
	}
	// Raw, to tell null (take it off) from a missing field.
	var req struct {
		SlaveID json.RawMessage `json:"slave_id"`
	}
	var slaveID *int64
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	if err := dec.Decode(&req); err != nil || req.SlaveID == nil || json.Unmarshal(req.SlaveID, &slaveID) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", `body must be {"slave_id": <integer or null>}`)
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unexpected data after the JSON body")
		return
	}

	roster, err := gear.Wear(r.Context(), s.pool, uid, itemID, slaveID)
	s.writeRoster(w, roster, err)
}

// takeOffAll takes everything off one slave. It can be repeated as well.
func (s *Server) takeOffAll(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	slaveID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "slave_not_found", "you do not own this slave")
		return
	}
	roster, err := gear.TakeOffAll(r.Context(), s.pool, uid, slaveID)
	s.writeRoster(w, roster, err)
}

// sellItem needs no Idempotency-Key: an item is sold once, and repeating the
// request answers with the same gold.
func (s *Server) sellItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	itemID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "item_not_found", "you do not own this item")
		return
	}
	gold, err := gear.Sell(r.Context(), s.pool, s.cfg.SellPercent, uid, itemID)
	switch {
	case errors.Is(err, gear.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "item_not_found", "you do not own this item")
	case errors.Is(err, gear.ErrNotSellable):
		writeError(w, http.StatusConflict, "not_sellable", "this item cannot be sold")
	case errors.Is(err, gear.ErrWorn):
		writeError(w, http.StatusConflict, "item_worn", "take the equipment off first")
	case errors.Is(err, gear.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
	case err != nil:
		s.internalError(w, err)
	default:
		s.pub.Publish(notify.Change{Users: []int64{uid}})
		writeJSON(w, http.StatusOK, map[string]any{"gold": gold})
	}
}

// writeRoster answers a change of equipment with its outcome.
func (s *Server) writeRoster(w http.ResponseWriter, roster gear.Roster, err error) {
	switch {
	case errors.Is(err, gear.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "item_not_found", "you do not own this equipment")
	case errors.Is(err, gear.ErrSlaveNotFound):
		writeError(w, http.StatusNotFound, "slave_not_found", "you do not own this slave")
	case errors.Is(err, gear.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown player")
	case err != nil:
		s.internalError(w, err)
	default:
		writeJSON(w, http.StatusOK, s.toRosterJSON(roster))
	}
}
