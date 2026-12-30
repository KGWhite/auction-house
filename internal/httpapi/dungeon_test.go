package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"auctionhouse/internal/db"
	"auctionhouse/internal/item"
	"auctionhouse/internal/testutil"
)

func TestDungeon(t *testing.T) {
	h := newHarness(t)
	if _, err := item.SeedTemplates(context.Background(), db.New(h.pool)); err != nil {
		t.Fatal(err)
	}
	u := testutil.NewUser(t, h.pool, 1, 0)
	const path = "/api/me/dungeon"

	if r := h.do("GET", path, 0, ""); r.status != 401 {
		t.Fatalf("anonymous: %d", r.status)
	}
	d := h.do("GET", path, u, "").json()
	if want := []string{"expedition", "floor", "floors", "next", "reset_seconds", "slaves", "starter_available", "team", "tries_left", "tries_per_day", "unlimited"}; !reflect.DeepEqual(keys(d), want) {
		t.Fatalf("keys %v", keys(d))
	}
	next := d["next"].(map[string]any)
	if d["floor"] != 0.0 || d["starter_available"] != true || len(d["team"].([]any)) != 0 || len(d["slaves"].([]any)) != 0 ||
		next["number"] != 1.0 || next["gold"] != 120.0 || len(next["monsters"].([]any)) != 1 {
		t.Fatalf("new player: %v", d)
	}

	r := h.do("POST", path+"/starter", u, "")
	if r.status != 200 || r.json()["starter_available"] != false {
		t.Fatalf("starter: %d %s", r.status, r.raw)
	}
	if r := h.do("POST", path+"/starter", u, ""); r.status != 409 || r.errorField("code") != "starter_taken" {
		t.Fatalf("second starter: %d %s", r.status, r.raw)
	}
	if n := h.do("GET", "/api/me", u, "").json()["inbox_count"]; n != 1.0 {
		t.Errorf("inbox count %v", n)
	}
	slave := r.json()["slaves"].([]any)[0].(map[string]any)
	if slave["kind"] != "blade" || slave["hp"].(float64) <= 0 {
		t.Errorf("slave %v", slave)
	}

	fights := path + "/fights"
	body := func(floor int, team string) string { return fmt.Sprintf(`{"floor": %d, "team": [%s]}`, floor, team) }
	id := fmt.Sprint(int64(slave["id"].(float64)))
	for name, c := range map[string]struct {
		body, key, code string
		status          int
	}{
		"no key":        {body(1, id), "", "missing_idempotency_key", 400},
		"not json":      {"x", "k", "invalid_request", 400},
		"trailing data": {body(1, id) + "x", "k", "invalid_request", 400},
		"no team":       {body(1, ""), "k", "invalid_team", 400},
		"unknown slave": {body(1, "999999"), "k", "slave_not_found", 404},
		"wrong floor":   {body(5, id), "k", "wrong_floor", 409},
	} {
		var hdr []string
		if c.key != "" {
			hdr = []string{"Idempotency-Key", c.key}
		}
		if r := h.do("POST", fights, u, c.body, hdr...); r.status != c.status || r.errorField("code") != c.code {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}

	r = h.do("POST", fights, u, body(1, id), "Idempotency-Key", "k1")
	if r.status != 200 {
		t.Fatalf("fight: %d %s", r.status, r.raw)
	}
	res := r.json()
	if want := []string{"floor", "gold", "monsters", "strikes", "team", "won"}; !reflect.DeepEqual(keys(res), want) || len(res["strikes"].([]any)) == 0 {
		t.Fatalf("result %s", r.raw)
	}
	if again := h.do("POST", fights, u, body(1, id), "Idempotency-Key", "k1"); !reflect.DeepEqual(again.json(), res) {
		t.Errorf("repeated fight differs: %s", again.raw)
	}
	d = h.do("GET", path, u, "").json()
	if res["won"] == true && (d["floor"] != 1.0 || d["tries_left"] != 3.0) || res["won"] == false && (d["floor"] != 0.0 || d["tries_left"] != 2.0) {
		t.Errorf("won=%v, then %v", res["won"], d)
	}

	// An expedition needs a beaten floor.
	exps := path + "/expeditions"
	if res["won"] == false {
		if r := h.do("POST", exps, u, body(1, id), "Idempotency-Key", "e0"); r.status != 409 || r.errorField("code") != "floor_not_beaten" {
			t.Fatalf("expedition to an unbeaten floor: %d %s", r.status, r.raw)
		}
		return
	}
	if e := d["expedition"].(map[string]any); e["tries"] != 6.0 || e["max"] != 6.0 || e["next_seconds"] != 0.0 || e["interval_seconds"] != 7200.0 || !reflect.DeepEqual(e["gold"], []any{65.0}) {
		t.Fatalf("expedition %v", e)
	}
	for i := range 6 {
		r := h.do("POST", exps, u, body(1, id), "Idempotency-Key", fmt.Sprint("e", i))
		if r.status != 200 || r.json()["expedition"] != true {
			t.Fatalf("expedition %d: %d %s", i, r.status, r.raw)
		}
	}
	if r := h.do("POST", exps, u, body(1, id), "Idempotency-Key", "e6"); r.status != 409 || r.errorField("code") != "no_expeditions_left" {
		t.Fatalf("seventh expedition: %d %s", r.status, r.raw)
	}
	testutil.RequireInvariants(t, h.pool)
}

func TestDungeonTeam(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := item.SeedTemplates(ctx, db.New(h.pool)); err != nil {
		t.Fatal(err)
	}
	u, other := testutil.NewUser(t, h.pool, 1, 0), testutil.NewUser(t, h.pool, 1, 0)
	own := func(owner int64, typ string) int64 {
		var id int64
		if err := h.pool.QueryRow(ctx, `INSERT INTO items (template_id, level, owner_id) SELECT id, 1, $1 FROM item_templates WHERE type = $2 ORDER BY id LIMIT 1 RETURNING id`, owner, typ).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b, c, d := own(u, "slave"), own(u, "slave"), own(u, "slave"), own(u, "slave")
	helmet, foreign := own(u, "helmet"), own(other, "slave")
	const path = "/api/me/dungeon/team"
	team := func(ids ...int64) string {
		raw, _ := json.Marshal(map[string]any{"team": append([]int64{}, ids...)})
		return string(raw)
	}
	saved := func() string { return fmt.Sprint(h.do("GET", "/api/me/dungeon", u, "").json()["team"]) }

	if r := h.do("PUT", path, 0, team(a)); r.status != 401 {
		t.Fatalf("anonymous: %d", r.status)
	}
	r := h.do("PUT", path, u, team(c, a, b))
	want := fmt.Sprint([]any{float64(c), float64(a), float64(b)})
	if r.status != 200 || fmt.Sprint(r.json()["team"]) != want || saved() != want {
		t.Fatalf("save: %d %s, then %s", r.status, r.raw, saved())
	}
	for name, bad := range map[string]struct {
		body, code string
		status     int
	}{
		"empty":         {team(), "invalid_team", 400},
		"missing":       {"{}", "invalid_team", 400},
		"twice":         {team(a, a), "invalid_team", 400},
		"four":          {team(a, b, c, d), "invalid_team", 400},
		"not a slave":   {team(a, helmet), "slave_not_found", 404},
		"not theirs":    {team(a, foreign), "slave_not_found", 404},
		"not json":      {"x", "invalid_request", 400},
		"trailing data": {team(a) + "x", "invalid_request", 400},
	} {
		if r := h.do("PUT", path, u, bad.body); r.status != bad.status || r.errorField("code") != bad.code {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}
	if saved() != want {
		t.Errorf("a refused team changed the saved one to %s", saved())
	}
	// Choosing a team is not a visit that costs anything.
	if s := h.do("GET", "/api/me/dungeon", u, "").json(); s["tries_left"] != 3.0 || s["starter_available"] != true || s["floor"] != 0.0 {
		t.Errorf("state %v", s)
	}
}
