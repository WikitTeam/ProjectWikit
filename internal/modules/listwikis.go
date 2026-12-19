package modules

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/listpages"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

func init() {
	module.Register("listwikis", renderListWikis)
	module.Register("totalwiki", renderTotalWiki)
}

type listWikis struct {
	order    wikiOrder
	period   time.Duration
	limit    int
	category string
	sites    []string
	conds    []listpages.FormCond
}

type wikiOrder struct {
	field string
	desc  bool
}

var wikiOrderFields = map[string]bool{
	"hot": true, "random": true, "created": true, "title": false, "pages": true, "edits": true,
	"posts": true, "files": true, "members": true, "new_pages": true, "recent_edits": true,
	"recent_posts": true, "last_edit": true, "last_post": true,
}

func parseWikiOrder(raw string) (wikiOrder, bool) {
	words := strings.Fields(strings.ToLower(raw))
	if len(words) == 0 {
		return wikiOrder{field: "hot", desc: true}, true
	}
	desc, ok := wikiOrderFields[words[0]]
	if !ok || len(words) > 2 {
		return wikiOrder{}, false
	}
	order := wikiOrder{field: words[0], desc: desc}
	if len(words) == 2 {
		switch words[1] {
		case "asc":
			order.desc = false
		case "desc":
			order.desc = true
		default:
			return wikiOrder{}, false
		}
	}
	return order, true
}

var periodPattern = regexp.MustCompile(`^(\d+)(h|d|w|m|y)$`)

var periodUnits = map[string]time.Duration{
	"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour,
	"m": 30 * 24 * time.Hour, "y": 365 * 24 * time.Hour,
}

func parsePeriod(raw string, fallback time.Duration) (time.Duration, bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	switch raw {
	case "":
		return fallback, true
	case "all":
		return 0, true
	}
	m := periodPattern.FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 {
		return 0, false
	}
	return time.Duration(n) * periodUnits[m[2]], true
}

const recentPeriod = 30 * 24 * time.Hour

var wikiCounts = []string{"pages", "edits", "posts", "files", "members", "new_pages", "recent_edits", "recent_posts"}

func parseListWikis(params map[string]string) (listWikis, bool) {
	list := listWikis{
		category: strings.TrimSpace(params["category"]),
		sites:    strings.Fields(strings.ToLower(params["site"])),
		conds:    listpages.FormConds(params),
	}
	var ok bool
	if list.order, ok = parseWikiOrder(params["order"]); !ok {
		return listWikis{}, false
	}
	if list.period, ok = parsePeriod(params["period"], recentPeriod); !ok {
		return listWikis{}, false
	}
	if raw := strings.TrimSpace(params["limit"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return listWikis{}, false
		}
		list.limit = n
	}
	// Form fields belong to the pages a category holds, so a condition without
	// one has nothing to read.
	if len(list.conds) > 0 && list.category == "" {
		return listWikis{}, false
	}
	return list, true
}

func wantedSites(names []string, current *db.Site) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	wanted := map[string]bool{}
	for _, slug := range names {
		if slug == "." {
			if current == nil {
				continue
			}
			slug = strings.ToLower(current.Slug)
		}
		wanted[slug] = true
	}
	return wanted
}

func pickWikis(wikis []db.Wiki, names []string, current *db.Site) []db.Wiki {
	wanted := wantedSites(names, current)
	if wanted == nil {
		return wikis
	}
	return slices.DeleteFunc(wikis, func(w db.Wiki) bool { return !wanted[strings.ToLower(w.Slug)] })
}

func unixOf(at *time.Time) int64 {
	if at == nil {
		return 0
	}
	return at.Unix()
}

func wikiNumber(w db.Wiki, field string) int64 {
	switch field {
	case "created":
		return w.ID
	case "pages":
		return int64(w.Pages)
	case "edits":
		return int64(w.Edits)
	case "posts":
		return int64(w.Posts)
	case "files":
		return int64(w.Files)
	case "members":
		return int64(w.Members)
	case "new_pages":
		return int64(w.NewPages)
	case "recent_edits":
		return int64(w.RecentEdits)
	case "recent_posts":
		return int64(w.RecentPosts)
	case "last_edit":
		return unixOf(w.LastEdit)
	case "last_post":
		return unixOf(w.LastPost)
	}
	return 0
}

