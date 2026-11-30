-- +goose Up
-- Dates the owner passed by ticking a whole plan day. Stored, not derived from
-- the ticks, so that editing the plan later cannot rewrite history.
CREATE TABLE challenge_checked_days (
    challenge_id INT  NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    date         DATE NOT NULL,
    PRIMARY KEY (challenge_id, date)
);
ALTER TABLE challenges ADD COLUMN copied_from INT REFERENCES challenges (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE challenges DROP COLUMN copied_from;
DROP TABLE challenge_checked_days;
