package admin

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/seed"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

const sitesSlug = "sites"

func init() {
	register(screen{slug: sitesSlug, label: "admin.sites", super: true, serve: (*Handler).sites})
}

type newSiteForm struct {
	Slug, Title, Headline, Domain, MediaDomain, Language, Superuser string
	Seed                                                            bool
}

func (h *Handler) sites(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	ctx := r.Context()
	form := newSiteForm{Language: site.FromContext(ctx).Language, Seed: true}
	problem := ""
	if r.Method == http.MethodPost {
		if !h.verified(w, r) {
			return nil
		}
		form = newSiteForm{
			Slug:        strings.TrimSpace(r.PostFormValue("slug")),
			Title:       strings.TrimSpace(r.PostFormValue("title")),
			Headline:    strings.TrimSpace(r.PostFormValue("headline")),
			Domain:      strings.ToLower(strings.TrimSpace(r.PostFormValue("domain"))),
			MediaDomain: strings.ToLower(strings.TrimSpace(r.PostFormValue("media_domain"))),
			Language:    r.PostFormValue("language"),
			Superuser:   strings.TrimSpace(r.PostFormValue("superuser")),
			Seed:        r.PostFormValue("seed") != "",
		}
		var err error
		problem, err = h.createSite(r, loc, form)
		if err != nil {
			return err
		}
		if problem == "" {
			redirect(w, Prefix+sitesSlug+"/?created="+form.Slug)
			return nil
		}
	}

	all, err := h.deps.DB.Sites(ctx)
	if err != nil {
		return err
	}
	var created *db.Site
	if slug := r.URL.Query().Get("created"); slug != "" {
		for i := range all {
			if all[i].Slug == slug {
				created = &all[i]
			}
		}
	}
	names := map[string]string{}
	for _, s := range all {
		names[s.Language] = h.deps.Bundle.Name(s.Language)
	}
	return h.page(w, r, loc, loc.T("admin.sites"), "site_list.html", map[string]any{
		"Sites":     all,
		"LangNames": names,
		"Created":   created,
		"Scheme":    scheme(r),
		"Port":      port(r),
		"NeedsTLS":  created != nil && site.PublicHost(created.Domain) && scheme(r) == "http",
		"Form":      form,
		"Languages": h.deps.Bundle.Choices(),
		"Error":     problem,
		"CSRF":      csrf.Issue(w, r),
		"Action":    Prefix + sitesSlug + "/",
	})
}

func port(r *http.Request) string {
	if _, p, err := net.SplitHostPort(r.Host); err == nil {
		return ":" + p
	}
	return ""
}

func scheme(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}
	return "http"
}

func (h *Handler) createSite(r *http.Request, loc *i18n.Localizer, f newSiteForm) (string, error) {
	ctx := r.Context()
	if f.Slug == "" || f.Title == "" || f.Domain == "" {
		return loc.T("admin.site-new-missing"), nil
	}
	if !site.ValidSlug(f.Slug) {
		return loc.T("admin.site-new-bad-slug"), nil
	}
	if f.MediaDomain == "" {
		f.MediaDomain = f.Domain
	}
	for _, host := range []string{f.Domain, f.MediaDomain} {
		if !site.ValidHost(host) {
			return loc.T("admin.site-new-bad-host", "host", host), nil
		}
	}
	if !h.deps.Bundle.Has(f.Language) {
		return loc.T("admin.site-bad-language"), nil
	}
	if _, err := h.deps.DB.SiteBySlug(ctx, f.Slug); err == nil {
		return loc.T("admin.site-new-slug-taken"), nil
	} else if !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	for _, host := range []string{f.Domain, f.MediaDomain} {
		taken, err := h.deps.DB.SiteHostExists(ctx, host)
		if err != nil {
			return "", err
		}
		if taken {
			return loc.T("admin.site-new-host-taken", "host", host), nil
		}
	}
	var superuser int64
	if f.Superuser != "" {
		u, err := h.deps.DB.UserByAnyName(ctx, wikidot.CanonicalizeUsername(f.Superuser), f.Superuser)
		if errors.Is(err, db.ErrNotFound) {
			return loc.T("admin.site-new-no-user", "name", f.Superuser), nil
		}
		if err != nil {
			return "", err
		}
		superuser = u.ID
	}

	speaks := h.deps.Bundle.Localizer(f.Language)
	id, err := h.deps.DB.CreateSite(ctx, db.NewSite{
		Slug: f.Slug, Title: f.Title, Headline: f.Headline,
		Domain: f.Domain, MediaDomain: f.MediaDomain, Language: speaks.Lang(),
		RoleNames: map[string]string{
			"admin":  speaks.T("site.role-admin"),
			"member": speaks.T("site.role-member"),
		},
		Superuser: superuser,
		CreatedBy: auth.FromContext(ctx).ID,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return "", err
	}
	if f.Seed {
		if _, err := seed.Run(ctx, h.deps.DB, id); err != nil {
			return "", err
		}
	}
	h.noteID(r, db.AdminCreated, sitesSlug, id, f.Title)
	return "", nil
}
