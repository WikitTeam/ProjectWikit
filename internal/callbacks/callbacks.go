package callbacks

import (
	_ "embed"
	"errors"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

//go:embed injected.js
var injectedCode string

var (
	ErrUserNotFound = errors.New("user not found")
	ErrNoRepository = errors.New("no repository configured")
)

type ModuleError struct{ Message string }

func (e *ModuleError) Error() string { return e.Message }

type Repository interface {
	RenderModule(pc *page.Context, name string, params map[string]string, body string) (string, error)
	RenderUser(username string, avatar bool) (string, error)
	PageInfo(refs []string) ([]renderer.PartialPageInfo, error)
	PageImages(fullName string) ([]string, error)

	// IncludeSources answers one page per name, in the order it was asked.
	IncludeSources(names []string) ([]renderer.FetchedPage, error)
}

type Callbacks struct {
	loc       *i18n.Localizer
	repo      Repository
	site      string
	vars      *page.Vars
	pageCtx   *page.Context
	templated map[string]bool
}

var _ renderer.Callbacks = (*Callbacks)(nil)

// SetPageVars names the page whose %%this|x%% an included page reaches. Without
// it every such name is left standing.
func (c *Callbacks) SetPageVars(vars *page.Vars) { c.vars = vars }

func (c *Callbacks) SetSite(slug string) { c.site = slug }

func (c *Callbacks) SetTemplateIncludes(names []string) {
	c.templated = make(map[string]bool, len(names))
	for _, name := range names {
		c.templated[wikidot.Normalize(name)] = true
	}
}

// SetContext hands the modules the page they are rendering into, which is what
// lets one of them redirect the whole request or set the description.
func (c *Callbacks) SetContext(pc *page.Context) { c.pageCtx = pc }

func New(loc *i18n.Localizer, repo Repository) *Callbacks {
	return &Callbacks{loc: loc, repo: repo}
}

func (c *Callbacks) ModuleHasBody(name string) (bool, error) {
	return module.HasContent(name), nil
}

func (c *Callbacks) ModuleIsInline(name string) (bool, error) {
	return module.IsInline(name), nil
}

func (c *Callbacks) RenderModule(name string, params map[string]string, body string) (string, error) {
	if c.repo == nil {
		return "", ErrNoRepository
	}
	lowered := make(map[string]string, len(params))
	for key, value := range params {
		lowered[strings.ToLower(key)] = value
	}
	html, err := c.repo.RenderModule(c.pageCtx, name, lowered, body)
	var moduleErr *ModuleError
	if errors.As(err, &moduleErr) {
		return `<div class="error-block"><p>` + escape.HTML(moduleErr.Message) + `</p></div>`, nil
	}
	if err != nil {
		return "", err
	}
	return html, nil
}

func (c *Callbacks) RenderUser(username string, avatar bool) (string, error) {
	if c.repo == nil {
		return "", ErrNoRepository
	}
	html, err := c.repo.RenderUser(username, avatar)
	if errors.Is(err, ErrUserNotFound) {
		return `<span class="error-inline">` + c.text("user-not-found", "name", escape.HTML(username)) + `</span>`, nil
	}
	if err != nil {
		return "", err
	}
	return html, nil
}

// An unknown id answers empty so the markup falls back to its own wording.
func (c *Callbacks) GetI18nMessage(id string) (string, error) {
	if c.loc == nil || !c.loc.Has(id) {
		return "", nil
	}
	return c.loc.T(id), nil
}

func (c *Callbacks) GetHTMLInjectedCode(string) (string, error) {
	return injectedCode, nil
}

func (c *Callbacks) GetPageInfo(refs []string) ([]renderer.PartialPageInfo, error) {
	if c.repo == nil {
		return nil, ErrNoRepository
	}
	return c.repo.PageInfo(refs)
}

func (c *Callbacks) NormalizePageName(fullName string) (string, error) {
	return wikidot.Normalize(fullName), nil
}

func (c *Callbacks) PageImages(fullName string) ([]string, error) {
	if c.repo == nil {
		return nil, ErrNoRepository
	}
	return c.repo.PageImages(fullName)
}

func (c *Callbacks) IncludePages(names []string) ([]renderer.FetchedPage, error) {
	if c.repo == nil {
		return nil, ErrNoRepository
	}
	local := make([]string, 0, len(names))
	for _, name := range names {
		bare, _ := c.localName(name)
		local = append(local, bare)
	}
	fetched, err := c.repo.IncludeSources(local)
	if err != nil {
		return nil, err
	}
	for i := range fetched {
		if i < len(names) {
			fetched[i].FullName = names[i]
		}
		if fetched[i].Content == nil {
			continue
		}
		// %%this|x%% in an included page names the including page, so the pass
		// runs here, on the way in, rather than wherever the include came from.
		content := *fetched[i].Content
		if i < len(names) && c.templated[names[i]] && c.vars != nil {
			for _, nested := range page.IncludesOutsideModules(content, module.HasItemBody) {
				c.templated[wikidot.Normalize(nested)] = true
			}
			content = page.OutsideModules(content, module.HasItemBody, func(s string) string {
				return page.PageVars(s, c.vars, 1, 1)
			})
		}
		substituted := page.PreRender(content, c.vars)
		fetched[i].Content = &substituted
	}
	return fetched, nil
}

// A ref naming this very wiki means the same as one naming no wiki. One naming
// another keeps its prefix, because only the repository can say whether that
// wiki exists and whether the reader may read there.
func (c *Callbacks) localName(fullName string) (string, bool) {
	slug, name := wikidot.SplitSiteRef(fullName)
	if slug == "" {
		return fullName, true
	}
	if c.site != "" && strings.EqualFold(slug, c.site) {
		return name, true
	}
	return fullName, false
}

// A ref that named another wiki gets one answer for every way it can fail, so
// the block cannot be used to tell a missing page from an unreadable one.
func (c *Callbacks) NoSuchInclude(fullName string) (string, error) {
	name, ok := c.localName(fullName)
	if !ok {
		return "[[div class=\"error-block\"]]\n" + c.text("include-off-site", "name", fullName) + "\n[[/div]]", nil
	}
	return "[[div class=\"error-block\"]]\n" + c.text("include-missing", "name", name) +
		` ([[a href="/` + name + `/edit/true" target="_blank"]]` + c.text("include-create") + "[[/a]])\n[[/div]]", nil
}

func (c *Callbacks) text(id string, args ...any) string {
	if c.loc == nil {
		return id
	}
	return c.loc.T(id, args...)
}
