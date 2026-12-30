package db_test

import (
	"context"
	"testing"

	"auctionhouse/internal/invariants"
)

// The migration leaves existing progress alone and gives everyone all tries;
// after rolling back, the next reward still gets an unused number.
func TestExpeditionMigration(t *testing.T) {
	ctx := context.Background()
	pool, provider := migrationDB(t, "expedition_migration_test")
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(provider.UpTo(ctx, 7))
	must(pool.Exec(ctx, `INSERT INTO users (name, level, gold_available) VALUES ('climber', 1, 230)`))
	must(pool.Exec(ctx, `INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) VALUES (1, 'grant', 100, 0, 'dungeon', 1)`))
	must(pool.Exec(ctx, `INSERT INTO dungeon_progress (user_id, floor, losses) VALUES (1, 1, 2)`))
	must(provider.UpTo(ctx, 8))
	must(pool.Exec(ctx, `INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) VALUES (1, 'grant', 65, 0, 'expedition', 1), (1, 'grant', 65, 0, 'expedition', 2)`))
	must(provider.DownTo(ctx, 7))
	must(provider.UpTo(ctx, 8))
	var floor, losses, count int
	var full bool
	must(nil, pool.QueryRow(ctx, `SELECT floor, losses, expedition_count, expedition_full_at < now() FROM dungeon_progress`).Scan(&floor, &losses, &count, &full))
	if floor != 1 || losses != 2 || count != 2 || !full {
		t.Errorf("floor %d, losses %d, count %d, full %v", floor, losses, count, full)
	}
	must(provider.Up(ctx)) // the checks need the latest schema
	if vs, err := invariants.CheckInvariants(ctx, pool); err != nil || len(vs) > 0 {
		t.Errorf("%v %v", vs, err)
	}
}
