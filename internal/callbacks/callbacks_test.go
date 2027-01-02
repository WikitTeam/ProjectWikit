package callbacks

import (
	"errors"
	"strings"
	"testing"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
)

type fakeRepo struct {
	moduleErr error
	userErr   error

	moduleName  string
	moduleParam map[string]string
	includeSeen []string
	includeBody string
}

func (r *fakeRepo) RenderModule(_ *page.Context, name string, params map[string]string, body string) (string, error) {
	r.moduleName = name
	r.moduleParam = params
	if r.moduleErr != nil {
		return "", r.moduleErr
	}
	return "<div>" + name + "</div>", nil
}

func (r *fakeRepo) RenderUser(username string, avatar bool) (string, error) {
	if r.userErr != nil {
		return "", r.userErr
	}
	return "<span>" + username + "</span>", nil
}

func (r *fakeRepo) PageInfo(refs []string) ([]renderer.PartialPageInfo, error) {
	out := make([]renderer.PartialPageInfo, 0, len(refs))
	for _, ref := range refs {
		out = append(out, renderer.PartialPageInfo{FullName: ref, Exists: true})
	}
	return out, nil
}

func (r *fakeRepo) PageImages(string) ([]string, error) { return nil, nil }

func (r *fakeRepo) IncludeSources(refs []string) ([]renderer.FetchedPage, error) {
	r.includeSeen = refs
	out := make([]renderer.FetchedPage, 0, len(refs))
	for _, ref := range refs {
		body := r.includeBody
		if body == "" {
			body = "内容"
		}
		out = append(out, renderer.FetchedPage{FullName: ref, Content: &body})
	}
	return out, nil
}

func message(t *testing.T, id string, args ...any) string {
	t.Helper()
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatalf("i18n.Load() err = %v, want nil", err)
	}
	return bundle.Localizer(i18n.DefaultLanguage).T(id, args...)
}

func newCallbacks(t *testing.T, repo Repository) *Callbacks {
	t.Helper()
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatalf("i18n.Load() err = %v, want nil", err)
	}
	return New(bundle.Localizer(i18n.DefaultLanguage), repo)
}

