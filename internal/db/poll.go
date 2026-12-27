package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type Poll struct {
	ID         int64
	SiteID     int64
	ArticleID  int64
	Name       string
	Question   string
	Options    []string
	MaxChoices int
	OpensAt    *time.Time
	ClosesAt   *time.Time
	RoleIDs    []int64
	Results    string
	Voters     string
	Managed    bool
	Present    bool
	Approved   bool
}

type PollCount struct {
	Choice string
	Votes  int
}

type PollVoter struct {
	Choice string
	User   User
}

const pollVoted = `EXISTS (SELECT 1 FROM pwikit_poll_vote v WHERE v.poll_id = p.id)`

// Once votes exist the page may only make voters more private, and an adjusted poll keeps every rule.
// Saving the page marks its polls absent until a render finds them on it again.
var qSavePoll = register("SavePoll", `
INSERT INTO pwikit_poll AS p (site_id, article_id, name, question, options, max_choices, closes_at, results, voters, created_at,
	opens_at, role_ids, approved)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (article_id, name) DO UPDATE SET
	question = EXCLUDED.question,
	options = EXCLUDED.options,
	max_choices = EXCLUDED.max_choices,
	closes_at = CASE WHEN p.managed OR `+pollVoted+` THEN p.closes_at ELSE EXCLUDED.closes_at END,
	results = CASE WHEN p.managed OR `+pollVoted+` THEN p.results ELSE EXCLUDED.results END,
	voters = CASE WHEN p.managed OR (`+pollVoted+` AND array_position(ARRAY['hidden', 'staff', 'shown'], EXCLUDED.voters)
		> array_position(ARRAY['hidden', 'staff', 'shown'], p.voters)) THEN p.voters ELSE EXCLUDED.voters END,
	opens_at = CASE WHEN p.managed OR `+pollVoted+` THEN p.opens_at ELSE EXCLUDED.opens_at END,
	role_ids = CASE WHEN p.managed OR `+pollVoted+` THEN p.role_ids ELSE EXCLUDED.role_ids END,
	present = true
WHERE NOT p.present OR ((p.question, p.options, p.max_choices, p.closes_at, p.results, p.voters, p.opens_at, p.role_ids)
	IS DISTINCT FROM (EXCLUDED.question, EXCLUDED.options, EXCLUDED.max_choices, EXCLUDED.closes_at, EXCLUDED.results,
		EXCLUDED.voters, EXCLUDED.opens_at, EXCLUDED.role_ids))
RETURNING `+pollColumns)

const pollColumns = `p.id, p.site_id, p.article_id, p.name, p.question, p.options, p.max_choices, p.closes_at, p.results,
	p.voters, p.opens_at, p.role_ids, p.managed, p.present, p.approved`

func scanPoll(row pgx.Row) (*Poll, error) {
	var p Poll
	err := row.Scan(&p.ID, &p.SiteID, &p.ArticleID, &p.Name, &p.Question, &p.Options, &p.MaxChoices, &p.ClosesAt,
		&p.Results, &p.Voters, &p.OpensAt, &p.RoleIDs, &p.Managed, &p.Present, &p.Approved)
	return &p, err
}

var qPollByName = register("PollByName", `
SELECT `+pollColumns+` FROM pwikit_poll p WHERE p.article_id = $1 AND p.name = $2`)

func (d *DB) SavePoll(ctx context.Context, p *Poll, at time.Time) error {
	if p.RoleIDs == nil {
		p.RoleIDs = []int64{}
	}
	saved, err := scanPoll(d.pool.QueryRow(ctx, qSavePoll, p.SiteID, p.ArticleID, p.Name, p.Question, p.Options,
		p.MaxChoices, p.ClosesAt, p.Results, p.Voters, at, p.OpensAt, p.RoleIDs, p.Approved))
	if errors.Is(err, pgx.ErrNoRows) {
		saved, err = d.PollByName(ctx, p.ArticleID, p.Name)
	}
	if err != nil {
		return fmt.Errorf("save poll %q of article %d: %w", p.Name, p.ArticleID, err)
	}
	*p = *saved
	return nil
}

