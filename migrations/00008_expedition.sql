-- +goose Up

-- Expeditions are fights on floors that are already beaten. A player has all
-- tries at expedition_full_at; every try used moves it one interval further.
-- expedition_count numbers the won ones and is the reference of their ledger
-- entries. The entries survive rolling back, so the count is restored from them.
ALTER TABLE dungeon_progress
    ADD COLUMN expedition_full_at timestamptz NOT NULL DEFAULT '-infinity',
    ADD COLUMN expedition_count   bigint      NOT NULL DEFAULT 0 CHECK (expedition_count >= 0);

UPDATE dungeon_progress p
SET expedition_count = l.cnt
FROM (
    SELECT user_id, count(*) AS cnt
    FROM gold_ledger
    WHERE entry_type = 'grant' AND ref_type = 'expedition'
    GROUP BY user_id
) l
WHERE l.user_id = p.user_id;

-- +goose Down

ALTER TABLE dungeon_progress
    DROP COLUMN expedition_count,
    DROP COLUMN expedition_full_at;
