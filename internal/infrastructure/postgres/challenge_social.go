package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/challenge"
)

func (r *ChallengeRepo) ChangeSkips(ctx context.Context, id int, change func(challenge.Challenge) ([]challenge.Skip, error)) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// the row lock keeps two changes from both passing the limits
		if _, err := tx.Exec(ctx, `SELECT 1 FROM challenges WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		c, err := scanChallenge(tx.QueryRow(ctx, `SELECT `+challengeCols+challengeFrom+`WHERE c.id = $1`, id))
		if err != nil {
			return err
		}
		skips, err := change(c)
		if err != nil {
			return err
		}
		for _, s := range skips {
			if _, err := tx.Exec(ctx, `INSERT INTO challenge_skip_days (challenge_id, date, kind) VALUES ($1, $2::date, $3)
				ON CONFLICT (challenge_id, date) DO UPDATE SET kind = EXCLUDED.kind`, id, s.Date, s.Kind); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *ChallengeRepo) RemoveRest(ctx context.Context, id int, date string) error {
	return execOne(ctx, r.db, `DELETE FROM challenge_skip_days WHERE challenge_id = $1 AND date = $2::date AND kind = 'rest'`, id, date)
}

func (r *ChallengeRepo) ListCatalog(ctx context.Context, q string, p domain.Paging) (challenge.Page, error) {
	return r.list(ctx, `c.in_catalog AND c.visibility = 'public' AND ($1::text = '' OR strpos(lower(c.title), lower($1)) > 0)
		AND EXISTS (SELECT 1 FROM challenge_plan_days d WHERE d.challenge_id = c.id)`, q, p)
}

// standings lists challenges matching where with their counted dates.
func (r *ChallengeRepo) standings(ctx context.Context, tail string, args ...any) ([]challenge.Standing, error) {
	rows, err := r.db.Query(ctx, `SELECT `+challengeCols+`,
		ARRAY(SELECT x.d::text FROM (`+challengeDates+`) x(d) ORDER BY x.d)`+challengeFrom+tail, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.Standing, error) {
		var s challenge.Standing
		var done []string
		c, err := scanChallenge(row, &done)
		s.Challenge, s.Done = c, done
		return s, err
	})
}

func (r *ChallengeRepo) CopyStandings(ctx context.Context, source int) ([]challenge.Standing, error) {
	return r.standings(ctx, `WHERE (c.id = $1 OR c.copied_from = $1) AND c.visibility = 'public'
		ORDER BY (SELECT count(*) FROM (`+challengeDates+`) y) DESC, c.id LIMIT $2`, source, challenge.MaxStandings)
}

func (r *ChallengeRepo) UserStandings(ctx context.Context, userID int) ([]challenge.Standing, error) {
	return r.standings(ctx, `WHERE c.user_id = $1 AND c.visibility = 'public' ORDER BY c.start_date, c.id`, userID)
}

func (r *ChallengeRepo) PartnerStandings(ctx context.Context, id int) ([]challenge.Standing, error) {
	return r.standings(ctx, `JOIN challenge_partners cp ON cp.partner_challenge_id = c.id
		WHERE cp.challenge_id = $1 ORDER BY c.id`, id)
}

const inviteUsable = ` token_hash = $1 AND revoked_at IS NULL AND uses < max_uses AND expires_at > $2`

func (r *ChallengeRepo) CreateInvite(ctx context.Context, hash []byte, in challenge.Invite) error {
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_invites (token_hash, challenge_id, partner, max_uses, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, hash, in.ChallengeID, in.Partner, in.MaxUses, in.ExpiresAt)
	if pgCode(err) == pgForeignKeyViolation {
		return domain.ErrNotFound
	}
	return err
}

func (r *ChallengeRepo) FindInvite(ctx context.Context, hash []byte, now time.Time) (challenge.Invite, error) {
	var in challenge.Invite
	err := r.db.QueryRow(ctx, `SELECT challenge_id, partner, max_uses, expires_at FROM challenge_invites WHERE`+inviteUsable,
		hash, now).Scan(&in.ChallengeID, &in.Partner, &in.MaxUses, &in.ExpiresAt)
	return in, notFound(err)
}

func (r *ChallengeRepo) UseInvite(ctx context.Context, hash []byte, now time.Time) error {
	return execOne(ctx, r.db, `UPDATE challenge_invites SET uses = uses + 1 WHERE`+inviteUsable, hash, now)
}

func (r *ChallengeRepo) ReleaseInvite(ctx context.Context, hash []byte) error {
	_, err := r.db.Exec(ctx, `UPDATE challenge_invites SET uses = uses - 1 WHERE token_hash = $1 AND uses > 0`, hash)
	return err
}

func (r *ChallengeRepo) RevokeInvites(ctx context.Context, challengeID int, now time.Time) error {
	_, err := r.db.Exec(ctx, `UPDATE challenge_invites SET revoked_at = $2 WHERE challenge_id = $1 AND revoked_at IS NULL`, challengeID, now)
	return err
}

func (r *ChallengeRepo) Pair(ctx context.Context, a, b int) error {
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_partners (challenge_id, partner_challenge_id)
		VALUES ($1, $2), ($2, $1) ON CONFLICT DO NOTHING`, a, b)
	if pgCode(err) == pgForeignKeyViolation {
		return domain.ErrNotFound
	}
	return err
}

