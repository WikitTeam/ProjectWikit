package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/textmerge"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

// A key that is present and null does not mean the same as a key that is
// absent, so the body is kept as fields until each one is asked for.
type fields map[string]json.RawMessage

func (f fields) has(key string) bool { _, ok := f[key]; return ok }

func (f fields) text(key string) (string, bool) {
	var out string
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &out) == nil {
		return out, true
	}
	return "", false
}

func (f fields) flag(key string) (bool, bool) {
	var out bool
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &out) == nil {
		return out, true
	}
	return false, false
}

func (f fields) number(key string) (int, bool) {
	var out int
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &out) == nil {
		return out, true
	}
	return 0, false
}

func (f fields) list(key string) ([]string, bool) {
	var out []string
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &out) == nil {
		return out, true
	}
	return nil, false
}

type editor struct {
	handler *Articles
	req     *http.Request
	loc     *i18n.Localizer
	site    *db.Site
	user    *db.User
	userID  *int64
	subject perms.Subject
	perm    *repo.Perms
	at      time.Time

	article *db.Article
	body    fields

	merged     *string
	mergedWith wikijson.Array
	conflict   *editConflict
}

type editConflict struct {
	chunks   []textmerge.Chunk
	theirs   wikijson.Array
	by       []wikijson.Array
	revision int
}

func (c *editConflict) json() wikijson.Array {
	out := make(wikijson.Array, 0, len(c.chunks))
	for i, chunk := range c.chunks {
		if chunk.Conflict {
			out = append(out, wikijson.Object{{Key: "mine", Value: chunk.Mine}, {Key: "theirs", Value: chunk.Theirs}, {Key: "by", Value: c.by[i]}})
		} else {
			out = append(out, wikijson.Object{{Key: "lines", Value: chunk.Lines}})
		}
	}
	return out
}

func (h *Articles) update(r *http.Request, loc *i18n.Localizer, name string) (string, int, error) {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		return "", 0, errors.New("webapi: the request carries no site")
	}
	if err := csrf.Verify(r, []string{current.Domain}); err != nil {
		body, status := csrfRefusal(r, loc)
		return body, status, nil
	}

	article, err := h.article(r, name)
	if err != nil {
		return "", 0, err
	}
	raw, err := readBody(r)
	if err != nil {
		return field("error", loc.T("api-bad-request")), http.StatusBadRequest, nil
	}
	var body fields
	if err := json.Unmarshal(raw, &body); err != nil {
		return field("error", loc.T("api-bad-json")), http.StatusBadRequest, nil
	}
	if bad := validateEdit(body); bad != nil {
		return field("error", loc.T(bad.key, bad.args...)), bad.status, nil
	}

	user := auth.FromContext(ctx)
	perm := repo.NewPerms(ctx, h.deps.DB)
	subject, err := perm.Subject(user, time.Now())
	if err != nil {
		return "", 0, err
	}
	e := &editor{
		handler: h, req: r, loc: loc, site: current, user: user,
		perm: perm, subject: subject, at: time.Now().UTC(),
		article: article, body: body,
	}
	if user != nil {
		e.userID = &user.ID
	}

	if bad, err := e.apply(); err != nil {
		return "", 0, err
	} else if e.conflict != nil {
		out, err := wikijson.Marshal(wikijson.Object{
			{Key: "error", Value: loc.T(bad.key, bad.args...)},
			{Key: "conflict", Value: e.conflict.json()},
			{Key: "theirs", Value: e.conflict.theirs},
			{Key: "revision", Value: e.conflict.revision},
		})
		return out, bad.status, err
	} else if bad != nil {
		return field("error", loc.T(bad.key, bad.args...)), bad.status, nil
	}
	return e.answer()
}

func readBody(r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, bodyLimit+1))
	if err != nil || len(raw) == 0 || len(raw) > bodyLimit {
		return nil, errors.New("webapi: the body is missing or too long")
	}
	return raw, nil
}

