package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

var effectColumns = []string{
	perms.ViewArticles, perms.CreateArticles, perms.EditArticles, perms.TagArticles, perms.MoveArticles,
	perms.ManageArticleFiles, perms.DeleteArticles, perms.CommentArticles, perms.RateArticles,
}

var pageWrites = []string{
	perms.CreateArticles, perms.EditArticles, perms.TagArticles, perms.MoveArticles,
	perms.ManageArticleFiles, perms.DeleteArticles,
}

type effectColumn struct {
	Name  string
	Short string
	Full  string
}

type effectCell struct {
	Allowed  bool
	Changed  bool
	ByAuthor bool
}

type effectRow struct {
	Label string
	Kind  string
	Cells []effectCell
}

type categoryEffect struct {
	Columns     []effectColumn
	Rows        []effectRow
	ChangedText string
	ShowAuthor  bool
}

func effectHeads(loc *i18n.Localizer) []effectColumn {
	var out []effectColumn
	for _, name := range effectColumns {
		out = append(out, effectColumn{Name: name, Short: loc.T("admin.effect-col-" + name), Full: loc.T("admin.perm-" + name)})
	}
	return out
}

func overridesOf(list []db.CategoryOverride) []perms.Override {
	out := make([]perms.Override, 0, len(list))
	for _, one := range list {
		out = append(out, perms.Override{RoleID: one.RoleID, Permissions: one.Allow, Restrictions: one.Deny, Withheld: one.Withhold})
	}
	return out
}

func roleBySlug(roles []db.RoleChoice, slug string) (db.RoleChoice, bool) {
	i := slices.IndexFunc(roles, func(r db.RoleChoice) bool { return r.Slug == slug })
	if i < 0 {
		return db.RoleChoice{}, false
	}
	return roles[i], true
}

func (h *Handler) categoryEffect(ctx context.Context, loc *i18n.Localizer, roles []db.RoleChoice, overrides []db.CategoryOverride, authorGrants []string) (categoryEffect, error) {
	ids := make([]int64, 0, len(roles))
	for _, one := range roles {
		ids = append(ids, one.ID)
	}
	loaded, err := h.deps.DB.RolePermissions(ctx, ids)
	if err != nil {
		return categoryEffect{}, err
	}
	byID := make(map[int64]perms.Role, len(loaded))
	for _, one := range loaded {
		byID[one.ID] = one
	}
	var base []perms.Role
	everyone, hasEveryone := roleBySlug(roles, "everyone")
	if hasEveryone {
		base = append(base, byID[everyone.ID])
	}
	registered, hasRegistered := roleBySlug(roles, "registered")
	signedIn := slices.Clone(base)
	if hasRegistered {
		signedIn = append(signedIn, byID[registered.ID])
	}

	out := categoryEffect{Columns: effectHeads(loc), ChangedText: loc.T("admin.effect-changed"), ShowAuthor: true}
	object := &perms.Object{Overrides: overridesOf(overrides)}
	row := func(label, kind string, subject perms.Subject, o *perms.Object, against []bool) ([]bool, effectRow) {
		site := perms.Resolve(subject, nil)
		here := perms.Resolve(subject, o)
		r := effectRow{Label: label, Kind: kind}
		got := make([]bool, len(effectColumns))
		for i, name := range effectColumns {
			got[i] = here.Has(name)
			cell := effectCell{Allowed: got[i], Changed: got[i] != site.Has(name)}
			if against != nil {
				cell.Changed = false
				cell.ByAuthor = got[i] && !against[i]
			}
			r.Cells = append(r.Cells, cell)
		}
		return got, r
	}

	_, anon := row(loc.T("admin.effect-anonymous"), "anonymous", perms.Subject{Anonymous: true, Roles: base}, object, nil)
	member, reg := row(loc.T("admin.effect-registered"), "registered", perms.Subject{Active: true, Roles: signedIn}, object, nil)
	out.Rows = append(out.Rows, anon, reg)
	for _, one := range roles {
		if one.Slug == "everyone" || one.Slug == "registered" {
			continue
		}
		_, r := row(one.Label(), "role", perms.Subject{Active: true, Roles: append(slices.Clone(signedIn), byID[one.ID])}, object, nil)
		out.Rows = append(out.Rows, r)
	}
	authored := &perms.Object{Overrides: object.Overrides, Author: true, AuthorGrants: authorGrants}
	_, author := row(loc.T("admin.author-grants"), "author", perms.Subject{Active: true, Roles: signedIn}, authored, member)
	out.Rows = append(out.Rows, author)
	return out, nil
}

