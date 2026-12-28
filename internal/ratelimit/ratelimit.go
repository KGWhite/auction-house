// Package ratelimit limits how often one client address may do something. The
// counts live in the memory of this process.
package ratelimit

import (
	"net/netip"
	"sync"
	"time"
)

const (
	maxKeys = 100_000 // about 10 MB
	// evictScan is how many entries are looked at to make room for a new one.
	evictScan = 20
)

// Limiter allows a burst of events per address, which then refills evenly.
// Addresses are compared after Key.
type Limiter struct {
	step   time.Duration // time to regain one event
	window time.Duration // time to regain the whole burst

	mu   sync.Mutex
	full map[netip.Addr]time.Time // when the whole burst is available again
	now  func() time.Time
}

// New allows burst events at once and regains them over the time refill. A
// burst of 0 or less means no limit.
func New(burst int, refill time.Duration) *Limiter {
	if burst <= 0 {
		return nil
	}
	return &Limiter{
		step:   refill / time.Duration(burst),
		window: refill,
		full:   map[netip.Addr]time.Time{},
		now:    time.Now,
	}
}

// Take uses up one event. When none is left it changes nothing and returns
// false with the time until the next one. A nil Limiter always allows.
func (l *Limiter) Take(addr netip.Addr) (wait time.Duration, ok bool) {
	if l == nil {
		return 0, true
	}
	key := Key(addr)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	full, known := l.full[key]
	if full.Before(now) {
		full = now
	}
	full = full.Add(l.step)
	if over := full.Sub(now) - l.window; over > 0 {
		return over, false
	}
	if !known && len(l.full) >= maxKeys {
		l.evict(now)
	}
	l.full[key] = full
	return 0, true
}

// Return gives back an event taken for something that did not happen after all.
func (l *Limiter) Return(addr netip.Addr) {
	if l == nil {
		return
	}
	key := Key(addr)
	l.mu.Lock()
	defer l.mu.Unlock()
	if full, ok := l.full[key]; ok {
		l.full[key] = full.Add(-l.step)
	}
}

// evict removes at least one entry, preferring those that no longer matter.
// Dropping everything instead would let an attacker reset all limits.
func (l *Limiter) evict(now time.Time) {
	var candidate netip.Addr
	seen, removed := 0, 0
	for key, full := range l.full {
		if !full.After(now) {
			delete(l.full, key)
			removed++
		} else if !candidate.IsValid() || full.Before(l.full[candidate]) {
			candidate = key
		}
		if seen++; seen >= evictScan {
			break
		}
	}
	if removed == 0 {
		delete(l.full, candidate)
	}
}

// Key returns the address that stands for one client: the address itself for
// IPv4, and the /64 network for IPv6, because a single customer usually gets at
// least that much and could otherwise use a new address for every request.
func Key(addr netip.Addr) netip.Addr {
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.Addr()
		}
	}
	return addr
}
