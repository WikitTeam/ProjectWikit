package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/changelog"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/quota"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/site"
)

const dashboardRows = 8

const recentChangesPage = "/system:recent-changes"

type queueItem struct {
	Href  string
	Label string
	Count int
}

type changeRow struct {
	Flags     []changelog.Flag
	Rev       int
	Title     string
	Href      string
	User      string
	UserHref  string
	Comment   string
	CreatedAt time.Time
}

type actionRow struct {
	Action    string
	Screen    string
	User      string
	UserHref  string
	Label     string
	CreatedAt time.Time
}

func (h *Handler) index(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, granted perms.Set) error {
	ctx := r.Context()
	current := site.FromContext(ctx)

	settings, err := h.deps.DB.SiteSettings(ctx, current.ID)
	if err != nil {
		return err
	}
	queue, err := h.queue(ctx, loc, granted)
	if err != nil {
		return err
	}
	changes, err := h.recentChanges(ctx, loc)
	if err != nil {
		return err
	}

	usage, err := h.fileUsage(ctx, current)
	if err != nil {
		return err
	}

	data := map[string]any{
		"Files":       usage,
		"Site":        current,
		"Settings":    settings,
		"Queue":       queue,
		"Changes":     changes,
		"ChangesHref": recentChangesPage,
		"SiteHref":    Prefix + siteSlug + "/",
		"MaySite":     granted.Has(perms.ManageSite),
	}
	if granted.Has(perms.ViewActionsLog) {
		actions, err := h.recentActions(ctx)
		if err != nil {
			return err
		}
		data["Actions"] = actions
		data["ActionsHref"] = Prefix + adminLogSlug + "/"
	}
	if user := auth.FromContext(ctx); h.deps.Updates != nil && user != nil && user.IsSuperuser {
		data["Version"] = h.deps.Updates.Current
		data["CheckHref"] = Prefix + updateSlug + "/check"
		data["CSRF"] = csrf.Issue(w, r)
		data["Checked"] = h.checkResult(r, loc)
	}
	return h.page(w, r, loc, loc.T("admin.dashboard"), "dashboard.html", data)
}

type fileUsage struct {
	Count    int
	Size     string
	Used     string
	Quota    string
	MaxFile  string
	Percent  int
	Limited  bool
	Nearly   bool
	FilesURL string
}

// A site with no ceiling still shows the bar, empty, so the box keeps its shape
// whether or not a limit is set.
func (h *Handler) fileUsage(ctx context.Context, current *db.Site) (fileUsage, error) {
	count, size, err := h.deps.DB.SiteFileStats(ctx, current.ID)
	if err != nil {
		return fileUsage{}, err
	}
	used, err := h.deps.DB.SiteFileUsage(ctx, current.ID)
	if err != nil {
		return fileUsage{}, err
	}
	maxFile, siteQuota, err := h.deps.DB.SiteUploadLimit(ctx, current.ID)
	if err != nil {
		return fileUsage{}, err
	}
	policy := h.deps.Uploads
	if policy == nil {
		policy = &quota.Policy{}
	}
	limits := policy.For(current.Slug, quota.Rule{MaxFile: maxFile, SiteQuota: siteQuota})
	out := fileUsage{Count: count, Size: quota.Format(size), Used: quota.Format(used)}
	if limits.MaxFile > 0 {
		out.MaxFile = quota.Format(limits.MaxFile)
	}
	if limits.SiteQuota > 0 {
		out.Limited = true
		out.Quota = quota.Format(limits.SiteQuota)
		out.Percent = int(min(100, used*100/limits.SiteQuota))
		out.Nearly = out.Percent >= 90
	}
	return out, nil
}

