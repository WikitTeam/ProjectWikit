package account

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/password"
	"github.com/WikitTeam/ProjectWikit/internal/session"
	"github.com/WikitTeam/ProjectWikit/internal/shell"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/token"
)

const (
	deletePath     = "/-/profile/delete"
	RestorePrefix  = "/-/restore/"
	DeletedPath    = "/-/restore/done"
	purposeRestore = "restore"
)

const (
	DeletionWindow    = 14 * 24 * time.Hour
	recentEmailChange = 7 * 24 * time.Hour
)

const accountTab = "/-/profile/edit?tab=account"

func (h *SettingsHandler) deleteAccount(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, user *db.User) {
	ctx := r.Context()
	back := func(outcome string) {
		redirect(w, accountTab+"&step=confirm&said="+outcome, http.StatusSeeOther)
	}
	if r.PostFormValue("understood") != "1" {
		back("account-unchecked")
		return
	}
	proven, err := h.knowsPassword(ctx, user, r.PostFormValue("password"))
	if err != nil {
		h.fail(w, r, user, err)
		return
	}
	if !proven {
		back("account-password-wrong")
		return
	}
	state, err := h.deps.DB.AccountEmail(ctx, user.ID)
	if err != nil {
		h.fail(w, r, user, err)
		return
	}

	now := time.Now()
	err = h.deps.DB.DeleteAccount(ctx, user.ID, loc.T("user-deleted"), now, now.Add(DeletionWindow))
	if errors.Is(err, db.ErrAccountGone) || errors.Is(err, db.ErrLastStaff) || errors.Is(err, db.ErrPendingTickets) {
		redirect(w, accountTab+"&said=account-blocked", http.StatusSeeOther)
		return
	}
	if err != nil {
		h.fail(w, r, user, err)
		return
	}
	h.deps.logger().Info("delete account", "user", user.ID, "username", user.Username)
	if r.PostFormValue("lock_name") == "1" {
		if err := h.deps.requestNameLock(ctx, user, strings.TrimSpace(r.PostFormValue("lock_reason")), now); err != nil {
			h.deps.logger().Error("request username lock", "user", user.ID, "err", err)
		}
	}

	deletion, err := h.deps.DB.AccountDeletion(ctx, user.ID)
	if err == nil {
		err = h.deps.mailDeletion(r, loc, user, state, deletion)
	}
	if err != nil {
		h.deps.logger().Error("mail account deletion", "user", user.ID, "err", err)
	}
	http.SetCookie(w, &http.Cookie{Name: session.CookieName, Value: "", Path: "/", MaxAge: -1})
	redirect(w, DeletedPath, http.StatusSeeOther)
}

func (d Deps) requestNameLock(ctx context.Context, user *db.User, reason string, at time.Time) error {
	if utf8.RuneCountInString(reason) > maxLockReason {
		reason = string([]rune(reason)[:maxLockReason])
	}
	if err := d.DB.RequestUsernameLock(ctx, user.Username, reason, user.ID, at); err != nil {
		return err
	}
	audience, err := d.DB.Superusers(ctx)
	if err != nil {
		return err
	}
	meta, err := json.Marshal(map[string]string{"username": user.Username, "reason": reason})
	if err != nil {
		return err
	}
	return d.DB.SendNotification(ctx, 0, db.NotifyUsernameLock, string(meta), audience, at)
}

const maxLockReason = 500

