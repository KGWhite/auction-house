package ratelimit

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"
)

func newTestLimiter(burst int, refill time.Duration) (*Limiter, *time.Time) {
	l := New(burst, refill)
	now := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return now }
	return l, &now
}

func TestBurstThenRefill(t *testing.T) {
	l, now := newTestLimiter(5, time.Hour)
	a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	for i := range 5 {
		if _, ok := l.Take(a); !ok {
			t.Fatalf("event %d refused", i)
		}
	}
	for range 3 { // refused events do not push the wait back
		if wait, ok := l.Take(a); ok || wait != 12*time.Minute {
			t.Fatalf("ok=%v wait=%v", ok, wait)
		}
	}
	if _, ok := l.Take(b); !ok {
		t.Fatal("another address is limited too")
	}
	*now = now.Add(12 * time.Minute)
	if _, ok := l.Take(a); !ok {
		t.Fatal("nothing regained")
	}
	if _, ok := l.Take(a); ok {
		t.Fatal("regained more than one")
	}
	l.Return(a)
	if _, ok := l.Take(a); !ok {
		t.Fatal("returned event not usable")
	}
	*now = now.Add(100 * time.Hour)
	n := 0
	for ; ; n++ {
		if _, ok := l.Take(a); !ok {
			break
		}
	}
	if n != 5 {
		t.Fatalf("%d events after a long pause, want 5", n)
	}
}

func TestNoLimit(t *testing.T) {
	l := New(0, time.Hour)
	for range 1000 {
		if _, ok := l.Take(netip.MustParseAddr("192.0.2.1")); !ok {
			t.Fatal("refused")
		}
	}
	l.Return(netip.MustParseAddr("192.0.2.1"))
}

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::",
		"fe80::1%eth0":         "fe80::",
	} {
		if got := Key(netip.MustParseAddr(in)); got != netip.MustParseAddr(want) {
			t.Errorf("Key(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestMemoryIsBounded(t *testing.T) {
	l, now := newTestLimiter(1, time.Hour)
	fill := func(first byte) {
		for i := range uint32(maxKeys + 1000) {
			b := binary.BigEndian.AppendUint32(nil, i)
			b[0] = first
			if _, ok := l.Take(netip.AddrFrom4([4]byte(b))); !ok {
				t.Fatal("new address refused")
			}
		}
		if len(l.full) > maxKeys {
			t.Fatalf("%d entries", len(l.full))
		}
	}
	fill(1)
	*now = now.Add(2 * time.Hour)
	fill(2)
}
