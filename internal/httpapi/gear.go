package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"auctionhouse/internal/gear"
)

type slaveJSON struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Level int        `json:"level"`
	Base  gear.Stats `json:"base"`
	Total gear.Stats `json:"total"` // with equipment
}

type equipmentJSON struct {
	ownedItemJSON
	SlaveID *int64 `json:"slave_id"` // who wears it, or null
}

type rosterJSON struct {
	Slaves    []slaveJSON     `json:"slaves"`
	Equipment []equipmentJSON `json:"equipment"`
}

func toRosterJSON(r gear.Roster) rosterJSON {
	out := rosterJSON{Slaves: make([]slaveJSON, 0, len(r.Slaves)), Equipment: make([]equipmentJSON, 0, len(r.Equipment))}
	for _, s := range r.Slaves {
		out.Slaves = append(out.Slaves, slaveJSON(s))
	}
	for _, e := range r.Equipment {
		out.Equipment = append(out.Equipment, equipmentJSON{
			ownedItemJSON: ownedItemJSON{ID: e.ID, itemJSON: itemJSON{Name: e.Name, Type: e.Type, Level: e.Level, Stats: e.Stats}},
			SlaveID:       e.WornBy,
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
	writeJSON(w, http.StatusOK, toRosterJSON(roster))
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
		writeJSON(w, http.StatusOK, toRosterJSON(roster))
	}
}
