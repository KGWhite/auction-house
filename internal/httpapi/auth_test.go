package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"auctionhouse/internal/config"
	"auctionhouse/internal/httpapi"
	"auctionhouse/internal/testutil"
)

func prod(c *config.Config) { c.AppEnv = "prod" }

// send performs a request and returns the response with its session cookie, if one was set.
func (h *harness) send(method, path, body string, cookie *http.Cookie, headers ...string) (response, *http.Cookie) {
	h.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	var set *http.Cookie
	if cs := rec.Result().Cookies(); len(cs) > 0 {
		set = cs[0]
	}
	return response{status: rec.Code, raw: rec.Body.Bytes(), t: h.t}, set
}

func creds(name, password string) string {
	return fmt.Sprintf(`{"name": %q, "password": %q}`, name, password)
}

func (h *harness) mustRegister(name, password string) *http.Cookie {
	h.t.Helper()
	r, c := h.send("POST", "/api/register", creds(name, password), nil)
	if r.status != 201 || c == nil {
		h.t.Fatalf("register: %d %s cookie=%v", r.status, r.raw, c)
	}
	return c
}

func TestRegisterThenBidWithSession(t *testing.T) {
	h := newHarness(t, prod, func(c *config.Config) { c.StartingLevel, c.StartingGold = 15, 5000 })
	c := h.mustRegister("新玩家", "correct horse")
	if c.Name != httpapi.SessionCookie || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.MaxAge <= 0 {
		t.Fatalf("cookie attributes: %+v", c)
	}

	s, _ := h.send("GET", "/api/session", "", c)
	p := s.json()["player"].(map[string]any)
	if p["name"] != "新玩家" || p["level"] != 15.0 || s.json()["dev_mode"] != false {
		t.Fatalf("session %s", s.raw)
	}
	a := testutil.NewAuction(t, h.pool, testutil.AuctionOpts{StartPrice: 1000})
	if r, _ := h.send("POST", fmt.Sprintf("/api/auctions/%d/bids", a), `{"amount":1000}`, c, "Idempotency-Key", "k"); r.status != 200 {
		t.Fatalf("bid: %d %s", r.status, r.raw)
	}
	me, _ := h.send("GET", "/api/me", "", c)
	if me.json()["gold_available"] != 4000.0 || me.json()["gold_frozen"] != 1000.0 {
		t.Fatalf("me %s", me.raw)
	}
	if v, _ := h.send("GET", fmt.Sprintf("/api/auctions/%d", a), "", c); v.json()["is_mine"] != true {
		t.Fatalf("view %s", v.raw)
	}
	testutil.RequireInvariants(t, h.pool)

	// The raw token and password are not stored.
	var leaked int
	if err := h.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM sessions WHERE token_hash = convert_to($1, 'UTF8'))
		+ (SELECT count(*) FROM user_credentials WHERE password_hash NOT LIKE '$argon2id$%')`, c.Value).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("leaked=%d err=%v", leaked, err)
	}
}

func TestDevHeaderCannotOverrideSessionOutsideDev(t *testing.T) {
	h := newHarness(t, prod)
	victim := testutil.NewUser(t, h.pool, 15, 5000)
	c := h.mustRegister("attacker", "password-1")
	r, _ := h.send("GET", "/api/me", "", c, httpapi.DevUserHeader, fmt.Sprint(victim))
	if r.status != 200 || r.json()["name"] != "attacker" {
		t.Fatalf("%d %s", r.status, r.raw)
	}
}

func TestLoginAndLogout(t *testing.T) {
	h := newHarness(t, prod)
	first := h.mustRegister("Alice", "password-1")

	for _, body := range []string{creds("Alice", "wrong-password"), creds("nobody", "password-1"), creds("", "")} {
		if r, c := h.send("POST", "/api/login", body, nil); r.status != 401 || r.errorField("code") != "invalid_credentials" || c != nil {
			t.Fatalf("%s: %d %s", body, r.status, r.raw)
		}
	}
	// Case and full-width variants are the same player.
	r, second := h.send("POST", "/api/login", creds("ＡＬＩＣＥ", "password-1"), nil)
	if r.status != 200 || second == nil || second.Value == first.Value {
		t.Fatalf("login: %d %s", r.status, r.raw)
	}
	for _, c := range []*http.Cookie{first, second} {
		if r, _ := h.send("GET", "/api/me", "", c); r.status != 200 {
			t.Fatalf("me: %d", r.status)
		}
	}
	r, cleared := h.send("POST", "/api/logout", "", second)
	if r.status != 204 || cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("logout: %d %+v", r.status, cleared)
	}
	if r, _ := h.send("GET", "/api/me", "", second); r.status != 401 {
		t.Fatalf("a logged out session still works: %d", r.status)
	}
	if r, _ := h.send("GET", "/api/me", "", first); r.status != 200 {
		t.Fatalf("logout ended another session: %d", r.status)
	}
}

func TestExpiredAndUnknownSessions(t *testing.T) {
	h := newHarness(t, prod)
	c := h.mustRegister("Alice", "password-1")
	if _, err := h.pool.Exec(context.Background(), `UPDATE sessions SET expires_at = now()`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*http.Cookie{c, {Name: httpapi.SessionCookie, Value: "made-up"}} {
		if r, _ := h.send("GET", "/api/me", "", c); r.status != 401 {
			t.Errorf("me: %d", r.status)
		}
		if r, _ := h.send("GET", "/api/session", "", c); r.status != 200 || r.json()["player"] != nil {
			t.Errorf("session: %d %s", r.status, r.raw)
		}
		if r, _ := h.send("GET", "/api/auctions", "", c); r.status != 200 {
			t.Errorf("browsing with a stale cookie: %d", r.status)
		}
	}
}

func TestRegisterValidation(t *testing.T) {
	h := newHarness(t, prod)
	h.mustRegister("Alice", "password-1")
	cases := []struct {
		body   string
		status int
		code   string
	}{
		{creds("alice", "password-2"), 409, "name_taken"},
		{creds("x", "password-1"), 400, "invalid_name"},
		{creds(strings.Repeat("名", 21), "password-1"), 400, "invalid_name"},
		{creds("a b", "password-1"), 400, "invalid_name"},
		{creds("bob\u200b", "password-1"), 400, "invalid_name"},
		{creds("bob", "short"), 400, "invalid_password"},
		{creds("bob", strings.Repeat("p", 257)), 400, "invalid_password"},
		{`not json`, 400, "invalid_request"},
	}
	for _, c := range cases {
		if r, _ := h.send("POST", "/api/register", c.body, nil); r.status != c.status || r.errorField("code") != c.code {
			t.Errorf("%s: %d %s", c.body, r.status, r.raw)
		}
	}
}

func TestConcurrentRegistrationOfOneName(t *testing.T) {
	h := newHarness(t, prod)
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	for i := range statuses {
		wg.Go(func() {
			r, _ := h.send("POST", "/api/register", creds("Alice", "password-1"), nil)
			statuses[i] = r.status
		})
	}
	wg.Wait()
	created := 0
	for _, s := range statuses {
		if s == 201 {
			created++
		} else if s != 409 {
			t.Errorf("status %d", s)
		}
	}
	if created != 1 {
		t.Errorf("%d registrations succeeded", created)
	}
	testutil.RequireInvariants(t, h.pool)
}

func TestLoginAttemptsAreLimited(t *testing.T) {
	h := newHarness(t, prod)
	session := h.mustRegister("Alice", "password-1")
	h.mustRegister("Bob", "password-1")
	var wg sync.WaitGroup
	var mu sync.Mutex
	counts := map[int]int{}
	for range 15 { // parallel guesses must not slip past the limit
		wg.Go(func() {
			r, _ := h.send("POST", "/api/login", creds("alice", "wrong-password"), nil)
			mu.Lock()
			defer mu.Unlock()
			counts[r.status]++
		})
	}
	wg.Wait()
	if counts[401] != 10 || counts[429] != 5 {
		t.Fatalf("statuses %v, want 10x401 and 5x429", counts)
	}
	if r, _ := h.send("POST", "/api/login", creds("Alice", "password-1"), nil); r.status != 429 || r.errorField("code") != "too_many_attempts" {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	if r, _ := h.send("GET", "/api/me", "", session); r.status != 200 {
		t.Fatalf("an existing session must keep working: %d", r.status)
	}
	if r, _ := h.send("POST", "/api/login", creds("Bob", "password-1"), nil); r.status != 200 {
		t.Fatalf("other players must be unaffected: %d", r.status)
	}
}

func TestCrossOriginWritesAreRefused(t *testing.T) {
	h := newHarness(t, prod)
	c := h.mustRegister("Alice", "password-1")
	for _, hdr := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"}, {"Origin", "https://evil.example"}} {
		if r, _ := h.send("POST", "/api/logout", "", c, hdr...); r.status != 403 || r.errorField("code") != "cross_origin" {
			t.Errorf("%v: %d %s", hdr, r.status, r.raw)
		}
	}
	// httptest requests are for example.com.
	if r, _ := h.send("POST", "/api/logout", "", c, "Origin", "http://example.com"); r.status != 204 {
		t.Errorf("same origin: %d %s", r.status, r.raw)
	}
}