func (h *Handler) queue(ctx context.Context, loc *i18n.Localizer, granted perms.Set) ([]queueItem, error) {
	var out []queueItem
	if granted.Has(perms.ViewUserReports) {
		_, total, err := h.deps.DB.AdminReports(ctx, siteID(ctx), db.ReportPending, 1, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, queueItem{Prefix + reportSlug + "/?status=" + db.ReportPending, loc.T("admin.reports"), total})
	}
	if granted.Has(perms.ViewUserTickets) {
		_, total, err := h.deps.DB.AdminTickets(ctx, siteID(ctx), db.TicketKind, db.TicketPending, 1, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, queueItem{Prefix + ticketSlug + "/?status=" + db.TicketPending, loc.T("admin.tickets"), total})
	}
	if granted.Has(perms.ReviewMembershipApplications) {
		_, total, err := h.deps.DB.AdminTickets(ctx, siteID(ctx), db.MembershipApplyKind, db.TicketPending, 1, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, queueItem{Prefix + membershipSlug + "/?status=" + db.TicketPending, loc.T("admin.membership"), total})
	}
	if granted.Has(perms.ManageUsers) {
		total, err := h.deps.DB.OpenInviteCount(ctx, siteID(ctx))
		if err != nil {
			return nil, err
		}
		out = append(out, queueItem{Prefix + inviteSlug + "/", loc.T("admin.open-invites"), total})
	}
	if granted.Has(perms.ManagePolls) {
		total, err := h.deps.DB.PendingPollCount(ctx, siteID(ctx))
		if err != nil {
			return nil, err
		}
		out = append(out, queueItem{Prefix + pollSlug + "/", loc.T("admin.pending-polls"), total})
	}
	return out, nil
}

func (h *Handler) recentChanges(ctx context.Context, loc *i18n.Localizer) ([]changeRow, error) {
	hidden, err := repo.HiddenCategories(ctx, h.deps.DB, auth.FromContext(ctx))
	if err != nil {
		return nil, err
	}
	found, err := h.deps.DB.SiteChanges(ctx, db.SiteChangeFilter{SiteID: siteID(ctx), Hidden: hidden}, 0, dashboardRows)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, c := range found {
		if c.UserID != nil {
			ids = append(ids, *c.UserID)
		}
	}
	people, err := h.usersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	users := func(want []int64) ([]db.User, error) { return h.deps.DB.UsersByIDs(ctx, want) }

	out := make([]changeRow, 0, len(found))
	for _, c := range found {
		row := changeRow{
			Rev:       c.RevNumber,
			Title:     c.ArticleTitle,
			Href:      "/" + c.ArticleName,
			CreatedAt: c.CreatedAt,
		}
		if c.ArticleCategory != "_default" {
			row.Href = "/" + c.ArticleCategory + ":" + c.ArticleName
		}
		if row.Title == "" {
			row.Title = c.ArticleName
		}
		if c.UserID != nil {
			if u, ok := people[*c.UserID]; ok {
				row.User = u.DisplayLabel()
				row.UserHref = profileHref(u.URLName())
			}
		}
		entry, err := changelog.Of(loc, users, c)
		switch {
		case errors.Is(err, changelog.ErrUnreadable):
		case err != nil:
			return nil, err
		default:
			row.Flags = entry.Flags
			row.Comment = entry.Comment
		}
		out = append(out, row)
	}
	return out, nil
}

func (h *Handler) recentActions(ctx context.Context) ([]actionRow, error) {
	found, err := h.deps.DB.AdminNotes(ctx, siteID(ctx), "", dashboardRows, 0)
	if err != nil {
		return nil, err
	}
	out := make([]actionRow, 0, len(found))
	for _, e := range found {
		who := e.User
		if who == "" {
			who = e.Stale
		}
		var href string
		if e.UserURL != "" {
			href = profileHref(e.UserURL)
		}
		out = append(out, actionRow{
			Action:    e.Action,
			Screen:    e.Screen,
			User:      who,
			UserHref:  href,
			Label:     e.Label,
			CreatedAt: e.CreatedAt,
		})
	}
	return out, nil
}

func (h *Handler) usersByID(ctx context.Context, ids []int64) (map[int64]db.User, error) {
	out := map[int64]db.User{}
	if len(ids) == 0 {
		return out, nil
	}
	users, err := h.deps.DB.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		out[u.ID] = u
	}
	return out, nil
}

func profileHref(name string) string {
	return "/-/users/" + url.PathEscape(name)
}

func (h *Handler) userNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	users, err := h.deps.DB.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		out[u.ID] = u.DisplayLabel()
	}
	return out, nil
}
