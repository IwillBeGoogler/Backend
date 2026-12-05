package postgres

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/challenge"
)

// ChallengeRepo implements challenge.Repository.
type ChallengeRepo struct{ db *pgxpool.Pool }

func NewChallengeRepo(db *pgxpool.Pool) *ChallengeRepo { return &ChallengeRepo{db: db} }

// challengePauses counts the paused dates of challenge c, which move its end.
const challengePauses = `(SELECT count(*)::int FROM challenge_skip_days z WHERE z.challenge_id = c.id AND z.kind = 'pause')`

// notPaused holds when date is not a paused date of challenge c.
func notPaused(date string) string {
	return `NOT EXISTS (SELECT 1 FROM challenge_skip_days z WHERE z.challenge_id = c.id AND z.kind = 'pause' AND z.date = ` + date + `)`
}

// challengeCounted holds for a post p that counts towards challenge c.
// 300 is challenge.MinChars.
var challengeCounted = `p.user_id = c.user_id AND p.status = 'published' AND char_length(p.body) >= 300
	AND ` + postDay + ` BETWEEN c.start_date AND c.start_date + c.days - 1 + ` + challengePauses + `
	AND ` + notPaused(postDay)

// publishedOn is the publish date of post p in the timezone of challenge c.
const publishedOn = `(p.published_at AT TIME ZONE c.timezone)::date`

// postDay is the day of challenge c that the linked post p (challenge_posts
// cp) fills: the day picked when linking, else its publish date.
const postDay = `COALESCE(cp.day, ` + publishedOn + `)`

// challengeDates selects the counted dates of challenge c: stories and passed
// checklists.
// A post filling a missed day afterwards is late and does not count.
var challengeDates = `SELECT ` + postDay + ` FROM challenge_posts cp
	JOIN posts p ON p.id = cp.post_id WHERE cp.challenge_id = c.id AND ` + challengeCounted + `
	AND ` + postDay + ` >= ` + publishedOn + `
	UNION SELECT k.date FROM challenge_checked_days k WHERE k.challenge_id = c.id
	AND k.date BETWEEN c.start_date AND c.start_date + c.days - 1 + ` + challengePauses + ` AND ` + notPaused(`k.date`)

var challengeCols = `c.id, c.user_id, u.username, c.title, c.description, c.days, c.visibility, c.timezone, c.start_date::text,
	(SELECT count(*) FROM (` + challengeDates + `) counted),
	c.created_at, c.updated_at, c.reminders, to_char(c.remind_at, 'HH24:MI'),
	COALESCE((SELECT jsonb_agg(jsonb_build_object('date', s.date, 'kind', s.kind) ORDER BY s.date)
		FROM challenge_skip_days s WHERE s.challenge_id = c.id), '[]'),
	c.in_catalog, (SELECT count(*) FROM challenges d WHERE d.copied_from = c.id)`

const challengeFrom = ` FROM challenges c JOIN users u ON u.id = c.user_id AND u.deleted_at IS NULL `

// challengeRunning holds while the last day is not over at the time in param.
func challengeRunning(param string) string {
	return `(` + param + `::timestamptz AT TIME ZONE c.timezone)::date < c.start_date + c.days + ` + challengePauses
}

func scanChallenge(row pgx.Row, extra ...any) (challenge.Challenge, error) {
	var c challenge.Challenge
	dest := append([]any{&c.ID, &c.UserID, &c.Author, &c.Title, &c.Description, &c.Days, &c.Visibility, &c.Timezone,
		&c.StartDate, &c.DaysDone, &c.CreatedAt, &c.UpdatedAt,
		&c.Reminders, &c.RemindAt, &c.Skips, &c.InCatalog, &c.CopyCount}, extra...)
	return c, notFound(row.Scan(dest...))
}

