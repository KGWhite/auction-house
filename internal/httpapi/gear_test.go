package httpapi_test

import (
	"fmt"
	"testing"

	"auctionhouse/internal/config"
	"auctionhouse/internal/testutil"
)

func TestRosterAndWear(t *testing.T) {
	h := newHarness(t)
	u, other := testutil.NewUser(t, h.pool, 15, 0), testutil.NewUser(t, h.pool, 15, 0)
	if r := h.do("GET", "/api/me/roster", u, ""); r.status != 200 || string(r.raw) != "{\"slaves\":[],\"equipment\":[]}\n" {
		t.Fatalf("empty roster: %d %s", r.status, r.raw)
	}
	slave := testutil.NewOwnedItem(t, h.pool, u, "slave", 0)
	boots := testutil.NewOwnedItem(t, h.pool, u, "boots", 10)
	path := fmt.Sprintf("/api/me/equipment/%d", boots)

	check := func(r response, total float64, wornBy any) {
		t.Helper()
		if r.status != 200 {
			t.Fatalf("status %d: %s", r.status, r.raw)
		}
		s := r.json()["slaves"].([]any)[0].(map[string]any)
		e := r.json()["equipment"].([]any)[0].(map[string]any)
		if s["base"].(map[string]any)["agility"] != 100.0 || s["total"].(map[string]any)["agility"] != total ||
			e["slave_id"] != wornBy || e["type"] != "boots" || e["stats"].(map[string]any)["agility"] != 150.0 {
			t.Fatalf("unexpected roster %s", r.raw)
		}
	}
	on := fmt.Sprintf(`{"slave_id": %d}`, slave)
	check(h.do("PUT", path, u, on), 250, float64(slave))
	check(h.do("GET", "/api/me/roster", u, ""), 250, float64(slave))
	check(h.do("PUT", path, u, `{"slave_id": null}`), 100, nil)
	check(h.do("PUT", path, u, on), 250, float64(slave))
	all := fmt.Sprintf("/api/me/slaves/%d/equipment", slave)
	for _, c := range []struct {
		path string
		user int64
		want int
		code string
	}{
		{all, 0, 401, "unauthorized"},
		{all, other, 404, "slave_not_found"},
		{"/api/me/slaves/abc/equipment", u, 404, "slave_not_found"},
	} {
		if r := h.do("DELETE", c.path, c.user, ""); r.status != c.want || r.errorField("code") != c.code {
			t.Errorf("DELETE %s: %d %s", c.path, r.status, r.raw)
		}
	}
	check(h.do("GET", "/api/me/roster", u, ""), 250, float64(slave))
	check(h.do("DELETE", all, u, ""), 100, nil)

	for _, c := range []struct {
		path string
		user int64
		body string
		want int
		code string
	}{
		{path, 0, on, 401, "unauthorized"},
		{path, u, `{}`, 400, "invalid_request"},
		{path, u, `{"slave_id": "x"}`, 400, "invalid_request"},
		{path, u, on + `x`, 400, "invalid_request"},
		{path, u, fmt.Sprintf(`{"slave_id": %d}`, boots), 404, "slave_not_found"},
		{path, other, on, 404, "item_not_found"},
		{"/api/me/equipment/abc", u, on, 404, "item_not_found"},
	} {
		if r := h.do("PUT", c.path, c.user, c.body); r.status != c.want || r.errorField("code") != c.code {
			t.Errorf("PUT %s %s: %d %s", c.path, c.body, r.status, r.raw)
		}
	}
	if r := h.do("GET", "/api/me/roster", 0, ""); r.status != 401 {
		t.Errorf("anonymous roster: %d", r.status)
	}
}

