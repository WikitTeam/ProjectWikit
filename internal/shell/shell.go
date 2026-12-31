// Package shell renders the HTML page that a rendered article is placed into.
package shell

import (
	"embed"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/static"
	"github.com/WikitTeam/ProjectWikit/internal/timezone"
	wikitm "github.com/WikitTeam/wikit-markup"
)

const (
	licenseURL  = "http://creativecommons.org/licenses/by-sa/3.0/"
	licenseName = "Creative Commons Attribution-ShareAlike 3.0 License"
)

//go:embed templates/*.html
var files embed.FS

// text/template rather than html/template because Go's escaper picks and spells
// different characters than these pages do, and the output is compared byte for
// byte.
var tmpl = template.Must(template.New("shell").Funcs(template.FuncMap{
	"esc":   escape.HTML,
	"escjs": escape.JS,
	"sub":   func(a, b int) int { return a - b },
	"feed":  newFeed,
	// Inline and ahead of the bundle, since a reader can click a footnote
	// before any deferred script would have run.
	"wikitmScript": func() string { return "<script>" + wikitm.Script + "</script>" },
}).ParseFS(files, "templates/*.html"))

type Breadcrumb struct {
	URL   string
	Title string
}

type Tag struct {
	Name     string
	FullName string
}

// Hidden marks the tags Wikidot keeps out of the tag block.
func (t Tag) Hidden() bool { return strings.HasPrefix(t.Name, "_") }

type TagCategory struct {
	Name string
	Tags []Tag
}

// Data is one page's worth of shell. NavTop, NavSide and Content arrive as
// rendered HTML and are written through untouched.
type Data struct {
	SiteName     string
	SiteHeadline string
	SiteTitle    string
	SiteIcon     string

	License string

	OGTitle       string
	OGDescription string
	OGImage       string
	OGURL         string

	NoIndex     bool
	GoogleTagID string

	ThemeURL       string
	NoBaseStyle    bool
	ComputedStyles []string

	NavTop  string
	NavSide string
	Framed  bool
	Shadow  bool
	Lang    string

	Title         string
	Content       string
	Breadcrumbs   []Breadcrumb
	TagCategories []TagCategory

	RevNumber int
	UpdatedAt time.Time
	TimeZone  *time.Location

	LoginStatusConfig string
	OptionsConfig     string
}

type NotFound struct {
	PageID      string
	AllowCreate bool
	Options     string
}

type Renderer struct {
	loc    *i18n.Localizer
	assets *static.Assets
}

func New(loc *i18n.Localizer, assets *static.Assets) *Renderer {
	return &Renderer{loc: loc, assets: assets}
}

func (r *Renderer) Page(w io.Writer, d Data) error {
	return tmpl.ExecuteTemplate(w, "page.html", view{Data: d, r: r})
}

func (r *Renderer) SiteFrame(w io.Writer, d Data) error {
	return tmpl.ExecuteTemplate(w, "site_frame.html", view{Data: d, r: r})
}

func (r *Renderer) Print(w io.Writer, d Data) error {
	return tmpl.ExecuteTemplate(w, "page_print.html", view{Data: d, r: r})
}

func (r *Renderer) NotFound(d NotFound) (string, error) {
	return r.execute("page_404.html", struct {
		AllowCreate bool
		Options     string
		Message     string
	}{
		AllowCreate: d.AllowCreate,
		Options:     d.Options,
		Message:     r.loc.T("page.not-found", "page", em(d.PageID)),
	})
}

func (r *Renderer) Forbidden(pageID string) (string, error) {
	return r.execute("page_403.html", struct{ Message string }{
		Message: r.loc.T("page.forbidden", "page", em(pageID)),
	})
}

