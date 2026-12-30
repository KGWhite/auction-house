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
	// ErrItemNotFound means the player does not own a piece of equipment with that id.
	ErrItemNotFound = errors.New("gear: equipment not found")
	// ErrSlaveNotFound means the player does not own a slave with that id.
	ErrSlaveNotFound = errors.New("gear: slave not found")
	// ErrUserNotFound is returned when the player does not exist.
	ErrUserNotFound = wallet.ErrUserNotFound
)

// Slave is a slave with the equipment it wears.
type Slave struct {
	ID    int64
	Name  string
	Level int
	Base  Stats // without equipment
	Total Stats // what it fights with

	StartPrice int64 // of its auction; 0 when it was never auctioned
}

// Equipment is a piece of equipment that a player owns.
type Equipment struct {
	ID     int64
	Name   string
	Type   string
	Level  int
	Stats  Stats
	WornBy *int64 // slave id, nil while nobody wears it

	StartPrice int64 // of its auction
}

// Roster is everything a player can fight with, highest level first.
type Roster struct {
	Slaves    []Slave
	Equipment []Equipment
}

// Load returns the player's roster. It is a single query, so the totals always
// belong to the equipment in the same result.
func Load(ctx context.Context, q *db.Queries, userID int64) (Roster, error) {
	rows, err := q.ListOwnedItems(ctx, userID)
	if err != nil {
		return Roster{}, fmt.Errorf("list owned items: %w", err)
	}
	var r Roster
	worn := map[int64]Stats{}
	for _, row := range rows {
		stats := ItemStats(row.Attack, row.Defense, row.Agility, row.Level)
		var startPrice int64
		if row.StartPrice != nil {
			startPrice = *row.StartPrice
		}
		if row.Type == TypeSlave {
			r.Slaves = append(r.Slaves, Slave{ID: row.ID, Name: row.Name, Level: int(row.Level), Base: stats, StartPrice: startPrice})
			continue
		}
		r.Equipment = append(r.Equipment, Equipment{
			ID: row.ID, Name: row.Name, Type: row.Type, Level: int(row.Level), Stats: stats, WornBy: row.SlaveID, StartPrice: startPrice,
		})
		if row.SlaveID != nil {
			worn[*row.SlaveID] = worn[*row.SlaveID].Add(stats)
		}
	}
	for i := range r.Slaves {
		r.Slaves[i].Total = r.Slaves[i].Base.Add(worn[r.Slaves[i].ID])
	}
	return r, nil
}

// Wear puts a piece of equipment on a slave, or takes it off when slaveID is
// nil, and returns the resulting roster. Whatever the slave had in that slot
// comes off, and so does the item from another slave. Repeating a call changes
// nothing.
//
// The player's row is locked first, so the changes of one player happen one
// after the other: two requests can neither fill the same slot nor use the same
// item twice, nor deadlock while swapping. Bids and settlements lock the row
// after the auction, and nothing here waits for an auction.
func Wear(ctx context.Context, pool *pgxpool.Pool, userID, itemID int64, slaveID *int64) (Roster, error) {
	var r Roster
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		slot, err := ownedType(ctx, q, userID, itemID)
		if err != nil {
			return err
		}
		if slot == "" || slot == TypeSlave {
			return ErrItemNotFound
		}
		if slaveID != nil {
			if typ, err := ownedType(ctx, q, userID, *slaveID); err != nil {
				return err
			} else if typ != TypeSlave {
				return ErrSlaveNotFound
			}
		}

		if err := q.TakeOffItem(ctx, itemID); err != nil {
			return fmt.Errorf("take off item: %w", err)
		}
		if slaveID != nil {
			if err := q.ClearSlot(ctx, db.ClearSlotParams{SlaveID: *slaveID, Slot: slot}); err != nil {
				return fmt.Errorf("clear slot: %w", err)
			}
			if err := q.PutOnItem(ctx, db.PutOnItemParams{ItemID: itemID, SlaveID: *slaveID, OwnerID: userID, Slot: slot}); err != nil {
				return fmt.Errorf("put on item: %w", err)
			}
		}
		r, err = Load(ctx, q, userID)
		return err
	})
	if err != nil {
		return Roster{}, err
	}
	return r, nil
}

// TakeOffAll takes everything off one slave and returns the resulting roster.
// Like Wear it locks the player's row first, and repeating it changes nothing.
func TakeOffAll(ctx context.Context, pool *pgxpool.Pool, userID, slaveID int64) (Roster, error) {
	var r Roster
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if err := wallet.LockUsers(ctx, q, userID); err != nil {
			return err
		}
		if typ, err := ownedType(ctx, q, userID, slaveID); err != nil {
			return err
		} else if typ != TypeSlave {
			return ErrSlaveNotFound
		}
		if err := q.ClearSlave(ctx, slaveID); err != nil {
			return fmt.Errorf("clear slave: %w", err)
		}
		var err error
		r, err = Load(ctx, q, userID)
		return err
	})
	if err != nil {
		return Roster{}, err
	}
	return r, nil
}

// ownedType returns the type of an item, or "" unless the player owns it.
func ownedType(ctx context.Context, q *db.Queries, userID, itemID int64) (string, error) {
	typ, err := q.GetOwnedItemType(ctx, db.GetOwnedItemTypeParams{ItemID: itemID, OwnerID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get item type: %w", err)
	}
	return typ, nil
}
