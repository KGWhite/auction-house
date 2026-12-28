// Package supply hands out the periodic gold supply, the recurring income that
// lets players keep bidding after their starting gold is spent.
package supply

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/wallet"
)

// ErrNotReady means the interval since the previous supply has not passed yet.
var ErrNotReady = errors.New("supply: not ready yet")

// Rules decide how often a player gets a supply and how much gold it holds.
type Rules struct {
	Interval     time.Duration
	GoldBase     int64
	GoldPerLevel int64
}

// RulesFromConfig extracts the supply rules from the configuration.
func RulesFromConfig(c config.Config) Rules {
	return Rules{Interval: c.SupplyInterval, GoldBase: c.SupplyGoldBase, GoldPerLevel: c.SupplyGoldPerLevel}
}

// Amount is the gold in one supply for a player of the given level.
func (r Rules) Amount(level int) int64 { return r.GoldBase + r.GoldPerLevel*int64(level) }

// Claim credits one supply to the player and returns its amount, or returns
// ErrNotReady. However long the player was away, they get one supply.
//
// Taking the supply and writing the ledger entry share one transaction. Of
// several simultaneous claims only one takes the supply (see TakeSupply), so a
// repeated request can never pay twice. Only the player's own row is locked,
// which cannot deadlock with bids and settlements.
func Claim(ctx context.Context, pool *pgxpool.Pool, r Rules, userID int64) (int64, error) {
	var amount int64
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		taken, err := q.TakeSupply(ctx, db.TakeSupplyParams{UserID: userID, IntervalMs: r.Interval.Milliseconds()})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotReady
		}
		if err != nil {
			return fmt.Errorf("take supply: %w", err)
		}
		amount = r.Amount(int(taken.Level))
		return wallet.GrantSupply(ctx, q, userID, amount, taken.SupplyCount)
	})
	if err != nil {
		return 0, err
	}
	return amount, nil
}
