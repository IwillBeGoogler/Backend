-- +goose Up
CREATE TABLE challenge_invites (
    token_hash   BYTEA PRIMARY KEY,
    challenge_id INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    partner      BOOLEAN NOT NULL DEFAULT false,
    max_uses     INT NOT NULL,
    uses         INT NOT NULL DEFAULT 0,
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ
);
CREATE INDEX challenge_invites_challenge_idx ON challenge_invites (challenge_id);

-- Both directions are stored.
CREATE TABLE challenge_partners (
    challenge_id         INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    partner_challenge_id INT NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    PRIMARY KEY (challenge_id, partner_challenge_id),
    CHECK (challenge_id <> partner_challenge_id)
);
CREATE INDEX challenge_partners_partner_idx ON challenge_partners (partner_challenge_id);

-- +goose Down
DROP TABLE challenge_partners;
DROP TABLE challenge_invites;