func (h *SettingsHandler) fail(w http.ResponseWriter, r *http.Request, user *db.User, err error) {
	h.deps.logger().Error("change account settings", "path", r.URL.Path, "user", user.ID, "err", err)
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func (d Deps) mailDeletion(r *http.Request, loc *i18n.Localizer, user *db.User, state db.AccountEmail, deletion *db.AccountDeletion) error {
	to := []string{}
	if state.Email != "" && state.VerifiedAt != nil {
		to = append(to, state.Email)
	}
	if state.Previous != "" && state.ChangedAt != nil && time.Since(*state.ChangedAt) < recentEmailChange &&
		lower(state.Previous) != lower(state.Email) {
		to = append(to, state.Previous)
	}
	if len(to) == 0 {
		return nil
	}
	ctx := r.Context()
	link := d.restoreLink(r, deletion)
	subject := loc.T("account.deleted-mail-subject", "site", d.siteTitle(ctx))
	body := loc.T("account.deleted-mail-body", "username", user.Username, "site", d.siteTitle(ctx),
		"when", d.When(ctx, user.ID, deletion.DeletedAt), "until", d.When(ctx, user.ID, deletion.PurgeAfter), "link", link)
	return d.Mail.Send(ctx, to, subject, body)
}

func (d Deps) restoreTokens() token.Generator {
	g := d.Tokens
	g.Timeout = DeletionWindow
	return g
}

func restoreValue(deletion *db.AccountDeletion) token.Value {
	return token.Custom(purposeRestore, id(deletion.UserID), strconv.FormatInt(deletion.DeletedAt.UnixNano(), 10))
}

func (d Deps) restoreLink(r *http.Request, deletion *db.AccountDeletion) string {
	uid := base64.RawURLEncoding.EncodeToString([]byte(id(deletion.UserID)))
	return d.home(r) + RestorePrefix + uid + "/" + d.restoreTokens().Make(restoreValue(deletion), time.Now())
}

type RestoreHandler struct {
	deps Deps
}

var _ http.Handler = (*RestoreHandler)(nil)

func NewRestore(d Deps) *RestoreHandler { return &RestoreHandler{deps: d} }

// Mail scanners open every link they find, so opening one only asks.
func (h *RestoreHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	loc := h.deps.Bundle.For(ctx)
	if r.URL.Path == DeletedPath {
		h.deps.notice(w, r, loc, current, http.StatusOK, shell.Notice{
			Heading: loc.T("account.deleted-title"),
			Body:    loc.T("account.deleted-body", "days", int(DeletionWindow/(24*time.Hour))),
			GoURL:   homePath, ActionText: loc.T("account.deleted-home"),
		})
		return
	}

	deletion, err := h.target(r)
	if err != nil {
		h.deps.logger().Error("read restore link", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if deletion == nil {
		h.deps.notice(w, r, loc, current, http.StatusOK, shell.Notice{
			Heading: loc.T("email.dead-title"), Body: loc.T("account.restore-dead"),
			LinkURL: LoginPath, LinkText: loc.T("reset.back-login"),
		})
		return
	}

	if r.Method != http.MethodPost {
		h.deps.notice(w, r, loc, current, http.StatusOK, shell.Notice{
			Heading: loc.T("account.restore-title"),
			Body: loc.T("account.restore-ask", "username", deletion.Username,
				"until", h.deps.When(ctx, deletion.UserID, deletion.PurgeAfter)),
			ActionURL: r.URL.Path, ActionText: loc.T("account.restore-submit"),
			CSRF: csrf.Issue(w, r),
		})
		return
	}
	if err := csrf.Verify(r, []string{current.Domain}); err != nil {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if err := h.restore(w, r, deletion); err != nil {
		h.deps.logger().Error("restore account", "user", deletion.UserID, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	redirect(w, accountTab+"&said=account-restored", http.StatusSeeOther)
}

func (h *RestoreHandler) target(r *http.Request) (*db.AccountDeletion, error) {
	rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, RestorePrefix), "/")
	uid, secret, found := strings.Cut(rest, "/")
	if !found || strings.Contains(secret, "/") {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(uid)
	if err != nil {
		return nil, nil
	}
	userID, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return nil, nil
	}
	deletion, err := h.deps.DB.AccountDeletion(r.Context(), userID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if !deletion.Restorable(now) || !h.deps.restoreTokens().Check(secret, restoreValue(deletion), now) {
		return nil, nil
	}
	return deletion, nil
}

func (h *RestoreHandler) restore(w http.ResponseWriter, r *http.Request, deletion *db.AccountDeletion) error {
	ctx := r.Context()
	if err := h.deps.DB.RestoreAccount(ctx, deletion.UserID, time.Now()); err != nil {
		return err
	}
	h.deps.logger().Info("restore account", "user", deletion.UserID, "username", deletion.Username)
	user, err := h.deps.DB.UserByID(ctx, deletion.UserID)
	if err != nil {
		return err
	}
	if viewer := auth.FromContext(ctx); viewer != nil && viewer.ID != user.ID {
		return nil
	}
	return h.deps.signIn(ctx, w, r, user)
}

func (d Deps) restoreAfterLogin(ctx context.Context, r *http.Request, name, plain string) (string, error) {
	deletion, hash, err := d.DB.DeletedAccountForLogin(ctx, name)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil
	}
	if err != nil || !deletion.Restorable(time.Now()) {
		return "", err
	}
	if ok, err := password.Verify(plain, hash); err != nil || !ok {
		return "", nil
	}
	return strings.TrimPrefix(d.restoreLink(r, deletion), d.home(r)), nil
}

func DeletionPurger(d *db.DB, log *slog.Logger, every time.Duration) func(ctx context.Context) {
	return func(ctx context.Context) {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			if n, err := d.PurgeDeletedAccounts(ctx, time.Now()); err != nil {
				if ctx.Err() == nil {
					log.Error("purge deleted accounts", "purged", n, "err", err)
				}
			} else if n > 0 {
				log.Info("purge deleted accounts", "purged", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}
}
