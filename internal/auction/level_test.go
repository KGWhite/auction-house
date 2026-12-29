package auction

import (
	"testing"

	"auctionhouse/internal/config"
)

func TestLevelRules(t *testing.T) {
	cfg := config.Default()
	r := RulesFromConfig(cfg).Levels
	if r.Max != 59 || Bracket(r.Max) != cfg.BracketMax {
		t.Fatalf("last level %d is not in the last bracket with auctions", r.Max)
	}
	for _, c := range []struct {
		level     int
		progress  int64
		wantLevel int
		wantLeft  int64
	}{
		{1, 0, 1, 0},
		{1, 749, 1, 749},
		{1, 750, 2, 0},
		{1, 10_000, 7, 1_750}, // all of the starting gold at once
		{1, 15_750, 10, 0},    // the next bracket
		{9, 2_750 + 3_000 + 1, 11, 1},
		{58, 15_000, 59, 0},
		{58, 1_000_000_000, 59, 0}, // never beyond the last bracket
		{59, 500, 59, 0},
		{70, 500, 70, 0}, // a level above the maximum is kept
	} {
		if level, left := r.Advance(c.level, c.progress); level != c.wantLevel || left != c.wantLeft {
			t.Errorf("Advance(%d, %d) = %d, %d, want %d, %d", c.level, c.progress, level, left, c.wantLevel, c.wantLeft)
		}
	}
	if r.XPToNext(1) != 750 || r.XPToNext(58) != 15_000 || r.XPToNext(59) != 0 {
		t.Errorf("XPToNext: %d, %d, %d", r.XPToNext(1), r.XPToNext(58), r.XPToNext(59))
	}
}
