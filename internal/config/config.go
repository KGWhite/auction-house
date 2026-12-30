// Package config loads runtime configuration from environment variables.
package config

import (
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the image has no time zone database
)

// Config holds every tunable of the system. All durations and thresholds come
// from environment variables so that tests and benchmarks can compress time.
type Config struct {
	AppEnv      string
	HTTPAddr    string
	DatabaseURL string

	BidIncrementPercent int64
	BidIncrementMin     int64

	BandVeryShort time.Duration
	BandShort     time.Duration
	BandMedium    time.Duration
	BandLong      time.Duration

	AuctionMinDuration time.Duration
	AuctionMaxDuration time.Duration

	SettleInterval  time.Duration
	SettleBatchSize int

	RefreshInterval  time.Duration
	ItemsPerBracket  int
	SlavesPerBracket int // of the ItemsPerBracket
	BracketMin       int
	BracketMax       int

	SessionTTL    time.Duration
	StartingLevel int   // level of a newly registered player
	StartingGold  int64 // gold granted to a newly registered player

	// A player can claim SupplyGoldBase + SupplyGoldPerLevel*level gold once per SupplyInterval.
	SupplyInterval     time.Duration
	SupplyGoldBase     int64
	SupplyGoldPerLevel int64

	// Getting from level n to n+1 takes LevelXPBase + LevelXPPerLevel*n experience.
	LevelXPBase     int64
	LevelXPPerLevel int64

	// Beating dungeon floor n for the first time pays DungeonGoldBase +
	// DungeonGoldPerFloor*n gold, twice that for a boss. A player may lose
	// DungeonLossesPerDay fights a day; days change at midnight in DungeonTimeZone.
	DungeonGoldBase     int64
	DungeonGoldPerFloor int64
	DungeonLossesPerDay int
	DungeonTimeZone     string

	// Winning on floor n again, an expedition, pays ExpeditionGoldBase +
	// ExpeditionGoldPerFloor*n gold. Won or lost it uses one of at most
	// ExpeditionMax tries, and one comes back every ExpeditionInterval.
	ExpeditionInterval     time.Duration
	ExpeditionMax          int
	ExpeditionGoldBase     int64
	ExpeditionGoldPerFloor int64

	// SellPercent of an item's start price is what a player gets for selling it
	// back; 0 turns selling off. It must stay below 100, or buying to sell pays.
	SellPercent int64

	// TestPlayers are the ids of accounts that may try the game out faster, on a
	// public server too: no limit on dungeon losses or expeditions, and ending an auction at once
	// when nobody outside this list has bid on it. Empty by default. They are ids
	// and not names so that nobody can get in by registering a listed name.
	TestPlayers []int64

	// TrustedProxies are the networks of our own reverse proxies. Only requests
	// that come from them may name the client's address in X-Real-IP.
	TrustedProxies []netip.Prefix

	// Limits per client address; 0 turns one off.
	RateLimitAPI      int // requests per second (bursts of 4 seconds' worth)
	RateLimitAuth     int // password checks and registration attempts per 5 minutes
	RateLimitRegister int // new players per hour
	LivePerIP         int // open event streams
}

// Default returns the defaults. AppEnv is "prod" so that forgetting to set
// APP_ENV never enables the development-only features.
func Default() Config {
	return Config{
		AppEnv:                 "prod",
		HTTPAddr:               ":8080",
		DatabaseURL:            "postgres://auction:auction@localhost:5432/auction?sslmode=disable",
		BidIncrementPercent:    5,
		BidIncrementMin:        10,
		BandVeryShort:          2 * time.Minute,
		BandShort:              5 * time.Minute,
		BandMedium:             10 * time.Minute,
		BandLong:               20 * time.Minute,
		AuctionMinDuration:     3 * time.Minute,
		AuctionMaxDuration:     25 * time.Minute,
		SettleInterval:         2 * time.Second,
		SettleBatchSize:        50,
		RefreshInterval:        5 * time.Minute,
		ItemsPerBracket:        8,
		SlavesPerBracket:       2,
		BracketMin:             0,
		BracketMax:             5,
		SessionTTL:             30 * 24 * time.Hour,
		StartingLevel:          1,
		StartingGold:           10_000,
		SupplyInterval:         4 * time.Hour,
		SupplyGoldBase:         500,
		SupplyGoldPerLevel:     100,
		LevelXPBase:            500,
		LevelXPPerLevel:        250,
		DungeonGoldBase:        100,
		DungeonGoldPerFloor:    20,
		DungeonLossesPerDay:    3,
		DungeonTimeZone:        "Asia/Taipei",
		ExpeditionInterval:     2 * time.Hour,
		ExpeditionMax:          6,
		ExpeditionGoldBase:     50,
		ExpeditionGoldPerFloor: 15,
		SellPercent:            25,
		RateLimitAPI:           50,
		RateLimitAuth:          30,
		RateLimitRegister:      5,
		LivePerIP:              100,
	}
}

