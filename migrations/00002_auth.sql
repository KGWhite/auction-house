-- +goose Up

-- Names identify players at login, so two names may not differ only by case.
CREATE UNIQUE INDEX users_name_lower_idx ON users (lower(name));

-- Kept apart from users so that reading a player never loads the hash. A
-- player without a row here cannot log in with a password.
CREATE TABLE user_credentials (
    user_id       bigint PRIMARY KEY REFERENCES users (id),
    password_hash text   NOT NULL
);

-- Only the SHA-256 of a session token is stored: reading this table does not
-- let anyone act as a player.
CREATE TABLE sessions (
    token_hash bytea       PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

-- +goose Down

DROP TABLE sessions;
DROP TABLE user_credentials;
DROP INDEX users_name_lower_idx;
