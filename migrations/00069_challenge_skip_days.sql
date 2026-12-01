-- +goose Up
CREATE TABLE challenge_skip_days (
    challenge_id INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    date         DATE NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('rest', 'pause')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (challenge_id, date)
);

-- +goose Down
DROP TABLE challenge_skip_days;
