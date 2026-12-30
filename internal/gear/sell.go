package gear

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/db"
	"auctionhouse/internal/wallet"
)

var (
	// ErrNotSellable means the item has no price: it was a gift, or selling is off.
	ErrNotSellable = errors.New("gear: item cannot be sold")
	// ErrWorn means a slave wears the item.
	ErrWorn = errors.New("gear: equipment is worn")
)

// SellPrice is what a player gets for an item whose auction started at the
// given price, or 0 when it cannot be sold. Nobody can win an item for less than
// its start price, so with percent < 100 buying and selling always costs gold.
//
// What was never auctioned (startPrice 0) has no price. That is the free slave
// of the dungeon: new accounts are worth nothing, and a player who sells
// everything else still has a slave, or can still take the free one.
func SellPrice(startPrice, percent int64) int64 { return startPrice * percent / 100 }

// Sell takes an item from the player for good and pays its price. A slave's
// equipment comes off and stays with the player; equipment that is worn is
// refused, so that no slave gets weaker by accident. Selling an item again
// returns what was paid the first time and changes nothing.
//
// Like Wear it locks the player's row first, so of several simultaneous
// requests one sells the item and the others see that it is sold. The ledger
// entry, unique for each item, is the record of the sale.
func Sell(ctx context.Context, pool *pgxpool.Pool, percent, userID, itemID int64) (int64, error) {
	var gold int64
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		var err error
		gold, err = q.GetSaleGold(ctx, db.GetSaleGoldParams{UserID: userID, ItemID: itemID})
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find sale: %w", err)
		}

		it, err := q.GetItemForSale(ctx, db.GetItemForSaleParams{ItemID: itemID, OwnerID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrItemNotFound
		}
		if err != nil {
			return fmt.Errorf("get item: %w", err)
		}
		if it.StartPrice != nil {
			gold = SellPrice(*it.StartPrice, percent)
		}
		if gold <= 0 {
			return ErrNotSellable
		}
		if it.SlaveID != nil {
			return ErrWorn
		}
		if it.Type == TypeSlave {
			if err := q.ClearSlave(ctx, itemID); err != nil {
				return fmt.Errorf("clear slave: %w", err)
			}
		}
		if _, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: itemID, OwnerID: nil}); err != nil {
			return fmt.Errorf("take item: %w", err)
		}
		return wallet.GrantSale(ctx, q, userID, gold, itemID)
	})
	if err != nil {
		return 0, err
	}
	return gold, nil
}
