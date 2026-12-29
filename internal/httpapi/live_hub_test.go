package httpapi

import (
	"net/netip"
	"testing"

	"auctionhouse/internal/auction"
)

func TestSlowClientIsDroppedWithoutBlockingOthers(t *testing.T) {
	h := newLiveHub(0)
	slow, fast := h.add(netip.Addr{}, ""), h.add(netip.Addr{}, "")
	got := 0
	for i := range int64(liveBuffer + 1) {
		h.sendAuctions([]auction.State{{ID: 1, CurrentPrice: 1000 + i, Status: "active"}})
		for len(fast.events) > 0 {
			<-fast.events
			got++
		}
	}
	if got != liveBuffer+1 {
		t.Fatalf("the fast client got %d events, want %d", got, liveBuffer+1)
	}
	n := 0
	for range slow.events { // ends only because the hub closed it
		n++
	}
	if n != liveBuffer || len(h.clients) != 1 {
		t.Fatalf("slow client: %d buffered events, %d clients left", n, len(h.clients))
	}
	h.remove(slow) // the handler's own cleanup must cope with that
}

func TestOnlyDifferencesAreSent(t *testing.T) {
	h := newLiveHub(0)
	c := h.add(netip.Addr{}, "")
	st := auction.State{ID: 1, CurrentPrice: 1000, Status: "active"}
	h.sendAuctions([]auction.State{st})
	h.sendAuctions([]auction.State{st})
	st.Status = "settled"
	h.sendAuctions([]auction.State{st})
	h.sendAuctions([]auction.State{st})
	if len(c.events) != 2 || len(h.known) != 0 {
		t.Fatalf("%d events, %d known auctions", len(c.events), len(h.known))
	}
}
