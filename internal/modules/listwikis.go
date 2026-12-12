package modules

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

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
	order    string
	limit    int
	category string
	sites    []string
	conds    []listpages.FormCond
}

func parseListWikis(params map[string]string) (listWikis, bool) {
	list := listWikis{
		order:    strings.ToLower(strings.TrimSpace(params["order"])),
		category: strings.TrimSpace(params["category"]),
		sites:    strings.Fields(strings.ToLower(params["site"])),
		conds:    listpages.FormConds(params),
	}
	if list.order == "" {
		list.order = "hot"
	}
	if !slices.Contains([]string{"hot", "random", "created", "title", "pages", "edits", "members"}, list.order) {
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

// A dot names the site the page is on, so one template serves every wiki that
// shows its own figures.
func pickWikis(wikis []db.Wiki, sites []string, current *db.Site) []db.Wiki {
	if len(sites) == 0 {
		return wikis
	}
	wanted := map[string]bool{}
	for _, slug := range sites {
		if slug == "." {
			if current == nil {
				continue
			}
			slug = strings.ToLower(current.Slug)
		}
		wanted[slug] = true
	}
	return slices.DeleteFunc(wikis, func(w db.Wiki) bool { return !wanted[strings.ToLower(w.Slug)] })
}

func sortWikis(wikis []db.Wiki, order string) {
	if order == "random" {
		rand.Shuffle(len(wikis), func(i, j int) { wikis[i], wikis[j] = wikis[j], wikis[i] })
		return
	}
	slices.SortStableFunc(wikis, func(a, b db.Wiki) int {
		switch order {
		case "hot":
			return cmp.Or(cmp.Compare(b.RecentEdits, a.RecentEdits), cmp.Compare(b.Edits, a.Edits))
		case "title":
			return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "pages":
			return cmp.Compare(b.Pages, a.Pages)
		case "edits":
			return cmp.Compare(b.Edits, a.Edits)
		case "members":
			return cmp.Compare(b.Members, a.Members)
		}
		return 0
	})
}

func wikiIcon(w db.Wiki) string {
	if w.Icon == "" {
		return ""
	}
	return "https://" + w.MediaDomain + "/local--files/" + w.Icon
}

// Every name carries a prefix so that a page found through the category keeps
// its own title and link.
func wikiVar(w db.Wiki, name string) (string, bool) {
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
	case "wiki_pages":
		return strconv.Itoa(w.Pages), true
	case "wiki_edits":
		return strconv.Itoa(w.Edits), true
	case "wiki_files":
		return strconv.Itoa(w.Files), true
	case "wiki_posts":
		return strconv.Itoa(w.Posts), true
	case "wiki_members":
		return strconv.Itoa(w.Members), true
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
	wikis, err := env.Data.Wikis()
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
		source.WriteString(page.ApplyTemplate(template, func(name string) (string, bool) {
			if value, ok := wikiVar(w, name); ok {
				return value, true
			}
			if vars == nil {
				return "", false
			}
			return vars.Lookup(name)
		}) + "\n")
	}
	return renderListSource(env, pc, source.String())
}

// A wiki is described by the page named after its slug, so the hub decides
// which wikis it lists and what it says about them.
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

func renderTotalWiki(env module.Env, _ map[string]string, body string) (string, error) {
	pc, err := listContext(env, "totalwiki")
	if err != nil {
		return "", err
	}
	wikis, err := env.Data.Wikis()
	if err != nil {
		return "", err
	}
	users, err := env.Data.UserCount()
	if err != nil {
		return "", err
	}
	accounts, err := env.Data.AccountCount()
	if err != nil {
		return "", err
	}
	members, err := env.Data.WikiMemberCount()
	if err != nil {
		return "", err
	}
	var pages, edits, files, posts int
	for _, w := range wikis {
		pages += w.Pages
		edits += w.Edits
		files += w.Files
		posts += w.Posts
	}
	totals := map[string]int{
		"users": users, "accounts": accounts, "members": members, "wikis": len(wikis), "pages": pages,
		"edits": edits, "files": files, "posts": posts,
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
