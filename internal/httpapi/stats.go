package httpapi

import (
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxBidSamples bounds the memory for one minute of bid durations.
const maxBidSamples = 10_000

// minuteStats is what happened within one minute.
type minuteStats struct {
	minute   int64 // Unix time / 60
	requests int
	errors   int             // responses with a 5xx status
	bids     int             // accepted or refused
	bidTimes []time.Duration // of the first maxBidSamples bids
}

// requestStats counts requests per minute, for GET /stats.
type requestStats struct {
	mu        sync.Mutex
	last, cur minuteStats
}

// roll starts a new minute when now is no longer in the current one. The caller holds mu.
func (s *requestStats) roll(now time.Time) {
	m := now.Unix() / 60
	if m <= s.cur.minute {
		return
	}
	s.last = minuteStats{minute: m - 1}
	if s.cur.minute == m-1 {
		s.last = s.cur
	}
	s.cur = minuteStats{minute: m}
}

func (s *requestStats) record(now time.Time, r *http.Request, status int, took time.Duration) {
	// The container's health check would hide that nobody is playing.
	if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && peer.Addr().Unmap().IsLoopback() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll(now)
	s.cur.requests++
	if status >= 500 {
		s.cur.errors++
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/auctions/") && strings.HasSuffix(r.URL.Path, "/bids") {
		s.cur.bids++
		if len(s.cur.bidTimes) < maxBidSamples {
			s.cur.bidTimes = append(s.cur.bidTimes, took)
		}
	}
}

// lastMinute returns the numbers of the last complete minute.
func (s *requestStats) lastMinute(now time.Time) minuteStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roll(now)
	return s.last // complete, so nothing writes to its bidTimes any more
}

// p95 returns the duration that 95% of the samples do not exceed, 0 without samples.
func p95(samples []time.Duration) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(samples))
	return sorted[int(math.Ceil(0.95*float64(len(sorted))))-1]
}

// online counts the different players connected to the event stream, and the
// connections of visitors who are not logged in. Hidden tabs do not count,
// because they close their stream.
func (h *liveHub) online() (players, visitors int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := map[int64]struct{}{}
	for c := range h.clients {
		if c.userID == 0 {
			visitors++
		} else {
			ids[c.userID] = struct{}{}
		}
	}
	return len(ids), visitors
}

// getStats answers `deploy.sh monitor` on the host with one "name value" pair
// per line. nginx forwards only /api/, so players cannot reach this path.
func (s *Server) getStats(w http.ResponseWriter, r *http.Request) {
	unsettled, err := s.queries.CountOverdueAuctions(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	players, visitors := s.live.online()
	m := s.stats.lastMinute(time.Now())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(w, "players %d\nvisitors %d\nrequests %d\nerrors %d\nbids %d\nbid_p95_ms %d\nunsettled %d\n",
		players, visitors, m.requests, m.errors, m.bids, p95(m.bidTimes).Milliseconds(), unsettled)
}
