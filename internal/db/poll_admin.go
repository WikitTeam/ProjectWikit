package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type PollRow struct {
	Poll
	Category string
	Page     string
	Title    string
	Voted    int
}

func (r *PollRow) PageName() string {
	if r.Category != DefaultCategory {
		return r.Category + ":" + r.Page
	}
	return r.Page
}

const pollRowColumns = pollColumns + `, a.category, a.name, a.title,
	(SELECT count(DISTINCT v.user_id)::int FROM pwikit_poll_vote v WHERE v.poll_id = p.id AND v.choice = ANY(p.options))`

func scanPollRow(row pgx.Row) (*PollRow, error) {
	var r PollRow
	err := row.Scan(&r.ID, &r.SiteID, &r.ArticleID, &r.Name, &r.Question, &r.Options, &r.MaxChoices, &r.ClosesAt,
		&r.Results, &r.Voters, &r.OpensAt, &r.RoleIDs, &r.Managed, &r.Present, &r.Approved, &r.Category, &r.Page, &r.Title, &r.Voted)
	return &r, err
}

var qSitePollCount = register("SitePollCount", `SELECT count(*)::int FROM pwikit_poll WHERE site_id = $1`)

var qSitePolls = register("SitePolls", `
SELECT `+pollRowColumns+`
FROM pwikit_poll p JOIN web_article a ON a.id = p.article_id
WHERE p.site_id = $1
ORDER BY p.created_at DESC, p.id DESC
LIMIT $2 OFFSET $3`)

func (d *DB) SitePolls(ctx context.Context, siteID int64, limit, offset int) ([]PollRow, int, error) {
	var total int
	if err := d.pool.QueryRow(ctx, qSitePollCount, siteID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count polls: %w", err)
	}
	rows, err := d.pool.Query(ctx, qSitePolls, siteID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list polls: %w", err)
	}
	defer rows.Close()
	var out []PollRow
	for rows.Next() {
		r, err := scanPollRow(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan poll: %w", err)
		}
		out = append(out, *r)
	}
	return out, total, rows.Err()
}

var qSitePoll = register("SitePoll", `
SELECT `+pollRowColumns+`
FROM pwikit_poll p JOIN web_article a ON a.id = p.article_id
WHERE p.site_id = $1 AND p.id = $2`)

func (d *DB) SitePoll(ctx context.Context, siteID, id int64) (*PollRow, error) {
	r, err := scanPollRow(d.pool.QueryRow(ctx, qSitePoll, siteID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read poll %d: %w", id, err)
	}
	return r, nil
}

var qManagePoll = register("ManagePoll", `
UPDATE pwikit_poll p SET
	managed = true,
	opens_at = $3,
	closes_at = $4,
	role_ids = $5,
	results = $6,
	voters = CASE WHEN `+pollVoted+` AND array_position(ARRAY['hidden', 'staff', 'shown'], $7::text)
		> array_position(ARRAY['hidden', 'staff', 'shown'], p.voters) THEN p.voters ELSE $7 END
WHERE p.site_id = $1 AND p.id = $2`)

func (d *DB) ManagePoll(ctx context.Context, siteID int64, p *Poll) error {
	if p.RoleIDs == nil {
		p.RoleIDs = []int64{}
	}
	tag, err := d.pool.Exec(ctx, qManagePoll, siteID, p.ID, p.OpensAt, p.ClosesAt, p.RoleIDs, p.Results, p.Voters)
	if err != nil {
		return fmt.Errorf("manage poll %d: %w", p.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var qReleasePoll = register("ReleasePoll", `UPDATE pwikit_poll SET managed = false WHERE site_id = $1 AND id = $2`)

func (d *DB) ReleasePoll(ctx context.Context, siteID, id int64) error {
	if _, err := d.pool.Exec(ctx, qReleasePoll, siteID, id); err != nil {
		return fmt.Errorf("release poll %d: %w", id, err)
	}
	return nil
}

var qClosePoll = register("ClosePoll", `
UPDATE pwikit_poll SET managed = true, closes_at = $3 WHERE site_id = $1 AND id = $2`)

func (d *DB) SetPollCloses(ctx context.Context, siteID, id int64, at *time.Time) error {
	if _, err := d.pool.Exec(ctx, qClosePoll, siteID, id, at); err != nil {
		return fmt.Errorf("close poll %d: %w", id, err)
	}
	return nil
}

var qClearPollVotes = register("ClearPollVotes", `
DELETE FROM pwikit_poll_vote v USING pwikit_poll p
WHERE p.id = v.poll_id AND p.site_id = $1 AND p.id = $2 AND ($3::bigint IS NULL OR v.user_id = $3)`)

func (d *DB) ClearPollVotes(ctx context.Context, siteID, id int64, userID *int64) (int64, error) {
	tag, err := d.pool.Exec(ctx, qClearPollVotes, siteID, id, userID)
	if err != nil {
		return 0, fmt.Errorf("clear votes of poll %d: %w", id, err)
	}
	return tag.RowsAffected(), nil
}

var qApprovePoll = register("ApprovePoll", `UPDATE pwikit_poll SET approved = true WHERE site_id = $1 AND id = $2`)

func (d *DB) ApprovePoll(ctx context.Context, siteID, id int64) error {
	if _, err := d.pool.Exec(ctx, qApprovePoll, siteID, id); err != nil {
		return fmt.Errorf("approve poll %d: %w", id, err)
	}
	return nil
}

var qPendingPollCount = register("PendingPollCount", `
SELECT count(*)::int FROM pwikit_poll WHERE site_id = $1 AND NOT approved AND present`)

func (d *DB) PendingPollCount(ctx context.Context, siteID int64) (int, error) {
	var total int
	if err := d.pool.QueryRow(ctx, qPendingPollCount, siteID).Scan(&total); err != nil {
		return 0, fmt.Errorf("count polls awaiting approval: %w", err)
	}
	return total, nil
}

var qSetPollsByMembers = register("SetPollsByMembers", `UPDATE web_site SET polls_by_members = $2 WHERE id = $1`)

func (d *DB) SetPollsByMembers(ctx context.Context, siteID int64, on bool) error {
	if _, err := d.pool.Exec(ctx, qSetPollsByMembers, siteID, on); err != nil {
		return fmt.Errorf("set member polls of site %d: %w", siteID, err)
	}
	return nil
}

var qLastSourceEditor = register("LastSourceEditor", `
SELECT user_id FROM web_articlelogentry
WHERE article_id = $1 AND type IN ('new', 'source', 'revert')
ORDER BY rev_number DESC
LIMIT 1`)

func (d *DB) LastSourceEditor(ctx context.Context, articleID int64) (*int64, error) {
	var id *int64
	err := d.pool.QueryRow(ctx, qLastSourceEditor, articleID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read last editor of article %d: %w", articleID, err)
	}
	return id, nil
}
