package callbacks

import (
	"context"
	"strings"
	"testing"

	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
)

type siteRepo struct {
	existing map[string]bool
}

func (r siteRepo) RenderModule(_ *page.Context, name string, params map[string]string, body string) (string, error) {
	return `<div class="module">` + name + "|" + body + `</div>`, nil
}

func (r siteRepo) RenderUser(username string, avatar bool) (string, error) {
	if username != "kakushi" {
		return "", ErrUserNotFound
	}
	return `<span class="user">kakushi</span>`, nil
}

func (r siteRepo) PageInfo(refs []string) ([]renderer.PartialPageInfo, error) {
	var out []renderer.PartialPageInfo
	for _, ref := range refs {
		if r.existing[ref] {
			title := ref
			out = append(out, renderer.PartialPageInfo{FullName: ref, Exists: true, Title: &title})
		}
	}
	return out, nil
}

func (r siteRepo) PageImages(string) ([]string, error) { return nil, nil }

func (r siteRepo) IncludeSources(refs []string) ([]renderer.FetchedPage, error) {
	out := make([]renderer.FetchedPage, 0, len(refs))
	for _, ref := range refs {
		page := renderer.FetchedPage{FullName: ref}
		if r.existing[ref] {
			body := "**被包含的内容**"
			page.Content = &body
		}
		out = append(out, page)
	}
	return out, nil
}

func renderWith(t *testing.T, source string) string {
	t.Helper()
	r := renderer.Wikitm{}

	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatalf("i18n.Load() err = %v, want nil", err)
	}
	cb := New(bundle.Localizer(i18n.DefaultLanguage), siteRepo{existing: map[string]bool{"exists": true}})

	info := renderer.PageInfo{Page: "173", Category: "scp", Domain: "example.org"}
	got, err := r.RenderHTML(context.Background(), source, info, cb, renderer.ModeArticle)
	if err != nil {
		t.Fatalf("RenderHTML(%q) err = %v, want nil", source, err)
	}
	return got.Body
}

func TestRealRenderUsesCallbacks(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"module", "[[module Rate]]", `<div class="module">Rate|</div>`},
		{"module with a body", "[[module CSS]]div{}[[/module]]", `<div class="module">CSS|div{}</div>`},
		{"red link", "[[[missing|红]]]", `class="newpage"`},
		{"existing link is not a red link", "[[[exists|蓝]]]", `href="/exists"`},
		{"user", "[[user kakushi]]", `<span class="user">kakushi</span>`},
		{"user not found", "[[user nobody]]", message(t, "user-not-found", "name", "nobody")},
		{"include miss", "[[include :other:page]]", strings.SplitN(message(t, "include-off-site", "name", ":other:page"), `"`, 2)[0]},
		{"include hit", "[[include exists]]", "<strong>被包含的内容</strong>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderWith(t, tt.source)
			if !strings.Contains(got, tt.want) {
				t.Errorf("RenderHTML(%q) = %q, want substring %q", tt.source, got, tt.want)
			}
		})
	}
}

func TestRealRenderUsesI18nCatalog(t *testing.T) {
	got := renderWith(t, "正文[[footnote]]脚注内容[[/footnote]]")
	want := message(t, "footnote-block-title")
	if !strings.Contains(got, want) {
		t.Errorf("RenderHTML() = %q, want substring %q", got, want)
	}
}
