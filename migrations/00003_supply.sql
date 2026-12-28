-- +goose Up

-- supply_count numbers a player's supply claims and is the reference of their
-- ledger entries. supplied_at starts at now(), so a new player waits a full
-- interval for the first supply, and so do existing players after this migration.
ALTER TABLE users
    ADD COLUMN supply_count bigint      NOT NULL DEFAULT 0 CHECK (supply_count >= 0),
    ADD COLUMN supplied_at  timestamptz NOT NULL DEFAULT now();

-- +goose Down

ALTER TABLE users
    DROP COLUMN supplied_at,
    DROP COLUMN supply_count;