func TestSellItem(t *testing.T) {
	h := newHarness(t)
	u, other := testutil.NewUser(t, h.pool, 15, 1000), testutil.NewUser(t, h.pool, 15, 0)
	slave, boots := testutil.NewWonItem(t, h.pool, u, "slave", 0, 400, 500), testutil.NewWonItem(t, h.pool, u, "boots", 0, 90, 90)
	starter := testutil.NewOwnedItem(t, h.pool, u, "slave", 0)
	if r := h.do("PUT", fmt.Sprintf("/api/me/equipment/%d", boots), u, fmt.Sprintf(`{"slave_id": %d}`, slave)); r.status != 200 {
		t.Fatalf("wear: %d %s", r.status, r.raw)
	}
	path := func(id int64) string { return fmt.Sprintf("/api/me/items/%d/sale", id) }

	prices := map[float64]any{}
	roster := h.do("GET", "/api/me/roster", u, "").json()
	for _, e := range append(roster["slaves"].([]any), roster["equipment"].([]any)...) {
		prices[e.(map[string]any)["id"].(float64)] = e.(map[string]any)["sell_price"]
	}
	if prices[float64(slave)] != 100.0 || prices[float64(boots)] != 22.0 || prices[float64(starter)] != nil {
		t.Fatalf("prices %v", prices)
	}
	if e := h.do("GET", "/api/me/inbox", u, "").json()["items"].([]any); len(e) != 2 || e[0].(map[string]any)["sell_price"] != 22.0 {
		t.Fatalf("inbox %v", e)
	}

	for _, c := range []struct {
		path string
		user int64
		want int
		code string
	}{
		{path(slave), 0, 401, "unauthorized"},
		{path(slave), other, 404, "item_not_found"},
		{"/api/me/items/abc/sale", u, 404, "item_not_found"},
		{path(starter), u, 409, "not_sellable"},
		{path(boots), u, 409, "item_worn"},
	} {
		if r := h.do("POST", c.path, c.user, ""); r.status != c.want || r.errorField("code") != c.code {
			t.Errorf("POST %s: %d %s", c.path, r.status, r.raw)
		}
	}

	for range 2 { // the second is a retry
		if r := h.do("POST", path(slave), u, ""); r.status != 200 || r.json()["gold"] != 100.0 {
			t.Fatalf("sell: %d %s", r.status, r.raw)
		}
	}
	// Left are the boots and the free slave.
	if me := h.do("GET", "/api/me", u, "").json(); me["gold_available"] != 1100.0 || me["inbox_count"] != 2.0 {
		t.Errorf("me %v", me)
	}
	if e := h.do("GET", "/api/me/inbox", u, "").json()["items"].([]any); len(e) != 1 || e[0].(map[string]any)["item"].(map[string]any)["type"] != "boots" {
		t.Errorf("inbox after the sale %v", e)
	}
	testutil.RequireInvariants(t, h.pool)

	off := newHarnessOn(t, h.pool, func(c *config.Config) { c.SellPercent = 0 })
	if e := off.do("GET", "/api/me/inbox", u, "").json()["items"].([]any); e[0].(map[string]any)["sell_price"] != nil {
		t.Errorf("inbox while selling is off %v", e)
	}
}

// Selling members of the saved team leaves the rest of it usable.
func TestSellTeamMember(t *testing.T) {
	h := newHarness(t)
	u := testutil.NewUser(t, h.pool, 15, 0)
	a, b := testutil.NewWonItem(t, h.pool, u, "slave", 0, 400, 500), testutil.NewWonItem(t, h.pool, u, "slave", 0, 400, 500)
	save := func(team string) response { return h.do("PUT", "/api/me/dungeon/team", u, `{"team": `+team+`}`) }
	fight := func(team, key string) response {
		return h.do("POST", "/api/me/dungeon/fights", u, `{"floor": 1, "team": `+team+`}`, "Idempotency-Key", key)
	}
	both, left := fmt.Sprintf("[%d,%d]", a, b), fmt.Sprintf("[%d]", b)
	if r := save(both); r.status != 200 {
		t.Fatalf("save: %d %s", r.status, r.raw)
	}
	if r := h.do("POST", fmt.Sprintf("/api/me/items/%d/sale", a), u, ""); r.status != 200 {
		t.Fatalf("sell: %d %s", r.status, r.raw)
	}
	if r := h.do("GET", "/api/me/dungeon", u, ""); r.status != 200 || len(r.json()["slaves"].([]any)) != 1 {
		t.Errorf("dungeon: %d %s", r.status, r.raw)
	}
	for name, r := range map[string]response{"save": save(both), "fight": fight(both, "k1")} {
		if r.status != 404 || r.errorField("code") != "slave_not_found" {
			t.Errorf("%s with a sold slave: %d %s", name, r.status, r.raw)
		}
	}
	if r := save(left); r.status != 200 {
		t.Errorf("save the rest: %d %s", r.status, r.raw)
	}
	if r := fight(left, "k2"); r.status != 200 {
		t.Errorf("fight with the rest: %d %s", r.status, r.raw)
	}
	testutil.RequireInvariants(t, h.pool)
}

func TestFilterSlavesAndEquipment(t *testing.T) {
	h := newHarness(t)
	if r := h.do("POST", "/api/dev/refresh", 0, ""); r.status != 200 {
		t.Fatal(r.status)
	}
	testutil.NewAuction(t, h.pool, testutil.AuctionOpts{}) // a weapon
	for typ, want := range map[string]int{"": 1, "equipment": 1, "weapon": 1, "slave": 0} {
		r := h.do("GET", "/api/auctions?type="+typ, 0, "")
		if r.status != 200 || len(r.json()["auctions"].([]any)) != want {
			t.Errorf("type %q: %d %s", typ, r.status, r.raw)
		}
	}
}
