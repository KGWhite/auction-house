package auction

import (
	"context"
	"fmt"

	"auctionhouse/internal/db"
)

// LevelRules decide how players level up. The gold paid for a won auction is
// the experience it gives, so nothing is gained by winning many cheap items
// instead of an expensive one, and levels cannot be reached faster than gold
// is earned.
type LevelRules struct {
	XPBase     int64
	XPPerLevel int64
	Max        int // the last level of the highest bracket that has auctions
}

// XPToNext is the experience needed to get from the given level to the next
// one, or 0 when the level is the last.
func (r LevelRules) XPToNext(level int) int64 {
	if level >= r.Max {
		return 0
	}
	return r.XPBase + r.XPPerLevel*int64(level)
}

// Advance spends progress on as many levels as it pays for and returns the new
// level and the progress that is left. Nothing is saved up at the last level.
func (r LevelRules) Advance(level int, progress int64) (int, int64) {
	for {
		need := r.XPToNext(level)
		if need <= 0 {
			return level, 0
		}
		if progress < need {
			return level, progress
		}
		progress -= need
		level++
	}
}

// levelUp raises the level of a player whose experience has just grown. The
// caller holds the lock on the user row.
func (s *Service) levelUp(ctx context.Context, q *db.Queries, userID int64) error {
	u, err := q.GetUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("load winner: %w", err)
	}
	level, progress := s.rules.Levels.Advance(int(u.Level), u.Xp-u.LevelXp)
	if err := q.SetUserLevel(ctx, db.SetUserLevelParams{ID: userID, Level: int32(level), LevelXp: u.Xp - progress}); err != nil {
		return fmt.Errorf("set level: %w", err)
	}
	return nil
}
