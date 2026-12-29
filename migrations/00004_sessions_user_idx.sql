-- +goose Up

-- Changing a password ends all sessions of the player.
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- +goose Down

DROP INDEX sessions_user_id_idx;
