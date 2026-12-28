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

-- Creates the session only while the password is still the one that was checked.
-- The lock makes a concurrent password change wait, or this statement wait for it.
-- name: CreateSessionForPassword :execrows
INSERT INTO sessions (token_hash, user_id, expires_at)
SELECT sqlc.arg(token_hash)::bytea, c.user_id, now() + sqlc.arg(ttl_ms)::bigint * interval '1 millisecond'
FROM user_credentials c
WHERE c.user_id = sqlc.arg(user_id) AND c.password_hash = sqlc.arg(password_hash)
FOR SHARE OF c;

-- name: GetPasswordHash :one
SELECT password_hash FROM user_credentials WHERE user_id = $1;

-- Affects 0 rows when the password is no longer the old one.
-- name: ReplacePasswordHash :execrows
UPDATE user_credentials
SET password_hash = sqlc.arg(new_hash)
WHERE user_id = sqlc.arg(user_id) AND password_hash = sqlc.arg(old_hash);

-- name: SetPasswordHash :exec
INSERT INTO user_credentials (user_id, password_hash)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET password_hash = excluded.password_hash;

-- name: DeleteUserSessions :many
DELETE FROM sessions WHERE user_id = $1 RETURNING token_hash;