func validateEdit(body fields) *refusal {
	id, ok := body.text("pageId")
	if !ok || id == "" || !wikidot.NameAllowed(id) {
		return ptr(refuse("api-bad-page-id", http.StatusBadRequest))
	}
	if body.has("source") {
		source, ok := body.text("source")
		if !ok || strings.TrimSpace(source) == "" {
			return ptr(refuse("api-missing-source", http.StatusBadRequest))
		}
		if len(source) > sourceLimit {
			return ptr(refuse("api-source-too-long", http.StatusBadRequest))
		}
	}
	if body.has("title") {
		if _, ok := body.text("title"); !ok {
			return ptr(refuse("api-missing-title", http.StatusBadRequest))
		}
	}
	return nil
}

// The order the pieces run in is the order the page's own history will show
// them, so a rename lands before the edit that follows it.
func (e *editor) apply() (*refusal, error) {
	for _, step := range []func() (*refusal, error){
		e.reconcile, e.rename, e.retitle, e.rewrite, e.retag, e.refield, e.reparent, e.relock, e.recredit,
	} {
		if bad, err := step(); err != nil || bad != nil {
			return bad, err
		}
	}
	return nil, nil
}

func (e *editor) may(permission string) bool {
	object, err := e.perm.Article(e.article, e.user)
	if err != nil {
		return false
	}
	return perms.Resolve(e.subject, object).Has(permission)
}

