package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"auctionhouse/internal/config"
)

// from performs a request with the given peer address and X-Real-IP header.
func (h *harness) from(peer, realIP, method, path, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(peer), 1234).String()
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func behindProxy(c *config.Config) {
	c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("172.16.0.0/12")}
}

func TestRegistrationLimitPerAddress(t *testing.T) {
	h := newHarness(t, prod, behindProxy, func(c *config.Config) { c.RateLimitRegister = 2 })
	n := 0
	register := func(peer, realIP string) *httptest.ResponseRecorder {
		n++
		return h.from(peer, realIP, "POST", "/api/register", creds(fmt.Sprintf("player%d", n), "password-1"))
	}
	const proxy = "172.18.0.5"
	if rec := register(proxy, "203.0.113.1"); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// A refused registration does not use up the limit.
	for range 5 {
		if rec := h.from(proxy, "203.0.113.1", "POST", "/api/register", creds("player1", "password-1")); rec.Code != 409 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	if rec := register(proxy, "203.0.113.1"); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec := register(proxy, "203.0.113.1")
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), "too_many_registrations") || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, rec.Header())
	}
	if rec := register(proxy, "203.0.113.2"); rec.Code != 201 {
		t.Fatalf("another client is limited too: %d", rec.Code)
	}
	// A client that reaches the server directly cannot choose its address.
	for i, want := range []int{201, 201, 429} {
		if rec := register("198.51.100.7", fmt.Sprintf("203.0.113.%d", 10+i)); rec.Code != want {
			t.Fatalf("forged header %d: %d, want %d", i, rec.Code, want)
		}
	}
	// IPv6 addresses of one network are one client.
	for i, want := range []int{201, 201, 429} {
		if rec := register(proxy, fmt.Sprintf("2001:db8::%d", 1+i)); rec.Code != want {
			t.Fatalf("IPv6 %d: %d, want %d", i, rec.Code, want)
		}
	}
}

func TestLoginLimitPerAddress(t *testing.T) {
	h := newHarness(t, prod, func(c *config.Config) { c.RateLimitAuth = 3 })
	// Different names, so the limit per name does not apply.
	for i, want := range []int{401, 401, 401, 429} {
		if rec := h.from("198.51.100.7", "", "POST", "/api/login", creds(fmt.Sprintf("name%d", i), "password-1")); rec.Code != want {
			t.Fatalf("attempt %d: %d, want %d", i, rec.Code, want)
		}
	}
	if rec := h.from("198.51.100.7", "", "GET", "/api/auctions", ""); rec.Code != 200 {
		t.Fatalf("browsing is limited too: %d", rec.Code)
	}
	if rec := h.from("198.51.100.8", "", "POST", "/api/login", creds("name9", "password-1")); rec.Code != 401 {
		t.Fatalf("another client is limited too: %d", rec.Code)
	}
}

func TestRequestLimitPerAddress(t *testing.T) {
	h := newHarness(t, prod, func(c *config.Config) { c.RateLimitAPI = 1 }) // bursts of 4
	refused := 0
	for range 8 {
		if h.from("198.51.100.7", "", "GET", "/api/session", "").Code == 429 {
			refused++
		}
	}
	if refused < 3 { // one or more may have been regained on a slow machine
		t.Fatalf("refused %d of 8", refused)
	}
	if rec := h.from("198.51.100.8", "", "GET", "/api/session", ""); rec.Code != 200 {
		t.Fatalf("another client is limited too: %d", rec.Code)
	}
}

func TestLiveConnectionsPerAddress(t *testing.T) {
	h := newHarness(t, prod, func(c *config.Config) { c.LivePerIP = 2 })
	srv := httptest.NewServer(h.handler)
	defer srv.Close()
	open := func() (*http.Response, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res, cancel
	}
	_, close1 := open()
	defer close1()
	_, close2 := open()
	defer close2()
	res, close3 := open()
	close3()
	if res.StatusCode != 503 {
		t.Fatalf("third stream: %d", res.StatusCode)
	}
	close1() // makes room, so reconnecting works
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		res, cancel := open()
		cancel()
		if res.StatusCode == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a closed stream still counts")
		}
	}
}
