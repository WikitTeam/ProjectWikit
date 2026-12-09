package admin

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

const pageFieldSlug = "page-fields"

func init() {
	register(screen{slug: pageFieldSlug, label: "admin.page-fields", need: perms.ManageCategories, serve: (*Handler).pageFields})
}

var pageFieldKey = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

func splitList(raw string) []string {
	var out []string
	for _, one := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == '，' }) {
		if one = strings.ToLower(strings.TrimSpace(one)); one != "" {
			out = append(out, one)
		}
	}
	return out
}

func (h *Handler) pageFields(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix+pageFieldSlug), "/")
	ctx := r.Context()

	if rest == "" && r.Method != http.MethodPost {
		found, err := h.deps.DB.PageFields(ctx, siteID(ctx))
		if err != nil {
			return err
		}
		return h.page(w, r, loc, loc.T("admin.page-fields"), "page_field_list.html", map[string]any{
			"Fields": found,
			"New":    Prefix + pageFieldSlug + "/new",
			"Base":   Prefix + pageFieldSlug + "/",
		})
	}

	field := db.PageField{}
	if rest != "new" {
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			notFound(w)
			return nil
		}
		found, err := h.deps.DB.PageField(ctx, siteID(ctx), id)
		if errors.Is(err, db.ErrNotFound) {
			notFound(w)
			return nil
		}
		if err != nil {
			return err
		}
		field = *found
	}

	problem := ""
	if r.Method == http.MethodPost {
		if !h.verified(w, r) {
			return nil
		}
		if r.PostFormValue("delete") != "" && field.ID != 0 {
			if err := h.deps.DB.DeletePageField(ctx, siteID(ctx), field.ID); err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
			h.noteID(r, db.AdminDeleted, pageFieldSlug, field.ID, field.Key)
			redirect(w, Prefix+pageFieldSlug+"/")
			return nil
		}
		field.Key = strings.ToLower(strings.TrimSpace(r.PostFormValue("key")))
		field.Label = strings.TrimSpace(r.PostFormValue("label"))
		field.Categories = splitList(r.PostFormValue("categories"))
		field.Tags = splitList(r.PostFormValue("tags"))
		field.Position = atoi(r.PostFormValue("position"))
		taken, err := h.deps.DB.PageFieldKeyTaken(ctx, siteID(ctx), field.Key, field.ID)
		if err != nil {
			return err
		}
		switch {
		case !pageFieldKey.MatchString(field.Key):
			problem = loc.T("admin.page-field-bad-key")
		case taken:
			problem = loc.T("admin.page-field-key-taken")
		default:
			did := db.AdminChanged
			if field.ID == 0 {
				did = db.AdminCreated
			}
			id, err := h.deps.DB.SavePageField(ctx, siteID(ctx), field)
			if errors.Is(err, db.ErrNotFound) {
				notFound(w)
				return nil
			}
			if err != nil {
				return err
			}
			h.noteID(r, did, pageFieldSlug, id, field.Key)
			redirect(w, Prefix+pageFieldSlug+"/")
			return nil
		}
	}

	return h.page(w, r, loc, loc.T("admin.page-fields"), "page_field_form.html", map[string]any{
		"Field":      field,
		"Categories": strings.Join(field.Categories, " "),
		"Tags":       strings.Join(field.Tags, " "),
		"CSRF":       csrf.Issue(w, r),
		"Error":      problem,
		"Action":     Prefix + pageFieldSlug + "/" + rest,
		"Back":       Prefix + pageFieldSlug + "/",
	})
}
