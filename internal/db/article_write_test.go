package db

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func writeTestDB(t *testing.T) *DB {
	t.Helper()
	dsn := os.Getenv(EnvWriteDSN)
	if dsn == "" {
		t.Skipf("%s not set, skipping the write test", EnvWriteDSN)
	}
	conn, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open() err = %v, want nil", err)
	}
	t.Cleanup(conn.Close)
	return conn
}

func scratchArticle(t *testing.T, d *DB) int64 {
	t.Helper()
	ctx := context.Background()
	name := "probe-write-" + time.Now().Format("20060102150405.000000")
	var id int64
	err := d.pool.QueryRow(ctx, `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($3, '_default', $1, 'Probe', false, now(), now(), $2)
RETURNING id`, name, name, seedSiteID(t, d)).Scan(&id)
	if err != nil {
		t.Fatalf("insert scratch article err = %v, want nil", err)
	}
	t.Cleanup(func() {
		clean := context.Background()
		for _, sql := range []string{
			`DELETE FROM web_articlelogentry WHERE article_id = $1`,
			`DELETE FROM web_articleversion WHERE article_id = $1`,
			`DELETE FROM web_articlefavourite WHERE article_id = $1`,
			`DELETE FROM web_forumpostlike WHERE post_id IN (
				SELECT p.id FROM web_forumpost p
				JOIN web_forumthread t ON t.id = p.thread_id
				WHERE t.article_id = $1)`,
			`DELETE FROM web_forumpost WHERE thread_id IN (
				SELECT id FROM web_forumthread WHERE article_id = $1)`,
			`DELETE FROM web_forumthread WHERE article_id = $1`,
			`DELETE FROM web_article WHERE id = $1`,
		} {
			if _, err := d.pool.Exec(clean, sql, id); err != nil {
				t.Errorf("clean up scratch article err = %v, want nil", err)
			}
		}
	})
	return id
}

func TestCreateArticleVersionNumbersFromZero(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchArticle(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	first, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "one", Kind: LogNew, Title: "Probe", At: at,
	})
	if err != nil {
		t.Fatalf("CreateArticleVersion(new) err = %v, want nil", err)
	}
	if first.RevNumber != 0 {
		t.Errorf("CreateArticleVersion(new).RevNumber = %d, want 0", first.RevNumber)
	}

	second, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "two", Kind: LogSource, Comment: "fixed a typo", At: at.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("CreateArticleVersion(source) err = %v, want nil", err)
	}
	if second.RevNumber != 1 {
		t.Errorf("CreateArticleVersion(source).RevNumber = %d, want 1", second.RevNumber)
	}
	if second.VersionID == first.VersionID {
		t.Errorf("CreateArticleVersion(source).VersionID = %d, want a new one", second.VersionID)
	}

	source, err := d.LatestSource(ctx, id)
	if err != nil {
		t.Fatalf("LatestSource() err = %v, want nil", err)
	}
	if source != "two" {
		t.Errorf("LatestSource() = %q, want %q", source, "two")
	}
}

func TestCreateArticleVersionMetaNamesTheVersion(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchArticle(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	rev, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "one", Kind: LogNew, Title: "Probe", At: at,
	})
	if err != nil {
		t.Fatalf("CreateArticleVersion(new) err = %v, want nil", err)
	}

	var kind, comment string
	var raw []byte
	err = d.pool.QueryRow(ctx, `
SELECT type, comment, meta FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 0`,
		id).Scan(&kind, &comment, &raw)
	if err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	if kind != LogNew {
		t.Errorf("revision type = %q, want %q", kind, LogNew)
	}

	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode meta err = %v, want nil", err)
	}
	if got, want := meta["version_id"], float64(rev.VersionID); got != want {
		t.Errorf("meta version_id = %v, want %v", got, want)
	}
	if got, want := meta["title"], "Probe"; got != want {
		t.Errorf("meta title = %v, want %q", got, want)
	}
}

func TestCreateArticleVersionKeepsTheTitleOffAnEdit(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchArticle(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	if _, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "one", Kind: LogNew, Title: "Probe", At: at,
	}); err != nil {
		t.Fatalf("CreateArticleVersion(new) err = %v, want nil", err)
	}
	if _, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "two", Kind: LogSource, Title: "Probe", At: at,
	}); err != nil {
		t.Fatalf("CreateArticleVersion(source) err = %v, want nil", err)
	}

	var raw []byte
	err := d.pool.QueryRow(ctx, `
SELECT meta FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 1`, id).Scan(&raw)
	if err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode meta err = %v, want nil", err)
	}
	if _, ok := meta["title"]; ok {
		t.Errorf("meta of an edit carries title = %v, want it absent", meta["title"])
	}
}

