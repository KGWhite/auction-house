-- name: CreateUser :one
INSERT INTO users (name, level)
VALUES ($1, $2)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: ListUsers :many
SELECT * FROM users ORDER BY id;

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: GrantGold :execrows
UPDATE users
SET gold_available = gold_available + sqlc.arg(amount)::bigint
WHERE id = sqlc.arg(user_id);

-- Conditional update: affects 0 rows when the user cannot afford the amount.
-- name: FreezeGold :execrows
UPDATE users
SET gold_available = gold_available - sqlc.arg(amount)::bigint,
    gold_frozen    = gold_frozen    + sqlc.arg(amount)::bigint
WHERE id = sqlc.arg(user_id)
  AND gold_available >= sqlc.arg(amount)::bigint;

-- name: UnfreezeGold :execrows
UPDATE users
SET gold_available = gold_available + sqlc.arg(amount)::bigint,
    gold_frozen    = gold_frozen    - sqlc.arg(amount)::bigint
WHERE id = sqlc.arg(user_id)
  AND gold_frozen >= sqlc.arg(amount)::bigint;

-- Gold spent is experience gained (see auction.LevelRules).
-- name: SpendFrozenGold :execrows
UPDATE users
SET gold_frozen = gold_frozen - sqlc.arg(amount)::bigint,
    xp          = xp          + sqlc.arg(amount)::bigint
WHERE id = sqlc.arg(user_id)
  AND gold_frozen >= sqlc.arg(amount)::bigint;

-- name: SetUserLevel :exec
UPDATE users SET level = $2, level_xp = $3 WHERE id = $1;

-- name: GetUserByName :one
SELECT * FROM users WHERE lower(name) = lower(sqlc.arg(name)::text);

-- Players with their inbox size (everything received is an item, and a sold one
-- has no owner) and the wait for the next supply, rounded up: 0
-- only when it is ready.
-- name: ListPlayerStates :many
SELECT sqlc.embed(users),
       GREATEST(0, CEIL(EXTRACT(EPOCH FROM
           supplied_at + sqlc.arg(interval_ms)::bigint * interval '1 millisecond' - now())))::bigint AS supply_wait_seconds,
       (SELECT count(*) FROM items WHERE items.owner_id = users.id) AS inbox_count
FROM users
WHERE id = ANY (sqlc.arg(ids)::bigint[]);

-- Affects no row while the interval has not passed. A concurrent claim waits for
-- the row lock and then evaluates the condition again on the updated row, so
-- only one of them succeeds.
-- name: TakeSupply :one
UPDATE users
SET supply_count = supply_count + 1,
    supplied_at  = now()
WHERE id = sqlc.arg(user_id)
  AND supplied_at <= now() - sqlc.arg(interval_ms)::bigint * interval '1 millisecond'
RETURNING level, supply_count;
