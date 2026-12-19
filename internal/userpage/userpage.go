// Package userpage answers the profile a user chip links to.
package userpage

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/changelog"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/listpages"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/pagerender"
	"github.com/WikitTeam/ProjectWikit/internal/printuser"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/roles"
	"github.com/WikitTeam/ProjectWikit/internal/shell"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/social"
	"github.com/WikitTeam/ProjectWikit/internal/static"
	"github.com/WikitTeam/ProjectWikit/internal/storage"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const (
	Prefix   = "/-/users/"
	IDPrefix = "/-/userid/"
)

type Deps struct {
	DB      *db.DB
	Engine  renderer.Renderer
	Bundle  *i18n.Bundle
	Icons   roles.IconLoader
	Assets  *static.Assets
	Storage *storage.Set
	Log     *slog.Logger
}

func (d Deps) logger() *slog.Logger {
	if d.Log == nil {
		return slog.Default()
	}
	return d.Log
}

type Handler struct {
	deps Deps
}

var _ http.Handler = (*Handler)(nil)

func New(d Deps) *Handler {
	return &Handler{deps: d}
}

func (h *Handler) log() *slog.Logger { return h.deps.logger() }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	if raw, ok := strings.CutPrefix(r.URL.Path, IDPrefix); ok {
		h.serveID(w, r, raw)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, Prefix)
	if !ok || name == "" || strings.Contains(name, "/") {
		h.userNotFound(w, r, name)
		return
	}

	if r.URL.Query().Get(dayParam) != "" {
		h.serveDay(w, r, name)
		return
	}
	profile, moved, err := h.lookup(r, name)
	if errors.Is(err, db.ErrNotFound) {
		h.userNotFound(w, r, name)
		return
	}
	if err != nil {
		h.log().Error("look up profile", "path", r.URL.Path, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if moved {
		redirect(w, canonicalURL(profile, r.URL.RawQuery), http.StatusFound)
		return
	}
	token, fresh := csrf.Token(r)
	body, err := h.page(r, profile, token)
	if err != nil {
		h.log().Error("render profile", "path", r.URL.Path, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	// Only the owner's own view carries a form, so nobody else is handed a token.
	if fresh && strings.Contains(body, token) {
		csrf.SetCookie(w, r, token)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func (h *Handler) serveID(w http.ResponseWriter, r *http.Request, raw string) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		h.userNotFound(w, r, raw)
		return
	}
	profile, err := h.deps.DB.ProfileByID(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		h.userNotFound(w, r, raw)
		return
	}
	if err != nil {
		h.log().Error("look up profile", "path", r.URL.Path, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	redirect(w, canonicalURL(profile, r.URL.RawQuery), http.StatusFound)
}

func canonicalURL(profile *db.Profile, query string) string {
	target := Prefix + url.PathEscape(profile.URLName())
	if query != "" {
		target += "?" + query
	}
	return target
}

func (h *Handler) page(r *http.Request, profile *db.Profile, token string) (string, error) {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		return "", errors.New("userpage: the request carries no site")
	}
	viewer := auth.FromContext(ctx)
	loc := h.deps.Bundle.For(ctx)

	data, err := h.data(r, loc, current, profile, viewer)
	if err != nil {
		return "", err
	}
	if data.IsSelf {
		data.CSRF = token
	}
	render := shell.New(loc, h.deps.Assets)
	content, err := render.Profile(data)
	if err != nil {
		return "", err
	}

	theme, err := site.ThemeURLByID(ctx, h.deps.DB, current.SystemThemeID)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	err = render.SystemPage(&out, shell.System{
		Title:     data.DisplayName,
		SiteTitle: siteTitle(current),
		ThemeURL:  theme,
		BodyClass: "wikit-page",
		Content:   content,
	})
	return out.String(), err
}

// A unique display name and the old id-prefixed links still resolve, but as
// moved, so the address bar always ends on the username.
func (h *Handler) lookup(r *http.Request, name string) (*db.Profile, bool, error) {
	ctx := r.Context()
	profile, err := h.deps.DB.ProfileByName(ctx, name)
	if !errors.Is(err, db.ErrNotFound) {
		return profile, false, err
	}
	if canonical := wikidot.CanonicalizeUsername(name); canonical != name && canonical != "" {
		profile, err = h.deps.DB.ProfileByName(ctx, canonical)
		if !errors.Is(err, db.ErrNotFound) {
			return profile, false, err
		}
	}
	profile, err = h.deps.DB.ProfileByDisplayName(ctx, name)
	if !errors.Is(err, db.ErrNotFound) {
		return profile, err == nil, err
	}
	if id, ok := numericID(name); ok {
		profile, err = h.deps.DB.ProfileByID(ctx, id)
		return profile, err == nil, err
	}
	return nil, false, db.ErrNotFound
}

func numericID(name string) (int64, bool) {
	digits, rest, found := strings.Cut(name, "-")
	if !found || rest == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || id < 0 {
		return 0, false
	}
	return id, true
}

func (h *Handler) data(r *http.Request, loc *i18n.Localizer, current *db.Site,
	profile *db.Profile, viewer *db.User) (shell.Profile, error) {

	ctx := r.Context()
	data := shell.Profile{
		ID:          profile.ID,
		ProfileURL:  Prefix + url.PathEscape(profile.URLName()),
		DisplayName: displayName(profile),
		Avatar:      avatar(profile),
		AuthIcon:    authIcon(current),
		SiteTitle:   siteTitle(current),
		FromWikidot: profile.Type == printuser.TypeWikidot,
		IsBot:       profile.Type == printuser.TypeBot,
		FullName:    strings.TrimSpace(profile.FirstName + " " + profile.LastName),
		Bio:         profile.Bio,
		JoinedAt:    profile.DateJoined,
		TimeZone:    site.Zone(ctx),
	}

	if profile.Deleted() {
		return h.deletedData(r, loc, current, profile, viewer, data)
	}

	titles, err := h.titles(ctx, loc, profile)
	if err != nil {
		return shell.Profile{}, err
	}
	data.Subtitle = strings.Join(titles, ", ")

	if viewer != nil && viewer.ID != profile.ID {
		blocked, err := h.deps.DB.DirectMessageBlocked(ctx, viewer.ID, profile.ID)
		if err != nil {
			return shell.Profile{}, err
		}
		data.CanDirectMessage = true
		data.IsBlocked = blocked
		config, err := wikijson.Marshal(wikijson.Object{
			{Key: "userId", Value: profile.ID},
			{Key: "isBlocked", Value: blocked},
		})
		if err != nil {
			return shell.Profile{}, err
		}
		data.ActionsConfig = config
	}
	data.IsSelf = viewer != nil && viewer.ID == profile.ID
	if data.IsSelf {
		if data.Unread, err = unreadOf(ctx, h.deps.DB, viewer.ID); err != nil {
			return shell.Profile{}, err
		}
	}

	data.Tab = tabOf(r)
	data.Tabs = tabs(r, loc, data.Tab)
	data.PinLimit = db.MaxPins
	if err := h.extras(ctx, profile, &data); err != nil {
		return shell.Profile{}, err
	}

	span, from, to := windowOf(r, site.Zone(ctx))
	switch data.Tab {
	case shell.ProfileTabEdits:
		data.Edits, err = h.edits(r, loc, current, profile, viewer, span)
		data.Edits.Tab, data.Edits.From, data.Edits.To = data.Tab, from, to
	case shell.ProfileTabPosts:
		data.Posts, err = h.posts(r, loc, current, profile, viewer, span, true)
		data.Posts.Tab, data.Posts.From, data.Posts.To = data.Tab, from, to
	case shell.ProfileTabPages:
		var all []shell.ProfilePage
		all, err = h.pages(ctx, current, profile, viewer, false, span)
		page, pages := pageOf(r, pagesParam, len(all))
		data.Pages = all[min(len(all), (page-1)*historyPerPage):min(len(all), page*historyPerPage)]
		data.PagesPagination = listpages.PaginationLinks(loc, pageHref(r, pagesParam), page, pages)
		data.PagesFrom, data.PagesTo = from, to
	default:
		if h.showsPins(ctx, profile.ID) {
			data.Pins, err = h.pages(ctx, current, profile, viewer, true, window{})
			if err == nil && data.IsSelf {
				data.PinPicker = true
				data.PinChoices, err = h.pages(ctx, current, profile, viewer, false, window{})
			}
		}
		if err == nil {
			data.Folders, err = h.favouriteFolders(ctx, loc, current, profile, viewer, data.ProfileURL)
			data.OpenFolder, data.FolderPagination, data.FolderAsked = openFolder(r, loc, data.Folders)
		}
		if err == nil && h.showsStats(ctx, profile.ID) {
			err = h.activity(r, loc, current, profile, viewer, &data)
		}
		if err != nil {
			return shell.Profile{}, err
		}
		data.Roles, err = h.roles(ctx, current, profile, data.IsSelf)
		data.RolesShown = db.MaxShownRoleSites
		for _, one := range data.Roles {
			if one.Folded {
				data.RolesFolded++
			}
		}
		if err == nil && profile.Bio != "" {
			data.BioHTML, err = h.bio(r, loc, current, profile, viewer)
		}
		if err == nil {
			data.PluginBadges, data.PluginSections, err = h.pluginSections(r, loc, current, profile, viewer)
		}
	}
	if err != nil {
		return shell.Profile{}, err
	}
	return data, nil
}

const historyPerPage = 10

const (
	tabParam   = "tab"
	editsParam = "edits"
	postsParam = "posts"
	pagesParam = "pages"
)

func tabOf(r *http.Request) string {
	switch tab := r.URL.Query().Get(tabParam); tab {
	case shell.ProfileTabEdits, shell.ProfileTabPosts, shell.ProfileTabPages:
		return tab
	}
	return shell.ProfileTabAbout
}

func tabs(r *http.Request, loc *i18n.Localizer, active string) []shell.ProfileTab {
	all := []struct{ tab, label string }{
		{shell.ProfileTabAbout, "profile.tab-about"},
		{shell.ProfileTabPages, "profile.tab-pages"},
		{shell.ProfileTabEdits, "profile.tab-edits"},
		{shell.ProfileTabPosts, "profile.tab-posts"},
	}
	out := make([]shell.ProfileTab, 0, len(all))
	for _, t := range all {
		href := r.URL.EscapedPath()
		if t.tab != shell.ProfileTabAbout {
			href += "?" + tabParam + "=" + t.tab
		}
		out = append(out, shell.ProfileTab{Label: loc.T(t.label), URL: href, Active: t.tab == active})
	}
	return out
}

type siteSet struct {
	all     []db.Site
	byID    map[int64]*db.Site
	current *db.Site
}

func (h *Handler) siteSet(ctx context.Context, current *db.Site) (*siteSet, error) {
	all, err := h.deps.DB.Sites(ctx)
	if err != nil {
		return nil, err
	}
	s := &siteSet{all: all, byID: make(map[int64]*db.Site, len(all)), current: current}
	for i := range all {
		s.byID[all[i].ID] = &all[i]
	}
	return s, nil
}

func (s *siteSet) of(id int64) *db.Site {
	if one, ok := s.byID[id]; ok {
		return one
	}
	return s.current
}

func (s *siteSet) href(one *db.Site, path string) string {
	if one.ID == s.current.ID {
		return path
	}
	return "//" + one.Domain + path
}

// The history is read through the viewer's permissions rather than the profile
// owner's, so a page one visitor may not see stays off the other's profile.
func (h *Handler) edits(r *http.Request, loc *i18n.Localizer, current *db.Site,
	profile *db.Profile, viewer *db.User, span window) (shell.ProfileFeed, error) {

	ctx := r.Context()
	sites, err := h.siteSet(ctx, current)
	if err != nil {
		return shell.ProfileFeed{}, err
	}
	hidden := make(map[int64][]string, len(sites.all))
	for i := range sites.all {
		one := &sites.all[i]
		if hidden[one.ID], err = repo.HiddenCategoriesOn(ctx, h.deps.DB, one, viewer); err != nil {
			return shell.ProfileFeed{}, err
		}
	}
	filter := db.SiteChangeFilter{
		AllSites:     true,
		HiddenBySite: hidden,
		HasUser:      true,
		UserIDs:      []int64{profile.ID},
		From:         span.from,
		Before:       span.before,
	}
	if span.site != nil {
		filter.AllSites, filter.SiteID, filter.Hidden = false, *span.site, hidden[*span.site]
	}
	offset, limit := 0, span.limit
	feed := shell.ProfileFeed{}
	if limit == 0 {
		total, err := h.deps.DB.SiteChangeCount(ctx, filter)
		if err != nil {
			return shell.ProfileFeed{}, err
		}
		page, pages := pageOf(r, editsParam, total)
		offset, limit = (page-1)*historyPerPage, historyPerPage
		feed.Pagination = listpages.PaginationLinks(loc, pageHref(r, editsParam), page, pages)
	}
	changes, err := h.deps.DB.SiteChanges(ctx, filter, offset, limit)
	if err != nil {
		return shell.ProfileFeed{}, err
	}
	feed.Items = make([]shell.ProfileItem, 0, len(changes))
	users := func(ids []int64) ([]db.User, error) { return h.deps.DB.UsersByIDs(ctx, ids) }
	for _, c := range changes {
		entry, err := changelog.Of(loc, users, c)
		if err != nil {
			return shell.ProfileFeed{}, err
		}
		article := db.Article{Category: c.ArticleCategory, Name: c.ArticleName, Title: c.ArticleTitle}
		on := sites.of(c.SiteID)
		feed.Items = append(feed.Items, shell.ProfileItem{
			URL:   sites.href(on, "/"+article.FullName()),
			Title: article.DisplayName(),
			Site:  on.Title,
			At:    c.CreatedAt,
			Flags: profileFlags(entry.Flags),
			Rev:   "#" + strconv.Itoa(c.RevNumber),
		})
	}
	return feed, nil
}

func profileFlags(flags []changelog.Flag) []shell.ProfileFlag {
	out := make([]shell.ProfileFlag, 0, len(flags))
	for _, f := range flags {
		out = append(out, shell.ProfileFlag{ID: f.ID, Desc: f.Desc})
	}
	return out
}

func (h *Handler) posts(r *http.Request, loc *i18n.Localizer, current *db.Site,
	profile *db.Profile, viewer *db.User, span window, withContent bool) (shell.ProfileFeed, error) {

	ctx := r.Context()
	sites, err := h.siteSet(ctx, current)
	if err != nil {
		return shell.ProfileFeed{}, err
	}
	var on []db.Site
	for _, one := range sites.all {
		if span.site == nil || one.ID == *span.site {
			on = append(on, one)
		}
	}
	ids, commentSites, err := repo.ReadablePosts(ctx, h.deps.DB, on, viewer)
	if err != nil {
		return shell.ProfileFeed{}, err
	}

	offset, limit := 0, span.limit
	feed := shell.ProfileFeed{}
	if limit == 0 {
		total, err := h.deps.DB.UserPostCount(ctx, profile.ID, ids, commentSites, span.from, span.before)
		if err != nil {
			return shell.ProfileFeed{}, err
		}
		page, pages := pageOf(r, postsParam, total)
		offset, limit = (page-1)*historyPerPage, historyPerPage
		feed.Pagination = listpages.PaginationLinks(loc, pageHref(r, postsParam), page, pages)
	}
	posts, err := h.deps.DB.UserPosts(ctx, profile.ID, ids, commentSites, span.from, span.before, offset, limit)
	if err != nil {
		return shell.ProfileFeed{}, err
	}
	feed.Items = make([]shell.ProfileItem, 0, len(posts))
	if !withContent {
		for _, p := range posts {
			on := sites.of(p.SiteID)
			feed.Items = append(feed.Items, shell.ProfileItem{
				URL:   sites.href(on, threadURL(p.ThreadID, threadName(p))+"#post-"+strconv.FormatInt(p.ID, 10)),
				Title: threadName(p),
				Site:  on.Title,
				At:    p.CreatedAt,
			})
		}
		return feed, nil
	}

	postIDs := make([]int64, 0, len(posts))
	for _, p := range posts {
		postIDs = append(postIDs, p.ID)
	}
	contents, err := h.deps.DB.ForumPostContents(ctx, postIDs)
	if err != nil {
		return shell.ProfileFeed{}, err
	}

	envs := map[int64]*pagerender.Env{}
	for _, p := range posts {
		on := sites.of(p.SiteID)
		// A post renders against the site it was written on, so its includes and
		// links resolve there rather than on the site the profile is read from.
		env, ok := envs[on.ID]
		if !ok {
			env = pagerender.Deps{DB: h.deps.DB, Engine: h.deps.Engine, Icons: h.deps.Icons}.
				Env(site.WithSite(ctx, on), loc, on, viewer)
			envs[on.ID] = env
		}
		content, err := env.Message(contents[p.ID].Source)
		if err != nil {
			return shell.ProfileFeed{}, err
		}
		feed.Items = append(feed.Items, shell.ProfileItem{
			URL:     sites.href(on, threadURL(p.ThreadID, threadName(p))+"#post-"+strconv.FormatInt(p.ID, 10)),
			Title:   threadName(p),
			Site:    on.Title,
			At:      p.CreatedAt,
			Content: content,
		})
	}
	return feed, nil
}

func (h *Handler) roles(ctx context.Context, current *db.Site, profile *db.Profile, self bool) ([]shell.ProfileRoles, error) {
	bySite, err := h.deps.DB.RolesOfUserOnEverySite(ctx, profile.ID)
	if err != nil || len(bySite) == 0 {
		return nil, err
	}
	sites, err := h.siteSet(ctx, current)
	if err != nil {
		return nil, err
	}
	var alone []int64
	if self {
		if alone, err = h.deps.DB.SitesOnlyUserRuns(ctx, profile.ID); err != nil {
			return nil, err
		}
	}
	out := make([]shell.ProfileRoles, 0, len(bySite))
	for _, one := range bySite {
		on, ok := sites.byID[one.SiteID]
		if !ok {
			continue
		}
		names := make([]string, 0, len(one.Roles))
		for _, role := range one.Roles {
			names = append(names, firstNonEmpty(role.Name, role.Slug))
		}
		entry := shell.ProfileRoles{SiteID: on.ID, Site: on.Title, Slug: on.Slug, URL: sites.href(on, "/"),
			Names: strings.Join(names, ", "), LastStaff: slices.Contains(alone, on.ID)}
		if on.ID == current.ID {
			out = append([]shell.ProfileRoles{entry}, out...)
			continue
		}
		out = append(out, entry)
	}
	foldRoles(out, h.shownRoleSites(ctx, profile.ID))
	return out, nil
}

func foldRoles(all []shell.ProfileRoles, picked []int64) {
	if len(all) <= db.MaxShownRoleSites {
		return
	}
	shown := 0
	for i := range all {
		if slices.Contains(picked, all[i].SiteID) {
			all[i].Shown = true
			shown++
		}
	}
	for i := range all {
		if !all[i].Shown && shown < db.MaxShownRoleSites {
			all[i].Shown = true
			shown++
		}
		all[i].Folded = !all[i].Shown
	}
	slices.SortStableFunc(all, func(a, b shell.ProfileRoles) int {
		switch {
		case a.Shown == b.Shown:
			return 0
		case a.Shown:
			return -1
		}
		return 1
	})
}

func (h *Handler) shownRoleSites(ctx context.Context, userID int64) []int64 {
	raw, err := h.deps.DB.UserPreference(ctx, userID, profileSection, db.ShownRoleSitesName)
	if err != nil {
		return nil
	}
	var out []int64
	for _, one := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(one, 10, 64); err == nil && len(out) < db.MaxShownRoleSites {
			out = append(out, id)
		}
	}
	return out
}

func pageOf(r *http.Request, key string, total int) (page, pages int) {
	pages = max(1, (total+historyPerPage-1)/historyPerPage)
	page, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || page < 1 {
		page = 1
	}
	return min(page, pages), pages
}

// The other section's page has to survive, so the link is the request's own
// query with one key replaced.
func pageHref(r *http.Request, key string) func(int) string {
	return func(p int) string {
		q := r.URL.Query()
		q.Set(key, strconv.Itoa(p))
		return escape.HTML(r.URL.EscapedPath() + "?" + q.Encode())
	}
}

// A comment thread carries the name the article was created with, so the
// article's own title is the one a reader recognises.
func threadName(p db.UserPost) string {
	if p.ThreadCategoryID == nil && p.ArticleName != nil {
		article := db.Article{Category: deref(p.ArticleCategory), Name: deref(p.ArticleName), Title: deref(p.ArticleTitle)}
		return article.DisplayName()
	}
	return p.ThreadName
}

func threadURL(id int64, name string) string {
	return "/forum/t-" + strconv.FormatInt(id, 10) + "/" + wikidot.Normalize(name)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// The two states that outrank every role are answered first, the way the chip
// beside a name answers them.
func (h *Handler) titles(ctx context.Context, loc *i18n.Localizer, profile *db.Profile) ([]string, error) {
	active := profile.ActiveAt(time.Now())
	switch {
	case !active && profile.Type == printuser.TypeWikidot:
		return []string{loc.T("user-inactive-title")}, nil
	case !active:
		return []string{loc.T("user-banned-title")}, nil
	case profile.Type == printuser.TypeBot:
		return []string{loc.T("user-bot-title")}, nil
	}
	rs, err := h.deps.DB.RolesByUser(ctx, siteID(ctx), profile.ID)
	if err != nil {
		return nil, err
	}
	return roles.ShowcaseOf(rs).Titles, nil
}

func (h *Handler) bio(r *http.Request, loc *i18n.Localizer, current *db.Site,
	profile *db.Profile, viewer *db.User) (string, error) {

	env := pagerender.Deps{DB: h.deps.DB, Engine: h.deps.Engine, Icons: h.deps.Icons}.
		Env(r.Context(), loc, current, viewer)
	pc := page.NewContext(nil, nil, nil, viewer)
	info, err := env.PageInfo(nil)
	if err != nil {
		return "", err
	}
	html, err := env.HTML(profile.Bio, info, env.Callbacks(nil, pc), renderer.ModeInline)
	if err != nil {
		return "", err
	}
	return html.Body, nil
}

func displayName(p *db.Profile) string {
	if p.Type == printuser.TypeWikidot {
		return "wd:" + firstNonEmpty(p.DisplayName, p.WikidotUsername)
	}
	return firstNonEmpty(p.DisplayName, p.Username)
}

const productName = "ProjectWikit"

func siteTitle(s *db.Site) string {
	if s.Title == "" {
		return productName
	}
	return s.Title
}

func authIcon(s *db.Site) string {
	if s.AuthIcon == "" {
		return ""
	}
	return "/local--files/" + s.AuthIcon
}

func avatar(p *db.Profile) string {
	if p.Type == printuser.TypeWikidot {
		return printuser.WikidotAvatar
	}
	if p.Avatar == "" {
		return printuser.DefaultAvatar
	}
	return "/local--files/" + p.Avatar
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (h *Handler) userNotFound(w http.ResponseWriter, r *http.Request, name string) {
	loc := h.deps.Bundle.For(r.Context())
	shell.New(loc, h.deps.Assets).MissingUser(w, r, loc.T("system.user-not-found", "name", name))
}

func siteID(ctx context.Context) int64 {
	if current := site.FromContext(ctx); current != nil {
		return current.ID
	}
	return 0
}

const (
	profileSection = "profile"
	showPinsName   = "show_pins"
	pagesListed    = 2000
)

func (h *Handler) showsPins(ctx context.Context, userID int64) bool {
	raw, err := h.deps.DB.UserPreference(ctx, userID, profileSection, showPinsName)
	return err != nil || raw != "False"
}

func (h *Handler) extras(ctx context.Context, profile *db.Profile, data *shell.Profile) error {
	fields, links, err := h.deps.DB.ProfileExtras(ctx, profile.ID)
	if err != nil {
		return err
	}
	for _, f := range fields {
		one := shell.ProfileField{Key: f.Label, Value: f.Value}
		if f.Label == "website" {
			website, _ := social.Find("website")
			one.Href = social.Href(website, f.Value)
		}
		data.Fields = append(data.Fields, one)
	}
	for _, l := range links {
		p, ok := social.Find(l.Platform)
		if !ok {
			p, _ = social.Find("other")
		}
		one := shell.ProfileSocial{Name: p.Name, Value: l.Value, Href: social.Href(p, l.Value), FA: p.FA, Color: p.Color}
		if p.Icon != "" {
			one.Icon = h.deps.Assets.URL("images/social/" + p.Icon + ".svg")
		}
		data.Socials = append(data.Socials, one)
	}
	return nil
}

// Pages are read through the viewer's permissions, the same as the history, so
// a page in a category they may not see stays off the list.
func (h *Handler) pages(ctx context.Context, current *db.Site, profile *db.Profile, viewer *db.User, pinned bool, span window) ([]shell.ProfilePage, error) {
	found, err := h.deps.DB.AuthoredPages(ctx, profile.ID, pinned, span.from, span.before, pagesListed)
	if err != nil {
		return nil, err
	}
	sites, err := h.siteSet(ctx, current)
	if err != nil {
		return nil, err
	}
	hidden := map[int64][]string{}
	out := make([]shell.ProfilePage, 0, len(found))
	for _, p := range found {
		on := sites.of(p.SiteID)
		if _, ok := hidden[on.ID]; !ok {
			if hidden[on.ID], err = repo.HiddenCategoriesOn(ctx, h.deps.DB, on, viewer); err != nil {
				return nil, err
			}
		}
		if slices.Contains(hidden[on.ID], p.Category) {
			continue
		}
		out = append(out, shell.ProfilePage{
			ArticleID: p.ArticleID, Title: p.Title, URL: sites.href(on, p.Path),
			Site: on.Title, At: p.CreatedAt, Pinned: p.Pinned,
		})
	}
	return out, nil
}

func (h *Handler) deletedData(r *http.Request, loc *i18n.Localizer, current *db.Site,
	profile *db.Profile, viewer *db.User, data shell.Profile) (shell.Profile, error) {

	ctx := r.Context()
	data.Deleted = true
	data.DisplayName = loc.T("user-deleted")
	data.Avatar = printuser.DeletedAvatar
	data.FromWikidot, data.FullName, data.Bio = false, "", ""
	deletion, err := h.deps.DB.AccountDeletion(ctx, profile.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return shell.Profile{}, err
	}
	if deletion != nil {
		data.Subtitle = loc.T("profile.deleted-on", "when", deletion.DeletedAt.In(site.Zone(ctx)).Format("2006-01-02"))
	}

	data.Tab = tabOf(r)
	data.Tabs = tabs(r, loc, data.Tab)
	span, from, to := windowOf(r, site.Zone(ctx))
	switch data.Tab {
	case shell.ProfileTabEdits:
		data.Edits, err = h.edits(r, loc, current, profile, viewer, span)
		data.Edits.Tab, data.Edits.From, data.Edits.To = data.Tab, from, to
	case shell.ProfileTabPosts:
		data.Posts, err = h.posts(r, loc, current, profile, viewer, span, true)
		data.Posts.Tab, data.Posts.From, data.Posts.To = data.Tab, from, to
	case shell.ProfileTabPages:
		var all []shell.ProfilePage
		all, err = h.pages(ctx, current, profile, viewer, false, span)
		page, pages := pageOf(r, pagesParam, len(all))
		data.Pages = all[min(len(all), (page-1)*historyPerPage):min(len(all), page*historyPerPage)]
		data.PagesPagination = listpages.PaginationLinks(loc, pageHref(r, pagesParam), page, pages)
		data.PagesFrom, data.PagesTo = from, to
	default:
		err = h.activity(r, loc, current, profile, viewer, &data)
	}
	if err != nil {
		return shell.Profile{}, err
	}
	return data, nil
}
