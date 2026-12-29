-- The state of a player who may not have visited yet. losses_today and the time
-- until the next day are by the database clock in the given time zone. That is not
-- now(), which stands still while a transaction waits for the player's lock: a
-- day must not come back once a later fight has counted in the next one.
-- name: GetDungeon :one
SELECT COALESCE(p.floor, 0)::int AS floor,
       COALESCE(p.team, '{}')::bigint[] AS team,
       (p.starter_item_id IS NOT NULL)::bool AS starter_taken,
       (CASE WHEN p.loss_day = d.today THEN p.losses ELSE 0 END)::int AS losses_today,
       CEIL(EXTRACT(EPOCH FROM (d.today + 1)::timestamp AT TIME ZONE sqlc.arg(time_zone)::text - d.now))::bigint AS reset_seconds
FROM (
    SELECT c.now, (c.now AT TIME ZONE sqlc.arg(time_zone)::text)::date AS today
    FROM (SELECT clock_timestamp() AS now) c
) d
LEFT JOIN dungeon_progress p ON p.user_id = sqlc.arg(user_id)::bigint;

-- name: GetDungeonReplay :one
SELECT last_result FROM dungeon_progress WHERE user_id = $1 AND last_key = sqlc.arg(key)::text;

-- name: EnterDungeon :exec
INSERT INTO dungeon_progress (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING;

-- name: SaveDungeonWin :exec
UPDATE dungeon_progress
SET floor = $2, team = $3, last_key = $4, last_result = $5
WHERE user_id = $1;

-- name: SaveDungeonLoss :exec
UPDATE dungeon_progress
SET losses = CASE WHEN loss_day = (clock_timestamp() AT TIME ZONE sqlc.arg(time_zone)::text)::date THEN losses + 1 ELSE 1 END,
    loss_day = (clock_timestamp() AT TIME ZONE sqlc.arg(time_zone)::text)::date,
    team = sqlc.arg(team), last_key = sqlc.arg(last_key), last_result = sqlc.arg(last_result)
WHERE user_id = sqlc.arg(user_id);

-- name: SetDungeonStarter :exec
UPDATE dungeon_progress SET starter_item_id = $2 WHERE user_id = $1;

-- The plainest slave that attacks.
-- name: CreateStarterSlave :one
INSERT INTO items (template_id, level, owner_id)
SELECT id, 1, sqlc.arg(owner_id)::bigint
FROM item_templates
WHERE type = 'slave'
ORDER BY min_level, attack DESC, id
LIMIT 1
RETURNING id;
