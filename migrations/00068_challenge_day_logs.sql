-- +goose Up
-- The owner's record of one challenge day. The note is private to the owner.
CREATE TABLE challenge_day_logs (
    challenge_id INT         NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    day          INT         NOT NULL CHECK (day BETWEEN 1 AND 365),
    note         TEXT        NOT NULL DEFAULT '' CHECK (char_length(note) <= 4000),
    minutes      INT         NOT NULL DEFAULT 0 CHECK (minutes BETWEEN 0 AND 1440),
    proof_url    TEXT        NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (challenge_id, day)
);

-- +goose Down
DROP TABLE challenge_day_logs;