// Create locks per user, so concurrent creates cannot pass the limit. A
// missing start date is computed by Postgres, which also rejects zones it lacks (one
// stored unknown zone would break every list query).
func (r *ChallengeRepo) Create(ctx context.Context, userID int, in challenge.Input, now time.Time) (challenge.Challenge, error) {
	return r.create(ctx, userID, nil, in, now)
}

func (r *ChallengeRepo) Copy(ctx context.Context, userID, source int, in challenge.Input, now time.Time) (challenge.Challenge, error) {
	return r.create(ctx, userID, &source, in, now)
}

// create inserts a challenge and, for a copy, the source's plan.
func (r *ChallengeRepo) create(ctx context.Context, userID int, source *int, in challenge.Input, now time.Time) (challenge.Challenge, error) {
	var id int
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('challenges'), $1)`, userID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM challenges c WHERE c.user_id = $1 AND `+challengeRunning("$2"),
			userID, now).Scan(&n); err != nil {
			return err
		}
		if n >= challenge.MaxActive {
			return challenge.ErrTooManyActive
		}
		err := tx.QueryRow(ctx, `INSERT INTO challenges (user_id, title, description, days, visibility, timezone, start_date, copied_from)
			VALUES ($1, $2, $3, $4, $5, $6, COALESCE(NULLIF($9, '')::date, ($7::timestamptz AT TIME ZONE $6)::date), $8) RETURNING id`,
			userID, in.Title, in.Description, in.Days, in.Visibility, in.Timezone, now, source, in.StartDate).Scan(&id)
		switch {
		case pgCode(err) == "22023": // invalid_parameter_value: unknown time zone
			return challenge.ErrBadTimezone
		case pgCode(err) == pgForeignKeyViolation && source != nil: // deleted meanwhile
			return domain.ErrNotFound
		case err != nil || source == nil:
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO challenge_plan_days (challenge_id, day, week, topic, items)
			SELECT $1, day, week, topic, items FROM challenge_plan_days WHERE challenge_id = $2`, id, *source)
		return err
	})
	if err != nil {
		return challenge.Challenge{}, err
	}
	return r.Get(ctx, id)
}

func (r *ChallengeRepo) Get(ctx context.Context, id int) (challenge.Challenge, error) {
	return scanChallenge(r.db.QueryRow(ctx, `SELECT `+challengeCols+challengeFrom+`WHERE c.id = $1`, id))
}

func (r *ChallengeRepo) OfPost(ctx context.Context, postID int) (challenge.Challenge, error) {
	return scanChallenge(r.db.QueryRow(ctx, `SELECT `+challengeCols+challengeFrom+
		`WHERE c.id = (SELECT challenge_id FROM challenge_posts WHERE post_id = $1)`, postID))
}

func (r *ChallengeRepo) Update(ctx context.Context, id int, in challenge.Input) (challenge.Challenge, error) {
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE challenges SET title = $2, description = $3, visibility = $4,
				reminders = COALESCE($5, reminders), remind_at = COALESCE(NULLIF($6, '')::time, remind_at),
				start_date = COALESCE(NULLIF($7, '')::date, start_date),
				in_catalog = $4 = 'public' AND COALESCE($8, in_catalog), updated_at = now()
			WHERE id = $1`, id, in.Title, in.Description, in.Visibility, in.Reminders, in.RemindAt, in.StartDate, in.InCatalog)
		switch {
		case err != nil:
			return err
		case tag.RowsAffected() == 0:
			return domain.ErrNotFound
		case in.StartDate == "":
			return nil
		}
		_, err = tx.Exec(ctx, `DELETE FROM challenge_skip_days WHERE challenge_id = $1`, id)
		return err
	})
	if err != nil {
		return challenge.Challenge{}, err
	}
	return r.Get(ctx, id)
}

func (r *ChallengeRepo) Delete(ctx context.Context, id int) error {
	return deleteByID(ctx, r.db, `DELETE FROM challenges WHERE id = $1`, id)
}

