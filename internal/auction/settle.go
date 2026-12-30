package auction

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"auctionhouse/internal/db"
	"auctionhouse/internal/notify"
	"auctionhouse/internal/wallet"
)

// SettleStats counts what one SettleDue call did.
type SettleStats struct {
	Settled int // auctions with a winner: gold spent, experience gained, item delivered
	Expired int // auctions that ended without bids
	Skipped int // auctions another worker (or an in-flight bid) held, or that were already done
	Found   int // due auctions returned by the batch query
}

// SettleDue settles one batch of ended auctions (at most batchSize).
//
// Step 1 lists the due auction ids (FOR UPDATE SKIP LOCKED, oldest first).
// Step 2 settles every auction in its own transaction, which locks the row
// again, re-checks that it is still active and due, and either completes the
// settlement or does nothing. That makes the whole operation idempotent and
// safe to run from several workers at once: a second worker skips rows the
// first one holds and ignores rows it has already finished, and the unique
// ledger key on ('spend', 'auction', id) is a last line of defence against a
// double charge (and so against gaining the experience twice).
//
// A failure on one auction does not stop the batch; the errors are joined.
func (s *Service) SettleDue(ctx context.Context, batchSize int) (SettleStats, error) {
	var stats SettleStats
	var ids []int64
	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		var err error
		ids, err = q.ListDueAuctionIDs(ctx, int32(batchSize))
		return err
	})
	if err != nil {
		return stats, fmt.Errorf("list due auctions: %w", err)
	}
	stats.Found = len(ids)

	var errs []error
	for _, id := range ids {
		outcome, err := s.settleOne(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("settle auction %d: %w", id, err))
			continue
		}
		switch outcome {
		case outcomeSettled:
			stats.Settled++
		case outcomeExpired:
			stats.Expired++
		default:
			stats.Skipped++
		}
	}
	return stats, errors.Join(errs...)
}

type settleOutcome int

const (
	outcomeSkipped settleOutcome = iota
	outcomeSettled
	outcomeExpired
)

func (s *Service) settleOne(ctx context.Context, auctionID int64) (settleOutcome, error) {
	outcome := outcomeSkipped
	changed := notify.Change{Auctions: []int64{auctionID}}
	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := q.LockDueAuctionForSettle(ctx, auctionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // locked by someone else, already settled, or not due
		}
		if err != nil {
			return fmt.Errorf("lock auction: %w", err)
		}

		if a.TopBidderID == nil {
			if err := setStatus(ctx, q, auctionID, "expired"); err != nil {
				return err
			}
			outcome = outcomeExpired
			return nil
		}

		winner := *a.TopBidderID
		if err := s.deliver(ctx, q, auctionID, a.ItemID, winner, a.CurrentPrice); err != nil {
			return err
		}
		outcome = outcomeSettled
		changed.Users = []int64{winner}
		return nil
	})
	if err != nil {
		return outcomeSkipped, err
	}
	if outcome != outcomeSkipped {
		s.pub.Publish(changed)
	}
	return outcome, nil
}

// SettleNow ends a running auction at once and settles it like any other: the
// top bidder pays and gets the item. It is a tool for test players on a server
// with real ones, so it refuses with ErrContested when anybody outside testers
// has ever bid on the auction: they could still win it.
func (s *Service) SettleNow(ctx context.Context, auctionID int64, testers []int64) error {
	var winner int64
	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		// Waits for bids in flight, so that the check below sees them.
		a, err := q.LockAuctionForBid(ctx, auctionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAuctionNotFound
		}
		if err != nil {
			return fmt.Errorf("lock auction: %w", err)
		}
		if a.Status != "active" || !a.IsOpen {
			return ErrAuctionEnded
		}
		if a.TopBidderID == nil {
			return ErrNoBids
		}
		contested, err := q.HasBidFromOthers(ctx, db.HasBidFromOthersParams{AuctionID: auctionID, UserIds: testers})
		if err != nil {
			return fmt.Errorf("look for other bidders: %w", err)
		}
		if contested {
			return ErrContested
		}
		itemID, err := q.EndAuctionNow(ctx, auctionID)
		if err != nil {
			return fmt.Errorf("end auction: %w", err)
		}
		winner = *a.TopBidderID
		return s.deliver(ctx, q, auctionID, itemID, winner, a.CurrentPrice)
	})
	if err != nil {
		return err
	}
	s.pub.Publish(notify.Change{Auctions: []int64{auctionID}, Users: []int64{winner}})
	return nil
}

// deliver settles an auction, whose row must be locked, in favour of the winner.
func (s *Service) deliver(ctx context.Context, q *db.Queries, auctionID, itemID, winner, price int64) error {
	if err := wallet.LockUsers(ctx, q, winner); err != nil {
		return err
	}
	if err := wallet.Spend(ctx, q, winner, price, auctionID); err != nil {
		return err
	}
	if err := s.levelUp(ctx, q, winner); err != nil {
		return err
	}
	if n, err := q.SetItemOwner(ctx, db.SetItemOwnerParams{ID: itemID, OwnerID: &winner}); err != nil {
		return fmt.Errorf("set item owner: %w", err)
	} else if n != 1 {
		return fmt.Errorf("item %d not found", itemID)
	}
	if _, err := q.InsertInbox(ctx, db.InsertInboxParams{
		UserID:    winner,
		ItemID:    &itemID,
		AuctionID: &auctionID,
		Message:   fmt.Sprintf("You won auction #%d for %d gold.", auctionID, price),
	}); err != nil {
		return fmt.Errorf("insert inbox: %w", err)
	}
	return setStatus(ctx, q, auctionID, "settled")
}

func setStatus(ctx context.Context, q *db.Queries, auctionID int64, status string) error {
	n, err := q.SetAuctionStatus(ctx, db.SetAuctionStatusParams{ID: auctionID, Status: status})
	if err != nil {
		return fmt.Errorf("set status %s: %w", status, err)
	}
	if n != 1 {
		return fmt.Errorf("auction %d is no longer active", auctionID)
	}
	return nil
}
