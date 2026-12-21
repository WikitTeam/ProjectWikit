package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/webapi"
)

const pageSlug = "pages"

const (
	pageActionDelete = "delete"
	pageActionRevert = "revert"
	pageActionRename = "rename"
	pageActionIndex  = "index"
	pageActionHide   = "noindex"
	pageActionLock   = "lock"
	pageActionUnlock = "unlock"
)

func init() {
	register(screen{slug: pageSlug, label: "admin.pages", need: perms.ManagePages, serve: (*Handler).pages})
}

func (h *Handler) pages(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix+pageSlug), "/")
	if rest == "" {
		if r.Method == http.MethodPost {
			return h.pageBatch(w, r, loc)
		}
		return h.pageList(w, r, loc, "")
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		notFound(w)
		return nil
	}
	if r.Method == http.MethodPost {
		return h.savePage(w, r, loc, id)
	}
	return h.pageForm(w, r, loc, id, "")
}

func (h *Handler) pageList(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, problem string) error {
	ctx := r.Context()
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	category := r.URL.Query().Get("c")
	page := atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	var tag *db.TagRow
	if wanted := atoi(r.URL.Query().Get("tag")); wanted > 0 {
		one, err := h.deps.DB.AdminTag(ctx, siteID(ctx), int64(wanted))
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if err == nil {
			tag = &one
		}
	}
	var tagID int64
	if tag != nil {
		tagID = tag.ID
	}
	hidden, err := repo.HiddenCategories(ctx, h.deps.DB, auth.FromContext(ctx))
	if err != nil {
		return err
	}
	found, total, err := h.deps.DB.AdminPages(ctx, siteID(ctx), query, category, tagID, hidden, perPage, (page-1)*perPage)
	if err != nil {
		return err
	}
	categories, err := h.deps.DB.AdminPageCategories(ctx, siteID(ctx), hidden)
	if err != nil {
		return err
	}
	return h.page(w, r, loc, loc.T("admin.pages"), "page_list.html", map[string]any{
		"Pages":      found,
		"Categories": categories,
		"Query":      query,
		"Category":   category,
		"Tag":        tag,
		"TagID":      tagID,
		"Page":       page,
		"Pages_":     (total + perPage - 1) / perPage,
		"Total":      total,
		"Error":      problem,
		"CSRF":       csrf.Issue(w, r),
		"Action":     Prefix + pageSlug + "/",
		"Base":       Prefix + pageSlug + "/",
	})
}

func (h *Handler) pageForm(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, id int64, problem string) error {
	ctx := r.Context()
	article, err := h.visibleArticle(r, id)
	if errors.Is(err, db.ErrNotFound) {
		notFound(w)
		return nil
	}
	if err != nil {
		return err
	}
	source, err := h.deps.DB.LatestSource(ctx, id)
	if err != nil {
		return err
	}
	one := 1
	log, err := h.deps.DB.ArticleLog(ctx, id, 0, &one)
	if err != nil {
		return err
	}
	head := 0
	if len(log) > 0 {
		head = log[0].RevNumber
	}
	return h.page(w, r, loc, article.FullName(), "page_edit.html", map[string]any{
		"Article": article,
		"Full":    article.FullName(),
		"Source":  source,
		"Head":    head,
		"Error":   problem,
		"CSRF":    csrf.Issue(w, r),
		"Action":  Prefix + pageSlug + "/" + strconv.FormatInt(id, 10),
		"Back":    Prefix + pageSlug + "/",
		"Access":  h.accessHref(ctx, "?target="+url.QueryEscape(article.FullName())),
	})
}

