-- +goose Up
-- The challenge day a post fills; NULL means the day it was published on.
ALTER TABLE challenge_posts ADD COLUMN day DATE;

-- +goose Down
ALTER TABLE challenge_posts DROP COLUMN day;
