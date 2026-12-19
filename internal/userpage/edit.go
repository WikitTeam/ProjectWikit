package userpage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/account"
	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/session"
	"github.com/WikitTeam/ProjectWikit/internal/shell"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/social"
)

const EditPrefix = "/-/profile/edit"

const loginPath = "/-/login"

const (
	maxAvatarBytes  = 5 << 20
	avatarMemory    = 1 << 20
	avatarDirectory = "-/users"
)

// The extension comes from what the bytes are rather than from what the upload
// called itself, so a name ending in .png cannot decide how the file is served.
var avatarTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

type EditHandler struct {
	deps Deps
}

var _ http.Handler = (*EditHandler)(nil)

func NewEdit(d Deps) *EditHandler { return &EditHandler{deps: d} }

func (h *EditHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	ctx := r.Context()
	current := site.FromContext(ctx)
	viewer := auth.FromContext(ctx)
	if current == nil || viewer == nil {
		redirect(w, loginPath+"?to="+url.QueryEscape(EditPrefix), http.StatusFound)
		return
	}
	loc := h.deps.Bundle.For(ctx)

	token := csrf.Issue(w, r)

	var problem string
	if r.Method == http.MethodPost {
		var err error
		problem, err = h.handle(w, r, loc, current, viewer)
		switch {
		case errors.Is(err, errBadToken):
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		case err != nil:
			h.deps.logger().Error("save profile", "user", viewer.ID, "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		case problem == "" && r.PostFormValue("section") == shell.SettingsTabNotify:
			redirect(w, EditPrefix+"?tab="+shell.SettingsTabNotify+"&saved=1", http.StatusSeeOther)
			return
		case problem == "":
			redirect(w, EditPrefix+"?saved=1", http.StatusSeeOther)
			return
		}
	}

	body, err := h.page(r, loc, current, viewer, token, problem)
	if err != nil {
		h.deps.logger().Error("render profile form", "user", viewer.ID, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

// Not http.Redirect, which writes an HTML body for GET where this response has
// none.
func redirect(w http.ResponseWriter, location string, status int) {
	w.Header().Set("Location", location)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(status)
}

var errBadToken = errors.New("userpage: the form carries no valid csrf token")

func (h *EditHandler) handle(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer,
	current *db.Site, viewer *db.User) (string, error) {

	if r.ContentLength > maxAvatarBytes {
		return loc.T("profile.error-avatar-size"), nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes)
	if err := csrf.Verify(r, []string{current.Domain}); err != nil {
		return "", errBadToken
	}
	if err := r.ParseMultipartForm(avatarMemory); err != nil {
		return loc.T("profile.error-avatar-size"), nil
	}

	if r.PostFormValue("section") == shell.SettingsTabNotify {
		for _, kind := range db.MutableKinds {
			on := pageconfig.PreferenceValue(r.PostFormValue("notify_"+kind) != "")
			if err := h.deps.DB.SetUserPreference(r.Context(), viewer.ID, db.NotifySection, kind, on); err != nil {
				return "", err
			}
		}
		return "", nil
	}

	avatar, problem, err := h.avatar(r, loc, viewer)
	if problem != "" || err != nil {
		return problem, err
	}

	first, last := splitFullName(r.PostFormValue("full_name"))
	bio := strings.TrimSpace(r.PostFormValue("bio"))
	wanted := r.PostFormValue("language")
	if wanted != "" && !h.deps.Bundle.Has(wanted) {
		return loc.T("profile.error-language"), nil
	}
	if err := h.deps.DB.UpdateProfile(r.Context(), viewer.ID, first, last, bio, avatar, wanted); err != nil {
		return "", err
	}
	if err := h.deps.DB.SetUserPreference(r.Context(), viewer.ID,
		pageconfig.PreferenceSection, pageconfig.PreferenceAdvancedSourceEditor,
		pageconfig.PreferenceValue(r.PostFormValue("advanced_editor") != "")); err != nil {
		return "", err
	}
	if err := h.deps.DB.SaveProfileExtras(r.Context(), viewer.ID, social.FieldsFrom(r.PostForm), social.LinksFrom(r.PostForm)); err != nil {
		return "", err
	}
	if err := h.deps.DB.SetUserPreference(r.Context(), viewer.ID, profileSection, showPinsName,
		pageconfig.PreferenceValue(r.PostFormValue("show_pins") != "")); err != nil {
		return "", err
	}
	for _, name := range []string{showStatsName, showTrendName} {
		if err := h.deps.DB.SetUserPreference(r.Context(), viewer.ID, profileSection, name,
			pageconfig.PreferenceValue(r.PostFormValue(name) != "")); err != nil {
			return "", err
		}
	}
	return "", nil
}

func (h *EditHandler) notifyChoices(ctx context.Context, userID int64) ([]shell.NotifyChoice, error) {
	out := make([]shell.NotifyChoice, 0, len(db.MutableKinds))
	for _, kind := range db.MutableKinds {
		raw, err := h.deps.DB.UserPreference(ctx, userID, db.NotifySection, kind)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		out = append(out, shell.NotifyChoice{Kind: kind, On: raw != "False"})
	}
	return out, nil
}

func (h *EditHandler) avatar(r *http.Request, loc *i18n.Localizer, viewer *db.User) (*string, string, error) {
	file, _, err := r.FormFile("avatar")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, "", nil
	}
	if err != nil {
		return nil, loc.T("profile.error-avatar-type"), nil
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxAvatarBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", nil
	}
	if len(data) > maxAvatarBytes {
		return nil, loc.T("profile.error-avatar-size"), nil
	}
	ext, ok := avatarTypes[mediaType(http.DetectContentType(data))]
	if !ok {
		return nil, loc.T("profile.error-avatar-type"), nil
	}

	data, ext = shrinkAvatar(data, ext)

	tag := make([]byte, 8)
	if _, err := rand.Read(tag); err != nil {
		return nil, "", err
	}
	stored := avatarDirectory + "/" + strconv.FormatInt(viewer.ID, 10) + "-" + hex.EncodeToString(tag) + ext

	if err := h.deps.Storage.Shared.Store.Put(r.Context(), stored, bytes.NewReader(data), int64(len(data))); err != nil {
		return nil, "", err
	}
	return &stored, "", nil
}

func mediaType(header string) string {
	kind, _, _ := strings.Cut(header, ";")
	return strings.TrimSpace(kind)
}

func splitFullName(value string) (first, last string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", ""
	}
	if i := strings.LastIndex(value, " "); i >= 0 {
		return value[:i], value[i+1:]
	}
	return value, ""
}

var settingsTabList = []struct{ tab, label string }{
	{shell.SettingsTabBasic, "profile.tab-basic"},
	{shell.SettingsTabNotify, "profile.tab-notify"},
	{shell.SettingsTabDevices, "profile.tab-devices"},
	{shell.SettingsTabAccount, "profile.tab-account"},
}

// The email, password and name forms post elsewhere and come back with only an
// outcome, so the outcome names the tab to reopen.
func settingsTab(r *http.Request) string {
	wanted := r.URL.Query().Get("tab")
	if wanted == "" {
		wanted, _, _ = strings.Cut(account.Outcome(r.URL.Query().Get("said")), "-")
	}
	if wanted == shell.SettingsTabEmail || wanted == shell.SettingsTabPassword {
		return shell.SettingsTabAccount
	}
	for _, t := range settingsTabList {
		if t.tab == wanted {
			return wanted
		}
	}
	return shell.SettingsTabBasic
}

func settingsTabs(loc *i18n.Localizer, active string) []shell.ProfileTab {
	out := make([]shell.ProfileTab, 0, len(settingsTabList))
	for _, t := range settingsTabList {
		href := EditPrefix
		if t.tab != shell.SettingsTabBasic {
			href += "?tab=" + t.tab
		}
		out = append(out, shell.ProfileTab{Label: loc.T(t.label), URL: href, Active: t.tab == active})
	}
	return out
}

func (h *EditHandler) page(r *http.Request, loc *i18n.Localizer, current *db.Site,
	viewer *db.User, token, problem string) (string, error) {

	profile, err := h.deps.DB.ProfileByID(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}

	raw, err := h.deps.DB.UserPreference(r.Context(), viewer.ID,
		pageconfig.PreferenceSection, pageconfig.PreferenceAdvancedSourceEditor)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}

	state, err := h.deps.DB.AccountEmail(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}
	renamedAt, err := h.deps.DB.UsernameChangedAt(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}

	unread, err := unreadOf(r.Context(), h.deps.DB, viewer.ID)
	if err != nil {
		return "", err
	}
	notify, err := h.notifyChoices(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}
	muted, err := h.deps.DB.Mutes(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}
	mutes := make([]shell.Mute, len(muted))
	for i, m := range muted {
		mutes[i] = shell.Mute{Title: m.Title, URL: "//" + m.SiteDomain + m.Path, Site: m.SiteTitle}
		if m.ArticleID != nil {
			mutes[i].ArticleID = *m.ArticleID
		}
		if m.ThreadID != nil {
			mutes[i].ThreadID = *m.ThreadID
		}
		if m.UserID != nil {
			mutes[i].UserID = *m.UserID
		}
	}
	fields, links, err := h.deps.DB.ProfileExtras(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}
	stored := make(map[string]string, len(fields))
	for _, f := range fields {
		stored[f.Label] = f.Value
	}
	editFields := make([]shell.ProfileField, 0, len(db.ProfileFieldKeys))
	for _, key := range db.ProfileFieldKeys {
		editFields = append(editFields, shell.ProfileField{Key: key, Value: stored[key]})
	}
	editLinks := make([]shell.ProfileLinkRow, 0, len(links)+1)
	for _, l := range links {
		editLinks = append(editLinks, shell.ProfileLinkRow{Platform: l.Platform, Value: l.Value})
	}
	editLinks = append(editLinks, shell.ProfileLinkRow{})
	platforms := make([]shell.PlatformChoice, 0, len(social.Platforms))
	for _, p := range social.Platforms {
		name := p.Name
		switch p.Key {
		case "email", "website", "other":
			name = loc.T("profile.platform-" + p.Key)
		}
		platforms = append(platforms, shell.PlatformChoice{Key: p.Key, Name: name})
	}
	showPins, err := h.deps.DB.UserPreference(r.Context(), viewer.ID, profileSection, showPinsName)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	showStats, err := h.deps.DB.UserPreference(r.Context(), viewer.ID, profileSection, showStatsName)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	showTrend, err := h.deps.DB.UserPreference(r.Context(), viewer.ID, profileSection, showTrendName)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	data := shell.ProfileEdit{
		Fields:         editFields,
		Links:          editLinks,
		Platforms:      platforms,
		ShowPins:       showPins != "False",
		ShowStats:      showStats != "False",
		ShowTrend:      showTrend == "True",
		Mutes:          mutes,
		Unread:         unread,
		Notify:         notify,
		AuthIcon:       authIcon(current),
		SiteTitle:      siteTitle(current),
		DisplayName:    displayName(profile),
		Avatar:         avatar(profile),
		ProfileURL:     Prefix + url.PathEscape(profile.URLName()),
		FullName:       strings.TrimSpace(profile.FirstName + " " + profile.LastName),
		Bio:            profile.Bio,
		AdvancedEditor: pageconfig.PreferenceEnabled(raw),
		Language:       viewer.Language,
		Languages:      h.deps.Bundle.Choices(),
		Email:          state.Email,
		EmailVerified:  state.VerifiedAt != nil,
		EmailPending:   state.Pending,
		EmailHeld:      state.Held,
		EmailHeldUntil: state.HeldUntil,
		CanRename:      renamedAt == nil || time.Since(*renamedAt) >= account.RenameCooldown,
		Said:           account.Outcome(r.URL.Query().Get("said")),
		Tab:            settingsTab(r),
		CSRF:           token,
		Error:          problem,
		Saved:          problem == "" && r.URL.Query().Get("saved") == "1",
	}

	data.Tabs = settingsTabs(loc, data.Tab)
	if data.Tab == shell.SettingsTabDevices {
		if data.Devices, err = h.devices(r, loc, viewer.ID); err != nil {
			return "", err
		}
	}
	if data.Tab == shell.SettingsTabAccount {
		if data.Deletion, err = h.deletion(r, loc, viewer, state); err != nil {
			return "", err
		}
	}

	render := shell.New(loc, h.deps.Assets)
	content, err := render.ProfileEdit(data)
	if err != nil {
		return "", err
	}
	theme, err := site.ThemeURLByID(r.Context(), h.deps.DB, current.SystemThemeID)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	err = render.SystemPage(&out, shell.System{
		Title:     loc.T("settings.title"),
		SiteTitle: siteTitle(current),
		ThemeURL:  theme,
		BodyClass: "wikit-page",
		Content:   content,
	})
	return out.String(), err
}

func (h *EditHandler) devices(r *http.Request, loc *i18n.Localizer, userID int64) ([]shell.Device, error) {
	rows, err := h.deps.DB.Devices(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	current := ""
	if c, err := r.Cookie(session.CookieName); err == nil {
		current = c.Value
	}
	out := make([]shell.Device, 0, len(rows))
	for _, row := range rows {
		out = append(out, shell.Device{
			ID: row.ID, Name: deviceName(loc, row.Agent), Site: row.SiteTitle, Address: row.Address,
			SignedIn: row.SignedInAt, Seen: row.SeenAt, Current: row.Key == current,
		})
	}
	return out, nil
}

func deviceName(loc *i18n.Localizer, ua string) string {
	a := account.ParseAgent(ua)
	switch {
	case a.Browser != "" && a.System != "":
		return loc.T("profile.device-name", "browser", a.Browser, "system", a.System)
	case a.Browser != "":
		return a.Browser
	case a.System != "":
		return a.System
	}
	return loc.T("profile.device-unknown")
}

func (h *EditHandler) deletion(r *http.Request, loc *i18n.Localizer, viewer *db.User, state db.AccountEmail) (*shell.Deletion, error) {
	ctx := r.Context()
	overview, err := h.deps.DB.DeletionOverview(ctx, viewer.ID)
	if err != nil {
		return nil, err
	}
	out := &shell.Deletion{
		ActiveDays: overview.ActiveDays, Sites: overview.Sites, Edits: overview.Edits,
		Posts: overview.Posts, Votes: overview.Votes, Pages: overview.Pages,
		Superuser: viewer.IsSuperuser, Days: int(account.DeletionWindow / (24 * time.Hour)),
	}
	if !overview.FirstActivity.IsZero() {
		out.First = &overview.FirstActivity
	}

	sites, err := h.deps.DB.Sites(ctx)
	if err != nil {
		return nil, err
	}
	titles := make(map[int64]string, len(sites))
	for _, s := range sites {
		titles[s.ID] = s.Title
	}
	held, err := h.deps.DB.RolesOfUserOnEverySite(ctx, viewer.ID)
	if err != nil {
		return nil, err
	}
	for _, one := range held {
		names := make([]string, 0, len(one.Roles))
		for _, role := range one.Roles {
			if role.Slug == "everyone" || role.Slug == "registered" {
				continue
			}
			names = append(names, firstNonEmpty(role.Name, role.Slug))
		}
		if len(names) == 0 {
			continue
		}
		out.Roles = append(out.Roles, shell.DeletionRoles{Site: titles[one.SiteID], Roles: strings.Join(names, loc.T("account.separator"))})
	}

	waiting, err := h.deps.DB.PendingOwnTickets(ctx, viewer.ID)
	if err != nil {
		return nil, err
	}
	out.Waiting = waiting
	if waiting > 0 {
		out.Blockers = append(out.Blockers, loc.T("account.block-tickets", "n", waiting))
	}
	if state.Pending != "" || (state.HeldUntil != nil && state.HeldUntil.After(time.Now())) {
		out.Blockers = append(out.Blockers, loc.T("account.block-email"))
	}
	if viewer.IsSuperuser {
		count, err := h.deps.DB.SuperuserCount(ctx)
		if err != nil {
			return nil, err
		}
		if count <= 1 {
			out.Blockers = append(out.Blockers, loc.T("account.block-superuser"))
		}
	}
	alone, err := h.deps.DB.SitesOnlyUserRuns(ctx, viewer.ID)
	if err != nil {
		return nil, err
	}
	if len(alone) > 0 {
		names := make([]string, 0, len(alone))
		for _, id := range alone {
			names = append(names, titles[id])
		}
		out.Blockers = append(out.Blockers, loc.T("account.block-staff", "sites", strings.Join(names, loc.T("account.separator"))))
	}
	out.Confirm = len(out.Blockers) == 0 && r.URL.Query().Get("step") == "confirm"
	return out, nil
}
