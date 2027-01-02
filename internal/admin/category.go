package admin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

const pageCategorySlug = "page-categories"

func init() {
	register(screen{slug: pageCategorySlug, label: "admin.page-categories", need: perms.ManageCategories, serve: (*Handler).pageCategories})
}

func (h *Handler) pageCategories(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix+pageCategorySlug), "/")
	if r.Method == http.MethodPost {
		return h.savePageCategory(w, r, loc, rest)
	}
	if rest == "" {
		found, err := h.deps.DB.AdminCategories(r.Context(), siteID(r.Context()))
		if err != nil {
			return err
		}
		return h.page(w, r, loc, loc.T("admin.page-categories"), "page_category_list.html", map[string]any{
			"Categories": found,
			"New":        Prefix + pageCategorySlug + "/new",
			"Base":       Prefix + pageCategorySlug + "/",
			"Pages":      Prefix + pageSlug + "/",
		})
	}
	return h.pageCategoryForm(w, r, loc, rest, "")
}

func (h *Handler) pageCategoryForm(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, rest, problem string) error {
	ctx := r.Context()
	// The site's own values name what "follow the site" resolves to, so the
	// choice can say it rather than leaving the reader to look it up.
	fallback, err := h.deps.DB.SiteSettings(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	row := db.CategoryRow{IsIndexed: true, Settings: db.SiteSettings{RatingMode: followSite, CreateTags: followSite}}
	if rest == "new" {
		row.Name = strings.TrimSpace(r.URL.Query().Get("name"))
	}
	if rest != "new" {
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			notFound(w)
			return nil
		}
		row, err = h.deps.DB.AdminCategory(ctx, siteID(ctx), id)
		if errors.Is(err, db.ErrNotFound) {
			notFound(w)
			return nil
		}
		if err != nil {
			return err
		}
		if row.Settings.RatingMode == "" {
			row.Settings = db.SiteSettings{RatingMode: followSite, CreateTags: followSite}
		}
	}
	roleList, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	catalog, err := h.deps.DB.PermissionCatalog(ctx)
	if err != nil {
		return err
	}
	catalog = pageScoped(catalog)
	themes, err := h.deps.DB.Themes(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	followTheme := loc.T("admin.theme-none")
	if current := site.FromContext(ctx); current != nil && current.ThemeID != nil {
		for _, one := range themes {
			if one.ID == *current.ThemeID {
				followTheme = one.Name
			}
		}
	}
	granted, _, err := h.access(ctx)
	if err != nil {
		return err
	}

	type cell struct {
		Role        db.RoleChoice
		Grants      []grantGroup
		Present     bool
		HideToolbar bool
		TagExempt   bool
	}
	byRole := map[int64]db.CategoryOverride{}
	for _, one := range row.Overrides {
		byRole[one.RoleID] = one
	}
	var hidden, exempt []int64
	requiredTags := r.PostFormValue("required_tags")
	if row.ID != 0 {
		hidden, err = h.deps.DB.ToolbarHiddenRoles(ctx, row.ID)
		if err != nil {
			return err
		}
		var stored string
		stored, exempt, err = h.deps.DB.TagRule(ctx, row.ID)
		if err != nil {
			return err
		}
		if r.Method != http.MethodPost {
			requiredTags = stored
		}
	}
	var authorGrants []string
	if row.ID != 0 {
		authorGrants, err = h.deps.DB.AuthorGrantsByID(ctx, row.ID)
		if err != nil {
			return err
		}
	}
	type authorRow struct {
		Name    string
		Granted bool
	}
	authorRows := make([]authorRow, 0, len(perms.AuthorGrantable))
	for _, name := range perms.AuthorGrantable {
		authorRows = append(authorRows, authorRow{Name: name, Granted: slices.Contains(authorGrants, name)})
	}
	cells := make([]cell, 0, len(roleList))
	for _, one := range roleList {
		override := byRole[one.ID]
		cells = append(cells, cell{
			Role:        one,
			Grants:      grantGroups(catalog, override.Allow, override.Deny, override.Withhold),
			Present:     len(override.Allow)+len(override.Deny)+len(override.Withhold) > 0,
			HideToolbar: slices.Contains(hidden, one.ID),
			TagExempt:   slices.Contains(exempt, one.ID),
		})
	}

	return h.page(w, r, loc, loc.T("admin.page-categories"), "page_category_form.html", map[string]any{
		"Category":     row,
		"Cells":        cells,
		"AuthorRows":   authorRows,
		"RequiredTags": requiredTags,
		"RatingModes":  settingChoices(loc, "admin.rating-", categoryRatingModes, siteSetting(fallback.RatingMode, "updown")),
		"TagModes":     settingChoices(loc, "admin.tagmode-", categoryTagModes, siteSetting(fallback.CreateTags, db.CreateTagsDisabled)),
		"Themes":       themes,
		"FollowTheme":  loc.T("admin.setting-follow", "mode", followTheme),
		"MayGrant":     granted.Has(perms.ManagePermissions),
		"CSRF":         csrf.Issue(w, r),
		"Error":        problem,
		"Action":       Prefix + pageCategorySlug + "/" + rest,
		"Back":         Prefix + pageCategorySlug + "/",
	})
}

func (h *Handler) savePageCategory(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, rest string) error {
	ctx := r.Context()
	if !h.verified(w, r) {
		return nil
	}
	row := db.CategoryRow{
		Name:      strings.TrimSpace(r.PostFormValue("name")),
		IsIndexed: r.PostFormValue("is_indexed") != "",
		Settings: db.SiteSettings{
			RatingMode: r.PostFormValue("rating_mode"),
			CreateTags: r.PostFormValue("can_user_create_tags"),
		},
		ThemeID: optionalID(r.PostFormValue("theme")),
		NavTop:  navPage(r.PostFormValue("nav_top")),
		NavSide: navPage(r.PostFormValue("nav_side")),
	}
	if rest != "new" {
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			notFound(w)
			return nil
		}
		row.ID = id
	}
	if r.PostFormValue("delete") != "" && row.ID != 0 {
		h.noteID(r, db.AdminDeleted, pageCategorySlug, row.ID, row.Name)
		if err := h.deps.DB.DeleteCategory(ctx, siteID(ctx), row.ID); err != nil {
			return err
		}
		redirect(w, Prefix+pageCategorySlug+"/")
		return nil
	}
	if row.Name == "" {
		return h.pageCategoryForm(w, r, loc, rest, loc.T("admin.category-no-name"))
	}
	if !contains(categoryRatingModes, row.Settings.RatingMode) || !contains(categoryTagModes, row.Settings.CreateTags) {
		return h.pageCategoryForm(w, r, loc, rest, loc.T("admin.site-bad-mode"))
	}
	if row.ThemeID != nil {
		themes, err := h.deps.DB.Themes(ctx, siteID(ctx))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(themes, func(t db.ThemeRow) bool { return t.ID == *row.ThemeID }) {
			return h.pageCategoryForm(w, r, loc, rest, loc.T("admin.category-bad-theme"))
		}
	}
	did := db.AdminChanged
	if row.ID == 0 {
		did = db.AdminCreated
	}
	if err := h.deps.DB.SaveCategory(ctx, siteID(ctx), row); err != nil {
		return err
	}

	granted, _, err := h.access(ctx)
	if err != nil {
		return err
	}
	if row.ID == 0 {
		found, err := h.deps.DB.AdminCategories(ctx, siteID(ctx))
		if err != nil {
			return err
		}
		for _, one := range found {
			if one.Name == row.Name {
				row.ID = one.ID
			}
		}
	}
	// Exemptions are a permission matter and follow the overrides below. Anyone
	// who may edit the category may still change the groups.
	_, exempt, err := h.deps.DB.TagRule(ctx, row.ID)
	if err != nil {
		return err
	}
	if !granted.Has(perms.ManagePermissions) {
		if err := h.deps.DB.SaveTagRule(ctx, row.ID, r.PostFormValue("required_tags"), exempt); err != nil {
			return err
		}
		h.noteID(r, did, pageCategorySlug, row.ID, row.Name)
		redirect(w, Prefix+pageCategorySlug+"/")
		return nil
	}
	roleList, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	catalog, err := h.deps.DB.PermissionCatalog(ctx)
	if err != nil {
		return err
	}
	catalog = pageScoped(catalog)
	var overrides []db.CategoryOverride
	var hidden []int64
	exempt = nil
	for _, one := range roleList {
		if r.PostFormValue("hide_toolbar_"+strconv.FormatInt(one.ID, 10)) != "" {
			hidden = append(hidden, one.ID)
		}
		if r.PostFormValue("tag_exempt_"+strconv.FormatInt(one.ID, 10)) != "" {
			exempt = append(exempt, one.ID)
		}
		if r.PostFormValue("override_"+strconv.FormatInt(one.ID, 10)) == "" {
			continue
		}
		next := db.CategoryOverride{RoleID: one.ID}
		for _, name := range catalog {
			switch r.PostFormValue("perm_" + strconv.FormatInt(one.ID, 10) + "_" + name) {
			case "allow":
				next.Allow = append(next.Allow, name)
			case "deny":
				next.Deny = append(next.Deny, name)
			case "withhold":
				next.Withhold = append(next.Withhold, name)
			}
		}
		// Ticking the box only opens the table, so a role left on inherit
		// throughout has nothing to store.
		if len(next.Allow)+len(next.Deny)+len(next.Withhold) == 0 {
			continue
		}
		overrides = append(overrides, next)
	}
	if err := h.deps.DB.SaveCategoryOverrides(ctx, row.ID, overrides); err != nil {
		return err
	}
	if err := h.deps.DB.SaveToolbarHiddenRoles(ctx, row.ID, hidden); err != nil {
		return err
	}
	var authorGrants []string
	for _, name := range perms.AuthorGrantable {
		if r.PostFormValue("author_"+name) != "" {
			authorGrants = append(authorGrants, name)
		}
	}
	if err := h.deps.DB.SaveAuthorGrants(ctx, row.ID, authorGrants); err != nil {
		return err
	}
	if err := h.deps.DB.SaveTagRule(ctx, row.ID, r.PostFormValue("required_tags"), exempt); err != nil {
		return err
	}
	h.noteID(r, did, pageCategorySlug, row.ID, row.Name)
	redirect(w, Prefix+pageCategorySlug+"/")
	return nil
}

func navPage(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return wikidot.Normalize(raw)
}