func sortWikis(wikis []db.Wiki, order wikiOrder) {
	if order.field == "random" {
		rand.Shuffle(len(wikis), func(i, j int) { wikis[i], wikis[j] = wikis[j], wikis[i] })
		return
	}
	slices.SortStableFunc(wikis, func(a, b db.Wiki) int {
		var c int
		switch order.field {
		case "hot":
			c = cmp.Or(cmp.Compare(a.RecentEdits, b.RecentEdits), cmp.Compare(a.Edits, b.Edits))
		case "title":
			c = strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		default:
			c = cmp.Compare(wikiNumber(a, order.field), wikiNumber(b, order.field))
		}
		if order.desc {
			return -c
		}
		return c
	})
}

func wikiIcon(w db.Wiki) string {
	if w.Icon == "" {
		return ""
	}
	return "https://" + w.MediaDomain + "/local--files/" + w.Icon
}

func wikiDate(at *time.Time, format string) string {
	if at == nil {
		return ""
	}
	if format != "" {
		return fmt.Sprintf(`[[date %d format="%s"]]`, at.Unix(), strings.TrimSpace(format))
	}
	return fmt.Sprintf("[[date %d]]", at.Unix())
}

// Every name carries a prefix so that a page found through the category keeps
// its own title and link.
func wikiVar(w db.Wiki, name string) (string, bool) {
	name, format, _ := strings.Cut(name, "|")
	switch name {
	case "wiki_title":
		return w.Title, true
	case "wiki_headline":
		return w.Headline, true
	case "wiki_slug":
		return w.Slug, true
	case "wiki_domain":
		return w.Domain, true
	case "wiki_url":
		return "https://" + w.Domain + "/", true
	case "wiki_icon":
		return wikiIcon(w), true
	case "wiki_last_edit":
		return wikiDate(w.LastEdit, format), true
	case "wiki_last_post":
		return wikiDate(w.LastPost, format), true
	}
	if field, ok := strings.CutPrefix(name, "wiki_"); ok && slices.Contains(wikiCounts, field) {
		return strconv.FormatInt(wikiNumber(w, field), 10), true
	}
	return "", false
}

func renderListWikis(env module.Env, params map[string]string, body string) (string, error) {
	pc, err := listContext(env, "listwikis")
	if err != nil {
		return "", err
	}
	list, ok := parseListWikis(params)
	if !ok {
		return "", &module.Error{Message: env.Text("module-listwikis-bad")}
	}
	wikis, err := env.Data.Wikis(list.period)
	if err != nil {
		return "", err
	}
	wikis = pickWikis(wikis, list.sites, env.Site)
	sortWikis(wikis, list.order)

	var hub map[string]*db.Article
	if list.category != "" {
		if hub, err = hubPages(env, list.category); err != nil {
			return "", err
		}
	}
	prepend, appendix := params["prependline"], params["appendline"]
	var head string
	if sections := listpages.Split(body); sections.HasBody {
		body, head = sections.Body, sections.Head
		if sections.Foot != "" {
			appendix = sections.Foot
		}
	}
	template := strings.Trim(body, "\n")
	var source strings.Builder
	shown := 0
	for _, w := range wikis {
		if list.limit > 0 && shown >= list.limit {
			break
		}
		var vars *page.Vars
		if list.category != "" {
			found, ok := hub[strings.ToLower(w.Slug)]
			if !ok {
				continue
			}
			matched, err := listpages.MatchesForm(env.Data, *found, list.conds)
			if err != nil {
				return "", err
			}
			if !matched {
				continue
			}
			vars = page.NewVars(found, env.User, env.Vars, env.Loc)
		}
		shown++
		rank := strconv.Itoa(shown)
		source.WriteString(page.ApplyTemplate(template, func(name string) (string, bool) {
			if name == "wiki_rank" {
				return rank, true
			}
			if value, ok := wikiVar(w, name); ok {
				return value, true
			}
			if vars == nil {
				return "", false
			}
			return vars.Lookup(name)
		}) + "\n")
	}
	if shown == 0 {
		return "", nil
	}
	switch {
	case head != "":
		return renderListSource(env, pc, head+"\n\n"+source.String()+appendix)
	case prepend != "":
		return renderListSource(env, pc, prepend+"\n"+source.String()+appendix)
	}
	return renderListSource(env, pc, source.String()+appendix)
}