func (h *Handler) savePage(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, id int64) error {
	if !h.verified(w, r) {
		return nil
	}
	article, err := h.visibleArticle(r, id)
	if errors.Is(err, db.ErrNotFound) {
		notFound(w)
		return nil
	}
	if err != nil {
		return err
	}

	body := map[string]any{"pageId": article.FullName()}
	if r.PostFormValue("action") == pageActionRename {
		wanted := strings.TrimSpace(r.PostFormValue("full_name"))
		if wanted == "" || wanted == article.FullName() {
			return h.pageForm(w, r, loc, id, loc.T("admin.page-no-name"))
		}
		body["pageId"] = wanted
	} else {
		source := r.PostFormValue("source")
		if strings.TrimSpace(source) == "" {
			return h.pageForm(w, r, loc, id, loc.T("admin.page-no-source"))
		}
		body["source"] = source
		body["title"] = strings.TrimSpace(r.PostFormValue("title"))
	}

	status, answer, err := h.callArticle(r, http.MethodPut, article.FullName(), "", body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return h.pageForm(w, r, loc, id, apiProblem(loc, answer))
	}
	h.noteID(r, db.AdminChanged, pageSlug, id, article.FullName())
	redirect(w, Prefix+pageSlug+"/"+strconv.FormatInt(id, 10))
	return nil
}

type batchResult struct {
	Full    string
	Problem string
}

func (h *Handler) pageBatch(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	if !h.verified(w, r) {
		return nil
	}
	action := r.PostFormValue("action")
	steps := atoi(r.PostFormValue("steps"))
	if action == pageActionRevert && steps < 1 {
		steps = 1
	}

	var picked []db.AdminPageRow
	for _, raw := range r.PostForm["id"] {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			continue
		}
		article, err := h.visibleArticle(r, id)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		picked = append(picked, db.AdminPageRow{
			ID: article.ID, Category: article.Category, Name: article.Name, Title: article.Title,
		})
	}
	if len(picked) == 0 {
		return h.pageList(w, r, loc, loc.T("admin.page-none-picked"))
	}

	// Indexing is one click away from being undone, so only the two that
	// destroy something stop to ask.
	needsConfirm := action == pageActionDelete || action == pageActionRevert
	if needsConfirm && r.PostFormValue("confirm") == "" {
		return h.page(w, r, loc, loc.T("admin.pages"), "page_confirm.html", map[string]any{
			"Picked": picked,
			"What":   action,
			"Steps":  steps,
			"CSRF":   csrf.Issue(w, r),
			"Action": Prefix + pageSlug + "/",
			"Back":   Prefix + pageSlug + "/",
		})
	}

	results := make([]batchResult, 0, len(picked))
	for _, one := range picked {
		results = append(results, batchResult{
			Full:    one.FullName(),
			Problem: h.applyOne(r, loc, one, action, steps),
		})
	}
	return h.page(w, r, loc, loc.T("admin.pages"), "page_done.html", map[string]any{
		"Results": results,
		"What":    action,
		"Back":    Prefix + pageSlug + "/",
	})
}

func (h *Handler) applyOne(r *http.Request, loc *i18n.Localizer, one db.AdminPageRow, action string, steps int) string {
	switch action {
	case pageActionDelete:
		status, answer, err := h.callArticle(r, http.MethodDelete, one.FullName(), "", nil)
		if err != nil {
			return err.Error()
		}
		if status != http.StatusOK {
			return apiProblem(loc, answer)
		}
		h.noteID(r, db.AdminDeleted, pageSlug, one.ID, one.FullName())
		return ""
	case pageActionIndex, pageActionHide:
		ctx := r.Context()
		allowed, err := h.mayOnPage(r, one.ID, perms.EditArticles)
		if err != nil {
			return err.Error()
		}
		if !allowed {
			return loc.T("api-forbidden")
		}
		if err := h.deps.DB.SetArticleIndexed(ctx, siteID(ctx), one.ID, action == pageActionIndex); err != nil {
			return err.Error()
		}
		h.noteID(r, db.AdminChanged, pageSlug, one.ID, one.FullName())
		return ""
	case pageActionLock, pageActionUnlock:
		status, answer, err := h.callArticle(r, http.MethodPut, one.FullName(), "",
			map[string]any{"pageId": one.FullName(), "locked": action == pageActionLock})
		if err != nil {
			return err.Error()
		}
		if status != http.StatusOK {
			return apiProblem(loc, answer)
		}
		h.noteID(r, db.AdminChanged, pageSlug, one.ID, one.FullName())
		return ""
	case pageActionRevert:
		target, err := h.revertTarget(r, one.ID, steps)
		if err != nil {
			return err.Error()
		}
		if target < 0 {
			return loc.T("admin.page-no-older")
		}
		status, answer, err := h.callArticle(r, http.MethodPut, one.FullName(), "log",
			map[string]any{"revNumber": target})
		if err != nil {
			return err.Error()
		}
		if status != http.StatusOK {
			return apiProblem(loc, answer)
		}
		h.noteID(r, db.AdminChanged, pageSlug, one.ID, one.FullName())
		return ""
	}
	return loc.T("admin.page-bad-action")
}