func (r *ChallengeRepo) ListPublicActive(ctx context.Context, now time.Time, p domain.Paging) (challenge.Page, error) {
	return r.list(ctx, `c.visibility = 'public' AND `+challengeRunning("$1"), now, p)
}

func (r *ChallengeRepo) ListByUser(ctx context.Context, userID int, p domain.Paging) (challenge.Page, error) {
	return r.list(ctx, `c.user_id = $1`, userID, p)
}

// list pages challenges matching where (which uses $1), newest start first;
// cursors are (start date as unix seconds, id).
func (r *ChallengeRepo) list(ctx context.Context, where string, key any, p domain.Paging) (challenge.Page, error) {
	page := challenge.Page{Items: []challenge.Challenge{}, Page: p.Page, Limit: p.Limit}
	args := []any{key}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	cursor, offset := "", p.Offset()
	if p.Cursor != "" {
		c, err := domain.DecodeCursor(p.Cursor, 2)
		if err != nil {
			return page, err
		}
		offset, page.Page = 0, 0
		cursor = "WHERE (c.start_date, c.id) < (" + arg(time.Unix(c[0], 0).UTC().Format(time.DateOnly)) + "::date, " + arg(c[1]) + ")"
	}
	// The window counts the whole list; the cursor filters afterwards. One extra row tells whether a next page exists.
	sql := `SELECT ` + challengeCols + `, c.total FROM (SELECT c.*, count(*) OVER () AS total` + challengeFrom + `WHERE ` + where + `) c
		JOIN users u ON u.id = c.user_id ` + cursor + `
		ORDER BY c.start_date DESC, c.id DESC LIMIT ` + arg(p.Limit+1) + ` OFFSET ` + arg(offset)
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		c, err := scanChallenge(rows, &page.Total)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, c)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) > p.Limit {
		page.Items = page.Items[:p.Limit]
		last := page.Items[p.Limit-1]
		start, err := time.Parse(time.DateOnly, last.StartDate)
		if err != nil {
			return page, err
		}
		page.NextCursor = domain.EncodeCursor(start.Unix(), int64(last.ID))
	}
	return page, nil
}

func (r *ChallengeRepo) Running(ctx context.Context, userID int, now time.Time) ([]challenge.Challenge, error) {
	rows, err := r.db.Query(ctx, `SELECT `+challengeCols+`,
			ARRAY(SELECT post_id FROM challenge_posts WHERE challenge_id = c.id ORDER BY post_id)`+challengeFrom+`
		WHERE c.user_id = $1 AND `+challengeRunning("$2")+` ORDER BY c.start_date DESC, c.id DESC`, userID, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.Challenge, error) {
		var ids []int
		c, err := scanChallenge(row, &ids)
		c.PostIDs = ids
		return c, err
	})
}

