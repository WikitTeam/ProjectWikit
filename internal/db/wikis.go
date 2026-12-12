package db

import (
	"context"
	"fmt"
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
	RecentEdits int
	Files       int
	Posts       int
	Members     int
}

// The counts are read per site in one statement. An instance hosts a handful of
// wikis, so the correlated counts stay cheaper than keeping totals in step.
var qWikis = register("Wikis", `
SELECT s.id, s.slug, s.title, s.headline, s.domain, s.media_domain, COALESCE(s.icon, ''),
  (SELECT count(*) FROM web_article a WHERE a.site_id = s.id),
  (SELECT count(*) FROM web_articlelogentry l JOIN web_article a ON a.id = l.article_id
   WHERE a.site_id = s.id),
  (SELECT count(*) FROM web_articlelogentry l JOIN web_article a ON a.id = l.article_id
   WHERE a.site_id = s.id AND l.created_at > now() - interval '30 days'),
  (SELECT count(*) FROM web_file f JOIN web_article a ON a.id = f.article_id
   WHERE a.site_id = s.id AND f.deleted_at IS NULL),
  (SELECT count(*) FROM web_forumpost p JOIN web_forumthread t ON t.id = p.thread_id
   WHERE t.site_id = s.id),
  (SELECT count(*) FROM web_user u WHERE `+siteMember("u.id", "s.id")+`)
FROM web_site s
ORDER BY s.id`)

func (d *DB) Wikis(ctx context.Context) ([]Wiki, error) {
	rows, err := d.pool.Query(ctx, qWikis)
	if err != nil {
		return nil, fmt.Errorf("read wikis: %w", err)
	}
	defer rows.Close()
	var out []Wiki
	for rows.Next() {
		var w Wiki
		if err := rows.Scan(&w.ID, &w.Slug, &w.Title, &w.Headline, &w.Domain, &w.MediaDomain, &w.Icon,
			&w.Pages, &w.Edits, &w.RecentEdits, &w.Files, &w.Posts, &w.Members); err != nil {
			return nil, fmt.Errorf("scan wikis: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

var qUserCount = register("UserCount", `
SELECT count(*)
FROM web_user u
WHERE `+realUser)

func (d *DB) UserCount(ctx context.Context) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qUserCount).Scan(&n); err != nil {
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
WHERE EXISTS (SELECT 1 FROM web_site s WHERE `+siteMember("u.id", "s.id")+`)`)

func (d *DB) WikiMemberCount(ctx context.Context) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qWikiMemberCount).Scan(&n); err != nil {
		return 0, fmt.Errorf("count wiki members: %w", err)
	}
	return n, nil
}