func TestModuleHasBody(t *testing.T) {
	c := newCallbacks(t, nil)
	tests := []struct {
		name string
		want bool
	}{
		{"css", true},
		{"CSS", true},
		{"rate", false},
		{"interwiki", false},
		{"nosuchmodule", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.ModuleHasBody(tt.name)
			if err != nil {
				t.Fatalf("ModuleHasBody(%q) err = %v, want nil", tt.name, err)
			}
			if got != tt.want {
				t.Errorf("ModuleHasBody(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestModuleIsInline(t *testing.T) {
	c := newCallbacks(t, nil)
	tests := []struct {
		name string
		want bool
	}{
		{"css", false},
		{"listpages", false},
		{"nosuchmodule", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.ModuleIsInline(tt.name)
			if err != nil {
				t.Fatalf("ModuleIsInline(%q) err = %v, want nil", tt.name, err)
			}
			if got != tt.want {
				t.Errorf("ModuleIsInline(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestRenderModuleLowercasesParamKeys(t *testing.T) {
	repo := &fakeRepo{}
	c := newCallbacks(t, repo)

	if _, err := c.RenderModule("Rate", map[string]string{"ShowVotes": "yes"}, ""); err != nil {
		t.Fatalf("RenderModule() err = %v, want nil", err)
	}
	if repo.moduleName != "Rate" {
		t.Errorf("moduleName = %q, want %q", repo.moduleName, "Rate")
	}
	if _, ok := repo.moduleParam["showvotes"]; !ok {
		t.Errorf("params = %v, want key %q", repo.moduleParam, "showvotes")
	}
}

func TestRenderModuleTurnsModuleErrorIntoErrorBlock(t *testing.T) {
	repo := &fakeRepo{moduleErr: &ModuleError{Message: `坏了 <b>&`}}
	c := newCallbacks(t, repo)

	got, err := c.RenderModule("rate", nil, "")
	if err != nil {
		t.Fatalf("RenderModule() err = %v, want nil", err)
	}
	want := `<div class="error-block"><p>坏了 &lt;b&gt;&amp;</p></div>`
	if got != want {
		t.Errorf("RenderModule() = %q, want %q", got, want)
	}
}

func TestRenderModulePropagatesOtherErrors(t *testing.T) {
	boom := errors.New("boom")
	c := newCallbacks(t, &fakeRepo{moduleErr: boom})

	if _, err := c.RenderModule("rate", nil, ""); !errors.Is(err, boom) {
		t.Errorf("RenderModule() err = %v, want %v", err, boom)
	}
}

func TestRenderUserNotFound(t *testing.T) {
	c := newCallbacks(t, &fakeRepo{userErr: ErrUserNotFound})

	got, err := c.RenderUser("kaku<shi", false)
	if err != nil {
		t.Fatalf("RenderUser() err = %v, want nil", err)
	}
	want := `<span class="error-inline">` + message(t, "user-not-found", "name", "kaku&lt;shi") + `</span>`
	if got != want {
		t.Errorf("RenderUser() = %q, want %q", got, want)
	}
}

func TestGetI18nMessage(t *testing.T) {
	c := newCallbacks(t, nil)
	tests := []struct {
		id   string
		want string
	}{
		{"toc-open", message(t, "toc-open")},
		{"toc-open", message(t, "toc-open")},
		{"no-such-message", ""},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			got, err := c.GetI18nMessage(tt.id)
			if err != nil {
				t.Fatalf("GetI18nMessage(%q) err = %v, want nil", tt.id, err)
			}
			if got != tt.want {
				t.Errorf("GetI18nMessage(%q) = %q, want %q", tt.id, got, tt.want)
			}
		})
	}
}

func TestGetHTMLInjectedCodeCarriesTheAPIBridge(t *testing.T) {
	c := newCallbacks(t, nil)

	got, err := c.GetHTMLInjectedCode("abc-12")
	if err != nil {
		t.Fatalf("GetHTMLInjectedCode() err = %v, want nil", err)
	}
	if !strings.Contains(got, "const api = new Proxy") {
		t.Errorf("GetHTMLInjectedCode() has no %q", "const api = new Proxy")
	}
}

func TestNormalizePageName(t *testing.T) {
	c := newCallbacks(t, nil)
	got, err := c.NormalizePageName("SCP 173")
	if err != nil {
		t.Fatalf("NormalizePageName() err = %v, want nil", err)
	}
	if got != "scp-173" {
		t.Errorf("NormalizePageName(%q) = %q, want %q", "SCP 173", got, "scp-173")
	}
}

func TestNoSuchIncludeReportsMissing(t *testing.T) {
	c := newCallbacks(t, &fakeRepo{})

	got, err := c.NoSuchInclude("scp-173")
	if err != nil {
		t.Fatalf("NoSuchInclude() err = %v, want nil", err)
	}
	want := "[[div class=\"error-block\"]]\n" + message(t, "include-missing", "name", "scp-173") +
		` ([[a href="/scp-173/edit/true" target="_blank"]]` + message(t, "include-create") + "[[/a]])\n[[/div]]"
	if got != want {
		t.Errorf("NoSuchInclude() = %q, want %q", got, want)
	}
}

func TestRepositoryBoundCallbacksFailWithoutRepository(t *testing.T) {
	c := newCallbacks(t, nil)

	if _, err := c.RenderModule("rate", nil, ""); !errors.Is(err, ErrNoRepository) {
		t.Errorf("RenderModule() err = %v, want ErrNoRepository", err)
	}
	if _, err := c.RenderUser("kakushi", false); !errors.Is(err, ErrNoRepository) {
		t.Errorf("RenderUser() err = %v, want ErrNoRepository", err)
	}
	if _, err := c.GetPageInfo([]string{"a"}); !errors.Is(err, ErrNoRepository) {
		t.Errorf("GetPageInfo() err = %v, want ErrNoRepository", err)
	}
	if _, err := c.IncludePages([]string{"a"}); !errors.Is(err, ErrNoRepository) {
		t.Errorf("IncludePages() err = %v, want ErrNoRepository", err)
	}
}

func TestPureCallbacksWorkWithoutRepository(t *testing.T) {
	c := newCallbacks(t, nil)

	if _, err := c.ModuleHasBody("css"); err != nil {
		t.Errorf("ModuleHasBody() err = %v, want nil", err)
	}
	if _, err := c.GetI18nMessage("toc-open"); err != nil {
		t.Errorf("GetI18nMessage() err = %v, want nil", err)
	}
	if _, err := c.GetHTMLInjectedCode("x"); err != nil {
		t.Errorf("GetHTMLInjectedCode() err = %v, want nil", err)
	}
	if _, err := c.NormalizePageName("x"); err != nil {
		t.Errorf("NormalizePageName() err = %v, want nil", err)
	}
	if _, err := c.NoSuchInclude("x"); err != nil {
		t.Errorf("NoSuchInclude() err = %v, want nil", err)
	}
}

func TestIncludePagesSubstitutesThisVars(t *testing.T) {
	repo := &fakeRepo{includeBody: "before %%this|title%% after"}
	c := newCallbacks(t, repo)
	c.SetPageVars(page.NewVars(&db.Article{Title: "Host Title"}, nil, nil, nil))

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "before Host Title after"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesWithoutPageVarsKeepsThisVars(t *testing.T) {
	repo := &fakeRepo{includeBody: "before %%this|title%% after"}
	c := newCallbacks(t, repo)

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "before %%this|title%% after"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesOfATemplatedPageSubstitutesPageVars(t *testing.T) {
	repo := &fakeRepo{includeBody: "title=%%title%%"}
	c := newCallbacks(t, repo)
	c.SetPageVars(page.NewVars(&db.Article{Title: "Host Title"}, nil, nil, nil))
	c.SetTemplateIncludes([]string{"component:box"})

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "title=Host Title"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesOfATemplatedPageLeavesModuleBodies(t *testing.T) {
	repo := &fakeRepo{includeBody: "[[module ListPages]]\n%%title%%\n[[/module]]"}
	c := newCallbacks(t, repo)
	c.SetPageVars(page.NewVars(&db.Article{Title: "Host Title"}, nil, nil, nil))
	c.SetTemplateIncludes([]string{"component:box"})

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "[[module ListPages]]\n%%title%%\n[[/module]]"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesOfATemplatedPageKeepsPageVarsOfOtherIncludes(t *testing.T) {
	repo := &fakeRepo{includeBody: "title=%%title%%"}
	c := newCallbacks(t, repo)
	c.SetPageVars(page.NewVars(&db.Article{Title: "Host Title"}, nil, nil, nil))
	c.SetTemplateIncludes([]string{"component:other"})

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "title=%%title%%"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesOfAPlainPageKeepsPageVars(t *testing.T) {
	repo := &fakeRepo{includeBody: "title=%%title%%"}
	c := newCallbacks(t, repo)
	c.SetPageVars(page.NewVars(&db.Article{Title: "Host Title"}, nil, nil, nil))

	got, err := c.IncludePages([]string{"component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if want := "title=%%title%%"; *got[0].Content != want {
		t.Errorf("Content = %q, want %q", *got[0].Content, want)
	}
}

func TestIncludePagesTakesARefNamingThisWikiAsLocal(t *testing.T) {
	repo := &fakeRepo{}
	c := newCallbacks(t, repo)
	c.SetSite("lostmedia")

	got, err := c.IncludePages([]string{":lostmedia:component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if len(repo.includeSeen) != 1 {
		t.Fatalf("len(refs reaching the repository) = %d, want 1", len(repo.includeSeen))
	}
	if repo.includeSeen[0] != "component:box" {
		t.Errorf("ref reaching the repository = %q, want %q", repo.includeSeen[0], "component:box")
	}
	if len(got) != 1 {
		t.Fatalf("len(IncludePages()) = %d, want 1", len(got))
	}
	if got[0].FullName != ":lostmedia:component:box" {
		t.Errorf("FullName going back = %q, want %q", got[0].FullName, ":lostmedia:component:box")
	}
}

func TestNoSuchIncludeTakesARefNamingThisWikiAsLocal(t *testing.T) {
	c := newCallbacks(t, &fakeRepo{})
	c.SetSite("lostmedia")

	got, err := c.NoSuchInclude(":lostmedia:missing")
	if err != nil {
		t.Fatalf("NoSuchInclude() err = %v, want nil", err)
	}
	want := "[[div class=\"error-block\"]]\n" + message(t, "include-missing", "name", "missing") +
		` ([[a href="/missing/edit/true" target="_blank"]]` + message(t, "include-create") + "[[/a]])\n[[/div]]"
	if got != want {
		t.Errorf("NoSuchInclude() = %q, want %q", got, want)
	}
}

func TestIncludePagesHandsAnOffSiteRefToTheRepository(t *testing.T) {
	repo := &fakeRepo{}
	c := newCallbacks(t, repo)

	got, err := c.IncludePages([]string{":other:component:box", "component:box"})
	if err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if len(repo.includeSeen) != 2 {
		t.Fatalf("len(refs reaching the repository) = %d, want 2", len(repo.includeSeen))
	}
	if repo.includeSeen[0] != ":other:component:box" {
		t.Errorf("ref reaching the repository = %q, want %q", repo.includeSeen[0], ":other:component:box")
	}
	if repo.includeSeen[1] != "component:box" {
		t.Errorf("ref reaching the repository = %q, want %q", repo.includeSeen[1], "component:box")
	}
	if len(got) != 2 {
		t.Errorf("len(IncludePages()) = %d, want 2", len(got))
	}
}

func TestIncludePagesStripsThisSiteFromARef(t *testing.T) {
	repo := &fakeRepo{}
	c := newCallbacks(t, repo)
	c.SetSite("wikit")

	if _, err := c.IncludePages([]string{":wikit:component:box"}); err != nil {
		t.Fatalf("IncludePages() err = %v, want nil", err)
	}
	if len(repo.includeSeen) != 1 {
		t.Fatalf("len(refs reaching the repository) = %d, want 1", len(repo.includeSeen))
	}
	if repo.includeSeen[0] != "component:box" {
		t.Errorf("ref reaching the repository = %q, want %q", repo.includeSeen[0], "component:box")
	}
}

func TestNoSuchIncludeReportsAnOffSiteRef(t *testing.T) {
	c := newCallbacks(t, &fakeRepo{})

	got, err := c.NoSuchInclude(":other:component:box")
	if err != nil {
		t.Fatalf("NoSuchInclude() err = %v, want nil", err)
	}
	want := "[[div class=\"error-block\"]]\n" + message(t, "include-off-site", "name", ":other:component:box") + "\n[[/div]]"
	if got != want {
		t.Errorf("NoSuchInclude() = %q, want %q", got, want)
	}
}