func (r *ChallengeRepo) CountActive(ctx context.Context, userID int, now time.Time) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM challenges c WHERE c.user_id = $1 AND `+challengeRunning("$2"), userID, now).Scan(&n)
	return n, err
}

func (r *ChallengeRepo) Link(ctx context.Context, id, postID int, day string) error {
	// On a repeat the update moves the post to day if it is in the same
	// challenge; the returned challenge tells a link to another one apart.
	var linked int
	err := r.db.QueryRow(ctx, `INSERT INTO challenge_posts (challenge_id, post_id, day) VALUES ($1, $2, NULLIF($3, '')::date)
		ON CONFLICT (post_id) DO UPDATE SET day = CASE WHEN challenge_posts.challenge_id = EXCLUDED.challenge_id
			THEN EXCLUDED.day ELSE challenge_posts.day END
		RETURNING challenge_id`, id, postID, day).Scan(&linked)
	switch {
	case pgCode(err) == pgForeignKeyViolation:
		return domain.ErrNotFound
	case err != nil:
		return err
	case linked != id:
		return domain.ErrConflict
	}
	return nil
}

func (r *ChallengeRepo) Unlink(ctx context.Context, id, postID int) error {
	return execOne(ctx, r.db, `DELETE FROM challenge_posts WHERE challenge_id = $1 AND post_id = $2`, id, postID)
}

func (r *ChallengeRepo) Days(ctx context.Context, id int) ([]challenge.Day, error) {
	// On-time posts sort first, so a late one never hides one on its day.
	rows, err := r.db.Query(ctx, `SELECT DISTINCT ON (d) d::text, d - c.start_date + 1 - (SELECT count(*)::int FROM challenge_skip_days z
			WHERE z.challenge_id = c.id AND z.kind = 'pause' AND z.date < d), p.id, p.title, p.slug, u.username, x.pub::text
		FROM challenges c
		JOIN users u ON u.id = c.user_id
		JOIN challenge_posts cp ON cp.challenge_id = c.id
		JOIN posts p ON p.id = cp.post_id
		CROSS JOIN LATERAL (SELECT `+postDay+` AS d, `+publishedOn+` AS pub) x
		WHERE c.id = $1 AND `+challengeCounted+`
		ORDER BY d, x.pub > d, p.published_at, p.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.Day, error) {
		var d challenge.Day
		err := row.Scan(&d.Date, &d.N, &d.PostID, &d.Title, &d.Slug, &d.Author, &d.PublishedOn)
		d.Late = d.IsLate()
		return d, err
	})
}

func (r *ChallengeRepo) Follow(ctx context.Context, id, userID int) error {
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_follows (challenge_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, userID)
	if pgCode(err) == pgForeignKeyViolation {
		return domain.ErrNotFound
	}
	return err
}

func (r *ChallengeRepo) Unfollow(ctx context.Context, id, userID int) error {
	_, err := r.db.Exec(ctx, `DELETE FROM challenge_follows WHERE challenge_id = $1 AND user_id = $2`, id, userID)
	return err
}

const challengeFollowers = ` FROM challenge_follows f JOIN users u ON u.id = f.user_id AND u.deleted_at IS NULL
	WHERE f.challenge_id = $1`

func (r *ChallengeRepo) FollowerIDs(ctx context.Context, id int) ([]int, error) {
	rows, err := r.db.Query(ctx, `SELECT f.user_id`+challengeFollowers+` ORDER BY f.user_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

func (r *ChallengeRepo) CountFollowers(ctx context.Context, id int) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT count(*)`+challengeFollowers, id).Scan(&n)
	return n, err
}

func (r *ChallengeRepo) IsFollowing(ctx context.Context, id, userID int) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM challenge_follows WHERE challenge_id = $1 AND user_id = $2)`,
		id, userID).Scan(&ok)
	return ok, err
}

func (r *ChallengeRepo) ListFollowed(ctx context.Context, userID int, p domain.Paging) (challenge.Page, error) {
	return r.list(ctx, `c.visibility = 'public' AND EXISTS (SELECT 1 FROM challenge_follows f
		WHERE f.challenge_id = c.id AND f.user_id = $1)`, userID, p)
}

func (r *ChallengeRepo) Cheer(ctx context.Context, id, userID int, day string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_cheers (challenge_id, user_id, day) VALUES ($1, $2, $3::date)
		ON CONFLICT DO NOTHING`, id, userID, day)
	if pgCode(err) == pgForeignKeyViolation {
		return domain.ErrNotFound
	}
	return err
}

func (r *ChallengeRepo) CheersOn(ctx context.Context, id int, day string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM challenge_cheers WHERE challenge_id = $1 AND day = $2::date`, id, day).Scan(&n)
	return n, err
}

func (r *ChallengeRepo) Cheered(ctx context.Context, id, userID int, day string) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM challenge_cheers
		WHERE challenge_id = $1 AND day = $2::date AND user_id = $3)`, id, day, userID).Scan(&ok)
	return ok, err
}

