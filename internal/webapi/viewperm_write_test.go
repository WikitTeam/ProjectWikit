package webapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
	"github.com/WikitTeam/ProjectWikit/internal/site"
)

var (
	includeTag = regexp.MustCompile(`\[\[include ([^\]\s]+)\]\]`)
	titleLink  = regexp.MustCompile(`\[\[\[([^|\]]+)\|\]\]\]`)
)

type echoEngine struct{}

func (echoEngine) RenderHTML(_ context.Context, source string, _ renderer.PageInfo, cb renderer.Callbacks, _ renderer.Mode) (renderer.Result, error) {
	out := source
	for _, m := range includeTag.FindAllStringSubmatch(source, -1) {
		pages, err := cb.IncludePages([]renderer.IncludeRef{{FullName: m[1]}})
		if err != nil {
			return renderer.Result{}, err
		}
		for _, p := range pages {
			if p.Content != nil {
				out += "\n[included " + p.FullName + "]" + *p.Content
			}
		}
	}
	for _, m := range titleLink.FindAllStringSubmatch(source, -1) {
		infos, err := cb.GetPageInfo([]string{m[1]})
		if err != nil {
			return renderer.Result{}, err
		}
		for _, info := range infos {
			if info.Title != nil {
				out += "\n[title " + info.FullName + "]" + *info.Title
			}
		}
	}
	return renderer.Result{Body: out}, nil
}

func (e echoEngine) RenderText(ctx context.Context, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	return e.RenderHTML(ctx, source, info, cb, mode)
}

func (echoEngine) CollectBacklinks(context.Context, string, renderer.PageInfo, renderer.Callbacks, renderer.Mode) (renderer.Result, error) {
	return renderer.Result{}, nil
}

func (echoEngine) CollectCodeAndHTML(context.Context, string, renderer.PageInfo, renderer.Callbacks, renderer.Mode) (renderer.Parts, error) {
	return renderer.Parts{}, nil
}

type restricted struct {
	conn     *db.DB
	site     *db.Site
	deps     Deps
	category string
	secret   string
	template string
	public   string
	pub      string
}

func restrictedFixture(t *testing.T) *restricted {
	t.Helper()
	dsn := os.Getenv(db.EnvWriteDSN)
	if dsn == "" {
		t.Skipf("%s not set, skipping the write test", db.EnvWriteDSN)
	}
	ctx := context.Background()
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("db.Open() err = %v, want nil", err)
	}
	t.Cleanup(conn.Close)
	current, err := conn.SiteByHosts(ctx, []string{"localhost"})
	if err != nil {
		t.Fatalf("SiteByHosts(localhost) err = %v, want nil", err)
	}
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatalf("i18n.Load() err = %v, want nil", err)
	}

	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	f := &restricted{
		conn:     conn,
		site:     current,
		deps:     Deps{DB: conn, Engine: echoEngine{}, Bundle: bundle},
		category: "sec" + suffix,
		secret:   "SECRET-" + suffix,
		template: "TEMPLATE-" + suffix,
		public:   "PUBLIC-" + suffix,
		pub:      "pub" + suffix,
	}

	if err := conn.SaveCategory(ctx, current.ID, db.CategoryRow{Name: f.category, IsIndexed: true}); err != nil {
		t.Fatalf("SaveCategory(%q) err = %v, want nil", f.category, err)
	}
	var categoryID int64
	rows, err := conn.AdminCategories(ctx, current.ID)
	if err != nil {
		t.Fatalf("AdminCategories() err = %v, want nil", err)
	}
	for _, row := range rows {
		if row.Name == f.category {
			categoryID = row.ID
		}
	}
	if categoryID == 0 {
		t.Fatalf("AdminCategories() lacks %q", f.category)
	}
	t.Cleanup(func() {
		if err := conn.DeleteCategory(context.Background(), current.ID, categoryID); err != nil {
			t.Errorf("DeleteCategory(%d) err = %v, want nil", categoryID, err)
		}
	})
	roles, err := conn.RoleIDsBySlug(ctx, current.ID, []string{"everyone", "registered"})
	if err != nil {
		t.Fatalf("RoleIDsBySlug() err = %v, want nil", err)
	}
	var overrides []db.CategoryOverride
	for _, id := range roles {
		overrides = append(overrides, db.CategoryOverride{RoleID: id, Deny: []string{perms.ViewArticles}})
	}
	if err := conn.SaveCategoryOverrides(ctx, categoryID, overrides); err != nil {
		t.Fatalf("SaveCategoryOverrides() err = %v, want nil", err)
	}

	f.page(t, f.category, "classified", f.secret)
	f.page(t, f.category, "_template", f.template+"\n%%content%%")
	f.page(t, db.DefaultCategory, f.pub, f.public)
	return f
}

