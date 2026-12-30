package httpapi_test

import (
	"fmt"
	"testing"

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