func (r *ChallengeRepo) Claim(ctx context.Context, key string) (bool, error) {
	tag, err := r.db.Exec(ctx, `INSERT INTO challenge_sent (key) VALUES ($1) ON CONFLICT DO NOTHING`, key)
	return tag.RowsAffected() == 1, err
}

func (r *ChallengeRepo) PurgeSent(ctx context.Context, before time.Time) error {
	_, err := r.db.Exec(ctx, `DELETE FROM challenge_sent WHERE created_at < $1 AND key NOT LIKE 'ms:%'`, before)
	return err
}

func (r *ChallengeRepo) ReminderCandidates(ctx context.Context, now time.Time) ([]challenge.Candidate, error) {
	rows, err := r.db.Query(ctx, `SELECT c.id, c.user_id, c.timezone, to_char(c.remind_at, 'HH24:MI'), c.start_date::text,
			ARRAY(SELECT x.d::text FROM (`+challengeDates+`) x(d) ORDER BY x.d),
			COALESCE((SELECT jsonb_agg(jsonb_build_object('date', s.date, 'kind', s.kind))
				FROM challenge_skip_days s WHERE s.challenge_id = c.id), '[]')`+
		challengeFrom+`WHERE c.reminders AND `+challengeRunning("$1")+` ORDER BY c.user_id, c.remind_at, c.id`, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.Candidate, error) {
		var c challenge.Candidate
		err := row.Scan(&c.ChallengeID, &c.UserID, &c.Timezone, &c.RemindAt, &c.StartDate, &c.Done, &c.Skips)
		return c, err
	})
}

func (r *ChallengeRepo) PlanDays(ctx context.Context, id int) ([]challenge.PlanDay, error) {
	rows, err := r.db.Query(ctx, `SELECT day, week, topic, items FROM challenge_plan_days
		WHERE challenge_id = $1 ORDER BY day`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.PlanDay, error) {
		var d challenge.PlanDay
		err := row.Scan(&d.Day, &d.Week, &d.Topic, &d.Items)
		return d, err
	})
}

func (r *ChallengeRepo) ReplacePlan(ctx context.Context, id int, days []challenge.PlanDay) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// the row lock keeps two uploads of one plan from interleaving
		if _, err := tx.Exec(ctx, `SELECT 1 FROM challenges WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM challenge_plan_days WHERE challenge_id = $1`, id); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for _, d := range days {
			batch.Queue(`INSERT INTO challenge_plan_days (challenge_id, day, week, topic, items)
				VALUES ($1, $2, $3, $4, $5)`, id, d.Day, d.Week, d.Topic, d.Items)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM challenge_plan_checks c WHERE c.challenge_id = $1 AND NOT EXISTS (
			SELECT 1 FROM challenge_plan_days d, jsonb_array_elements(d.items) i
			WHERE d.challenge_id = c.challenge_id AND d.day = c.day AND i->>'key' = c.item_key)`, id)
		return err
	})
}

func (r *ChallengeRepo) PlanChecks(ctx context.Context, id, userID int) (map[int][]string, error) {
	rows, err := r.db.Query(ctx, `SELECT day, item_key FROM challenge_plan_checks
		WHERE challenge_id = $1 AND user_id = $2 ORDER BY day, item_key`, id, userID)
	if err != nil {
		return nil, err
	}
	checks := map[int][]string{}
	var day int
	var key string
	_, err = pgx.ForEachRow(rows, []any{&day, &key}, func() error {
		checks[day] = append(checks[day], key)
		return nil
	})
	return checks, err
}

func (r *ChallengeRepo) PlanItemExists(ctx context.Context, id, day int, key string) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM challenge_plan_days WHERE challenge_id = $1 AND day = $2
		AND items @> jsonb_build_array(jsonb_build_object('key', $3::text)))`, id, day, key).Scan(&ok)
	return ok, err
}

func (r *ChallengeRepo) Tick(ctx context.Context, id, userID, day int, key string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_plan_checks (challenge_id, user_id, day, item_key)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id, userID, day, key)
	return err
}