func TestCreateArticleVersionTouchesTheArticle(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchArticle(t, d)
	at := time.Date(2030, 4, 5, 6, 7, 8, 0, time.UTC)

	if _, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "one", Kind: LogNew, At: at,
	}); err != nil {
		t.Fatalf("CreateArticleVersion(new) err = %v, want nil", err)
	}

	var updated time.Time
	if err := d.pool.QueryRow(ctx, `SELECT updated_at FROM web_article WHERE id = $1`, id).Scan(&updated); err != nil {
		t.Fatalf("read article err = %v, want nil", err)
	}
	if !updated.Equal(at) {
		t.Errorf("article updated_at = %v, want %v", updated, at)
	}
}

func linkSet(t *testing.T, d *DB, from string) map[string]bool {
	t.Helper()
	rows, err := d.pool.Query(context.Background(), `
SELECT link_type, link_to FROM web_externallink WHERE link_from = $1`, from)
	if err != nil {
		t.Fatalf("read links err = %v, want nil", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var kind, to string
		if err := rows.Scan(&kind, &to); err != nil {
			t.Fatalf("scan link err = %v, want nil", err)
		}
		out[kind+" "+to] = true
	}
	return out
}

func scratchLinkOwner(t *testing.T, d *DB) string {
	t.Helper()
	from := "probe-links-" + time.Now().Format("20060102150405.000000")
	t.Cleanup(func() {
		if _, err := d.pool.Exec(context.Background(),
			`DELETE FROM web_externallink WHERE link_from = $1`, from); err != nil {
			t.Errorf("clean up links err = %v, want nil", err)
		}
	})
	return from
}

func TestReplaceArticleLinksWritesBothKinds(t *testing.T) {
	d := writeTestDB(t)
	from := scratchLinkOwner(t, d)

	err := d.ReplaceArticleLinks(context.Background(), seedSiteID(t, d), from, []ArticleLink{
		{To: "component:box", Kind: LinkInclude},
		{To: "scp-173", Kind: LinkPlain},
	})
	if err != nil {
		t.Fatalf("ReplaceArticleLinks() err = %v, want nil", err)
	}

	got := linkSet(t, d, from)
	for _, want := range []string{"include component:box", "link scp-173"} {
		if !got[want] {
			t.Errorf("links of %q missing %q, got %v", from, want, got)
		}
	}
	if len(got) != 2 {
		t.Errorf("len(links) = %d, want 2", len(got))
	}
}

func TestReplaceArticleLinksKeepsTheSameLinkOnTwoSites(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	other := scratchSite(t, d)
	from := scratchLinkOwner(t, d)

	links := []ArticleLink{{To: "nav:top-impl", Kind: LinkInclude}}
	for _, site := range []int64{seedSiteID(t, d), other} {
		if err := d.ReplaceArticleLinks(ctx, site, from, links); err != nil {
			t.Fatalf("ReplaceArticleLinks(site %d) err = %v, want nil", site, err)
		}
	}

	var got int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM web_externallink WHERE link_from = $1`, from).Scan(&got); err != nil {
		t.Fatalf("count links err = %v, want nil", err)
	}
	if got != 2 {
		t.Errorf("count(links of %q) = %d, want 2", from, got)
	}
}

func TestReplaceArticleLinksDropsWhatIsGone(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	from := scratchLinkOwner(t, d)

	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, []ArticleLink{{To: "old", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks(first) err = %v, want nil", err)
	}
	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, []ArticleLink{{To: "new", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks(second) err = %v, want nil", err)
	}

	got := linkSet(t, d, from)
	if got["link old"] {
		t.Errorf("links of %q still carry the dropped one, got %v", from, got)
	}
	if !got["link new"] {
		t.Errorf("links of %q missing %q, got %v", from, "link new", got)
	}
}

func TestReplaceArticleLinksCollapsesRepeats(t *testing.T) {
	d := writeTestDB(t)
	from := scratchLinkOwner(t, d)

	err := d.ReplaceArticleLinks(context.Background(), seedSiteID(t, d), from, []ArticleLink{
		{To: "component:box", Kind: LinkInclude},
		{To: "component:box", Kind: LinkInclude},
		{To: "component:box", Kind: LinkPlain},
	})
	if err != nil {
		t.Fatalf("ReplaceArticleLinks() err = %v, want nil", err)
	}
	if got := linkSet(t, d, from); len(got) != 2 {
		t.Errorf("len(links) = %d, want 2, got %v", len(got), got)
	}
}

func TestReplaceArticleLinksEmptiesTheSet(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	from := scratchLinkOwner(t, d)

	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, []ArticleLink{{To: "old", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks(first) err = %v, want nil", err)
	}
	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, nil); err != nil {
		t.Fatalf("ReplaceArticleLinks(none) err = %v, want nil", err)
	}
	if got := linkSet(t, d, from); len(got) != 0 {
		t.Errorf("len(links) = %d, want 0, got %v", len(got), got)
	}
}

func dropArticle(t *testing.T, d *DB, id int64) {
	t.Helper()
	t.Cleanup(func() {
		clean := context.Background()
		for _, sql := range []string{
			`DELETE FROM web_articlelogentry WHERE article_id = $1`,
			`DELETE FROM web_articleversion WHERE article_id = $1`,
			`DELETE FROM web_article_authors WHERE article_id = $1`,
			`DELETE FROM web_article WHERE id = $1`,
		} {
			if _, err := d.pool.Exec(clean, sql, id); err != nil {
				t.Errorf("clean up article err = %v, want nil", err)
			}
		}
	})
}

func TestCreateArticleCreditsTheAuthor(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()

	var author int64
	if err := d.pool.QueryRow(ctx, `SELECT id FROM web_user ORDER BY id LIMIT 1`).Scan(&author); err != nil {
		t.Fatalf("read a user err = %v, want nil", err)
	}
	name := "probe-new-" + time.Now().Format("20060102150405.000000")

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", name, "Probe", &author, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	var authors int
	if err := d.pool.QueryRow(ctx,
		`SELECT count(*) FROM web_article_authors WHERE article_id = $1 AND user_id = $2`,
		id, author).Scan(&authors); err != nil {
		t.Fatalf("read authors err = %v, want nil", err)
	}
	if authors != 1 {
		t.Errorf("count(authors) = %d, want 1", authors)
	}
}

func TestCreateArticleWithoutAnAuthor(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	name := "probe-new-" + time.Now().Format("20060102150405.000000")

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", name, "Probe", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	article, err := d.ArticleByID(ctx, seedSiteID(t, d), id)
	if err != nil {
		t.Fatalf("ArticleByID() err = %v, want nil", err)
	}
	if article.Title != "Probe" {
		t.Errorf("ArticleByID().Title = %q, want %q", article.Title, "Probe")
	}
	if article.Locked {
		t.Error("ArticleByID().Locked = true, want false")
	}
}

func TestCreateArticleNamesTheMediaDirectoryApart(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	stamp := time.Now().Format("20060102150405.000000")

	first, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", "probe-media-a-"+stamp, "A", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle(a) err = %v, want nil", err)
	}
	dropArticle(t, d, first)
	second, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", "probe-media-b-"+stamp, "B", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle(b) err = %v, want nil", err)
	}
	dropArticle(t, d, second)

	var a, b string
	if err := d.pool.QueryRow(ctx, `SELECT media_name FROM web_article WHERE id = $1`, first).Scan(&a); err != nil {
		t.Fatalf("read media_name err = %v, want nil", err)
	}
	if err := d.pool.QueryRow(ctx, `SELECT media_name FROM web_article WHERE id = $1`, second).Scan(&b); err != nil {
		t.Fatalf("read media_name err = %v, want nil", err)
	}
	if a == b {
		t.Errorf("media_name of two articles = %q for both, want them apart", a)
	}
	if len(a) != 36 {
		t.Errorf("len(media_name) = %d, want 36", len(a))
	}
}

func TestSetArticleParentRecordsTheMove(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	stamp := time.Now().Format("20060102150405.000000")

	parent, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", "probe-parent-"+stamp, "Parent", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle(parent) err = %v, want nil", err)
	}
	dropArticle(t, d, parent)
	child, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", "probe-child-"+stamp, "Child", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle(child) err = %v, want nil", err)
	}
	dropArticle(t, d, child)

	meta := `{"parent": "probe-parent", "prev_parent": null, "parent_id": null, "prev_parent_id": null}`
	rev, err := d.SetArticleParent(ctx, child, &parent, nil, meta, at)
	if err != nil {
		t.Fatalf("SetArticleParent() err = %v, want nil", err)
	}
	if rev.RevNumber != 0 {
		t.Errorf("SetArticleParent().RevNumber = %d, want 0", rev.RevNumber)
	}

	article, err := d.ArticleByID(ctx, seedSiteID(t, d), child)
	if err != nil {
		t.Fatalf("ArticleByID() err = %v, want nil", err)
	}
	if article.ParentID == nil || *article.ParentID != parent {
		t.Errorf("ArticleByID().ParentID = %v, want %d", article.ParentID, parent)
	}

	var kind string
	if err := d.pool.QueryRow(ctx,
		`SELECT type FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 0`,
		child).Scan(&kind); err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	if kind != LogParent {
		t.Errorf("revision type = %q, want %q", kind, LogParent)
	}
}

func TestSubscribeToArticleOnlyOnce(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()

	var user int64
	if err := d.pool.QueryRow(ctx, `SELECT id FROM web_user ORDER BY id LIMIT 1`).Scan(&user); err != nil {
		t.Fatalf("read a user err = %v, want nil", err)
	}
	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-sub-"+time.Now().Format("20060102150405.000000"), "Probe", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)
	t.Cleanup(func() {
		if _, err := d.pool.Exec(context.Background(),
			`DELETE FROM web_usernotificationsubscription WHERE article_id = $1`, id); err != nil {
			t.Errorf("clean up subscription err = %v, want nil", err)
		}
	})

	for i := 0; i < 2; i++ {
		if err := d.SubscribeToArticle(ctx, user, id); err != nil {
			t.Fatalf("SubscribeToArticle(%d) err = %v, want nil", i, err)
		}
	}

	var rows int
	if err := d.pool.QueryRow(ctx,
		`SELECT count(*) FROM web_usernotificationsubscription WHERE article_id = $1 AND subscriber_id = $2`,
		id, user).Scan(&rows); err != nil {
		t.Fatalf("count subscriptions err = %v, want nil", err)
	}
	if rows != 1 {
		t.Errorf("count(subscriptions) = %d, want 1", rows)
	}
}

func TestUpdateArticleTitleRecordsWhatItWas(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-title-"+time.Now().Format("20060102150405.000000"), "Before", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	rev, err := d.UpdateArticleTitle(ctx, id, "After", nil, at)
	if err != nil {
		t.Fatalf("UpdateArticleTitle() err = %v, want nil", err)
	}
	if rev.RevNumber != 0 {
		t.Errorf("UpdateArticleTitle().RevNumber = %d, want 0", rev.RevNumber)
	}

	article, err := d.ArticleByID(ctx, seedSiteID(t, d), id)
	if err != nil {
		t.Fatalf("ArticleByID() err = %v, want nil", err)
	}
	if article.Title != "After" {
		t.Errorf("ArticleByID().Title = %q, want %q", article.Title, "After")
	}

	var kind string
	var raw []byte
	if err := d.pool.QueryRow(ctx,
		`SELECT type, meta FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 0`,
		id).Scan(&kind, &raw); err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	if kind != LogTitle {
		t.Errorf("revision type = %q, want %q", kind, LogTitle)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode meta err = %v, want nil", err)
	}
	if got, want := meta["prev_title"], "Before"; got != want {
		t.Errorf("meta prev_title = %v, want %q", got, want)
	}
	if got, want := meta["title"], "After"; got != want {
		t.Errorf("meta title = %v, want %q", got, want)
	}
}

func TestSetArticleLockLeavesNoRevision(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-lock-"+time.Now().Format("20060102150405.000000"), "Probe", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	if err := d.SetArticleLock(ctx, id, true); err != nil {
		t.Fatalf("SetArticleLock() err = %v, want nil", err)
	}
	article, err := d.ArticleByID(ctx, seedSiteID(t, d), id)
	if err != nil {
		t.Fatalf("ArticleByID() err = %v, want nil", err)
	}
	if !article.Locked {
		t.Error("ArticleByID().Locked = false, want true")
	}

	var revisions int
	if err := d.pool.QueryRow(ctx,
		`SELECT count(*) FROM web_articlelogentry WHERE article_id = $1`, id).Scan(&revisions); err != nil {
		t.Fatalf("count revisions err = %v, want nil", err)
	}
	if revisions != 0 {
		t.Errorf("count(revisions) after locking = %d, want 0", revisions)
	}
}

func twoUsers(t *testing.T, d *DB) (int64, int64) {
	t.Helper()
	rows, err := d.pool.Query(context.Background(), `SELECT id FROM web_user ORDER BY id LIMIT 2`)
	if err != nil {
		t.Fatalf("read users err = %v, want nil", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan user err = %v, want nil", err)
		}
		ids = append(ids, id)
	}
	if len(ids) < 2 {
		t.Skip("the database holds fewer than two users")
	}
	return ids[0], ids[1]
}

func authorsOf(t *testing.T, d *DB, id int64) []int64 {
	t.Helper()
	rows, err := d.pool.Query(context.Background(),
		`SELECT user_id FROM web_article_authors WHERE article_id = $1 ORDER BY user_id`, id)
	if err != nil {
		t.Fatalf("read authors err = %v, want nil", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var user int64
		if err := rows.Scan(&user); err != nil {
			t.Fatalf("scan author err = %v, want nil", err)
		}
		out = append(out, user)
	}
	return out
}

func TestSetArticleAuthorsReplacesTheCredit(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	first, second := twoUsers(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-authors-"+time.Now().Format("20060102150405.000000"), "Probe", &first, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	rev, wrote, err := d.SetArticleAuthors(ctx, id, []int64{second}, nil, at)
	if err != nil {
		t.Fatalf("SetArticleAuthors() err = %v, want nil", err)
	}
	if !wrote {
		t.Fatal("SetArticleAuthors() wrote no revision, want one")
	}
	if rev.RevNumber != 0 {
		t.Errorf("SetArticleAuthors().RevNumber = %d, want 0", rev.RevNumber)
	}

	got := authorsOf(t, d, id)
	if len(got) != 1 || got[0] != second {
		t.Errorf("authors = %v, want [%d]", got, second)
	}

	var raw []byte
	if err := d.pool.QueryRow(ctx,
		`SELECT meta FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 0`, id).Scan(&raw); err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	var meta map[string][]int64
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode meta err = %v, want nil", err)
	}
	if len(meta["added_authors"]) != 1 || meta["added_authors"][0] != second {
		t.Errorf("meta added_authors = %v, want [%d]", meta["added_authors"], second)
	}
	if len(meta["removed_authors"]) != 1 || meta["removed_authors"][0] != first {
		t.Errorf("meta removed_authors = %v, want [%d]", meta["removed_authors"], first)
	}
}

func TestSetArticleAuthorsKeepsQuietWhenNothingMoves(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	first, _ := twoUsers(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-samecredit-"+time.Now().Format("20060102150405.000000"), "Probe", &first, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	_, wrote, err := d.SetArticleAuthors(ctx, id, []int64{first}, nil, at)
	if err != nil {
		t.Fatalf("SetArticleAuthors() err = %v, want nil", err)
	}
	if wrote {
		t.Error("SetArticleAuthors() wrote a revision, want none")
	}
}

func TestSetArticleAuthorsIgnoresAnEmptyList(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	first, _ := twoUsers(t, d)
	at := time.Now().UTC().Truncate(time.Second)

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default",
		"probe-nocredit-"+time.Now().Format("20060102150405.000000"), "Probe", &first, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)

	if _, wrote, err := d.SetArticleAuthors(ctx, id, nil, nil, at); err != nil || wrote {
		t.Errorf("SetArticleAuthors(nil) = %v, %v, want false, nil", wrote, err)
	}
	if got := authorsOf(t, d, id); len(got) != 1 || got[0] != first {
		t.Errorf("authors = %v, want [%d]", got, first)
	}
}

func TestRenameArticleTakesItsLinksAlong(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	stamp := time.Now().Format("20060102150405.000000")
	from := "probe-from-" + stamp
	to := "probe-to-" + stamp

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", from, "Probe", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)
	t.Cleanup(func() {
		for _, name := range []string{from, to} {
			if _, err := d.pool.Exec(context.Background(),
				`DELETE FROM web_externallink WHERE link_from = $1`, name); err != nil {
				t.Errorf("clean up links err = %v, want nil", err)
			}
		}
	})

	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, []ArticleLink{{To: "main", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks() err = %v, want nil", err)
	}

	rev, err := d.RenameArticle(ctx, seedSiteID(t, d), id, "_default", to, from, nil, at)
	if err != nil {
		t.Fatalf("RenameArticle() err = %v, want nil", err)
	}
	if rev.RevNumber != 0 {
		t.Errorf("RenameArticle().RevNumber = %d, want 0", rev.RevNumber)
	}

	article, err := d.ArticleByID(ctx, seedSiteID(t, d), id)
	if err != nil {
		t.Fatalf("ArticleByID() err = %v, want nil", err)
	}
	if article.Name != to {
		t.Errorf("ArticleByID().Name = %q, want %q", article.Name, to)
	}
	if got := linkSet(t, d, to); !got["link main"] {
		t.Errorf("links of %q = %v, want them moved over", to, got)
	}
	if got := linkSet(t, d, from); len(got) != 0 {
		t.Errorf("links of %q = %v, want none left", from, got)
	}

	var kind string
	var raw []byte
	if err := d.pool.QueryRow(ctx,
		`SELECT type, meta FROM web_articlelogentry WHERE article_id = $1 AND rev_number = 0`,
		id).Scan(&kind, &raw); err != nil {
		t.Fatalf("read revision err = %v, want nil", err)
	}
	if kind != LogName {
		t.Errorf("revision type = %q, want %q", kind, LogName)
	}
	var meta map[string]string
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode meta err = %v, want nil", err)
	}
	if meta["prev_name"] != from || meta["name"] != to {
		t.Errorf("meta = %v, want prev_name %q and name %q", meta, from, to)
	}
}

func TestRenameArticleClearsWhatSatUnderTheNewName(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	stamp := time.Now().Format("20060102150405.000000")
	from := "probe-old-" + stamp
	to := "probe-new-" + stamp

	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", from, "Probe", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	dropArticle(t, d, id)
	t.Cleanup(func() {
		for _, name := range []string{from, to} {
			if _, err := d.pool.Exec(context.Background(),
				`DELETE FROM web_externallink WHERE link_from = $1`, name); err != nil {
				t.Errorf("clean up links err = %v, want nil", err)
			}
		}
	})

	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), from, []ArticleLink{{To: "kept", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks(from) err = %v, want nil", err)
	}
	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), to, []ArticleLink{{To: "stale", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks(to) err = %v, want nil", err)
	}

	if _, err := d.RenameArticle(ctx, seedSiteID(t, d), id, "_default", to, from, nil, at); err != nil {
		t.Fatalf("RenameArticle() err = %v, want nil", err)
	}
	got := linkSet(t, d, to)
	if got["link stale"] {
		t.Errorf("links of %q still carry the stale one, got %v", to, got)
	}
	if !got["link kept"] {
		t.Errorf("links of %q missing the moved one, got %v", to, got)
	}
}

func TestDeleteArticleTakesEverythingThatPointsAtIt(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	stamp := time.Now().Format("20060102150405.000000")
	name := "probe-doomed-" + stamp

	var author int64
	if err := d.pool.QueryRow(ctx, `SELECT id FROM web_user ORDER BY id LIMIT 1`).Scan(&author); err != nil {
		t.Fatalf("read a user err = %v, want nil", err)
	}
	id, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", name, "Probe", &author, at)
	if err != nil {
		t.Fatalf("CreateArticle() err = %v, want nil", err)
	}
	if _, err := d.CreateArticleVersion(ctx, VersionWrite{
		ArticleID: id, Source: "body", Kind: LogNew, Title: "Probe", At: at,
	}); err != nil {
		t.Fatalf("CreateArticleVersion() err = %v, want nil", err)
	}
	if err := d.SubscribeToArticle(ctx, author, id); err != nil {
		t.Fatalf("SubscribeToArticle() err = %v, want nil", err)
	}
	if err := d.ReplaceArticleLinks(ctx, seedSiteID(t, d), name, []ArticleLink{{To: "main", Kind: LinkPlain}}); err != nil {
		t.Fatalf("ReplaceArticleLinks() err = %v, want nil", err)
	}

	child, err := d.CreateArticle(ctx, seedSiteID(t, d), "_default", "probe-orphan-"+stamp, "Child", nil, at)
	if err != nil {
		t.Fatalf("CreateArticle(child) err = %v, want nil", err)
	}
	dropArticle(t, d, child)
	if _, err := d.SetArticleParent(ctx, child, &id, nil,
		`{"parent": "x", "prev_parent": null, "parent_id": null, "prev_parent_id": null}`, at); err != nil {
		t.Fatalf("SetArticleParent() err = %v, want nil", err)
	}

	if err := d.DeleteArticle(ctx, seedSiteID(t, d), id, name); err != nil {
		t.Fatalf("DeleteArticle() err = %v, want nil", err)
	}

	for _, probe := range []struct {
		what string
		sql  string
	}{
		{"article", `SELECT count(*) FROM web_article WHERE id = $1`},
		{"versions", `SELECT count(*) FROM web_articleversion WHERE article_id = $1`},
		{"revisions", `SELECT count(*) FROM web_articlelogentry WHERE article_id = $1`},
		{"authors", `SELECT count(*) FROM web_article_authors WHERE article_id = $1`},
		{"subscriptions", `SELECT count(*) FROM web_usernotificationsubscription WHERE article_id = $1`},
	} {
		var left int
		if err := d.pool.QueryRow(ctx, probe.sql, id).Scan(&left); err != nil {
			t.Fatalf("count %s err = %v, want nil", probe.what, err)
		}
		if left != 0 {
			t.Errorf("count(%s) after deleting = %d, want 0", probe.what, left)
		}
	}
	if got := linkSet(t, d, name); len(got) != 0 {
		t.Errorf("links of %q after deleting = %v, want none", name, got)
	}

	orphan, err := d.ArticleByID(ctx, seedSiteID(t, d), child)
	if err != nil {
		t.Fatalf("ArticleByID(child) err = %v, want nil", err)
	}
	if orphan.ParentID != nil {
		t.Errorf("child ParentID after deleting the parent = %v, want nil", orphan.ParentID)
	}
}

func TestArticleLinksAreReadBackPerSite(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	here := seedSiteID(t, d)
	from := "probe-links-" + time.Now().Format("20060102150405.000000")
	to := from + "-target"

	if err := d.ReplaceArticleLinks(ctx, here, from, []ArticleLink{
		{To: to, Kind: LinkInclude, ToSiteID: &here},
	}); err != nil {
		t.Fatalf("ReplaceArticleLinks() err = %v, want nil", err)
	}
	t.Cleanup(func() {
		d.pool.Exec(context.Background(), `DELETE FROM web_externallink WHERE link_from = $1`, from)
	})

	found, err := d.LinksTo(ctx, here, to)
	if err != nil {
		t.Fatalf("LinksTo(here) err = %v, want nil", err)
	}
	if len(found) != 1 {
		t.Fatalf("len(LinksTo(here, %q)) = %d, want 1", to, len(found))
	}
	if found[0].From != from {
		t.Errorf("LinksTo(here, %q)[0].From = %q, want %q", to, found[0].From, from)
	}

	elsewhere, err := d.LinksTo(ctx, here+1000, to)
	if err != nil {
		t.Fatalf("LinksTo(other) err = %v, want nil", err)
	}
	if len(elsewhere) != 0 {
		t.Errorf("len(LinksTo(other site, %q)) = %d, want 0", to, len(elsewhere))
	}
}

func TestMaxNumberedName(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := seedSiteID(t, d)
	category := "probe-numbered-" + time.Now().Format("20060102150405000000")
	t.Cleanup(func() {
		if _, err := d.pool.Exec(context.Background(), `DELETE FROM web_article WHERE site_id = $1 AND category = $2`, site, category); err != nil {
			t.Errorf("clean up numbered articles err = %v, want nil", err)
		}
	})

	got, err := d.MaxNumberedName(ctx, site, category)
	if err != nil {
		t.Fatalf("MaxNumberedName(empty) err = %v, want nil", err)
	}
	if got != 0 {
		t.Errorf("MaxNumberedName(empty) = %d, want 0", got)
	}

	for _, name := range []string{"2", "10", "9", "10a", "a10", "1234567890123456789"} {
		_, err := d.pool.Exec(ctx, `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($1, $2, $3, 'Probe', false, now(), now(), $4)`, site, category, name, category+"-"+name)
		if err != nil {
			t.Fatalf("insert %s:%s err = %v, want nil", category, name, err)
		}
	}
	got, err = d.MaxNumberedName(ctx, site, category)
	if err != nil {
		t.Fatalf("MaxNumberedName() err = %v, want nil", err)
	}
	if got != 10 {
		t.Errorf("MaxNumberedName() = %d, want 10", got)
	}
}