func (r *Renderer) execute(name string, data any) (string, error) {
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, name, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func em(s string) string { return "<em>" + escape.HTML(s) + "</em>" }

func orUTC(zone *time.Location) *time.Location {
	if zone == nil {
		return time.UTC
	}
	return zone
}

type view struct {
	Data
	r *Renderer
}

func (v view) Lang() string { return v.r.loc.Lang() }

func (v view) T(id string, args ...any) string { return v.r.loc.T(id, args...) }

func (v view) Asset(name string) string { return v.r.assets.URL(name) }

func (v view) LicenseHTML() string {
	if v.Data.License != "" {
		return v.Data.License
	}
	return v.T("page.license", "link",
		`<a href="`+licenseURL+`" target="_blank">`+licenseName+`</a>`)
}

func (v view) PageInfo() string {
	date := `<span class="odate w-date" data-timestamp="` +
		strconv.FormatInt(v.UpdatedAt.Unix(), 10) + `000" data-format="` +
		escape.HTML(v.T("page.date-format-js")) + `" style="display: inline">` +
		escape.HTML(v.date()) + `</span>`
	return v.T("page.page-info", "rev", v.RevNumber, "date", date)
}

func (v view) date() string {
	at := v.UpdatedAt.In(orUTC(v.TimeZone))
	return v.T("page.date-format",
		"year", strconv.Itoa(at.Year()),
		"month", strconv.Itoa(int(at.Month())),
		"day", strconv.Itoa(at.Day()),
		"hour", fmt.Sprintf("%02d", at.Hour()),
		"minute", fmt.Sprintf("%02d", at.Minute()),
		"zone", timezone.Label(at))
}

// System is the page the wiki's own pages sit in, which is not the one an
// article sits in.
type System struct {
	Title     string
	SiteTitle string
	ThemeURL  string
	Before    string
	Heading   string
	BodyClass string
	BackLink  bool
	Content   string

	Stylesheets []string
}

type Reactive struct {
	ThemeURL string
	Config   string
}

type ProfileField struct {
	Key   string
	Value string
	Href  string
}

type ProfileSocial struct {
	Name  string
	Value string
	Href  string
	Icon  string
	FA    string
	Color string
}

type ProfilePage struct {
	ArticleID int64
	Title     string
	URL       string
	Site      string
	At        time.Time
	Pinned    bool
}

type ProfileFolder struct {
	Key   string
	Name  string
	URL   string
	Count int
	Pages []ProfilePage
}

type ActivityCell struct {
	Date  string
	Count int
	Level int
	Blank bool
}

type ProfileActivity struct {
	Weeks   [][]ActivityCell
	Months  []ActivityMonth
	Total   int
	Summary string
	From    string
	To      string
}

type YearChoice struct {
	Value  string
	Label  string
	Picked bool
}

type ActivityMonth struct {
	Column int
	Label  string
}

type ProfileStats struct {
	Pages int
	Score string
	Edits int
	Posts int
}

type ScoreTrend struct {
	Path    string
	Zero    float64
	Max     string
	Min     string
	From    string
	To      string
	Current string
	Points  string
}

type SiteChoice struct {
	Slug   string
	Title  string
	Picked bool
}

type Profile struct {
	ID          int64
	Deleted     bool
	ProfileURL  string
	DisplayName string
	Avatar      string
	Subtitle    string
	AuthIcon    string
	SiteTitle   string

	IsSelf           bool
	Unread           Unread
	CanDirectMessage bool
	IsBlocked        bool
	ActionsConfig    string

	FromWikidot bool
	IsBot       bool
	FullName    string
	Bio         string
	BioHTML     string
	JoinedAt    time.Time
	TimeZone    *time.Location

	Fields     []ProfileField
	Socials    []ProfileSocial
	Activity   *ProfileActivity
	Stats      *ProfileStats
	Trend      *ScoreTrend
	Sites      []SiteChoice
	Years      []YearChoice
	Pins       []ProfilePage
	PinChoices []ProfilePage
	PinPicker  bool
	Folders    []ProfileFolder

	FolderAsked      bool
	OpenFolder       *ProfileFolder
	FolderPagination string
	Pages            []ProfilePage
	PinLimit         int
	CSRF             string

	Tab         string
	Tabs        []ProfileTab
	Roles       []ProfileRoles
	RolesFolded int
	RolesShown  int
	Edits       ProfileFeed
	Posts       ProfileFeed

	PagesFrom, PagesTo string
	PagesPagination    string

	PluginSections []PluginSection
	PluginBadges   []PluginSection
}

const (
	SettingsTabBasic    = ""
	SettingsTabEmail    = "email"
	SettingsTabPassword = "password"
	SettingsTabDevices  = "devices"
	SettingsTabNotify   = "notify"
	SettingsTabAccount  = "account"
)

const (
	ProfileTabAbout = ""
	ProfileTabEdits = "edits"
	ProfileTabPosts = "posts"
	ProfileTabPages = "pages"
)

type Unread struct {
	Notices  int
	Comments int
	Messages int
}

type Mute struct {
	ArticleID int64
	ThreadID  int64
	UserID    int64
	Title     string
	URL       string
	Site      string
}

type ProfileLinkRow struct {
	Platform string
	Value    string
}

type PlatformChoice struct {
	Key  string
	Name string
}

type NotifyChoice struct {
	Kind string
	On   bool
}

type ProfileTab struct {
	Label  string
	URL    string
	Active bool
}

type ProfileRoles struct {
	SiteID    int64
	Site      string
	Slug      string
	URL       string
	Names     string
	Folded    bool
	Shown     bool
	LastStaff bool
}

type ProfileFeed struct {
	Items      []ProfileItem
	Pagination string

	Tab, From, To string
}

type ProfileFlag struct {
	ID   string
	Desc string
}

type ProfileItem struct {
	URL     string
	Title   string
	Site    string
	At      time.Time
	Flags   []ProfileFlag
	Rev     string
	Content string
}

type feed struct {
	View  profileView
	Label string
	Feed  ProfileFeed
	Empty string
}

func newFeed(v profileView, label string, f ProfileFeed, empty string) feed {
	return feed{View: v, Label: label, Feed: f, Empty: empty}
}

type Login struct {
	AuthIcon     string
	SiteTitle    string
	SignupClosed bool

	Username string
	CSRF     string
	Error    string
}

type Signup struct {
	AuthIcon  string
	SiteTitle string
	Notice    string

	Username  string
	Email     string
	IsWikidot bool
	Sent      bool
	Closed    bool
	CSRF      string
	Error     string
}

type Notice struct {
	AuthIcon   string
	SiteTitle  string
	Heading    string
	Body       string
	ActionURL  string
	GoURL      string
	ActionText string
	CSRF       string
	LinkURL    string
	LinkText   string
}

type Reset struct {
	Stage     string
	AuthIcon  string
	SiteTitle string
	Help      string
	Email     string
	Finished  bool
	CSRF      string
	Error     string
}

type Accept struct {
	Username  string
	Email     string
	IsWikidot bool
	Sent      bool
	CSRF      string
	Error     string
	Fatal     bool
}

type ProfileEdit struct {
	AuthIcon    string
	SiteTitle   string
	DisplayName string
	Avatar      string
	ProfileURL  string

	FullName string
	Bio      string
	Unread   Unread
	Notify   []NotifyChoice
	Mutes    []Mute

	Fields    []ProfileField
	Links     []ProfileLinkRow
	Platforms []PlatformChoice
	ShowPins  bool
	ShowStats bool
	ShowTrend bool

	AdvancedEditor bool
	Language       string
	Languages      []i18n.Choice

	Email          string
	EmailVerified  bool
	EmailPending   string
	EmailHeld      string
	EmailHeldUntil *time.Time
	CanRename      bool

	Devices []Device

	Deletion *Deletion

	Tab  string
	Tabs []ProfileTab

	Said  string
	CSRF  string
	Error string
	Saved bool
}

func (r *Renderer) SystemPage(w io.Writer, d System) error {
	return tmpl.ExecuteTemplate(w, "system.html", systemView{System: d, r: r})
}

func (r *Renderer) Reactive(w io.Writer, d Reactive) error {
	return tmpl.ExecuteTemplate(w, "reactive.html", reactiveView{Reactive: d, r: r})
}

func (r *Renderer) Profile(d Profile) (string, error) {
	return r.execute("profile.html", profileView{Profile: d, r: r})
}

func (r *Renderer) ProfileEdit(d ProfileEdit) (string, error) {
	return r.execute("profile_edit.html", profileEditView{ProfileEdit: d, r: r})
}

func (r *Renderer) Login(d Login) (string, error) {
	return r.execute("login.html", loginView{Login: d, r: r})
}

func (r *Renderer) Signup(d Signup) (string, error) {
	return r.execute("signup.html", signupView{Signup: d, r: r})
}

func (r *Renderer) Accept(d Accept) (string, error) {
	return r.execute("accept.html", acceptView{Accept: d, r: r})
}

func (r *Renderer) Notice(d Notice) (string, error) {
	return r.execute("notice.html", noticeView{Notice: d, r: r})
}

type noticeView struct {
	Notice
	r *Renderer
}

func (v noticeView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v noticeView) Asset(name string) string        { return v.r.assets.URL(name) }

func (r *Renderer) Reset(d Reset) (string, error) {
	return r.execute("reset.html", resetView{Reset: d, r: r})
}

type resetView struct {
	Reset
	r *Renderer
}

func (v resetView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v resetView) Asset(name string) string        { return v.r.assets.URL(name) }

type signupView struct {
	Signup
	r *Renderer
}

func (v signupView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v signupView) Asset(name string) string        { return v.r.assets.URL(name) }

type acceptView struct {
	Accept
	r *Renderer
}

func (v acceptView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v acceptView) Asset(name string) string        { return v.r.assets.URL(name) }

type loginView struct {
	Login
	r *Renderer
}

func (v loginView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v loginView) Asset(name string) string        { return v.r.assets.URL(name) }

type profileEditView struct {
	ProfileEdit
	r *Renderer
}

func (v profileEditView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v profileEditView) Asset(name string) string        { return v.r.assets.URL(name) }
func (v profileEditView) Initial() string                 { return initial(v.DisplayName) }
func (v profileEditView) Nav() []ProfileTab {
	return v.r.personalNav(v.ProfileURL, navEdit, v.Unread)
}

func (v profileEditView) HoldNote() string {
	email := escape.HTML(v.EmailHeld)
	if v.EmailHeldUntil == nil {
		return v.T("profile.email-held-waiting", "email", email)
	}
	return v.T("profile.email-held", "email", email, "when", v.Time(*v.EmailHeldUntil))
}

// The text inside is only what shows before the script swaps in the reader's
// own clock, so it names its zone.
func (v profileEditView) Time(at any) string {
	var t time.Time
	switch x := at.(type) {
	case time.Time:
		t = x
	case *time.Time:
		if x == nil {
			return ""
		}
		t = *x
	default:
		return ""
	}
	t = t.UTC()
	return `<span class="odate w-date" data-timestamp="` +
		strconv.FormatInt(t.Unix(), 10) + `000" data-format="` +
		escape.HTML(v.T("profile.date-format-js")) + `" style="display: inline">` +
		escape.HTML(timezone.Label(t)+" "+t.Format("2006-01-02 15:04")) + `</span>`
}

type Deletion struct {
	Confirm    bool
	First      *time.Time
	ActiveDays int
	Sites      int
	Edits      int
	Posts      int
	Votes      int
	Pages      int
	Roles      []DeletionRoles
	Superuser  bool
	Blockers   []string
	Waiting    int
	Days       int
}

type DeletionRoles struct {
	Site  string
	Roles string
}

type Device struct {
	ID       int64
	Name     string
	Site     string
	Address  string
	SignedIn *time.Time
	Seen     time.Time
	Current  bool
}

type systemView struct {
	System
	r *Renderer
}

func (v systemView) Lang() string                    { return v.r.loc.Lang() }
func (v systemView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v systemView) Asset(name string) string        { return v.r.assets.URL(name) }

type reactiveView struct {
	Reactive
	r *Renderer
}

func (v reactiveView) Lang() string             { return v.r.loc.Lang() }
func (v reactiveView) Asset(name string) string { return v.r.assets.URL(name) }

type profileView struct {
	Profile
	r *Renderer
}

func (v profileView) T(id string, args ...any) string { return v.r.loc.T(id, args...) }
func (v profileView) Asset(name string) string        { return v.r.assets.URL(name) }

func (v profileView) Initial() string { return initial(v.DisplayName) }

func (v profileView) Nav() []ProfileTab {
	if !v.IsSelf {
		return nil
	}
	return v.r.personalNav(v.ProfileURL, navProfile, v.Unread)
}

const (
	navProfile = "profile"
	navEdit    = "edit-profile"
)

func (r *Renderer) personalNav(profileURL, here string, unread Unread) []ProfileTab {
	links := []struct {
		key, url string
		count    int
	}{
		{navProfile, profileURL, 0},
		{navEdit, "/-/profile/edit", 0},
		{"notifications", "/-/notifications", unread.Notices},
		{"comments", "/-/notifications/comments", unread.Comments},
		{"messages", "/-/messages", unread.Messages},
		{"favourites", "/-/favourites", 0},
		{"ratings", "/-/ratings", 0},
		{"liked-posts", "/-/liked-posts", 0},
		{"my-tickets", "/-/my-tickets", 0},
	}
	out := make([]ProfileTab, len(links))
	for i, l := range links {
		label := r.loc.T("nav." + l.key)
		if l.count > 0 {
			label = r.loc.T("nav.with-count", "label", label, "count", l.count)
		}
		out[i] = ProfileTab{Label: label, URL: l.url, Active: l.key == here}
	}
	return out
}

func initial(name string) string {
	for _, r := range name {
		return strings.ToUpper(string(r))
	}
	return ""
}

func (v profileView) ODate(at time.Time) string {
	return `<span class="odate w-date" data-timestamp="` +
		strconv.FormatInt(at.Unix(), 10) + `000" data-format="` +
		escape.HTML(v.T("profile.date-format-js")) + `" style="display: inline" data-ago-tip>` +
		escape.HTML(v.date(at)) + `</span>`
}

func (v profileView) date(at time.Time) string {
	at = at.In(orUTC(v.TimeZone))
	return v.T("profile.date-format",
		"year", strconv.Itoa(at.Year()),
		"month", strconv.Itoa(int(at.Month())),
		"day", strconv.Itoa(at.Day()))
}

func (r *Renderer) Missing(w http.ResponseWriter, req *http.Request, message string) {
	r.missing(w, req, r.loc.T("system.not-found-title"), message)
}

func (r *Renderer) MissingUser(w http.ResponseWriter, req *http.Request, message string) {
	r.missing(w, req, r.loc.T("system.user-not-found-title"), message)
}

func (r *Renderer) missing(w http.ResponseWriter, req *http.Request, heading, message string) {
	content, err := r.Notice(Notice{Heading: heading, Body: message, LinkURL: "/", LinkText: r.loc.T("system.back-home")})
	var out strings.Builder
	if err == nil {
		err = r.SystemPage(&out, System{Title: heading, BodyClass: "wikit-page", Content: content})
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	if req.Method != http.MethodHead {
		_, _ = io.WriteString(w, out.String())
	}
}

func SystemNotFound(bundle *i18n.Bundle, assets *static.Assets) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		loc := bundle.For(req.Context())
		name, _, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/-/"), "/")
		New(loc, assets).Missing(w, req, loc.T("system.category-not-found", "name", name))
	})
}

type PluginSection struct {
	Title string
	HTML  string
}
