package articlepage

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/shell"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

const FramePath = "/-/site-frame"

// Only a navigation page can be asked for as the side bar, so the frame is no
// way round the rules that guard any other page.
const sideCategory = "nav"

func (h *Handler) SiteFrame() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		body, err := h.siteFrame(r, r.URL.Query().Get("side"), false)
		if err != nil {
			h.log().Error("render site frame", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Language", h.deps.Bundle.For(r.Context()).Lang())
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write([]byte(body))
	})
}

func sideName(raw string) (string, bool) {
	name := wikidot.Normalize(strings.TrimSpace(raw))
	category, rest := wikidot.Split(name)
	return name, category == sideCategory && rest != ""
}

func (h *Handler) FrameShadow(r *http.Request, side string) (string, error) {
	return h.siteFrame(r, side, true)
}

func (h *Handler) siteFrame(r *http.Request, side string, shadow bool) (string, error) {
	ctx := r.Context()
	found := site.FromContext(ctx)
	if found == nil {
		return "", errors.New("articlepage: the request carries no site")
	}
	req := &request{ctx: ctx, loc: h.deps.Bundle.For(ctx), site: found, user: auth.FromContext(ctx), name: found.HomePage}
	req.csrf, _ = csrf.Token(r)
	category, _ := wikidot.Split(req.name)
	look, err := h.deps.DB.CategoryLook(ctx, found.ID, category)
	if err != nil {
		return "", err
	}
	req.look = look
	navTop, styles, err := h.nav(req, firstNonEmpty(look.NavTop, "nav:top"))
	if err != nil {
		return "", err
	}
	data := shell.Data{SiteName: found.Title, SiteHeadline: found.Headline, NavTop: navTop}
	data.Shadow, data.Lang = shadow, req.loc.Lang()
	if side, ok := sideName(side); ok {
		html, sideStyles, err := h.nav(req, side)
		if err != nil {
			return "", err
		}
		// A program asks for its side bar before anyone has written it, so an
		// unwritten one leaves the site's own side bar in place.
		if strings.TrimSpace(html) == "" {
			if html, sideStyles, err = h.nav(req, firstNonEmpty(look.NavSide, "nav:side")); err != nil {
				return "", err
			}
		}
		data.Framed, data.NavSide = true, html
		styles = slices.Concat(styles, sideStyles)
	}
	data.ComputedStyles = styles
	if data.ThemeURL, err = h.themeURL(req); err != nil {
		return "", err
	}
	if data.LoginStatusConfig, err = h.loginStatus(req); err != nil {
		return "", err
	}
	var out strings.Builder
	err = h.shell(req.loc).SiteFrame(&out, data)
	return out.String(), err
}