func (e *editor) rename() (*refusal, error) {
	asked, _ := e.body.text("pageId")
	from := e.article.FullName()
	if strings.EqualFold(asked, from) {
		return nil, nil
	}
	wanted := wikidot.Normalize(asked)
	if strings.EqualFold(wanted, from) {
		return nil, nil
	}

	if !e.may(perms.MoveArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	// A category only knows its roles, so asking it again would take back what
	// authorship gave on this page.
	if category, _ := wikidot.Split(wanted); category != e.article.Category {
		target, err := e.perm.Category(category)
		if err != nil {
			return nil, err
		}
		if !perms.Resolve(e.subject, target).Has(perms.MoveArticles) {
			return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
		}
	}

	forced, _ := e.body.flag("forcePageId")
	taken, err := e.handler.deps.DB.ArticleByName(e.req.Context(), siteID(e.req.Context()), wanted)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	if taken != nil && taken.ID != e.article.ID && !forced {
		return ptr(refuse("api-page-exists", http.StatusConflict)), nil
	}
	free, err := e.free(wanted)
	if err != nil {
		return nil, err
	}

	newCategory, newName := wikidot.Split(free)
	rev, err := e.handler.deps.DB.RenameArticle(e.req.Context(), siteID(e.req.Context()), e.article.ID,
		newCategory, newName, from, e.userID, e.at)
	if err != nil {
		return nil, err
	}
	e.article.Category, e.article.Name = newCategory, newName
	return nil, e.announce(rev)
}

// Without a free name the move would fail on the unique constraint.
func (e *editor) free(wanted string) (string, error) {
	for i := 1; ; i++ {
		candidate := wanted
		if i > 1 {
			candidate = wanted + "-" + strconv.Itoa(i)
		}
		found, err := e.handler.deps.DB.ArticleByName(e.req.Context(), siteID(e.req.Context()), candidate)
		if errors.Is(err, db.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		if found.ID == e.article.ID {
			return candidate, nil
		}
	}
}

func (e *editor) retitle() (*refusal, error) {
	title, ok := e.body.text("title")
	if !ok || title == e.article.Title {
		return nil, nil
	}
	if !e.may(perms.EditArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	rev, err := e.handler.deps.DB.UpdateArticleTitle(e.req.Context(), e.article.ID, title, e.userID, e.at)
	if err != nil {
		return nil, err
	}
	e.article.Title = title
	return nil, e.announce(rev)
}

// An editor opened at an older revision would otherwise silently undo whatever
// was saved since, so the two edits are merged and only overlapping ones stop.
func (e *editor) reconcile() (*refusal, error) {
	source, ok := e.body.text("source")
	base, known := e.body.number("baseRevision")
	if !ok || !known {
		return nil, nil
	}
	ctx := e.req.Context()
	latest, err := e.handler.deps.DB.LatestRevNumber(ctx, e.article.ID)
	if err != nil || latest <= base {
		return nil, err
	}
	original, err := e.handler.deps.DB.SourceAtRevision(ctx, e.article.ID, base)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	current, err := e.handler.deps.DB.LatestSource(ctx, e.article.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	if current == original {
		return nil, nil
	}

	editors, err := e.handler.deps.DB.EditorsSince(ctx, e.article.ID, base)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(editors))
	for _, one := range editors {
		ids = append(ids, one.ID)
	}
	userRoles, err := e.handler.deps.DB.RolesByUsers(ctx, siteID(ctx), ids)
	if err != nil {
		return nil, err
	}
	who := make(wikijson.Array, 0, len(editors))
	for i := range editors {
		who = append(who, pageconfig.SignedInUserJSON(&editors[i], userRoles[editors[i].ID], true, false).Object())
	}
	chunks, conflict := textmerge.Merge(original, source, current)
	if conflict {
		by, err := e.blame(base, original, current, chunks, editors, who)
		if err != nil {
			return nil, err
		}
		e.conflict = &editConflict{chunks: chunks, theirs: who, by: by, revision: latest}
		return ptr(refuse("api-edit-conflict", http.StatusConflict)), nil
	}
	merged := textmerge.Text(chunks)
	e.merged, e.mergedWith = &merged, who
	return nil, nil
}

// Several people may have saved since the editor opened, and each conflict
// names only those whose saves reached its lines.
func (e *editor) blame(base int, original, current string, chunks []textmerge.Chunk, editors []db.User, who wikijson.Array) ([]wikijson.Array, error) {
	revisions, err := e.handler.deps.DB.SourceRevisionsSince(e.req.Context(), e.article.ID, base)
	if err != nil {
		return nil, err
	}
	versions, owners := []string{original}, []*int64{nil}
	for _, one := range revisions {
		versions, owners = append(versions, one.Source), append(owners, one.UserID)
	}
	if versions[len(versions)-1] != current {
		versions, owners = append(versions, current), append(owners, nil)
	}
	lines, gaps := textmerge.Blame(versions)

	by := make([]wikijson.Array, len(chunks))
	for i, chunk := range chunks {
		if !chunk.Conflict {
			continue
		}
		touched := map[int64]bool{}
		mark := func(set []int) {
			for _, v := range set {
				if owners[v] != nil {
					touched[*owners[v]] = true
				}
			}
		}
		end := chunk.At + len(chunk.Theirs)
		for k := chunk.At; k < end && k < len(lines); k++ {
			mark(lines[k])
		}
		for k := chunk.At; k <= end && k < len(gaps); k++ {
			mark(gaps[k])
		}
		by[i] = wikijson.Array{}
		for n, one := range editors {
			if touched[one.ID] {
				by[i] = append(by[i], who[n])
			}
		}
	}
	return by, nil
}

func (e *editor) rewrite() (*refusal, error) {
	source, ok := e.body.text("source")
	if !ok {
		return nil, nil
	}
	if e.merged != nil {
		source = *e.merged
	}
	ctx := e.req.Context()
	previous, err := e.handler.deps.DB.LatestSource(ctx, e.article.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	if source == previous {
		return nil, nil
	}
	if !e.may(perms.EditArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}

	comment, _ := e.body.text("comment")
	rev, err := e.handler.deps.DB.CreateArticleVersion(ctx, db.VersionWrite{
		ArticleID: e.article.ID,
		Source:    source,
		UserID:    e.userID,
		Kind:      db.LogSource,
		Comment:   comment,
		At:        e.at,
	})
	if err != nil {
		return nil, err
	}
	if err := e.handler.refreshLinks(e.req, e.site, e.article.ID, source); err != nil {
		return nil, err
	}
	return nil, e.announce(rev)
}

func (e *editor) retag() (*refusal, error) {
	tags, ok := e.body.list("tags")
	if !ok {
		return nil, nil
	}
	if !e.may(perms.TagArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	groups, err := e.handler.requiredTags(e.req.Context(), e.site.ID, e.article.Category, e.subject)
	if err != nil {
		return nil, err
	}
	if bad := missingTagsRefusal(groups, tags); bad != nil {
		return bad, nil
	}
	allow, err := e.mayCreateTags()
	if err != nil {
		return nil, err
	}
	rev, _, err := e.handler.deps.DB.SetArticleTags(e.req.Context(), siteID(e.req.Context()), e.article.ID, tags, allow, e.userID, e.at)
	var unknown *db.UnknownTagsError
	if errors.As(err, &unknown) {
		return &refusal{key: "api-tags-unknown", status: http.StatusBadRequest, args: []any{"tags", strings.Join(unknown.Names, " ")}}, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, e.announce(rev)
}

func (e *editor) mayCreateTags() (bool, error) {
	return e.handler.tagsCreatable(e.req.Context(), e.site.ID, e.article.Category)
}

func (e *editor) reparent() (*refusal, error) {
	if !e.body.has("parent") {
		return nil, nil
	}
	if !e.may(perms.EditArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	ctx := e.req.Context()

	wanted, _ := e.body.text("parent")
	var parentID *int64
	if wanted != "" {
		parent, err := e.handler.deps.DB.ArticleByName(ctx, siteID(ctx), wikidot.Normalize(wanted))
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		if parent != nil {
			parentID = &parent.ID
		}
	}
	if samePointer(e.article.ParentID, parentID) {
		return nil, nil
	}

	previous, err := e.parentName(e.article.ParentID)
	if err != nil {
		return nil, err
	}
	meta, err := json.Marshal(map[string]any{
		"parent": nullable(wanted), "prev_parent": nullable(previous),
		"parent_id": parentID, "prev_parent_id": e.article.ParentID,
	})
	if err != nil {
		return nil, err
	}
	rev, err := e.handler.deps.DB.SetArticleParent(ctx, e.article.ID, parentID, e.userID, string(meta), e.at)
	if err != nil {
		return nil, err
	}
	if err := e.announce(rev); err != nil {
		return nil, err
	}
	e.article.ParentID = parentID
	return nil, nil
}

func (e *editor) parentName(id *int64) (string, error) {
	return e.handler.parentName(e.req.Context(), id)
}

func (h *Articles) parentName(ctx context.Context, id *int64) (string, error) {
	if id == nil {
		return "", nil
	}
	parent, err := h.deps.DB.ArticleByID(ctx, siteID(ctx), *id)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return parent.FullName(), nil
}

func (e *editor) relock() (*refusal, error) {
	locked, ok := e.body.flag("locked")
	if !ok || locked == e.article.Locked {
		return nil, nil
	}
	if !e.may(perms.LockArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	if err := e.handler.deps.DB.SetArticleLock(e.req.Context(), e.article.ID, locked); err != nil {
		return nil, err
	}
	e.article.Locked = locked
	return nil, nil
}

func (e *editor) recredit() (*refusal, error) {
	raw, ok := e.body.list("authorsIds")
	if !ok {
		return nil, nil
	}
	if !e.may(perms.EditArticles) || !e.may(perms.ManageArticleAuthors) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}

	ids := make([]int64, 0, len(raw))
	for _, one := range raw {
		if id, err := strconv.ParseInt(one, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	rev, _, err := e.handler.deps.DB.SetArticleAuthors(e.req.Context(), e.article.ID, ids, e.userID, e.at)
	if err != nil {
		return nil, err
	}
	return nil, e.announce(rev)
}

// Tags are read back after the save's own tag change, so a field that a new
// tag brings in can be filled in the same save.
func (e *editor) refield() (*refusal, error) {
	raw, ok := e.body["fields"]
	if !ok {
		return nil, nil
	}
	var sent map[string]string
	if json.Unmarshal(raw, &sent) != nil {
		return ptr(refuse("api-bad-json", http.StatusBadRequest)), nil
	}
	if len(sent) == 0 {
		return nil, nil
	}
	if !e.may(perms.EditArticles) {
		return ptr(refuse("api-forbidden", http.StatusForbidden)), nil
	}
	tags, err := e.handler.deps.DB.ArticleTags(e.req.Context(), e.article.ID)
	if err != nil {
		return nil, err
	}
	rev, err := e.handler.writePageFields(e.req, e.article, tags, lowerKeys(sent), e.userID, e.at)
	if err != nil || rev == nil {
		return nil, err
	}
	return nil, e.announce(*rev)
}

func (e *editor) announce(rev db.Revision) error {
	return e.handler.notifyRevision(e.req, e.article, rev)
}

func (e *editor) answer() (string, int, error) {
	ctx := e.req.Context()
	article, err := e.handler.deps.DB.ArticleByID(ctx, siteID(ctx), e.article.ID)
	if err != nil {
		return "", 0, err
	}
	source, err := e.handler.latestSource(ctx, article.ID)
	if err != nil {
		return "", 0, err
	}
	if source != nil {
		if err := e.reindex(article, *source); err != nil {
			return "", 0, err
		}
	}

	var extra []wikijson.Field
	if e.merged != nil {
		extra = append(extra, wikijson.Field{Key: "mergedWith", Value: e.mergedWith})
	}
	body, err := e.handler.articleJSON(e.req, article, source, extra...)
	if err != nil {
		return "", 0, err
	}
	return body, http.StatusOK, nil
}

// A source the engine cannot read still has to be searchable, so the raw text
// stands in for the rendering.
func (e *editor) reindex(article *db.Article, source string) error {
	if source == "" {
		return nil
	}
	indexed := article.Title + "\n\n" + source
	plaintext := indexed
	if text, err := e.handler.renderText(e.req, e.site, article, source); err == nil {
		plaintext = article.Title + "\n\n" + text
	}
	return e.handler.deps.DB.UpdateSearchIndex(e.req.Context(), article.ID, indexed, plaintext)
}

func samePointer(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (h *Articles) renderText(r *http.Request, current *db.Site, article *db.Article, source string) (string, error) {
	env := h.env(r, current, nil)
	info, err := env.PageInfo(article)
	if err != nil {
		return "", err
	}
	result, err := env.Text(source, info, env.Callbacks(nil, nil), renderer.ModeSystem)
	if err != nil {
		return "", err
	}
	return result.Body, nil
}

func (h *Articles) articleJSON(r *http.Request, article *db.Article, source *string, extra ...wikijson.Field) (string, error) {
	ctx := r.Context()
	tags, err := h.deps.DB.ArticleTags(ctx, article.ID)
	if err != nil {
		return "", err
	}
	for i := range tags {
		tags[i] = strings.ToLower(tags[i])
	}
	slices.Sort(tags)
	authors, err := h.deps.DB.ArticleAuthors(ctx, article.ID)
	if err != nil {
		return "", err
	}

	rendered := make(wikijson.Array, 0, len(authors))
	for i := range authors {
		one, err := repo.UserJSON(ctx, h.deps.DB, &authors[i])
		if err != nil {
			return "", err
		}
		rendered = append(rendered, one)
	}
	if len(rendered) == 0 {
		nobody, err := repo.UserJSON(ctx, h.deps.DB, nil)
		if err != nil {
			return "", err
		}
		rendered = append(rendered, nobody)
	}

	parent := ""
	if article.ParentID != nil {
		if found, err := h.deps.DB.ArticleByID(ctx, siteID(ctx), *article.ParentID); err == nil {
			parent = found.FullName()
		} else if !errors.Is(err, db.ErrNotFound) {
			return "", err
		}
	}

	revision, err := h.deps.DB.LatestRevNumber(ctx, article.ID)
	if err != nil {
		return "", err
	}
	return wikijson.Marshal(append(wikijson.Object{
		{Key: "uid", Value: article.ID},
		{Key: "pageId", Value: article.FullName()},
		{Key: "title", Value: article.Title},
		{Key: "source", Value: textOrNil(source)},
		{Key: "tags", Value: tags},
		{Key: "author", Value: rendered[0]},
		{Key: "authors", Value: rendered},
		{Key: "parent", Value: nullable(parent)},
		{Key: "locked", Value: article.Locked},
		{Key: "revision", Value: revision},
	}, extra...))
}