func (r *ChallengeRepo) Untick(ctx context.Context, id, userID, day int, key string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM challenge_plan_checks
		WHERE challenge_id = $1 AND user_id = $2 AND day = $3 AND item_key = $4`, id, userID, day, key)
	return err
}

func (r *ChallengeRepo) CheckedDates(ctx context.Context, id int) ([]string, error) {
	rows, err := r.db.Query(ctx, `SELECT k.date::text FROM challenge_checked_days k JOIN challenges c ON c.id = k.challenge_id
		WHERE k.challenge_id = $1 AND k.date BETWEEN c.start_date AND c.start_date + c.days - 1 + `+challengePauses+`
			AND `+notPaused(`k.date`)+` ORDER BY k.date`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *ChallengeRepo) SyncCheckedDay(ctx context.Context, id, userID, day int, date string) (bool, error) {
	var passed bool
	err := r.db.QueryRow(ctx, `WITH full_day AS (
			SELECT 1 FROM challenge_plan_days d WHERE d.challenge_id = $1 AND d.day = $3 AND NOT EXISTS (
				SELECT 1 FROM jsonb_array_elements(d.items) i WHERE NOT EXISTS (
					SELECT 1 FROM challenge_plan_checks k
					WHERE k.challenge_id = $1 AND k.user_id = $2 AND k.day = $3 AND k.item_key = i->>'key'))
		), cleared AS (
			DELETE FROM challenge_checked_days WHERE challenge_id = $1 AND date = $4::date AND NOT EXISTS (SELECT 1 FROM full_day)
		), added AS (
			INSERT INTO challenge_checked_days (challenge_id, date) SELECT $1, $4::date FROM full_day
			ON CONFLICT DO NOTHING RETURNING 1
		)
		SELECT EXISTS (SELECT 1 FROM added)`, id, userID, day, date).Scan(&passed)
	return passed, err
}

func (r *ChallengeRepo) CopiedFrom(ctx context.Context, id int) (challenge.Source, error) {
	var s challenge.Source
	err := r.db.QueryRow(ctx, `SELECT c.id, u.username, c.title`+challengeFrom+
		`WHERE c.visibility = 'public' AND c.id = (SELECT copied_from FROM challenges WHERE id = $1)`, id).
		Scan(&s.ID, &s.Author, &s.Title)
	return s, notFound(err)
}

func (r *ChallengeRepo) CountCopies(ctx context.Context, id int) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT count(*)`+challengeFrom+`WHERE c.copied_from = $1`, id).Scan(&n)
	return n, err
}

func (r *ChallengeRepo) DayLogs(ctx context.Context, id int) ([]challenge.DayLog, error) {
	rows, err := r.db.Query(ctx, `SELECT day, note, minutes, proof_url FROM challenge_day_logs
		WHERE challenge_id = $1 ORDER BY day`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (challenge.DayLog, error) {
		var l challenge.DayLog
		err := row.Scan(&l.Day, &l.Note, &l.Minutes, &l.ProofURL)
		return l, err
	})
}

func (r *ChallengeRepo) SaveDayLog(ctx context.Context, id int, l challenge.DayLog) error {
	if l.Empty() {
		_, err := r.db.Exec(ctx, `DELETE FROM challenge_day_logs WHERE challenge_id = $1 AND day = $2`, id, l.Day)
		return err
	}
	_, err := r.db.Exec(ctx, `INSERT INTO challenge_day_logs (challenge_id, day, note, minutes, proof_url)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (challenge_id, day) DO UPDATE
		SET note = EXCLUDED.note, minutes = EXCLUDED.minutes, proof_url = EXCLUDED.proof_url, updated_at = now()`,
		id, l.Day, l.Note, l.Minutes, l.ProofURL)
	if pgCode(err) == pgForeignKeyViolation { // deleted meanwhile
		return domain.ErrNotFound
	}
	return err
}
