-- name: GetCredentialsByName :one
SELECT u.id AS user_id, c.password_hash
FROM users u
JOIN user_credentials c ON c.user_id = u.id
WHERE lower(u.name) = lower(sqlc.arg(name)::text);

-- Affects 0 rows when the player already has a password.
-- name: CreateCredentials :execrows
INSERT INTO user_credentials (user_id, password_hash)
VALUES ($1, $2)
ON CONFLICT (user_id) DO NOTHING;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(user_id), now() + sqlc.arg(ttl_ms)::bigint * interval '1 millisecond');

-- name: GetSessionUser :one
SELECT user_id
FROM sessions
WHERE token_hash = $1 AND expires_at > now();

-- Which of the given sessions are still valid.
-- name: ListValidSessions :many
SELECT token_hash
FROM sessions
WHERE token_hash = ANY (sqlc.arg(token_hashes)::bytea[]) AND expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= now();
