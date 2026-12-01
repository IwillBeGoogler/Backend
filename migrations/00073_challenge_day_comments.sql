-- +goose Up
CREATE TABLE challenge_day_comments (
    id           SERIAL PRIMARY KEY,
    challenge_id INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    day          INT NOT NULL CHECK (day BETWEEN 1 AND 365),
    user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body         TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX challenge_day_comments_day_idx ON challenge_day_comments (challenge_id, day, id);
CREATE INDEX challenge_day_comments_user_idx ON challenge_day_comments (user_id);

ALTER TABLE reports DROP CONSTRAINT reports_target_type_check;
ALTER TABLE reports ADD CONSTRAINT reports_target_type_check
    CHECK (target_type IN ('post', 'comment', 'user', 'diagram', 'challenge_comment'));

-- +goose Down
DELETE FROM reports WHERE target_type = 'challenge_comment';
ALTER TABLE reports DROP CONSTRAINT reports_target_type_check;
ALTER TABLE reports ADD CONSTRAINT reports_target_type_check
    CHECK (target_type IN ('post', 'comment', 'user', 'diagram'));
DROP TABLE challenge_day_comments;
