package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
)

const usernameLockSlug = "username-locks"

func init() {
	register(screen{slug: usernameLockSlug, label: "admin.username-locks", super: true, serve: (*Handler).usernameLocks})
}

func (h *Handler) usernameLocks(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	ctx := r.Context()
	problem := ""
	if r.Method == http.MethodPost {
		if !h.verified(w, r) {
			return nil
		}
		name := strings.TrimSpace(r.PostFormValue("username"))
		me := auth.FromContext(ctx)
		switch {
		case name == "":
			problem = loc.T("admin.username-lock-empty")
		case r.PostFormValue("unlock") != "":
			gone, err := h.deps.DB.UnlockUsername(ctx, name)
			if err != nil {
				return err
			}
			if gone {
				h.note(r, db.AdminDeleted, usernameLockSlug, name, name)
			}
			redirect(w, Prefix+usernameLockSlug+"/")
			return nil
		default:
			reason := strings.TrimSpace(r.PostFormValue("reason"))
			if err := h.deps.DB.LockUsername(ctx, name, reason, me.ID, time.Now().UTC()); err != nil {
				return err
			}
			h.note(r, db.AdminCreated, usernameLockSlug, name, name)
			redirect(w, Prefix+usernameLockSlug+"/")
			return nil
		}
	}

	locks, err := h.deps.DB.UsernameLocks(ctx)
	if err != nil {
		return err
	}
	return h.page(w, r, loc, loc.T("admin.username-locks"), "username_lock_list.html", map[string]any{
		"Locks":    locks,
		"Error":    problem,
		"Username": r.PostFormValue("username"),
		"Reason":   r.PostFormValue("reason"),
		"CSRF":     csrf.Issue(w, r),
		"Action":   Prefix + usernameLockSlug + "/",
	})
}