func (f *restricted) page(t *testing.T, category, name, source string) {
	t.Helper()
	ctx := context.Background()
	id, err := f.conn.CreateArticle(ctx, f.site.ID, category, name, strings.ToUpper(source), nil, time.Now())
	if err != nil {
		t.Fatalf("CreateArticle(%s:%s) err = %v, want nil", category, name, err)
	}
	t.Cleanup(func() {
		if err := f.conn.DeleteArticle(context.Background(), f.site.ID, id, category+":"+name); err != nil {
			t.Errorf("DeleteArticle(%s:%s) err = %v, want nil", category, name, err)
		}
	})
	if _, err := f.conn.CreateArticleVersion(ctx, db.VersionWrite{ArticleID: id, Source: source, Kind: db.LogNew, At: time.Now()}); err != nil {
		t.Fatalf("CreateArticleVersion(%s:%s) err = %v, want nil", category, name, err)
	}
}

func (f *restricted) post(t *testing.T, h http.Handler, path string, user *db.User, body any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal() err = %v, want nil", err)
	}
	ctx := csrf.Exempt(site.WithSite(context.Background(), f.site))
	if user != nil {
		ctx = auth.NewContext(ctx, user)
	}
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func superuser() *db.User {
	return &db.User{ID: -1, Username: "probe", IsActive: true, IsSuperuser: true}
}

func (f *restricted) secretName() string { return f.category + ":classified" }

func TestPreviewRefusesHiddenCategory(t *testing.T) {
	f := restrictedFixture(t)
	h := NewPreview(f.deps)
	source := "%%this|title%% %%this|content{1}%% %%this|preview(100)%%"

	tests := []struct {
		name   string
		user   *db.User
		pageID string
		status int
	}{
		{"anonymous on a hidden page", nil, f.secretName(), http.StatusForbidden},
		{"anonymous on a missing page in a hidden category", nil, f.category + ":nope", http.StatusForbidden},
		{"anonymous on a hidden page in other case", nil, strings.ToUpper(f.secretName()), http.StatusForbidden},
		{"anonymous on a public page", nil, f.pub, http.StatusOK},
		{"superuser on a hidden page", superuser(), f.secretName(), http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := f.post(t, h, PreviewPath, tt.user, map[string]string{"pageId": tt.pageID, "title": "", "source": source})
			if status != tt.status {
				t.Errorf("POST %s pageId=%q status = %d, want %d", PreviewPath, tt.pageID, status, tt.status)
			}
			if tt.status == http.StatusForbidden && (strings.Contains(body, f.secret) || strings.Contains(body, f.template)) {
				t.Errorf("POST %s pageId=%q body = %q, want no hidden text", PreviewPath, tt.pageID, body)
			}
		})
	}

	_, body := f.post(t, h, PreviewPath, superuser(), map[string]string{"pageId": f.secretName(), "title": "", "source": source})
	if !strings.Contains(body, f.secret) {
		t.Errorf("POST %s as superuser body = %q, want substring %q", PreviewPath, body, f.secret)
	}
}

