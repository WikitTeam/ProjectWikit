package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

type ForumSection struct {
	ID          int64
	Name        string
	Description string
	IsHidden    bool
	IsIndexed   bool
	Overrides   []perms.Override
}

type ForumCategory struct {
	ID            int64
	SectionID     int64
	Name          string
	Description   string
	IsForComments bool
}

// ForumLastPost carries ids rather than rows so the caller can reach for the
// article and the author through the lookups it already has.
type ForumLastPost struct {
	ID               int64
	CreatedAt        time.Time
	ThreadID         int64
	ThreadName       string
	ThreadCategoryID *int64
	ThreadArticleID  *int64
	AuthorID         *int64
}

type ForumCounts struct {
	Threads int
	Posts   int
}

const forumSectionColumns = `id, name, description, is_hidden, is_indexed`

var qForumSections = register("ForumSections", `
SELECT `+forumSectionColumns+`
FROM web_forumsection
WHERE site_id = $1
ORDER BY "order", id`)

func (d *DB) ForumSections(ctx context.Context, siteID int64) ([]ForumSection, error) {
	rows, err := d.pool.Query(ctx, qForumSections, siteID)
	if err != nil {
		return nil, fmt.Errorf("query forum sections: %w", err)
	}
	defer rows.Close()

	var out []ForumSection
	for rows.Next() {
		var s ForumSection
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.IsHidden, &s.IsIndexed); err != nil {
			return nil, fmt.Errorf("scan forum section: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, d.withSectionOverrides(ctx, siteID, out)
}

var qForumSection = register("ForumSection", `
SELECT `+forumSectionColumns+`
FROM web_forumsection
WHERE id = $1 AND site_id = $2`)

func (d *DB) ForumSection(ctx context.Context, siteID, id int64) (*ForumSection, error) {
	var s ForumSection
	err := d.pool.QueryRow(ctx, qForumSection, id, siteID).Scan(
		&s.ID, &s.Name, &s.Description, &s.IsHidden, &s.IsIndexed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query forum section %d: %w", id, err)
	}
	one := []ForumSection{s}
	if err := d.withSectionOverrides(ctx, siteID, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

var qForumCategories = register("ForumCategories", `
SELECT c.id, c.section_id, c.name, c.description, c.is_for_comments
FROM web_forumcategory c
JOIN web_forumsection s ON s.id = c.section_id
WHERE s.site_id = $1
ORDER BY c."order", c.id`)

func (d *DB) ForumCategories(ctx context.Context, siteID int64) ([]ForumCategory, error) {
	rows, err := d.pool.Query(ctx, qForumCategories, siteID)
	if err != nil {
		return nil, fmt.Errorf("query forum categories: %w", err)
	}
	defer rows.Close()

	var out []ForumCategory
	for rows.Next() {
		var c ForumCategory
		if err := rows.Scan(&c.ID, &c.SectionID, &c.Name, &c.Description, &c.IsForComments); err != nil {
			return nil, fmt.Errorf("scan forum category: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

var qForumCategoryCounts = register("ForumCategoryCounts", `
SELECT (SELECT count(*) FROM web_forumthread WHERE category_id = $1 AND `+threadShown+`),
       (SELECT count(*) FROM web_forumpost p
        JOIN web_forumthread t ON t.id = p.thread_id
        WHERE t.category_id = $1)`)

func (d *DB) ForumCategoryCounts(ctx context.Context, categoryID int64) (ForumCounts, error) {
	var c ForumCounts
	if err := d.pool.QueryRow(ctx, qForumCategoryCounts, categoryID).Scan(&c.Threads, &c.Posts); err != nil {
		return ForumCounts{}, fmt.Errorf("count forum category %d: %w", categoryID, err)
	}
	return c, nil
}

// A category marked for comments counts every article's thread, whichever
// category the reader is looking at.
var qForumCommentCounts = register("ForumCommentCounts", `
SELECT (SELECT count(*) FROM web_forumthread WHERE site_id = $1 AND article_id IS NOT NULL AND `+threadShown+`),
       (SELECT count(*) FROM web_forumpost p
        JOIN web_forumthread t ON t.id = p.thread_id
        WHERE t.site_id = $1 AND t.article_id IS NOT NULL)`)

func (d *DB) ForumCommentCounts(ctx context.Context, siteID int64) (ForumCounts, error) {
	var c ForumCounts
	if err := d.pool.QueryRow(ctx, qForumCommentCounts, siteID).Scan(&c.Threads, &c.Posts); err != nil {
		return ForumCounts{}, fmt.Errorf("count forum comments: %w", err)
	}
	return c, nil
}

const forumLastPostColumns = `p.id, p.created_at, t.id, t.name, t.category_id, t.article_id, p.author_id`

var qForumCategoryLastPost = register("ForumCategoryLastPost", `
SELECT `+forumLastPostColumns+`
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
WHERE t.category_id = $1
ORDER BY p.created_at DESC
LIMIT 1`)

func (d *DB) ForumCategoryLastPost(ctx context.Context, categoryID int64) (*ForumLastPost, error) {
	return d.scanLastPost(ctx, qForumCategoryLastPost, categoryID)
}

var qForumCommentLastPost = register("ForumCommentLastPost", `
SELECT `+forumLastPostColumns+`
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
WHERE t.site_id = $1 AND t.article_id IS NOT NULL
ORDER BY p.created_at DESC
LIMIT 1`)

func (d *DB) ForumCommentLastPost(ctx context.Context, siteID int64) (*ForumLastPost, error) {
	return d.scanLastPost(ctx, qForumCommentLastPost, siteID)
}

func (d *DB) scanLastPost(ctx context.Context, sql string, args ...any) (*ForumLastPost, error) {
	var p ForumLastPost
	err := d.pool.QueryRow(ctx, sql, args...).Scan(
		&p.ID, &p.CreatedAt, &p.ThreadID, &p.ThreadName, &p.ThreadCategoryID, &p.ThreadArticleID, &p.AuthorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query last forum post: %w", err)
	}
	return &p, nil
}

type ForumThread struct {
	ID          int64
	Name        string
	Description string
	CategoryID  *int64
	ArticleID   *int64
	AuthorID    *int64
	IsPinned    bool
	IsLocked    bool
	CreatedAt   time.Time
}

type ForumThreadSort int

const (
	ForumThreadsByReply ForumThreadSort = iota
	ForumThreadsByStart
)

const forumThreadColumns = `id, name, description, category_id, article_id, author_id, is_pinned, is_locked, created_at`

// Opening a page's discussion makes its thread, so one nobody has posted in
// yet stays out of every listing.
const threadShown = `(article_id IS NULL OR EXISTS (SELECT 1 FROM web_forumpost p WHERE p.thread_id = web_forumthread.id))`

var qForumThreadsByReply = register("ForumThreadsByReply", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE category_id = $1 AND `+threadShown+`
ORDER BY is_pinned DESC, updated_at DESC
OFFSET $2 LIMIT $3`)

var qForumThreadsByStart = register("ForumThreadsByStart", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE category_id = $1 AND `+threadShown+`
ORDER BY is_pinned DESC, created_at DESC
OFFSET $2 LIMIT $3`)

var qForumCommentThreadsByReply = register("ForumCommentThreadsByReply", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE site_id = $1 AND article_id IS NOT NULL AND `+threadShown+`
ORDER BY is_pinned DESC, updated_at DESC
OFFSET $2 LIMIT $3`)

var qForumCommentThreadsByStart = register("ForumCommentThreadsByStart", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE site_id = $1 AND article_id IS NOT NULL AND `+threadShown+`
ORDER BY is_pinned DESC, created_at DESC
OFFSET $2 LIMIT $3`)

func (d *DB) ForumThreads(ctx context.Context, categoryID int64, sort ForumThreadSort, offset, limit int) ([]ForumThread, error) {
	sql, args := qForumThreadsByReply, []any{categoryID, offset, limit}
	if sort == ForumThreadsByStart {
		sql = qForumThreadsByStart
	}
	return d.scanThreads(ctx, sql, args...)
}

func (d *DB) ForumCommentThreads(ctx context.Context, siteID int64, sort ForumThreadSort, offset, limit int) ([]ForumThread, error) {
	sql := qForumCommentThreadsByReply
	if sort == ForumThreadsByStart {
		sql = qForumCommentThreadsByStart
	}
	return d.scanThreads(ctx, sql, siteID, offset, limit)
}

func (d *DB) scanThreads(ctx context.Context, sql string, args ...any) ([]ForumThread, error) {
	rows, err := d.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query forum threads: %w", err)
	}
	defer rows.Close()

	var out []ForumThread
	for rows.Next() {
		var t ForumThread
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.CategoryID, &t.ArticleID,
			&t.AuthorID, &t.IsPinned, &t.IsLocked, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan forum thread: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Pinned threads keep their place in date order, unlike a category listing. A
// news column would otherwise open with an old item.
var qForumThreadsInCategories = register("ForumThreadsInCategories", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE category_id = ANY($1) AND `+threadShown+`
ORDER BY created_at DESC, id DESC
OFFSET $2 LIMIT $3`)

func (d *DB) ForumThreadsInCategories(ctx context.Context, categoryIDs []int64, offset, limit int) ([]ForumThread, error) {
	return d.scanThreads(ctx, qForumThreadsInCategories, categoryIDs, offset, limit)
}

var qForumFirstPosts = register("ForumFirstPosts", `
SELECT DISTINCT ON (thread_id) `+forumPostColumns+`
FROM web_forumpost
WHERE thread_id = ANY($1) AND reply_to_id IS NULL
ORDER BY thread_id, created_at`)

func (d *DB) ForumFirstPosts(ctx context.Context, threadIDs []int64) (map[int64]ForumThreadPost, error) {
	posts, err := d.scanPosts(ctx, qForumFirstPosts, threadIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]ForumThreadPost, len(posts))
	for _, post := range posts {
		out[post.ThreadID] = post
	}
	return out, nil
}

var qForumThreadPostCounts = register("ForumThreadPostCounts", `
SELECT thread_id, count(*)
FROM web_forumpost
WHERE thread_id = ANY($1)
GROUP BY thread_id`)

func (d *DB) ForumThreadPostCounts(ctx context.Context, threadIDs []int64) (map[int64]int, error) {
	rows, err := d.pool.Query(ctx, qForumThreadPostCounts, threadIDs)
	if err != nil {
		return nil, fmt.Errorf("count posts per thread: %w", err)
	}
	defer rows.Close()

	out := make(map[int64]int, len(threadIDs))
	for rows.Next() {
		var id, count int64
		if err := rows.Scan(&id, &count); err != nil {
			return nil, fmt.Errorf("scan thread post count: %w", err)
		}
		out[id] = int(count)
	}
	return out, rows.Err()
}

var qForumThreadPostCount = register("ForumThreadPostCount", `
SELECT count(*) FROM web_forumpost WHERE thread_id = $1`)

func (d *DB) ForumThreadPostCount(ctx context.Context, threadID int64) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qForumThreadPostCount, threadID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count posts in thread %d: %w", threadID, err)
	}
	return n, nil
}

var qForumThreadLastPost = register("ForumThreadLastPost", `
SELECT id, created_at, author_id
FROM web_forumpost
WHERE thread_id = $1
ORDER BY created_at
OFFSET $2 LIMIT 1`)

type ForumPost struct {
	ID        int64
	CreatedAt time.Time
	AuthorID  *int64
}

func (d *DB) ForumThreadLastPost(ctx context.Context, threadID int64, count int) (*ForumPost, error) {
	var p ForumPost
	err := d.pool.QueryRow(ctx, qForumThreadLastPost, threadID, count-1).Scan(&p.ID, &p.CreatedAt, &p.AuthorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query last post in thread %d: %w", threadID, err)
	}
	return &p, nil
}

var qForumCategory = register("ForumCategory", `
SELECT id, section_id, name, description, is_for_comments
FROM web_forumcategory
WHERE id = $1 AND section_id IN (SELECT id FROM web_forumsection WHERE site_id = $2)`)

func (d *DB) ForumCategory(ctx context.Context, siteID, id int64) (*ForumCategory, error) {
	var c ForumCategory
	err := d.pool.QueryRow(ctx, qForumCategory, id, siteID).Scan(
		&c.ID, &c.SectionID, &c.Name, &c.Description, &c.IsForComments)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query forum category %d: %w", id, err)
	}
	return &c, nil
}

var qForumThread = register("ForumThread", `
SELECT `+forumThreadColumns+`
FROM web_forumthread
WHERE id = $1 AND site_id = $2`)

func (d *DB) ForumThread(ctx context.Context, siteID, id int64) (*ForumThread, error) {
	var t ForumThread
	err := d.pool.QueryRow(ctx, qForumThread, id, siteID).Scan(&t.ID, &t.Name, &t.Description,
		&t.CategoryID, &t.ArticleID, &t.AuthorID, &t.IsPinned, &t.IsLocked, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query forum thread %d: %w", id, err)
	}
	return &t, nil
}

type ForumThreadPost struct {
	ID        int64
	ThreadID  int64
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
	AuthorID  *int64
	ReplyToID *int64
}

const forumPostColumns = `id, thread_id, name, created_at, updated_at, author_id, reply_to_id`

var qForumRootPostCount = register("ForumRootPostCount", `
SELECT count(*) FROM web_forumpost WHERE thread_id = $1 AND reply_to_id IS NULL`)

func (d *DB) ForumRootPostCount(ctx context.Context, threadID int64) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qForumRootPostCount, threadID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count root posts in thread %d: %w", threadID, err)
	}
	return n, nil
}

var qForumRootPosts = register("ForumRootPosts", `
SELECT `+forumPostColumns+`
FROM web_forumpost
WHERE thread_id = $1 AND reply_to_id IS NULL
ORDER BY created_at
OFFSET $2 LIMIT $3`)

func (d *DB) ForumRootPosts(ctx context.Context, threadID int64, offset, limit int) ([]ForumThreadPost, error) {
	return d.scanPosts(ctx, qForumRootPosts, threadID, offset, limit)
}

var qForumRootPostIDs = register("ForumRootPostIDs", `
SELECT id
FROM web_forumpost
WHERE thread_id = $1 AND reply_to_id IS NULL
ORDER BY created_at`)

func (d *DB) ForumRootPostIDs(ctx context.Context, threadID int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qForumRootPostIDs, threadID)
	if err != nil {
		return nil, fmt.Errorf("query root post ids of thread %d: %w", threadID, err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan root post id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var qForumPostReplies = register("ForumPostReplies", `
SELECT `+forumPostColumns+`
FROM web_forumpost
WHERE reply_to_id = $1
ORDER BY created_at`)

func (d *DB) ForumPostReplies(ctx context.Context, postID int64) ([]ForumThreadPost, error) {
	return d.scanPosts(ctx, qForumPostReplies, postID)
}

var qForumPost = register("ForumPost", `
SELECT `+forumPostColumns+`
FROM web_forumpost
WHERE id = $1 AND thread_id IN (SELECT id FROM web_forumthread WHERE site_id = $2)`)

func (d *DB) ForumPost(ctx context.Context, siteID, id int64) (*ForumThreadPost, error) {
	var p ForumThreadPost
	err := d.pool.QueryRow(ctx, qForumPost, id, siteID).Scan(&p.ID, &p.ThreadID, &p.Name,
		&p.CreatedAt, &p.UpdatedAt, &p.AuthorID, &p.ReplyToID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query forum post %d: %w", id, err)
	}
	return &p, nil
}

func (d *DB) scanPosts(ctx context.Context, sql string, args ...any) ([]ForumThreadPost, error) {
	rows, err := d.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query forum posts: %w", err)
	}
	defer rows.Close()

	var out []ForumThreadPost
	for rows.Next() {
		var p ForumThreadPost
		if err := rows.Scan(&p.ID, &p.ThreadID, &p.Name, &p.CreatedAt, &p.UpdatedAt,
			&p.AuthorID, &p.ReplyToID); err != nil {
			return nil, fmt.Errorf("scan forum post: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type ForumPostContent struct {
	Source   string
	AuthorID *int64
}

var qForumPostContents = register("ForumPostContents", `
SELECT DISTINCT ON (post_id) post_id, source, author_id
FROM web_forumpostversion
WHERE post_id = ANY($1)
ORDER BY post_id, created_at DESC`)

func (d *DB) ForumPostContents(ctx context.Context, postIDs []int64) (map[int64]ForumPostContent, error) {
	rows, err := d.pool.Query(ctx, qForumPostContents, postIDs)
	if err != nil {
		return nil, fmt.Errorf("query forum post contents: %w", err)
	}
	defer rows.Close()

	out := make(map[int64]ForumPostContent, len(postIDs))
	for rows.Next() {
		var id int64
		var content ForumPostContent
		if err := rows.Scan(&id, &content.Source, &content.AuthorID); err != nil {
			return nil, fmt.Errorf("scan forum post content: %w", err)
		}
		out[id] = content
	}
	return out, rows.Err()
}

type RecentPost struct {
	ID        int64
	Name      string
	CreatedAt time.Time
	AuthorID  *int64

	ThreadID         int64
	ThreadName       string
	ThreadCategoryID *int64
	ThreadArticleID  *int64
	ThreadAuthorID   *int64
}

// An empty category list with comments switched off matches nothing, which is
// what a reader who may see no category is meant to get.
const recentPostFilter = `
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
WHERE t.category_id = ANY($1) OR ($2::boolean AND t.article_id IS NOT NULL AND t.site_id = $3)`

var qRecentPostCount = register("RecentPostCount", `SELECT count(*)`+recentPostFilter)

func (d *DB) RecentPostCount(ctx context.Context, siteID int64, categoryIDs []int64, comments bool) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qRecentPostCount, categoryIDs, comments, siteID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count recent posts: %w", err)
	}
	return n, nil
}

var qRecentPosts = register("RecentPosts", `
SELECT p.id, p.name, p.created_at, p.author_id,
       t.id, t.name, t.category_id, t.article_id, t.author_id`+recentPostFilter+`
ORDER BY p.created_at DESC
OFFSET $4 LIMIT $5`)

func (d *DB) RecentPosts(ctx context.Context, siteID int64, categoryIDs []int64, comments bool, offset, limit int) ([]RecentPost, error) {
	rows, err := d.pool.Query(ctx, qRecentPosts, categoryIDs, comments, siteID, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent posts: %w", err)
	}
	defer rows.Close()

	var out []RecentPost
	for rows.Next() {
		var p RecentPost
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.AuthorID,
			&p.ThreadID, &p.ThreadName, &p.ThreadCategoryID, &p.ThreadArticleID,
			&p.ThreadAuthorID); err != nil {
			return nil, fmt.Errorf("scan recent post: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type UserPost struct {
	ID        int64
	SiteID    int64
	Name      string
	CreatedAt time.Time

	ThreadID         int64
	ThreadName       string
	ThreadCategoryID *int64

	ArticleTitle    *string
	ArticleName     *string
	ArticleCategory *string
}

// The same visibility rule the recent-post listing uses, so one reader never
// sees a post on the profile that the forum would have kept from them. Comment
// threads belong to no category, so the sites whose comments count are named.
var qUserPosts = register("UserPosts", `
SELECT p.id, t.site_id, p.name, p.created_at,
       t.id, t.name, t.category_id,
       a.title, a.name, a.category
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
LEFT JOIN web_article a ON a.id = t.article_id
WHERE p.author_id = $1
  AND (t.category_id = ANY($2) OR (t.article_id IS NOT NULL AND t.site_id = ANY($3)))
  AND ($6::timestamptz IS NULL OR p.created_at >= $6)
  AND ($7::timestamptz IS NULL OR p.created_at < $7)
ORDER BY p.created_at DESC
OFFSET $4 LIMIT $5`)

var qUserPostCount = register("UserPostCount", `
SELECT count(*)
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
WHERE p.author_id = $1
  AND (t.category_id = ANY($2) OR (t.article_id IS NOT NULL AND t.site_id = ANY($3)))
  AND ($4::timestamptz IS NULL OR p.created_at >= $4)
  AND ($5::timestamptz IS NULL OR p.created_at < $5)`)

func (d *DB) UserPostCount(ctx context.Context, authorID int64, categoryIDs, commentSites []int64, from, before *time.Time) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qUserPostCount, authorID, categoryIDs, commentSites, from, before).Scan(&n); err != nil {
		return 0, fmt.Errorf("count posts of user %d: %w", authorID, err)
	}
	return n, nil
}

type SitePost struct {
	UserPost
	AuthorID *int64
}

var qSitePosts = register("SitePosts", `
SELECT p.id, t.site_id, p.name, p.created_at,
       t.id, t.name, t.category_id,
       a.title, a.name, a.category, p.author_id
FROM web_forumpost p
JOIN web_forumthread t ON t.id = p.thread_id
LEFT JOIN web_article a ON a.id = t.article_id
WHERE (t.category_id = ANY($1) OR (t.article_id IS NOT NULL AND t.site_id = ANY($2)))
  AND ($3::timestamptz IS NULL OR p.created_at >= $3)
ORDER BY p.created_at DESC
LIMIT $4`)

func (d *DB) SitePosts(ctx context.Context, categoryIDs, commentSites []int64, since *time.Time, limit int) ([]SitePost, error) {
	rows, err := d.pool.Query(ctx, qSitePosts, categoryIDs, commentSites, since, limit)
	if err != nil {
		return nil, fmt.Errorf("query site posts: %w", err)
	}
	defer rows.Close()

	var out []SitePost
	for rows.Next() {
		var p SitePost
		if err := rows.Scan(&p.ID, &p.SiteID, &p.Name, &p.CreatedAt,
			&p.ThreadID, &p.ThreadName, &p.ThreadCategoryID,
			&p.ArticleTitle, &p.ArticleName, &p.ArticleCategory, &p.AuthorID); err != nil {
			return nil, fmt.Errorf("scan site post: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) UserPosts(ctx context.Context, authorID int64, categoryIDs, commentSites []int64,
	from, before *time.Time, offset, limit int) ([]UserPost, error) {

	rows, err := d.pool.Query(ctx, qUserPosts, authorID, categoryIDs, commentSites, offset, limit, from, before)
	if err != nil {
		return nil, fmt.Errorf("query posts of user %d: %w", authorID, err)
	}
	defer rows.Close()

	var out []UserPost
	for rows.Next() {
		var p UserPost
		if err := rows.Scan(&p.ID, &p.SiteID, &p.Name, &p.CreatedAt,
			&p.ThreadID, &p.ThreadName, &p.ThreadCategoryID,
			&p.ArticleTitle, &p.ArticleName, &p.ArticleCategory); err != nil {
			return nil, fmt.Errorf("scan post of user %d: %w", authorID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
