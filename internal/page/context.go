package page

import (
	"net/http"

	"github.com/WikitTeam/ProjectWikit/internal/db"
)

// Context is the state one render writes back to the page around it. Modules
// reach it through the render callback, which is why a module can set the HTTP
// status or redirect the whole page.
type Context struct {
	Article       *db.Article
	SourceArticle *db.Article
	PathParams    PathParams
	User          *db.User

	// The handler owns this because it is the only layer that can also plant
	// the cookie a form needs.
	CSRF string

	// An empty list means every module, which is what an article gets.
	OnlyModules []string

	Title      string
	Status     int
	RedirectTo string
	NoIndex    bool

	Depth int

	Draft bool

	Preview bool

	AddCSS         string
	ComputedStyles []string
	DropTheme      ThemeDrop
	OGDescription  string
	OGImage        string

	claimed map[string]bool
}

type ThemeDrop int

const (
	KeepTheme ThemeDrop = iota
	DropSiteTheme
	DropAllThemes
)

func NewContext(article, sourceArticle *db.Article, pathParams PathParams, user *db.User) *Context {
	c := &Context{
		Article:       article,
		SourceArticle: sourceArticle,
		PathParams:    pathParams,
		User:          user,
		Status:        http.StatusOK,
		claimed:       map[string]bool{},
	}
	if article != nil {
		c.Title = article.Title
	}
	return c
}

// CloneWith starts a nested render. Only the three fields listed carry over:
// the styles and the Open Graph fields belong to the page that produced them,
// and Merge is what brings the styles back.
func (c *Context) CloneWith(article, sourceArticle *db.Article, pathParams PathParams, user *db.User) *Context {
	clone := NewContext(article, sourceArticle, pathParams, user)
	clone.Depth = c.Depth + 1
	clone.Status = c.Status
	clone.RedirectTo = c.RedirectTo
	clone.NoIndex = c.NoIndex
	clone.Title = c.Title
	clone.CSRF = c.CSRF
	clone.OnlyModules = c.OnlyModules
	clone.Draft = c.Draft
	clone.Preview = c.Preview
	clone.claimed = c.claimed
	return clone
}

// Nested renders share one set of claims.
func (c *Context) Claim(key string) bool {
	if c.claimed == nil {
		c.claimed = map[string]bool{}
	}
	if c.claimed[key] {
		return false
	}
	c.claimed[key] = true
	return true
}

// Merge folds a nested render back. ComputedStyles accumulates; the rest is
// overwritten, so the innermost render decides the status and the title.
func (c *Context) Merge(other *Context) {
	c.Status = other.Status
	c.RedirectTo = other.RedirectTo
	c.NoIndex = c.NoIndex || other.NoIndex
	c.ComputedStyles = append(c.ComputedStyles, other.ComputedStyles...)
	c.DropTheme = max(c.DropTheme, other.DropTheme)
	c.Title = other.Title
}
