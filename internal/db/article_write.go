package db

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	LogNew    = "new"
	LogSource = "source"
	LogParent = "parent"
	LogTitle  = "title"
	LogName   = "name"

	LogAuthorship = "authorship"

	LogFileAdded   = "file_added"
	LogFileDeleted = "file_deleted"
	LogFileRenamed = "file_renamed"
)

type Revision struct {
	VersionID int64
	EntryID   int64
	RevNumber int
}

type VersionWrite struct {
	ArticleID int64
	Source    string
	UserID    *int64
	Kind      string
	Comment   string
	At        time.Time

	// Title rides along on the revision that created the page and nowhere else,
	// so an empty one still has to be written.
	Title string
}

var qInsertArticleVersion = register("InsertArticleVersion", `
WITH stale AS (UPDATE pwikit_poll SET present = false WHERE article_id = $1)
INSERT INTO web_articleversion (article_id, source, created_at)
VALUES ($1, $2, $3)
RETURNING id`)

// The version and the revision naming it go in together, so a failed write
// cannot leave behind a version nothing points at.
func (d *DB) CreateArticleVersion(ctx context.Context, w VersionWrite) (Revision, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, fmt.Errorf("begin version: %w", err)
	}
	defer tx.Rollback(ctx)

	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleVersion, w.ArticleID, w.Source, w.At).Scan(&rev.VersionID); err != nil {
		return Revision{}, fmt.Errorf("write version of %d: %w", w.ArticleID, err)
	}

	meta, err := versionMeta(rev.VersionID, w)
	if err != nil {
		return Revision{}, err
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, w.ArticleID); err != nil {
		return Revision{}, fmt.Errorf("lock article log %d: %w", w.ArticleID, err)
	}
	if err := tx.QueryRow(ctx, qInsertArticleLog, w.ArticleID, w.UserID, w.Kind, meta,
		w.Comment, w.At).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, fmt.Errorf("write revision of %d: %w", w.ArticleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, w.ArticleID, w.At); err != nil {
		return Revision{}, fmt.Errorf("touch article %d: %w", w.ArticleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, fmt.Errorf("commit version of %d: %w", w.ArticleID, err)
	}
	return rev, nil
}

func versionMeta(versionID int64, w VersionWrite) (string, error) {
	fields := map[string]any{"version_id": versionID}
	if w.Kind == LogNew {
		fields["title"] = w.Title
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("encode revision meta of %d: %w", w.ArticleID, err)
	}
	return string(encoded), nil
}

type ArticleLink struct {
	To   string
	Kind string

	// ToSiteID is nil for a target on the same site, which is every link that
	// does not name one.
	ToSiteID *int64
}

var (
	qDropArticleLinks = register("DropArticleLinks", `
DELETE FROM web_externallink WHERE link_from = $1 AND from_site_id = $2`)

	qInsertArticleLinks = register("InsertArticleLinks", `
INSERT INTO web_externallink (link_from, link_type, link_to, from_site_id, to_site_id)
SELECT $1, kind, target, $4, coalesce(site, $4)
FROM unnest($2::text[], $3::text[], $5::bigint[]) AS t(kind, target, site)
ON CONFLICT DO NOTHING`)
)

