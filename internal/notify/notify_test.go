package notify

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestSplitKeepsEverythingWithinThePayloadLimit(t *testing.T) {
	var c Change
	for i := range int64(250) {
		c.Auctions = append(c.Auctions, math.MaxInt64-i)
		c.Users = append(c.Users, math.MaxInt64-i)
	}
	for range 130 {
		c.Sessions = append(c.Sessions, strings.Repeat("f", 64))
	}
	var a, u, s int
	for _, part := range split(c) {
		b, err := json.Marshal(part)
		if err != nil || len(b) >= 8000 {
			t.Fatalf("payload of %d bytes, %v", len(b), err)
		}
		a, u, s = a+len(part.Auctions), u+len(part.Users), s+len(part.Sessions)
	}
	if a != 250 || u != 250 || s != 130 {
		t.Fatalf("split lost something: %d auctions, %d users, %d sessions", a, u, s)
	}
	if len(split(Change{})) != 0 {
		t.Fatal("an empty change needs no notification")
	}
}

func TestNilPublisherIgnoresChanges(t *testing.T) {
	var p *Publisher
	p.Publish(Change{Users: []int64{1}})
}
