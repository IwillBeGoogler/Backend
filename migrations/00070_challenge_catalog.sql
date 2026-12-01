-- +goose Up
ALTER TABLE challenges ADD COLUMN in_catalog BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE challenges DROP COLUMN in_catalog;