func (d *DB) PollByName(ctx context.Context, articleID int64, name string) (*Poll, error) {
	p, err := scanPoll(d.pool.QueryRow(ctx, qPollByName, articleID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read poll %q of article %d: %w", name, articleID, err)
	}
	return p, nil
}

const pollLiveVotes = `pwikit_poll_vote v JOIN pwikit_poll p ON p.id = v.poll_id AND v.choice = ANY(p.options)`

var qPollCounts = register("PollCounts", `
SELECT v.choice, count(*)::int FROM `+pollLiveVotes+` WHERE v.poll_id = $1 GROUP BY v.choice`)

var qPollVoterCount = register("PollVoterCount", `
SELECT count(DISTINCT v.user_id)::int FROM `+pollLiveVotes+` WHERE v.poll_id = $1`)

func (d *DB) PollCounts(ctx context.Context, pollID int64) ([]PollCount, int, error) {
	rows, err := d.pool.Query(ctx, qPollCounts, pollID)
	if err != nil {
		return nil, 0, fmt.Errorf("count votes of poll %d: %w", pollID, err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PollCount, error) {
		var c PollCount
		return c, row.Scan(&c.Choice, &c.Votes)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan votes of poll %d: %w", pollID, err)
	}
	var voters int
	if err := d.pool.QueryRow(ctx, qPollVoterCount, pollID).Scan(&voters); err != nil {
		return nil, 0, fmt.Errorf("count voters of poll %d: %w", pollID, err)
	}
	return out, voters, nil
}

var qPollChoices = register("PollChoices", `
SELECT v.choice FROM `+pollLiveVotes+` WHERE v.poll_id = $1 AND v.user_id = $2`)

func (d *DB) PollChoices(ctx context.Context, pollID, userID int64) ([]string, error) {
	rows, err := d.pool.Query(ctx, qPollChoices, pollID, userID)
	if err != nil {
		return nil, fmt.Errorf("read choices in poll %d: %w", pollID, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("scan choices in poll %d: %w", pollID, err)
	}
	return out, nil
}

var qPollVoters = register("PollVoters", `
SELECT v.choice, `+prefixed("u", userColumns)+`
FROM pwikit_poll_vote v
JOIN web_user u ON u.id = v.user_id
WHERE v.poll_id = $1
ORDER BY v.created_at, u.username`)

func (d *DB) PollVoters(ctx context.Context, pollID int64) ([]PollVoter, error) {
	rows, err := d.pool.Query(ctx, qPollVoters, pollID)
	if err != nil {
		return nil, fmt.Errorf("read voters of poll %d: %w", pollID, err)
	}
	defer rows.Close()
	var out []PollVoter
	for rows.Next() {
		var v PollVoter
		dest, finish := userDest(&v.User)
		if err := rows.Scan(append([]any{&v.Choice}, dest...)...); err != nil {
			return nil, fmt.Errorf("scan voter of poll %d: %w", pollID, err)
		}
		finish()
		out = append(out, v)
	}
	return out, rows.Err()
}

var qLockPoll = register("LockPoll", `SELECT 1 FROM pwikit_poll WHERE id = $1 FOR UPDATE`)

var qClearPollChoices = register("ClearPollChoices", `
DELETE FROM pwikit_poll_vote WHERE poll_id = $1 AND user_id = $2`)

var qAddPollChoice = register("AddPollChoice", `
INSERT INTO pwikit_poll_vote (poll_id, user_id, choice, created_at) VALUES ($1, $2, $3, $4)`)

func (d *DB) SetPollChoices(ctx context.Context, pollID, userID int64, choices []string, at time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin poll vote: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, qLockPoll, pollID); err != nil {
		return fmt.Errorf("lock poll %d: %w", pollID, err)
	}
	if _, err := tx.Exec(ctx, qClearPollChoices, pollID, userID); err != nil {
		return fmt.Errorf("clear choices in poll %d: %w", pollID, err)
	}
	for _, choice := range choices {
		if _, err := tx.Exec(ctx, qAddPollChoice, pollID, userID, choice, at); err != nil {
			return fmt.Errorf("add choice in poll %d: %w", pollID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit poll vote: %w", err)
	}
	return nil
}
