package db_test

import (
	"context"
	"testing"

	"auctionhouse/internal/invariants"
)

// Rolling the dungeon back and forward again keeps the floors that were
// rewarded and does not hand out a second starter.
func TestDungeonMigrationRestoresProgress(t *testing.T) {
	ctx := context.Background()
	pool, provider := migrationDB(t, "dungeon_migration_test")
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(provider.UpTo(ctx, 7))
	must(pool.Exec(ctx, `INSERT INTO users (name, level, gold_available) VALUES ('climber', 1, 300), ('starter', 1, 0), ('buyer', 1, 0), ('new', 1, 0)`))
	must(pool.Exec(ctx, `INSERT INTO item_templates (name, type, base_value, min_level) VALUES ('slave', 'slave', 1, 1)`))
	must(pool.Exec(ctx, `INSERT INTO items (template_id, level, owner_id) VALUES (1, 1, 2), (1, 1, 3)`))
	must(pool.Exec(ctx, `INSERT INTO auction_rounds DEFAULT VALUES`))
	must(pool.Exec(ctx, `INSERT INTO auctions (round_id, item_id, level_bracket, start_price, current_price, end_at) VALUES (1, 2, 0, 1, 1, now())`))
	must(pool.Exec(ctx, `INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id) VALUES (1, 'grant', 100, 0, 'dungeon', 1), (1, 'grant', 200, 0, 'dungeon', 2)`))
	must(pool.Exec(ctx, `INSERT INTO dungeon_progress (user_id, floor) VALUES (1, 2)`))
	must(pool.Exec(ctx, `INSERT INTO dungeon_progress (user_id, starter_item_id) VALUES (2, 1)`))

	must(provider.DownTo(ctx, 6))
	must(provider.UpTo(ctx, 7))
	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(user_id || ':' || floor || ':' || COALESCE(starter_item_id, 0), ' ' ORDER BY user_id) FROM dungeon_progress`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1:2:0 2:0:1" {
		t.Errorf("restored %q", got)
	}
	must(provider.Up(ctx)) // the checks need the latest schema
	if vs, err := invariants.CheckInvariants(ctx, pool); err != nil || len(vs) > 0 {
		t.Errorf("%v %v", vs, err)
	}
}
