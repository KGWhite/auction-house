-- +goose Up

-- xp is all the gold a player has ever spent on won auctions; it only grows.
-- level_xp is the part of it that the levels reached so far have used up, so
-- xp - level_xp is the progress towards the next level. Existing players keep
-- their level and start with no progress.
ALTER TABLE users
    ADD COLUMN xp       bigint NOT NULL DEFAULT 0,
    ADD COLUMN level_xp bigint NOT NULL DEFAULT 0;

UPDATE users u
SET xp = s.total, level_xp = s.total
FROM (SELECT user_id, SUM(-delta_frozen) AS total FROM gold_ledger WHERE entry_type = 'spend' GROUP BY user_id) s
WHERE s.user_id = u.id;

ALTER TABLE users ADD CONSTRAINT users_xp_progress CHECK (level_xp >= 0 AND xp >= level_xp);

-- +goose Down

ALTER TABLE users
    DROP COLUMN level_xp,
    DROP COLUMN xp;
