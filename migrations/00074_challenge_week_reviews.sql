-- +goose Up
CREATE TABLE challenge_week_reviews (
    challenge_id INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    week         INT NOT NULL CHECK (week BETWEEN 1 AND 53),
    answers      TEXT[] NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (challenge_id, week)
);

-- +goose Down
DROP TABLE challenge_week_reviews;
