package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"auctionhouse/internal/auth"
	"auctionhouse/internal/httpapi"
	"auctionhouse/internal/testutil"
)

func passwords(current, next string) string {
	return fmt.Sprintf(`{"current_password": %q, "new_password": %q}`, current, next)
}

func (h *harness) status(method, path, body string, c *http.Cookie) int {
	h.t.Helper()
	r, _ := h.send(method, path, body, c)
	return r.status
}

func TestChangePassword(t *testing.T) {
	h := newHarness(t, prod)
	here := h.mustRegister("Alice", "password-1")
	_, elsewhere := h.send("POST", "/api/login", creds("Alice", "password-1"), nil)
	bob := h.mustRegister("Bob", "password-1")

	for _, c := range []struct {
		cookie *http.Cookie
		body   string
		status int
		code   string
	}{
		{nil, passwords("password-1", "password-2"), 401, "unauthorized"},
		{here, passwords("wrong-password", "password-2"), 403, "wrong_password"},
		{here, passwords("password-1", "short"), 400, "invalid_password"},
		{here, "not json", 400, "invalid_request"},
	} {
		if r, set := h.send("POST", "/api/me/password", c.body, c.cookie); r.status != c.status || r.errorField("code") != c.code || set != nil {
			t.Errorf("%s: %d %s", c.body, r.status, r.raw)
		}
	}
	r, fresh := h.send("POST", "/api/me/password", passwords("password-1", "password-2"), here)
	if r.status != 204 || fresh == nil || fresh.Value == here.Value || !fresh.HttpOnly || !fresh.Secure {
		t.Fatalf("%d %s %+v", r.status, r.raw, fresh)
	}
	for _, c := range []struct {
		name   string
		cookie *http.Cookie
		want   int
	}{{"new", fresh, 200}, {"replaced", here, 401}, {"other device", elsewhere, 401}, {"other player", bob, 200}} {
		if got := h.status("GET", "/api/me", "", c.cookie); got != c.want {
			t.Errorf("%s session: %d, want %d", c.name, got, c.want)
		}
	}
	if got := h.status("POST", "/api/login", creds("Alice", "password-1"), nil); got != 401 {
		t.Errorf("old password: %d", got)
	}
	if got := h.status("POST", "/api/login", creds("Alice", "password-2"), nil); got != 200 {
		t.Errorf("new password: %d", got)
	}
}

func TestChangePasswordIgnoresDevHeader(t *testing.T) {
	h := newHarness(t)
	victim := testutil.NewUser(t, h.pool, 15, 0)
	if r, _ := h.send("POST", "/api/me/password", passwords("x", "password-2"), nil, httpapi.DevUserHeader, fmt.Sprint(victim)); r.status != 401 {
		t.Fatalf("%d %s", r.status, r.raw)
	}
}

func TestChangePasswordGuessesAreLimited(t *testing.T) {
	h := newHarness(t, prod)
	c := h.mustRegister("Alice", "password-1")
	for range 10 {
		if got := h.status("POST", "/api/me/password", passwords("wrong-password", "password-2"), c); got != 403 {
			t.Fatalf("%d", got)
		}
	}
	if got := h.status("POST", "/api/me/password", passwords("password-1", "password-2"), c); got != 429 {
		t.Fatalf("%d", got)
	}
}

// A login with the old password that overlaps the change must not leave a
// working session behind.
func TestLoginsDuringPasswordChange(t *testing.T) {
	h := newHarness(t, prod)
	for round := range 5 {
		name := fmt.Sprintf("Alice%d", round)
		c := h.mustRegister(name, "password-1")
		var wg sync.WaitGroup
		cookies := make([]*http.Cookie, 6)
		for i := range cookies {
			wg.Go(func() { _, cookies[i] = h.send("POST", "/api/login", creds(name, "password-1"), nil) })
		}
		var changed int
		wg.Go(func() { changed = h.status("POST", "/api/me/password", passwords("password-1", "password-2"), c) })
		wg.Wait()
		if changed != 204 {
			t.Fatalf("change: %d", changed)
		}
		for _, c := range cookies {
			if c != nil && h.status("GET", "/api/me", "", c) != 401 {
				t.Fatal("a session made with the old password survived")
			}
		}
	}
}

func TestResetPassword(t *testing.T) {
	h := newHarness(t, prod)
	c := h.mustRegister("Alice", "password-1")
	ctx := context.Background()
	if _, _, _, err := auth.ResetPassword(ctx, h.pool, "nobody"); err != auth.ErrNoSuchPlayer {
		t.Fatalf("err = %v", err)
	}
	user, password, ended, err := auth.ResetPassword(ctx, h.pool, "alice")
	if err != nil || user.Name != "Alice" || len(ended) != 1 || ended[0] != auth.SessionKey(c.Value) {
		t.Fatalf("%+v %v %v", user, ended, err)
	}
	if got := h.status("GET", "/api/me", "", c); got != 401 {
		t.Errorf("old session: %d", got)
	}
	if got := h.status("POST", "/api/login", creds("Alice", password), nil); got != 200 {
		t.Errorf("new password: %d", got)
	}
}