// IsDev reports whether the development-only features (X-Dev-User-Id header,
// /api/dev/* and /api/users routes) are enabled.
func (c Config) IsDev() bool { return c.AppEnv == "dev" }

// IsTester reports whether the player is one of the TestPlayers.
func (c Config) IsTester(userID int64) bool { return slices.Contains(c.TestPlayers, userID) }

// Load reads the configuration from the process environment.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads the configuration using the given lookup function. An empty
// value falls back to the default.
func LoadFrom(getenv func(string) string) (Config, error) {
	c := Default()
	var errs []string

	str := func(key string, dst *string) {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			*dst = v
		}
	}
	i64 := func(key string, dst *int64) {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
				return
			}
			*dst = n
		}
	}
	integer := func(key string, dst *int) {
		var n = int64(*dst)
		i64(key, &n)
		*dst = int(n)
	}
	dur := func(key string, dst *time.Duration) {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
				return
			}
			*dst = d
		}
	}

	str("APP_ENV", &c.AppEnv)
	str("HTTP_ADDR", &c.HTTPAddr)
	str("DATABASE_URL", &c.DatabaseURL)
	i64("BID_INCREMENT_PERCENT", &c.BidIncrementPercent)
	i64("BID_INCREMENT_MIN", &c.BidIncrementMin)
	dur("BAND_VERY_SHORT", &c.BandVeryShort)
	dur("BAND_SHORT", &c.BandShort)
	dur("BAND_MEDIUM", &c.BandMedium)
	dur("BAND_LONG", &c.BandLong)
	dur("AUCTION_MIN_DURATION", &c.AuctionMinDuration)
	dur("AUCTION_MAX_DURATION", &c.AuctionMaxDuration)
	dur("SETTLE_INTERVAL", &c.SettleInterval)
	integer("SETTLE_BATCH_SIZE", &c.SettleBatchSize)
	dur("REFRESH_INTERVAL", &c.RefreshInterval)
	integer("ITEMS_PER_BRACKET", &c.ItemsPerBracket)
	integer("SLAVES_PER_BRACKET", &c.SlavesPerBracket)
	integer("BRACKET_MIN", &c.BracketMin)
	integer("BRACKET_MAX", &c.BracketMax)
	dur("SESSION_TTL", &c.SessionTTL)
	integer("STARTING_LEVEL", &c.StartingLevel)
	i64("STARTING_GOLD", &c.StartingGold)
	dur("SUPPLY_INTERVAL", &c.SupplyInterval)
	i64("SUPPLY_GOLD_BASE", &c.SupplyGoldBase)
	i64("SUPPLY_GOLD_PER_LEVEL", &c.SupplyGoldPerLevel)
	i64("LEVEL_XP_BASE", &c.LevelXPBase)
	i64("LEVEL_XP_PER_LEVEL", &c.LevelXPPerLevel)
	i64("DUNGEON_GOLD_BASE", &c.DungeonGoldBase)
	i64("DUNGEON_GOLD_PER_FLOOR", &c.DungeonGoldPerFloor)
	integer("DUNGEON_LOSSES_PER_DAY", &c.DungeonLossesPerDay)
	str("DUNGEON_TIME_ZONE", &c.DungeonTimeZone)
	dur("EXPEDITION_INTERVAL", &c.ExpeditionInterval)
	integer("EXPEDITION_MAX", &c.ExpeditionMax)
	i64("EXPEDITION_GOLD_BASE", &c.ExpeditionGoldBase)
	i64("EXPEDITION_GOLD_PER_FLOOR", &c.ExpeditionGoldPerFloor)
	i64("SELL_PERCENT", &c.SellPercent)
	list := func(key string) []string {
		return strings.FieldsFunc(getenv(key), func(r rune) bool { return r == ',' || r == ' ' })
	}
	for _, v := range list("TEST_PLAYER_IDS") {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			errs = append(errs, fmt.Sprintf("TEST_PLAYER_IDS: %q is not a player id", v))
			continue
		}
		c.TestPlayers = append(c.TestPlayers, id)
	}
	for _, v := range list("TRUSTED_PROXIES") {
		p, err := netip.ParsePrefix(v)
		if err != nil {
			errs = append(errs, fmt.Sprintf("TRUSTED_PROXIES: %v", err))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	integer("RATE_LIMIT_API", &c.RateLimitAPI)
	integer("RATE_LIMIT_AUTH", &c.RateLimitAuth)
	integer("RATE_LIMIT_REGISTER", &c.RateLimitRegister)
	integer("LIVE_PER_IP", &c.LivePerIP)

	if len(errs) > 0 {
		return c, fmt.Errorf("invalid configuration: %s", strings.Join(errs, "; "))
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

// Validate checks cross-field constraints.
func (c Config) Validate() error {
	switch {
	case c.BidIncrementPercent < 0 || c.BidIncrementMin < 1:
		return fmt.Errorf("invalid configuration: bid increment must be percent>=0 and min>=1")
	case !(0 < c.BandVeryShort && c.BandVeryShort < c.BandShort && c.BandShort < c.BandMedium && c.BandMedium < c.BandLong):
		return fmt.Errorf("invalid configuration: BAND_* thresholds must be positive and strictly increasing")
	case c.AuctionMinDuration <= 0 || c.AuctionMinDuration > c.AuctionMaxDuration:
		return fmt.Errorf("invalid configuration: need 0 < AUCTION_MIN_DURATION <= AUCTION_MAX_DURATION")
	case c.SettleInterval <= 0 || c.SettleBatchSize <= 0 || c.RefreshInterval <= 0:
		return fmt.Errorf("invalid configuration: SETTLE_INTERVAL, SETTLE_BATCH_SIZE and REFRESH_INTERVAL must be positive")
	case c.ItemsPerBracket <= 0 || c.SlavesPerBracket < 0 || c.BracketMin < 0 || c.BracketMax < c.BracketMin:
		return fmt.Errorf("invalid configuration: need ITEMS_PER_BRACKET>0, SLAVES_PER_BRACKET>=0 and 0<=BRACKET_MIN<=BRACKET_MAX")
	case c.SessionTTL < time.Minute || c.StartingLevel < 0 || c.StartingGold < 0:
		return fmt.Errorf("invalid configuration: need SESSION_TTL>=1m, STARTING_LEVEL>=0 and STARTING_GOLD>=0")
	case c.SupplyInterval < time.Second || c.SupplyGoldBase < 1 || c.SupplyGoldPerLevel < 0:
		return fmt.Errorf("invalid configuration: need SUPPLY_INTERVAL>=1s, SUPPLY_GOLD_BASE>=1 and SUPPLY_GOLD_PER_LEVEL>=0")
	case c.LevelXPBase < 1 || c.LevelXPPerLevel < 0:
		return fmt.Errorf("invalid configuration: need LEVEL_XP_BASE>=1 and LEVEL_XP_PER_LEVEL>=0")
	case c.DungeonGoldBase < 1 || c.DungeonGoldPerFloor < 0 || c.DungeonLossesPerDay < 1:
		return fmt.Errorf("invalid configuration: need DUNGEON_GOLD_BASE>=1, DUNGEON_GOLD_PER_FLOOR>=0 and DUNGEON_LOSSES_PER_DAY>=1")
	case c.ExpeditionInterval < time.Second || c.ExpeditionMax < 1 || c.ExpeditionGoldBase < 1 || c.ExpeditionGoldPerFloor < 0:
		return fmt.Errorf("invalid configuration: need EXPEDITION_INTERVAL>=1s, EXPEDITION_MAX>=1, EXPEDITION_GOLD_BASE>=1 and EXPEDITION_GOLD_PER_FLOOR>=0")
	case c.SellPercent < 0 || c.SellPercent > 99:
		return fmt.Errorf("invalid configuration: need 0<=SELL_PERCENT<=99")
	case c.RateLimitAPI < 0 || c.RateLimitAuth < 0 || c.RateLimitRegister < 0 || c.LivePerIP < 0:
		return fmt.Errorf("invalid configuration: RATE_LIMIT_* and LIVE_PER_IP must not be negative")
	}
	// "Local" would be the server's own zone, which PostgreSQL does not know.
	if _, err := time.LoadLocation(c.DungeonTimeZone); err != nil || c.DungeonTimeZone == "Local" {
		return fmt.Errorf("invalid configuration: DUNGEON_TIME_ZONE must be a name such as Asia/Taipei")
	}
	return nil
}
