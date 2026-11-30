-- +goose Up
CREATE TABLE challenge_plan_days (
    challenge_id INT   NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    day          INT   NOT NULL CHECK (day BETWEEN 1 AND 365),
    week         TEXT  NOT NULL DEFAULT '',
    topic        TEXT  NOT NULL,
    items        JSONB NOT NULL, -- [{"key","kind","text","url"}]
    PRIMARY KEY (challenge_id, day)
);
-- No FK to days: item keys live in JSON. ReplacePlan drops orphaned ticks.
CREATE TABLE challenge_plan_checks (
    challenge_id INT         NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    user_id      INT         NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day          INT         NOT NULL,
    item_key     TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (challenge_id, user_id, day, item_key)
);

-- +goose Down
DROP TABLE challenge_plan_checks;
DROP TABLE challenge_plan_days;
