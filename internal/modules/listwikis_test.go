package modules

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/form"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
)

type wikiData struct {
	*listData
	wikis       []db.Wiki
	users       int
	newUsers    int
	accounts    int
	members     int
	form        *form.Definition
	sources     map[int64]string
	period      time.Duration
	memberSites []int64
}

func (d *wikiData) Wikis(period time.Duration) ([]db.Wiki, error) {
	d.period = period
	return slices.Clone(d.wikis), nil
}

func (d *wikiData) UserCount(period time.Duration) (int, error) {
	if period > 0 {
		return d.newUsers, nil
	}
	return d.users, nil
}

func (d *wikiData) AccountCount() (int, error) { return d.accounts, nil }

func (d *wikiData) WikiMemberCount(sites []int64) (int, error) {
	d.memberSites = sites
	return d.members, nil
}

func (d *wikiData) CategoryForm(string) (*form.Definition, error) { return d.form, nil }

func (d *wikiData) LatestSource(id int64) (string, error) { return d.sources[id], nil }

func at(unix int64) *time.Time {
	t := time.Unix(unix, 0)
	return &t
}

func sampleWikis() []db.Wiki {
	return []db.Wiki{
		{ID: 1, Slug: "hub", Title: "Hub", Domain: "hub.test", MediaDomain: "files.hub.test", Pages: 10, Edits: 50, RecentEdits: 2,
			NewPages: 1, RecentPosts: 5, LastEdit: at(300), LastPost: at(900)},
		{ID: 2, Slug: "scr", Title: "SCR", Domain: "scr.test", MediaDomain: "files.scr.test", Icon: "-/sites/scr.png", Pages: 300, Edits: 900, RecentEdits: 40, Files: 7, Posts: 12,
			NewPages: 20, RecentPosts: 3, LastEdit: at(800), LastPost: at(100)},
		{ID: 3, Slug: "new", Title: "New", Domain: "new.test", MediaDomain: "files.new.test", Pages: 3, Edits: 4, RecentEdits: 4, Posts: 1,
			LastEdit: at(500)},
	}
}

func wikiEnv(t *testing.T, data *wikiData) (module.Env, *[]string) {
	t.Helper()
	env, seen := listEnv(t, data.listData, page.NewContext(hostPage(), hostPage(), nil, nil))
	env.Data = data
	return env, seen
}

func TestListWikisHotOrder(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)

	if _, err := module.Render(env, "listwikis", map[string]string{"limit": "2"}, "\n%%wiki_title%% %%wiki_url%% %%wiki_icon%%\n"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	want := "SCR https://scr.test/ https://files.scr.test/local--files/-/sites/scr.png\nNew https://new.test/ \n"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
}

func TestListWikisRandomKeepsEveryWiki(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)

	if _, err := module.Render(env, "listwikis", map[string]string{"order": "random"}, "%%wiki_slug%%"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("rendered sources = %q, want one", *seen)
	}
	got := strings.Fields((*seen)[0])
	slices.Sort(got)
	if want := []string{"hub", "new", "scr"}; !slices.Equal(got, want) {
		t.Errorf("listed slugs = %q, want %q", got, want)
	}
}

func TestListWikisFiltersOnHubForm(t *testing.T) {
	def, _, err := form.Parse("[[form]]\nfields:\n status:\n  type: select\n  values:\n   open: open\n   building: building\n[[/form]]")
	if err != nil {
		t.Fatalf("form.Parse() err = %v, want nil", err)
	}
	data := &wikiData{
		listData: &listData{listed: []db.Article{
			{ID: 20, Category: "wiki", Name: "scr", Title: "SCR page"},
			{ID: 30, Category: "wiki", Name: "new", Title: "New page"},
		}},
		wikis:   sampleWikis(),
		form:    def,
		sources: map[int64]string{20: "status: open\n", 30: "status: building\n"},
	}
	env, seen := wikiEnv(t, data)

	params := map[string]string{"category": "wiki", "_status": "building"}
	if _, err := module.Render(env, "listwikis", params, "%%wiki_title%% %%title%%"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if len(*seen) != 1 || (*seen)[0] != "New New page\n" {
		t.Errorf("rendered sources = %q, want [%q]", *seen, "New New page\n")
	}
	if !slices.Equal(data.filter.Categories, []string{"wiki"}) {
		t.Errorf("filter categories = %q, want [wiki]", data.filter.Categories)
	}
}

func TestListWikisCategorySkipsWikisWithoutAPage(t *testing.T) {
	data := &wikiData{
		listData: &listData{listed: []db.Article{{ID: 20, Category: "wiki", Name: "scr"}}},
		wikis:    sampleWikis(),
	}
	env, seen := wikiEnv(t, data)

	if _, err := module.Render(env, "listwikis", map[string]string{"category": "wiki"}, "%%wiki_slug%%"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if len(*seen) != 1 || (*seen)[0] != "scr\n" {
		t.Errorf("rendered sources = %q, want [%q]", *seen, "scr\n")
	}
}

func TestParseListWikisRefuses(t *testing.T) {
	cases := map[string]map[string]string{
		"unknown order":         {"order": "rating"},
		"unknown direction":     {"order": "pages up"},
		"bad period":            {"period": "week"},
		"zero period":           {"period": "0d"},
		"zero limit":            {"limit": "0"},
		"word limit":            {"limit": "ten"},
		"form without category": {"_status": "open"},
	}
	for name, params := range cases {
		if _, ok := parseListWikis(params); ok {
			t.Errorf("parseListWikis(%s) ok = true, want false", name)
		}
	}
}

func TestTotalWikiSums(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis(), users: 42, accounts: 50, members: 9}
	env, seen := wikiEnv(t, data)

	body := "%%users%% %%accounts%% %%members%% %%wikis%% %%pages%% %%edits%% %%files%% %%posts%% %%other%%"
	if _, err := module.Render(env, "totalwiki", nil, body); err != nil {
		t.Fatalf("Render(totalwiki) err = %v, want nil", err)
	}
	want := "42 50 9 3 313 954 7 13 %%other%%"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
	if data.memberSites != nil {
		t.Errorf("WikiMemberCount sites = %v, want nil", data.memberSites)
	}
}

func TestTotalWikiSiteAndPeriod(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis(), users: 42, newUsers: 6, members: 2}
	env, seen := wikiEnv(t, data)
	env.Site = &db.Site{Slug: "hub"}

	body := "%%wikis%% %%pages%% %%new_pages%% %%recent_edits%% %%recent_posts%% %%members%% %%new_users%%"
	if _, err := module.Render(env, "totalwiki", map[string]string{"site": ". scr", "period": "7d"}, body); err != nil {
		t.Fatalf("Render(totalwiki) err = %v, want nil", err)
	}
	if want := "2 310 21 42 8 2 6"; len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
	if !slices.Equal(data.memberSites, []int64{1, 2}) {
		t.Errorf("WikiMemberCount sites = %v, want [1 2]", data.memberSites)
	}
	if data.period != 7*24*time.Hour {
		t.Errorf("Wikis period = %v, want 168h", data.period)
	}
}

