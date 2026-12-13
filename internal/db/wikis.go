package db

import (
	"context"
	"fmt"
	"time"
)

type Wiki struct {
	ID          int64
	Slug        string
	Title       string
	Headline    string
	Domain      string
	MediaDomain string
	Icon        string
	Pages       int
	Edits       int
	Files       int
	Posts       int
	Members     int
	NewPages    int
	RecentEdits int
	RecentPosts int
	LastEdit    *time.Time
	LastPost    *time.Time
}

var qWikis = register("Wikis", `
SELECT s.id, s.slug, s.title, s.headline, s.domain, s.media_domain, COALESCE(s.icon, ''),
  (SELECT count(*) FROM web_article a WHERE a.site_id = s.id),
  edits.total, edits.recent, edits.last,
  (SELECT count(*) FROM web_file f JOIN web_article a ON a.id = f.article_id
   WHERE a.site_id = s.id AND f.deleted_at IS NULL),
  posts.total, posts.recent, posts.last,
  (SELECT count(*) FROM web_user u WHERE `+siteMember("u.id", "s.id")+`),
  (SELECT count(*) FROM web_article a
   WHERE a.site_id = s.id AND ($1::timestamptz IS NULL OR a.created_at >= $1))
FROM web_site s
CROSS JOIN LATERAL (
  SELECT count(*) AS total,
         count(*) FILTER (WHERE $1::timestamptz IS NULL OR l.created_at >= $1) AS recent,
         max(l.created_at) AS last
  FROM web_articlelogentry l JOIN web_article a ON a.id = l.article_id
  WHERE a.site_id = s.id) edits
CROSS JOIN LATERAL (
  SELECT count(*) AS total,
         count(*) FILTER (WHERE $1::timestamptz IS NULL OR p.created_at >= $1) AS recent,
         max(p.created_at) AS last
  FROM web_forumpost p JOIN web_forumthread t ON t.id = p.thread_id
  WHERE t.site_id = s.id) posts
ORDER BY s.id`)

func (d *DB) Wikis(ctx context.Context, since *time.Time) ([]Wiki, error) {
	rows, err := d.pool.Query(ctx, qWikis, since)
	if err != nil {
		return nil, fmt.Errorf("read wikis: %w", err)
	}
	defer rows.Close()
	var out []Wiki
	for rows.Next() {
		var w Wiki
		if err := rows.Scan(&w.ID, &w.Slug, &w.Title, &w.Headline, &w.Domain, &w.MediaDomain, &w.Icon,
			&w.Pages, &w.Edits, &w.RecentEdits, &w.LastEdit, &w.Files, &w.Posts, &w.RecentPosts, &w.LastPost,
			&w.Members, &w.NewPages); err != nil {
			return nil, fmt.Errorf("scan wikis: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

var qUserCount = register("UserCount", `
SELECT count(*)
FROM web_user u
WHERE `+realUser+` AND ($1::timestamptz IS NULL OR u.date_joined >= $1)`)

func (d *DB) UserCount(ctx context.Context, since *time.Time) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qUserCount, since).Scan(&n); err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

var qAccountCount = register("AccountCount", `SELECT count(*) FROM web_user`)

func (d *DB) AccountCount(ctx context.Context) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qAccountCount).Scan(&n); err != nil {
		return 0, fmt.Errorf("count accounts: %w", err)
	}
	return n, nil
}

// Someone who joined several wikis is one person, so this is counted on its own
// rather than summed from the wikis.
var qWikiMemberCount = register("WikiMemberCount", `
SELECT count(*)
FROM web_user u
WHERE EXISTS (SELECT 1 FROM web_site s
              WHERE ($1::bigint[] IS NULL OR s.id = ANY($1)) AND `+siteMember("u.id", "s.id")+`)`)

func (d *DB) WikiMemberCount(ctx context.Context, sites []int64) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qWikiMemberCount, sites).Scan(&n); err != nil {
		return 0, fmt.Errorf("count wiki members: %w", err)
	}
	return n, nil
}
