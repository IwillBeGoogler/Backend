-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS challenges_catalog_idx ON challenges (start_date DESC, id DESC) WHERE in_catalog;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS challenges_catalog_idx;