func (r *ChallengeRepo) Unpair(ctx context.Context, a, b int) error {
	_, err := r.db.Exec(ctx, `DELETE FROM challenge_partners
		WHERE (challenge_id = $1 AND partner_challenge_id = $2) OR (challenge_id = $2 AND partner_challenge_id = $1)`, a, b)
	return err
}

const dayCommentSelect = `SELECT m.id, m.challenge_id, m.day, m.user_id, u.username, m.body, m.created_at
	FROM challenge_day_comments m JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL `

func scanDayComment(row pgx.CollectableRow) (challenge.DayComment, error) {
	var c challenge.DayComment
	err := row.Scan(&c.ID, &c.ChallengeID, &c.Day, &c.UserID, &c.Author, &c.Body, &c.CreatedAt)
	return c, err
}

func (r *ChallengeRepo) AddDayComment(ctx context.Context, c challenge.DayComment) (challenge.DayComment, error) {
	err := r.db.QueryRow(ctx, `INSERT INTO challenge_day_comments (challenge_id, day, user_id, body)
		VALUES ($1, $2, $3, $4) RETURNING id, created_at`, c.ChallengeID, c.Day, c.UserID, c.Body).Scan(&c.ID, &c.CreatedAt)
	if pgCode(err) == pgForeignKeyViolation {
		return c, domain.ErrNotFound
	}
	return c, err
}

func (r *ChallengeRepo) DayComment(ctx context.Context, id int) (challenge.DayComment, error) {
	rows, err := r.db.Query(ctx, dayCommentSelect+`WHERE m.id = $1`, id)
	if err != nil {
		return challenge.DayComment{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanDayComment)
	return c, notFound(err)
}

func (r *ChallengeRepo) DayComments(ctx context.Context, id, day int) ([]challenge.DayComment, error) {
	// the newest ones, so a flood cannot hide what is written now
	rows, err := r.db.Query(ctx, `SELECT * FROM (`+dayCommentSelect+`WHERE m.challenge_id = $1 AND m.day = $2
		ORDER BY m.id DESC LIMIT $3) latest ORDER BY id`,
		id, day, challenge.MaxDayComments)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDayComment)
}

func (r *ChallengeRepo) DayCommentCounts(ctx context.Context, id int) (map[int]int, error) {
	rows, err := r.db.Query(ctx, `SELECT m.day, count(*) FROM challenge_day_comments m
		JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL WHERE m.challenge_id = $1 GROUP BY m.day`, id)
	if err != nil {
		return nil, err
	}
	counts := map[int]int{}
	var day, n int
	_, err = pgx.ForEachRow(rows, []any{&day, &n}, func() error {
		counts[day] = n
		return nil
	})
	return counts, err
}

func (r *ChallengeRepo) DeleteDayComment(ctx context.Context, id int) error {
	return deleteByID(ctx, r.db, `DELETE FROM challenge_day_comments WHERE id = $1`, id)
}

func (r *ChallengeRepo) Reviews(ctx context.Context, id int) ([]challenge.Review, error) {
	rows, err := r.db.Query(ctx, `SELECT week, answers FROM challenge_week_reviews WHERE challenge_id = $1 ORDER BY week`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.Review, error) {
		var v challenge.Review
		err := row.Scan(&v.Week, &v.Answers)
		return v, err
	})
}

func (r *ChallengeRepo) SaveReview(ctx context.Context, id int, v challenge.Review) error {
	if v.Empty() {
		_, err := r.db.Exec(ctx, `DELETE FROM challenge_week_reviews WHERE challenge_id = $1 AND week = $2`, id, v.Week)
		return err
	}
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_week_reviews (challenge_id, week, answers) VALUES ($1, $2, $3)
		ON CONFLICT (challenge_id, week) DO UPDATE SET answers = EXCLUDED.answers, updated_at = now()`, id, v.Week, v.Answers)
	if pgCode(err) == pgForeignKeyViolation {
		return domain.ErrNotFound
	}
	return err
}
