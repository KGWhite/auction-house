-- +goose Up

-- One row per player, created on their first visit. floor is the highest one
-- they have beaten. losses counts the lost fights of loss_day only.
CREATE TABLE dungeon_progress (
    user_id         bigint PRIMARY KEY REFERENCES users (id),
    floor           int      NOT NULL DEFAULT 0 CHECK (floor >= 0),
    losses          int      NOT NULL DEFAULT 0 CHECK (losses >= 0),
    loss_day        date     NOT NULL DEFAULT '-infinity',
    team            bigint[] NOT NULL DEFAULT '{}', -- of the last fight, front to back
    starter_item_id bigint   UNIQUE REFERENCES items (id), -- the free slave, once taken
    -- The last fight, so that a repeated request gets the same answer.
    last_key        text,
    last_result     jsonb
);

-- Rolling back keeps the ledger and the starters, so what players had reached
-- can be restored. Only a starter has an owner without having been auctioned.
INSERT INTO dungeon_progress (user_id, floor, starter_item_id)
SELECT u.id, COALESCE(l.floor, 0), s.item_id
FROM users u
LEFT JOIN (
    SELECT user_id, MAX(ref_id)::int AS floor
    FROM gold_ledger
    WHERE entry_type = 'grant' AND ref_type = 'dungeon'
    GROUP BY user_id
) l ON l.user_id = u.id
LEFT JOIN (
    SELECT i.owner_id, MIN(i.id) AS item_id
    FROM items i
    WHERE i.owner_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM auctions a WHERE a.item_id = i.id)
    GROUP BY i.owner_id
) s ON s.owner_id = u.id
WHERE l.floor IS NOT NULL OR s.item_id IS NOT NULL;

-- +goose Down

DROP TABLE dungeon_progress;