func hubPages(env module.Env, category string) (map[string]*db.Article, error) {
	hidden, err := env.Data.HiddenCategories(env.User)
	if err != nil {
		return nil, err
	}
	category = wikidot.Normalize(category)
	if slices.Contains(hidden, category) {
		return nil, nil
	}
	found, err := env.Data.ListArticles(db.ListFilter{Hidden: hidden, Categories: []string{category}}, 0, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*db.Article, len(found))
	for i := range found {
		out[strings.ToLower(found[i].Name)] = &found[i]
	}
	return out, nil
}

func renderTotalWiki(env module.Env, params map[string]string, body string) (string, error) {
	pc, err := listContext(env, "totalwiki")
	if err != nil {
		return "", err
	}
	period, ok := parsePeriod(params["period"], recentPeriod)
	if !ok {
		return "", &module.Error{Message: env.Text("module-activity-bad", "name", "TotalWiki")}
	}
	names := strings.Fields(strings.ToLower(params["site"]))
	wikis, err := env.Data.Wikis(period)
	if err != nil {
		return "", err
	}
	wikis = pickWikis(wikis, names, env.Site)
	users, err := env.Data.UserCount(0)
	if err != nil {
		return "", err
	}
	newUsers, err := env.Data.UserCount(period)
	if err != nil {
		return "", err
	}
	accounts, err := env.Data.AccountCount()
	if err != nil {
		return "", err
	}
	var ids []int64
	if len(names) > 0 {
		ids = []int64{}
		for _, w := range wikis {
			ids = append(ids, w.ID)
		}
	}
	members := 0
	if ids == nil || len(ids) > 0 {
		if members, err = env.Data.WikiMemberCount(ids); err != nil {
			return "", err
		}
	}
	totals := map[string]int{"users": users, "new_users": newUsers, "accounts": accounts, "wikis": len(wikis)}
	for _, field := range wikiCounts {
		totals[field] = 0
	}
	totals["members"] = members
	for _, w := range wikis {
		totals["pages"] += w.Pages
		totals["edits"] += w.Edits
		totals["files"] += w.Files
		totals["posts"] += w.Posts
		totals["new_pages"] += w.NewPages
		totals["recent_edits"] += w.RecentEdits
		totals["recent_posts"] += w.RecentPosts
	}
	source := page.ApplyTemplate(strings.Trim(body, "\n"), func(name string) (string, bool) {
		n, ok := totals[name]
		return strconv.Itoa(n), ok
	})
	return renderListSource(env, pc, source)
}

func listContext(env module.Env, name string) (*page.Context, error) {
	if env.Render == nil || env.Data == nil {
		return nil, &module.Error{Message: env.Text("module-failed", "name", name)}
	}
	pc := env.Page
	if pc == nil {
		pc = page.NewContext(nil, nil, nil, env.User)
	}
	if pc.Depth >= maxNesting {
		return nil, &module.Error{Message: env.Text("module-failed", "name", name)}
	}
	return pc, nil
}

func renderListSource(env module.Env, pc *page.Context, source string) (string, error) {
	if strings.TrimSpace(source) == "" {
		return "", nil
	}
	common := pc.CloneWith(pc.Article, pc.Article, pc.PathParams, pc.User)
	out, err := env.Render(source, common)
	if err != nil {
		return "", err
	}
	pc.Merge(common)
	return out, nil
}
