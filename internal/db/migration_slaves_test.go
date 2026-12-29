package db_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"auctionhouse/internal/gear"
	"auctionhouse/internal/item"
	"auctionhouse/internal/testutil"
	"auctionhouse/migrations"
)

// migrationDB creates an empty database and the means to migrate it step by step.
func migrationDB(t *testing.T, name string) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
	ctx := context.Background()
	admin := testutil.Pool(t)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)") })
	cfg, err := pgxpool.ParseConfig(testutil.DSN())
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	// Statements cached before a migration would not match the changed tables.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	return pool, provider
}

// A database from before slaves existed ends up with the same templates as a
// new one, and items that players already own get stats and can be worn.
func TestSlaveMigrationOfExistingData(t *testing.T) {
	ctx := context.Background()
	pool, provider := migrationDB(t, "slave_migration_test")
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(provider.UpTo(ctx, 5))
	must(pool.Exec(ctx, `INSERT INTO users (name, level) VALUES ('old', 20)`))
	for _, tm := range item.DefaultTemplates() {
		if tm.Type != gear.TypeSlave {
			must(pool.Exec(ctx, `INSERT INTO item_templates (name, type, base_value, min_level) VALUES ($1, $2, $3, $4)`, tm.Name, tm.Type, tm.BaseValue, tm.MinLevel))
		}
	}
	must(pool.Exec(ctx, `INSERT INTO items (template_id, level, owner_id) SELECT id, 20, 1 FROM item_templates`))

	check := func() {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT name, type, base_value, min_level, attack, defense, agility FROM item_templates ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
			var tm item.Template
			err := r.Scan(&tm.Name, &tm.Type, &tm.BaseValue, &tm.MinLevel, &tm.Stats.Attack, &tm.Stats.Defense, &tm.Stats.Agility)
			return fmt.Sprintf("%+v", tm), err
		})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{}
		for _, tm := range item.DefaultTemplates() {
			want[fmt.Sprintf("%+v", tm)] = true
		}
		for _, g := range got {
			if !want[g] {
				t.Errorf("unexpected template %s", g)
			}
			delete(want, g)
		}
		if len(want) > 0 {
			t.Errorf("missing templates: %v", want)
		}
	}

	must(provider.UpTo(ctx, 6))
	check()
	must(pool.Exec(ctx, `INSERT INTO items (template_id, level, owner_id) SELECT id, 20, 1 FROM item_templates WHERE name = '見習劍鬥士'`))
	const swordID, slaveID = 1, 33
	slave := int64(slaveID)
	r, err := gear.Wear(ctx, pool, 1, swordID, &slave)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Equipment) != 32 || len(r.Slaves) != 1 || r.Slaves[0].Total != (gear.Stats{Attack: 240, Defense: 60, Agility: 80}) {
		t.Fatalf("%d pieces of equipment, slaves %+v", len(r.Equipment), r.Slaves)
	}

	// Rolling back keeps the slaves that players have paid for.
	must(provider.DownTo(ctx, 5))
	must(provider.UpTo(ctx, 6))
	check()
	var owned int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM items WHERE owner_id = 1`).Scan(&owned); err != nil || owned != 33 {
		t.Fatalf("%d owned items, want 33 (err=%v)", owned, err)
	}
}
