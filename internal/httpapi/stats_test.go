package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestRequestStatsReportTheLastCompleteMinute(t *testing.T) {
	var s requestStats
	start := time.Unix(60_000, 0)
	bid := httptest.NewRequest("POST", "/api/auctions/7/bids", nil)
	list := httptest.NewRequest("GET", "/api/auctions", nil)
	health := httptest.NewRequest("GET", "/api/auctions", nil)
	health.RemoteAddr = "127.0.0.1:1234"

	for i := 1; i <= 100; i++ {
		s.record(start, bid, 409, time.Duration(i)*time.Millisecond)
	}
	s.record(start.Add(59*time.Second), list, 503, time.Second)
	s.record(start, health, 200, time.Second)
	if m := s.lastMinute(start.Add(59 * time.Second)); m.requests != 0 {
		t.Fatalf("the running minute was reported: %+v", m)
	}
	m := s.lastMinute(start.Add(time.Minute))
	if m.requests != 101 || m.errors != 1 || m.bids != 100 || p95(m.bidTimes) != 95*time.Millisecond {
		t.Fatalf("requests %d, errors %d, bids %d, p95 %s", m.requests, m.errors, m.bids, p95(m.bidTimes))
	}
	// A minute without any request in between must not repeat old numbers.
	if m := s.lastMinute(start.Add(2 * time.Minute)); m.requests != 0 || p95(m.bidTimes) != 0 {
		t.Fatalf("an idle minute reports %+v", m)
	}
	s.record(start.Add(3*time.Minute), list, 200, 0)
	if m := s.lastMinute(start.Add(10 * time.Minute)); m.requests != 0 {
		t.Fatalf("stale minute reported: %+v", m)
	}
}

func TestOnlineCountsPlayersOnce(t *testing.T) {
	h := newLiveHub(0)
	for _, id := range []int64{7, 7, 8, 0, 0, 0} {
		h.identify(h.add(netip.Addr{}, ""), id)
	}
	if p, v := h.online(); p != 2 || v != 3 {
		t.Fatalf("%d players, %d visitors", p, v)
	}
}