func TestListWikisOrders(t *testing.T) {
	cases := []struct {
		order string
		want  string
	}{
		{"created", "new scr hub"},
		{"created asc", "hub scr new"},
		{"title", "hub new scr"},
		{"title desc", "scr new hub"},
		{"new_pages", "scr hub new"},
		{"recent_posts", "hub scr new"},
		{"last_edit", "scr new hub"},
		{"last_post asc", "new scr hub"},
		{"pages asc", "new hub scr"},
	}
	for _, c := range cases {
		data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
		env, seen := wikiEnv(t, data)
		if _, err := module.Render(env, "listwikis", map[string]string{"order": c.order}, "%%wiki_slug%%"); err != nil {
			t.Fatalf("Render(listwikis order=%q) err = %v, want nil", c.order, err)
		}
		if got := strings.Join(strings.Fields(strings.Join(*seen, "")), " "); got != c.want {
			t.Errorf("Render(listwikis order=%q) = %q, want %q", c.order, got, c.want)
		}
	}
}

func TestListWikisVariables(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)
	body := "%%wiki_rank%% %%wiki_slug%% %%wiki_new_pages%% %%wiki_recent_posts%% %%wiki_last_edit%% %%wiki_last_post|%Y%%"
	if _, err := module.Render(env, "listwikis", map[string]string{"order": "pages", "limit": "2", "period": "24h"}, body); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	want := "1 scr 20 3 [[date 800]] [[date 100 format=\"%Y\"]]\n2 hub 1 5 [[date 300]] [[date 900 format=\"%Y\"]]\n"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
	if data.period != 24*time.Hour {
		t.Errorf("Wikis period = %v, want 24h", data.period)
	}
}

func TestListWikisDefaultPeriod(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, _ := wikiEnv(t, data)
	if _, err := module.Render(env, "listwikis", map[string]string{"period": "all"}, "%%wiki_slug%%"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if data.period != 0 {
		t.Errorf("Wikis(period=all) period = %v, want 0", data.period)
	}
	if _, err := module.Render(env, "listwikis", nil, "%%wiki_slug%%"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if data.period != 30*24*time.Hour {
		t.Errorf("Wikis() period = %v, want 720h", data.period)
	}
}

func TestListWikisPicksSites(t *testing.T) {
	cases := []struct {
		site string
		want string
	}{
		{"scr", "scr\n"},
		{"NEW hub", "new\nhub\n"},
		{".", "hub\n"},
		{"missing", ""},
	}
	for _, c := range cases {
		data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
		env, seen := wikiEnv(t, data)
		env.Site = &db.Site{Slug: "hub"}
		if _, err := module.Render(env, "listwikis", map[string]string{"site": c.site}, "%%wiki_slug%%"); err != nil {
			t.Fatalf("Render(listwikis site=%q) err = %v, want nil", c.site, err)
		}
		got := strings.Join(*seen, "")
		if got != c.want {
			t.Errorf("Render(listwikis site=%q) source = %q, want %q", c.site, got, c.want)
		}
	}
}

func TestListWikisPrependAndAppendLine(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)
	params := map[string]string{"order": "pages", "limit": "2", "prependline": "||~ Site||", "appendline": "|| end ||"}
	if _, err := module.Render(env, "listwikis", params, "||%%wiki_slug%%||"); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	want := "||~ Site||\n||scr||\n||hub||\n|| end ||"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
}

func TestListWikisHeadAndFoot(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)
	body := "[[head]]\nTop\n[[/head]]\n[[body]]\n* %%wiki_slug%%\n[[/body]]\n[[foot]]\nBottom\n[[/foot]]"
	if _, err := module.Render(env, "listwikis", map[string]string{"order": "pages", "limit": "1", "prependline": "ignored"}, body); err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	want := "Top\n\n* scr\nBottom"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
}

func TestListWikisEmptySkipsPrependLine(t *testing.T) {
	data := &wikiData{listData: &listData{}, wikis: sampleWikis()}
	env, seen := wikiEnv(t, data)
	params := map[string]string{"site": "nowhere", "prependline": "head", "appendline": "foot"}
	out, err := module.Render(env, "listwikis", params, "%%wiki_slug%%")
	if err != nil {
		t.Fatalf("Render(listwikis) err = %v, want nil", err)
	}
	if out != "" || len(*seen) != 0 {
		t.Errorf("Render(listwikis) = %q with sources %q, want empty", out, *seen)
	}
}
