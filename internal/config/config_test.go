package config

import (
	"net/netip"
	"reflect"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := LoadFrom(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, Default()) {
		t.Fatalf("expected defaults, got %+v", c)
	}
	if c.IsDev() {
		t.Fatal("development features must be opt-in")
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := LoadFrom(env(map[string]string{
		"APP_ENV":               "dev",
		"BID_INCREMENT_PERCENT": "7",
		"BAND_VERY_SHORT":       "10s",
		"BAND_SHORT":            "20s",
		"BAND_MEDIUM":           "30s",
		"BAND_LONG":             "40s",
		"AUCTION_MIN_DURATION":  "1s",
		"AUCTION_MAX_DURATION":  "2s",
		"SETTLE_BATCH_SIZE":     "9",
		"TRUSTED_PROXIES":       "10.0.0.0/8, fd00::/8",
		"RATE_LIMIT_API":        "0",
		"TEST_PLAYER_IDS":       "7,12",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsDev() || c.BidIncrementPercent != 7 || c.BandVeryShort != 10*time.Second ||
		c.AuctionMaxDuration != 2*time.Second || c.SettleBatchSize != 9 {
		t.Fatalf("unexpected config %+v", c)
	}
	if !c.IsTester(7) || !c.IsTester(12) || c.IsTester(1) || c.IsTester(0) || Default().IsTester(7) {
		t.Fatalf("test players %v", c.TestPlayers)
	}
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	if !reflect.DeepEqual(c.TrustedProxies, proxies) || c.RateLimitAPI != 0 {
		t.Fatalf("unexpected config %+v", c)
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := []map[string]string{
		{"BID_INCREMENT_PERCENT": "abc"},
		{"TEST_PLAYER_IDS": "7,alice"},
		{"TEST_PLAYER_IDS": "0"},
		{"BAND_SHORT": "1s"},           // not above BAND_VERY_SHORT
		{"AUCTION_MIN_DURATION": "1h"}, // min > max
		{"ITEMS_PER_BRACKET": "0"},
		{"SLAVES_PER_BRACKET": "-1"},
		{"DUNGEON_LOSSES_PER_DAY": "0"},
		{"DUNGEON_TIME_ZONE": "Asia/Nowhere"},
		{"DUNGEON_TIME_ZONE": "Local"},
		{"EXPEDITION_INTERVAL": "0s"},
		{"EXPEDITION_MAX": "0"},
		{"EXPEDITION_GOLD_BASE": "0"},
		{"SELL_PERCENT": "-1"},
		{"SELL_PERCENT": "100"},
		{"BRACKET_MIN": "3", "BRACKET_MAX": "2"},
		{"SETTLE_INTERVAL": "nonsense"},
		{"SESSION_TTL": "0s"},
		{"STARTING_GOLD": "-1"},
		{"SUPPLY_INTERVAL": "0s"},
		{"SUPPLY_GOLD_BASE": "0"},
		{"SUPPLY_GOLD_PER_LEVEL": "-1"},
		{"LEVEL_XP_BASE": "0"},
		{"LEVEL_XP_PER_LEVEL": "-1"},
		{"TRUSTED_PROXIES": "10.0.0.0/8,proxy"},
		{"RATE_LIMIT_AUTH": "-1"},
	}
	for i, m := range cases {
		if _, err := LoadFrom(env(m)); err == nil {
			t.Errorf("case %d: expected error for %v", i, m)
		}
	}
}