// The whole set is replaced under one transaction, so nobody reads a page as
// having no links at all while it is being saved.
func (d *DB) ReplaceArticleLinks(ctx context.Context, siteID int64, from string, links []ArticleLink) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin links of %q: %w", from, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, qDropArticleLinks, from, siteID); err != nil {
		return fmt.Errorf("drop links of %q: %w", from, err)
	}
	if len(links) > 0 {
		kinds := make([]string, 0, len(links))
		targets := make([]string, 0, len(links))
		sites := make([]*int64, 0, len(links))
		for _, link := range links {
			kinds = append(kinds, link.Kind)
			targets = append(targets, link.To)
			sites = append(sites, link.ToSiteID)
		}
		if _, err := tx.Exec(ctx, qInsertArticleLinks, from, kinds, targets, siteID, sites); err != nil {
			return fmt.Errorf("write links of %q: %w", from, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit links of %q: %w", from, err)
	}
	return nil
}

var (
	qInsertArticle = register("InsertArticle", `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($1, $2, $3, $4, false, $5, $5, $6)
RETURNING id`)

	qInsertArticleAuthor = register("InsertArticleAuthor", `
INSERT INTO web_article_authors (article_id, user_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING`)
)

func (d *DB) CreateArticle(ctx context.Context, siteID int64, category, name, title string, authorID *int64, at time.Time) (int64, error) {
	media, err := mediaName()
	if err != nil {
		return 0, err
	}

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin article %q: %w", name, err)
	}
	defer tx.Rollback(ctx)

	var id int64
	if err := tx.QueryRow(ctx, qInsertArticle, siteID, category, name, title, at, media).Scan(&id); err != nil {
		return 0, fmt.Errorf("write article %q: %w", name, err)
	}
	if authorID != nil {
		if _, err := tx.Exec(ctx, qInsertArticleAuthor, id, *authorID); err != nil {
			return 0, fmt.Errorf("credit author of %q: %w", name, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit article %q: %w", name, err)
	}
	return id, nil
}

// The directory a page's files live in is named after the row rather than after
// the page, so renaming a page moves nothing on disk.
func mediaName() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("pick a media name: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

var qSetArticleParent = register("SetArticleParent", `
UPDATE web_article SET parent_id = $2 WHERE id = $1`)

func (d *DB) SetArticleParent(ctx context.Context, articleID int64, parentID *int64,
	userID *int64, meta string, at time.Time) (Revision, error) {

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, fmt.Errorf("begin parent of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, qSetArticleParent, articleID, parentID); err != nil {
		return Revision{}, fmt.Errorf("set parent of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, articleID); err != nil {
		return Revision{}, fmt.Errorf("lock article log %d: %w", articleID, err)
	}
	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleLog, articleID, userID, LogParent, meta, "", at).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, fmt.Errorf("write revision of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, articleID, at); err != nil {
		return Revision{}, fmt.Errorf("touch article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, fmt.Errorf("commit parent of %d: %w", articleID, err)
	}
	return rev, nil
}

// Nothing stops a second row for the same pair, so the check rides inside the
// insert rather than following it.
var qSubscribeToArticle = register("SubscribeToArticle", `
INSERT INTO web_usernotificationsubscription (subscriber_id, article_id, forum_thread_id)
SELECT $1, $2, NULL
WHERE NOT EXISTS (SELECT 1 FROM web_usernotificationsubscription
                  WHERE subscriber_id = $1 AND article_id = $2 AND forum_thread_id IS NULL)`)

func (d *DB) SubscribeToArticle(ctx context.Context, userID, articleID int64) error {
	if _, err := d.pool.Exec(ctx, qSubscribeToArticle, userID, articleID); err != nil {
		return fmt.Errorf("subscribe %d to article %d: %w", userID, articleID, err)
	}
	return nil
}

var (
	qReadArticleTitle = register("ReadArticleTitle", `
SELECT title FROM web_article WHERE id = $1 FOR UPDATE`)

	qUpdateArticleTitle = register("UpdateArticleTitle", `
UPDATE web_article SET title = $2 WHERE id = $1`)
)

// The old title is read under the same lock that replaces it, so the revision
// cannot name a title some other writer has already moved past.
func (d *DB) UpdateArticleTitle(ctx context.Context, articleID int64, title string,
	userID *int64, at time.Time) (Revision, error) {

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, fmt.Errorf("begin title of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	var previous string
	if err := tx.QueryRow(ctx, qReadArticleTitle, articleID).Scan(&previous); err != nil {
		return Revision{}, fmt.Errorf("read title of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qUpdateArticleTitle, articleID, title); err != nil {
		return Revision{}, fmt.Errorf("set title of %d: %w", articleID, err)
	}

	meta, err := json.Marshal(map[string]any{"title": title, "prev_title": previous})
	if err != nil {
		return Revision{}, fmt.Errorf("encode title meta of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, articleID); err != nil {
		return Revision{}, fmt.Errorf("lock article log %d: %w", articleID, err)
	}
	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleLog, articleID, userID, LogTitle, string(meta), "", at).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, fmt.Errorf("write revision of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, articleID, at); err != nil {
		return Revision{}, fmt.Errorf("touch article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, fmt.Errorf("commit title of %d: %w", articleID, err)
	}
	return rev, nil
}

// Locking leaves no revision behind, so the page history says nothing about it.
var qSetArticleLock = register("SetArticleLock", `
UPDATE web_article SET locked = $2 WHERE id = $1`)

func (d *DB) SetArticleLock(ctx context.Context, articleID int64, locked bool) error {
	if _, err := d.pool.Exec(ctx, qSetArticleLock, articleID, locked); err != nil {
		return fmt.Errorf("set lock of %d: %w", articleID, err)
	}
	return nil
}

var (
	qKnownUsers = register("KnownUsers", `
SELECT id FROM web_user WHERE id = ANY($1)`)

	qReadArticleAuthors = register("ReadArticleAuthors", `
SELECT user_id FROM web_article_authors WHERE article_id = $1 ORDER BY user_id`)

	qDropArticleAuthors = register("DropArticleAuthors", `
DELETE FROM web_article_authors WHERE article_id = $1 AND NOT (user_id = ANY($2))`)
)

// An empty list means the caller had nothing to say, not that the page should
// lose the credit it has.
func (d *DB) SetArticleAuthors(ctx context.Context, articleID int64, authorIDs []int64,
	userID *int64, at time.Time) (Revision, bool, error) {

	if len(authorIDs) == 0 {
		return Revision{}, false, nil
	}

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, false, fmt.Errorf("begin authors of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	wanted, err := scanIDs(ctx, tx, qKnownUsers, authorIDs)
	if err != nil {
		return Revision{}, false, fmt.Errorf("look up authors of %d: %w", articleID, err)
	}
	if len(wanted) == 0 {
		return Revision{}, false, nil
	}
	held, err := scanIDs(ctx, tx, qReadArticleAuthors, articleID)
	if err != nil {
		return Revision{}, false, fmt.Errorf("read authors of %d: %w", articleID, err)
	}

	added := missingFrom(wanted, held)
	removed := missingFrom(held, wanted)
	if len(added) == 0 && len(removed) == 0 {
		return Revision{}, false, nil
	}
	if _, err := tx.Exec(ctx, qDropArticleAuthors, articleID, wanted); err != nil {
		return Revision{}, false, fmt.Errorf("drop authors of %d: %w", articleID, err)
	}
	for _, id := range added {
		if _, err := tx.Exec(ctx, qInsertArticleAuthor, articleID, id); err != nil {
			return Revision{}, false, fmt.Errorf("credit author of %d: %w", articleID, err)
		}
	}

	meta, err := json.Marshal(map[string]any{"added_authors": added, "removed_authors": removed})
	if err != nil {
		return Revision{}, false, fmt.Errorf("encode authorship meta of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, articleID); err != nil {
		return Revision{}, false, fmt.Errorf("lock article log %d: %w", articleID, err)
	}
	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleLog, articleID, userID, LogAuthorship, string(meta), "", at).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, false, fmt.Errorf("write revision of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, articleID, at); err != nil {
		return Revision{}, false, fmt.Errorf("touch article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, false, fmt.Errorf("commit authors of %d: %w", articleID, err)
	}
	return rev, true, nil
}

// The result is never nil. A nil slice reaches Postgres as NULL, and a delete
// guarded by NOT (x = ANY(NULL)) then clears nothing at all.
func scanIDs(ctx context.Context, tx pgx.Tx, sql string, arg any) ([]int64, error) {
	rows, err := tx.Query(ctx, sql, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func missingFrom(want, have []int64) []int64 {
	out := []int64{}
	for _, id := range want {
		if !slices.Contains(have, id) {
			out = append(out, id)
		}
	}
	return out
}

var (
	qRenameArticle = register("RenameArticle", `
UPDATE web_article SET category = $2, name = $3 WHERE id = $1`)

	qDropLinksFrom = register("DropLinksFrom", `
DELETE FROM web_externallink WHERE link_from = $1 AND from_site_id = $2`)

	qMoveLinksFrom = register("MoveLinksFrom", `
UPDATE web_externallink SET link_from = $2 WHERE link_from = $1 AND from_site_id = $3`)
)

// What a page points at moves with it, but what points at the page does not.
// Everyone who linked to the old name keeps linking to the old name.
func (d *DB) RenameArticle(ctx context.Context, siteID, articleID int64, category, name, from string,
	userID *int64, at time.Time) (Revision, error) {

	to := (&Article{Category: category, Name: name}).FullName()

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, fmt.Errorf("begin rename of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, qRenameArticle, articleID, category, name); err != nil {
		return Revision{}, fmt.Errorf("rename article %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qDropLinksFrom, to, siteID); err != nil {
		return Revision{}, fmt.Errorf("drop links of %q: %w", to, err)
	}
	if _, err := tx.Exec(ctx, qMoveLinksFrom, from, to, siteID); err != nil {
		return Revision{}, fmt.Errorf("move links of %q: %w", from, err)
	}

	meta, err := json.Marshal(map[string]any{"name": to, "prev_name": from})
	if err != nil {
		return Revision{}, fmt.Errorf("encode rename meta of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, articleID); err != nil {
		return Revision{}, fmt.Errorf("lock article log %d: %w", articleID, err)
	}
	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleLog, articleID, userID, LogName, string(meta), "", at).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, fmt.Errorf("write revision of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, articleID, at); err != nil {
		return Revision{}, fmt.Errorf("touch article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, fmt.Errorf("commit rename of %d: %w", articleID, err)
	}
	return rev, nil
}
