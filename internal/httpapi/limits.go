package httpapi

import (
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"auctionhouse/internal/config"
	"auctionhouse/internal/ratelimit"
)

// limits are counted per client address, see docs/decisions.md 60-63.
type limits struct {
	api      *ratelimit.Limiter // every request
	auth     *ratelimit.Limiter // attempts to log in, register or change a password
	register *ratelimit.Limiter // players created
}

func newLimits(cfg config.Config) limits {
	const apiBurst = 4 // seconds' worth of requests, for loading the page in several tabs
	return limits{
		api:      ratelimit.New(cfg.RateLimitAPI*apiBurst, apiBurst*time.Second),
		auth:     ratelimit.New(cfg.RateLimitAuth, 5*time.Minute),
		register: ratelimit.New(cfg.RateLimitRegister, time.Hour),
	}
}

// clientIP returns the address of the client. X-Real-IP is believed only when
// the request comes from one of our own proxies, which always overwrite it;
// anyone else could write any address there.
func (s *Server) clientIP(r *http.Request) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{} // cannot happen with net/http; all such requests share one limit
	}
	addr := peer.Addr().Unmap()
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(addr) {
			if real, err := netip.ParseAddr(r.Header.Get("X-Real-IP")); err == nil {
				return real.Unmap()
			}
			break
		}
	}
	return addr
}

func (s *Server) limitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wait, ok := s.limits.api.Take(s.clientIP(r)); !ok {
			writeLimited(w, wait, "rate_limited", "too many requests from this address, slow down")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// takeAuthAttempt counts an attempt before any password is hashed, or writes an
// error and returns false.
func (s *Server) takeAuthAttempt(w http.ResponseWriter, r *http.Request) bool {
	wait, ok := s.limits.auth.Take(s.clientIP(r))
	if !ok {
		writeLimited(w, wait, "rate_limited", "too many attempts from this address, try again later")
	}
	return ok
}

func writeLimited(w http.ResponseWriter, wait time.Duration, code, message string) {
	seconds := (wait + time.Second - 1) / time.Second // rounded up
	w.Header().Set("Retry-After", strconv.Itoa(int(seconds)))
	writeError(w, http.StatusTooManyRequests, code, message)
}