// Opening the screen does not open every page on it. A category hidden from
// this account stays hidden here too.
func (h *Handler) visibleArticle(r *http.Request, id int64) (*db.Article, error) {
	ctx := r.Context()
	article, err := h.deps.DB.ArticleByID(ctx, siteID(ctx), id)
	if err != nil {
		return nil, err
	}
	hidden, err := repo.HiddenCategories(ctx, h.deps.DB, auth.FromContext(ctx))
	if err != nil {
		return nil, err
	}
	if slices.Contains(hidden, article.Category) {
		return nil, db.ErrNotFound
	}
	return article, nil
}

func (h *Handler) mayOnPage(r *http.Request, id int64, need string) (bool, error) {
	ctx := r.Context()
	article, err := h.deps.DB.ArticleByID(ctx, siteID(ctx), id)
	if err != nil {
		return false, err
	}
	user := auth.FromContext(ctx)
	resolver := repo.NewPerms(ctx, h.deps.DB)
	subject, err := resolver.Subject(user, time.Now())
	if err != nil {
		return false, err
	}
	object, err := resolver.Article(article, user)
	if err != nil {
		return false, err
	}
	return perms.Resolve(subject, object).Has(need), nil
}

func (h *Handler) revertTarget(r *http.Request, id int64, steps int) (int, error) {
	limit := steps + 1
	log, err := h.deps.DB.ArticleLog(r.Context(), id, 0, &limit)
	if err != nil {
		return 0, err
	}
	if len(log) <= steps {
		return -1, nil
	}
	return log[steps].RevNumber, nil
}

// Driven in process because the article API is the only place that knows what
// a page write drags along. The context carries the admin into the history.
func (h *Handler) callArticle(r *http.Request, method, name, tail string, body any) (int, string, error) {
	if h.deps.Articles == nil {
		return 0, "", errors.New("admin: no article API to call")
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return 0, "", err
		}
	}
	url := webapi.ArticlesPrefix + name
	if tail != "" {
		url += "/" + tail
	}
	ctx := csrf.Exempt(r.Context())
	sub, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
	if err != nil {
		return 0, "", err
	}
	sub.Header.Set("Content-Type", "application/json")
	sub.Host = r.Host

	rec := &recorder{status: http.StatusOK}
	h.deps.Articles.ServeHTTP(rec, sub)
	return rec.status, rec.body.String(), nil
}

type recorder struct {
	status int
	body   bytes.Buffer
	header http.Header
}

func (rec *recorder) Header() http.Header {
	if rec.header == nil {
		rec.header = http.Header{}
	}
	return rec.header
}

func (rec *recorder) Write(p []byte) (int, error) { return rec.body.Write(p) }
func (rec *recorder) WriteHeader(status int)      { rec.status = status }

func apiProblem(loc *i18n.Localizer, answer string) string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(answer), &body) == nil && body.Error != "" {
		return body.Error
	}
	return loc.T("admin.page-failed")
}