func TestPreviewIncludeHonoursViewer(t *testing.T) {
	f := restrictedFixture(t)
	h := NewPreview(f.deps)

	tests := []struct {
		name   string
		user   *db.User
		pageID string
		want   bool
	}{
		{"anonymous from a public page", nil, f.pub, false},
		{"anonymous from a missing page", nil, "nope-" + f.pub, false},
		{"superuser from a public page", superuser(), f.pub, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := f.post(t, h, PreviewPath, tt.user,
				map[string]string{"pageId": tt.pageID, "title": "", "source": "[[include " + f.secretName() + "]] [[[" + f.secretName() + "|]]]"})
			if status != http.StatusOK {
				t.Fatalf("POST %s status = %d, want %d", PreviewPath, status, http.StatusOK)
			}
			if got := strings.Contains(body, f.secret); got != tt.want {
				t.Errorf("POST %s body contains %q = %v, want %v", PreviewPath, f.secret, got, tt.want)
			}
			if got := strings.Contains(body, strings.ToUpper(f.secret)); got != tt.want {
				t.Errorf("POST %s body contains title %q = %v, want %v", PreviewPath, strings.ToUpper(f.secret), got, tt.want)
			}
		})
	}

	status, body := f.post(t, h, PreviewPath, nil,
		map[string]string{"pageId": f.pub, "title": "", "source": "[[include " + f.pub + "]]"})
	if status != http.StatusOK || !strings.Contains(body, "[included") {
		t.Errorf("POST %s include of a public page = %d %q, want %d with the page", PreviewPath, status, body, http.StatusOK)
	}
}

func TestModulesRefuseHiddenCategory(t *testing.T) {
	f := restrictedFixture(t)
	h := New(f.deps, http.NotFoundHandler())
	content := "%%this|title%% %%this|content{1}%%"

	tests := []struct {
		name   string
		user   *db.User
		pageID string
		status int
	}{
		{"anonymous on a hidden page", nil, f.secretName(), http.StatusForbidden},
		{"anonymous on a missing page in a hidden category", nil, f.category + ":nope", http.StatusForbidden},
		{"anonymous on a public page", nil, f.pub, http.StatusOK},
		{"superuser on a hidden page", superuser(), f.secretName(), http.StatusOK},
	}
	for _, module := range []string{"countpages", "listpages"} {
		for _, tt := range tests {
			t.Run(module+" "+tt.name, func(t *testing.T) {
				status, body := f.post(t, h, ModulesPath, tt.user, map[string]any{
					"module": module, "method": "render", "pageId": tt.pageID,
					"params": map[string]string{"fullname": f.pub, "separate": "no"}, "content": content,
				})
				if status != tt.status {
					t.Errorf("POST %s %s pageId=%q status = %d, want %d", ModulesPath, module, tt.pageID, status, tt.status)
				}
				if tt.status == http.StatusForbidden && strings.Contains(body, f.secret) {
					t.Errorf("POST %s %s pageId=%q body = %q, want no hidden text", ModulesPath, module, tt.pageID, body)
				}
			})
		}
	}
}

func TestModulesIncludeHonoursViewer(t *testing.T) {
	f := restrictedFixture(t)
	h := New(f.deps, http.NotFoundHandler())

	for _, tt := range []struct {
		name string
		user *db.User
		want bool
	}{
		{"anonymous", nil, false},
		{"superuser", superuser(), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, body := f.post(t, h, ModulesPath, tt.user, map[string]any{
				"module": "listpages", "method": "render",
				"params": map[string]string{"fullname": f.pub}, "content": "[[include " + f.secretName() + "]]",
			})
			if status != http.StatusOK {
				t.Fatalf("POST %s status = %d, want %d", ModulesPath, status, http.StatusOK)
			}
			if got := strings.Contains(body, f.secret); got != tt.want {
				t.Errorf("POST %s body contains %q = %v, want %v", ModulesPath, f.secret, got, tt.want)
			}
		})
	}
}