func overridesFromForm(r *http.Request, roles []db.RoleChoice, catalog []string) []db.CategoryOverride {
	var out []db.CategoryOverride
	for _, one := range roles {
		id := strconv.FormatInt(one.ID, 10)
		if r.PostFormValue("override_"+id) == "" {
			continue
		}
		next := db.CategoryOverride{RoleID: one.ID}
		for _, name := range catalog {
			switch r.PostFormValue("perm_" + id + "_" + name) {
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
		out = append(out, next)
	}
	return out
}

func authorGrantsFromForm(r *http.Request) []string {
	var out []string
	for _, name := range perms.AuthorGrantable {
		if r.PostFormValue("author_"+name) != "" {
			out = append(out, name)
		}
	}
	return out
}

func (h *Handler) previewCategoryEffect(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	ctx := r.Context()
	granted, _, err := h.access(ctx)
	if err != nil {
		return err
	}
	if !granted.Has(perms.ManagePermissions) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return nil
	}
	roles, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	catalog, err := h.deps.DB.PermissionCatalog(ctx)
	if err != nil {
		return err
	}
	effect, err := h.categoryEffect(ctx, loc, roles, overridesFromForm(r, roles, pageScoped(catalog)), authorGrantsFromForm(r))
	if err != nil {
		return err
	}
	return h.writeEffect(w, loc, effect)
}

type presetValues struct {
	Roles  map[string]map[string]string `json:"roles"`
	Author []string                     `json:"author"`
}

type categoryPreset struct {
	Key    string
	Label  string
	Values string
}

func categoryPresets(loc *i18n.Localizer, roles []db.RoleChoice) []categoryPreset {
	set := func(values map[string]string, names []string, to string) {
		for _, name := range names {
			values[name] = to
		}
	}
	build := func(apply func(one db.RoleChoice, values map[string]string), author []string) string {
		p := presetValues{Roles: map[string]map[string]string{}, Author: author}
		for _, one := range roles {
			values := map[string]string{}
			if !one.IsStaff {
				apply(one, values)
			}
			p.Roles[strconv.FormatInt(one.ID, 10)] = values
		}
		if p.Author == nil {
			p.Author = []string{}
		}
		data, _ := json.Marshal(p)
		return string(data)
	}
	open := func(editor string) func(db.RoleChoice, map[string]string) {
		return func(one db.RoleChoice, v map[string]string) {
			switch one.Slug {
			case editor:
				set(v, pageWrites, "allow")
			case "everyone", "registered":
				set(v, pageWrites, "withhold")
			}
		}
	}
	own := func(editor string) func(db.RoleChoice, map[string]string) {
		return func(one db.RoleChoice, v map[string]string) {
			set(v, pageWrites, "withhold")
			if one.Slug == editor {
				v[perms.CreateArticles] = "allow"
			}
		}
	}
	authorWrites := []string{perms.EditArticles, perms.TagArticles, perms.ManageArticleFiles}
	out := []categoryPreset{
		{Key: "site", Values: build(func(db.RoleChoice, map[string]string) {}, nil)},
		{Key: "open", Values: build(open("registered"), nil)},
	}
	_, hasMember := roleBySlug(roles, "member")
	if hasMember {
		out = append(out, categoryPreset{Key: "open-member", Values: build(open("member"), nil)})
	}
	out = append(out, categoryPreset{Key: "own", Values: build(own("registered"), authorWrites)})
	if hasMember {
		out = append(out, categoryPreset{Key: "own-member", Values: build(own("member"), authorWrites)})
	}
	out = append(out,
		categoryPreset{Key: "readonly", Values: build(func(_ db.RoleChoice, v map[string]string) {
			set(v, pageWrites, "withhold")
		}, nil)},
		categoryPreset{Key: "staff", Values: build(func(_ db.RoleChoice, v map[string]string) {
			set(v, pageWrites, "withhold")
			set(v, []string{perms.ViewArticles, perms.CommentArticles, perms.RateArticles, perms.ViewArticleComments}, "withhold")
		}, nil)},
	)
	for i := range out {
		out[i].Label = loc.T("admin.preset-" + out[i].Key)
	}
	return out
}

func (h *Handler) roleEffect(ctx context.Context, loc *i18n.Localizer, self db.RoleChoice, allow, deny []string) (categoryEffect, error) {
	roles, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return categoryEffect{}, err
	}
	var ids []int64
	everyone, hasEveryone := roleBySlug(roles, "everyone")
	registered, hasRegistered := roleBySlug(roles, "registered")
	if hasEveryone && self.Slug != "everyone" {
		ids = append(ids, everyone.ID)
	}
	if hasRegistered && self.Slug != "everyone" && self.Slug != "registered" {
		ids = append(ids, registered.ID)
	}
	held, err := h.deps.DB.RolePermissions(ctx, ids)
	if err != nil {
		return categoryEffect{}, err
	}
	held = append(held, perms.Role{ID: self.ID, Permissions: allow, Restrictions: deny})
	subject := perms.Subject{Active: true, Roles: held}
	if self.Slug == "everyone" {
		subject = perms.Subject{Anonymous: true, Roles: held}
	}

	out := categoryEffect{Columns: effectHeads(loc), ChangedText: loc.T("admin.effect-changed-category")}
	site := perms.Resolve(subject, nil)
	row := effectRow{Label: loc.T("admin.effect-site"), Kind: "site"}
	for _, name := range effectColumns {
		row.Cells = append(row.Cells, effectCell{Allowed: site.Has(name)})
	}
	out.Rows = append(out.Rows, row)

	categories, err := h.deps.DB.AdminCategories(ctx, siteID(ctx))
	if err != nil {
		return categoryEffect{}, err
	}
	for _, c := range categories {
		if c.ID == 0 {
			continue
		}
		overrides, err := h.deps.DB.CategoryOverrides(ctx, siteID(ctx), c.Name)
		if err != nil {
			return categoryEffect{}, err
		}
		here := perms.Resolve(subject, &perms.Object{Overrides: overrides})
		row := effectRow{Label: c.Name, Kind: "category"}
		for _, name := range effectColumns {
			row.Cells = append(row.Cells, effectCell{Allowed: here.Has(name), Changed: here.Has(name) != site.Has(name)})
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func rolePermsFromForm(r *http.Request, catalog []string) (allow, deny []string) {
	for _, name := range catalog {
		switch r.PostFormValue("perm_" + name) {
		case "allow":
			allow = append(allow, name)
		case "deny":
			deny = append(deny, name)
		}
	}
	return allow, deny
}

func (h *Handler) writeEffect(w http.ResponseWriter, loc *i18n.Localizer, effect categoryEffect) error {
	tpl, err := h.bind(loc)
	if err != nil {
		return err
	}
	var body strings.Builder
	if err := tpl.ExecuteTemplate(&body, "category_effect", effect); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, err = w.Write([]byte(body.String()))
	return err
}
