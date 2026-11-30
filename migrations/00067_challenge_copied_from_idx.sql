-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS challenges_copied_from_idx ON challenges (copied_from) WHERE copied_from IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS challenges_copied_from_idx;
