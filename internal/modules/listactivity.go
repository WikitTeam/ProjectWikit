package modules

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/changelog"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/listpages"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
)

func init() {
	module.Register("listedits", renderListEdits)
	module.Register("listposts", renderListPosts)
}

const activityLimit = 10

type listActivity struct {
	period time.Duration
	limit  int
	sites  []string
	types  []string
}

func parseListActivity(params map[string]string, typed bool) (listActivity, bool) {
	list := listActivity{limit: activityLimit, sites: strings.Fields(strings.ToLower(params["site"]))}
	var ok bool
	if list.period, ok = parsePeriod(params["period"], 0); !ok {
		return listActivity{}, false
	}
	if raw := strings.TrimSpace(params["limit"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return listActivity{}, false
		}
		list.limit = min(n, listpages.MaxPerPage)
	}
	for _, t := range strings.FieldsFunc(strings.ToLower(params["type"]), func(r rune) bool { return r == ',' || r == ' ' }) {
		if !typed || !slices.Contains(siteChangeTypes, t) {
			return listActivity{}, false
		}
		list.types = append(list.types, t)
	}
	return list, true
}

func activitySites(env module.Env, names []string) ([]int64, map[int64]db.Site, error) {
	all, err := env.Data.Sites()
	if err != nil {
		return nil, nil, err
	}
	wanted := wantedSites(names, env.Site)
	var ids []int64
	byID := make(map[int64]db.Site, len(all))
	for _, s := range all {
		byID[s.ID] = s
		if wanted == nil || wanted[strings.ToLower(s.Slug)] {
			ids = append(ids, s.ID)
		}
	}
	return ids, byID, nil
}

func activityUsers(env module.Env, ids []int64) (map[int64]db.User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := env.Data.UsersByIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]db.User, len(users))
	for _, u := range users {
		out[u.ID] = u
	}
	return out, nil
}

func activityAuthor(env module.Env, users map[int64]db.User, id *int64) string {
	if id == nil {
		return env.Text("user-system")
	}
	u, ok := users[*id]
	if !ok {
		return env.Text("user-system")
	}
	return "[[*user " + u.Username + "]]"
}

func siteVar(s db.Site, name string) (string, bool) {
	switch name {
	case "wiki_title":
		return s.Title, true
	case "wiki_headline":
		return s.Headline, true
	case "wiki_slug":
		return s.Slug, true
	case "wiki_domain":
		return s.Domain, true
	case "wiki_url":
		return "https://" + s.Domain + "/", true
	}
	return "", false
}

type activityRow struct {
	site   db.Site
	at     time.Time
	values map[string]string
}

func activityVar(row activityRow, index int, name string) (string, bool) {
	if value, ok := siteVar(row.site, name); ok {
		return value, true
	}
	if name == "index" {
		return strconv.Itoa(index), true
	}
	if name == "date" {
		return wikiDate(&row.at, ""), true
	}
	if format, ok := strings.CutPrefix(name, "date|"); ok {
		return wikiDate(&row.at, format), true
	}
	value, ok := row.values[name]
	return value, ok
}

func renderActivity(env module.Env, pc *page.Context, body string, rows []activityRow) (string, error) {
	template := strings.Trim(body, "\n")
	var source strings.Builder
	for i, row := range rows {
		source.WriteString(page.ApplyTemplate(template, func(name string) (string, bool) {
			return activityVar(row, i+1, name)
		}) + "\n")
	}
	return renderListSource(env, pc, source.String())
}

func renderListEdits(env module.Env, params map[string]string, body string) (string, error) {
	pc, err := listContext(env, "listedits")
	if err != nil {
		return "", err
	}
	list, ok := parseListActivity(params, true)
	if !ok {
		return "", &module.Error{Message: env.Text("module-activity-bad", "name", "ListEdits")}
	}
	ids, sites, err := activitySites(env, list.sites)
	if err != nil {
		return "", err
	}
	changes, err := env.Data.InstanceChanges(ids, list.types, list.period, list.limit)
	if err != nil {
		return "", err
	}
	var userIDs []int64
	for _, c := range changes {
		if c.UserID != nil {
			userIDs = append(userIDs, *c.UserID)
		}
	}
	users, err := activityUsers(env, userIDs)
	if err != nil {
		return "", err
	}
	rows := make([]activityRow, 0, len(changes))
	for _, c := range changes {
		entry, err := changelog.Of(env.Loc, env.Data.UsersByIDs, c)
		if err != nil {
			return "", err
		}
		var flags, descs []string
		for _, f := range entry.Flags {
			flags = append(flags, f.ID)
			descs = append(descs, f.Desc)
		}
		site := sites[c.SiteID]
		article := db.Article{Category: c.ArticleCategory, Name: c.ArticleName, Title: c.ArticleTitle}
		rows = append(rows, activityRow{site: site, at: c.CreatedAt, values: map[string]string{
			"title":    article.DisplayName(),
			"fullname": article.FullName(),
			"url":      "https://" + site.Domain + "/" + article.FullName(),
			"author":   activityAuthor(env, users, c.UserID),
			"revision": strconv.Itoa(c.RevNumber),
			"comment":  entry.Comment,
			"flags":    strings.Join(flags, ""),
			"changes":  strings.Join(descs, ", "),
		}})
	}
	return renderActivity(env, pc, body, rows)
}

func renderListPosts(env module.Env, params map[string]string, body string) (string, error) {
	pc, err := listContext(env, "listposts")
	if err != nil {
		return "", err
	}
	list, ok := parseListActivity(params, false)
	if !ok {
		return "", &module.Error{Message: env.Text("module-activity-bad", "name", "ListPosts")}
	}
	ids, sites, err := activitySites(env, list.sites)
	if err != nil {
		return "", err
	}
	posts, err := env.Data.InstancePosts(ids, list.period, list.limit)
	if err != nil {
		return "", err
	}
	var userIDs []int64
	for _, p := range posts {
		if p.AuthorID != nil {
			userIDs = append(userIDs, *p.AuthorID)
		}
	}
	users, err := activityUsers(env, userIDs)
	if err != nil {
		return "", err
	}
	rows := make([]activityRow, 0, len(posts))
	for _, p := range posts {
		site := sites[p.SiteID]
		thread := p.ThreadName
		if p.ThreadCategoryID == nil && p.ArticleName != nil {
			article := db.Article{Name: *p.ArticleName}
			if p.ArticleCategory != nil {
				article.Category = *p.ArticleCategory
			}
			if p.ArticleTitle != nil {
				article.Title = *p.ArticleTitle
			}
			thread = article.DisplayName()
		}
		title := strings.TrimSpace(p.Name)
		if title == "" {
			title = thread
		}
		threadURL := "https://" + site.Domain + forumThreadURL(p.ThreadID, thread)
		rows = append(rows, activityRow{site: site, at: p.CreatedAt, values: map[string]string{
			"title":      title,
			"thread":     thread,
			"thread_url": threadURL,
			"url":        threadURL + "#post-" + strconv.FormatInt(p.ID, 10),
			"author":     activityAuthor(env, users, p.AuthorID),
		}})
	}
	return renderActivity(env, pc, body, rows)
}
