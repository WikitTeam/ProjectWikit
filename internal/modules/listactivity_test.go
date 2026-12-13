package modules

import (
	"slices"
	"testing"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
)

type activityData struct {
	*listData
	changes []db.SiteChange
	posts   []db.SitePost
	sites   []int64
	types   []string
	period  time.Duration
	limit   int
}

func (d *activityData) Sites() ([]db.Site, error) {
	return []db.Site{
		{ID: 1, Slug: "hub", Title: "Hub", Domain: "hub.test"},
		{ID: 2, Slug: "scr", Title: "SCR", Domain: "scr.test"},
	}, nil
}

func (d *activityData) InstanceChanges(sites []int64, types []string, period time.Duration, limit int) ([]db.SiteChange, error) {
	d.sites, d.types, d.period, d.limit = sites, types, period, limit
	return d.changes, nil
}

func (d *activityData) InstancePosts(sites []int64, period time.Duration, limit int) ([]db.SitePost, error) {
	d.sites, d.period, d.limit = sites, period, limit
	return d.posts, nil
}

func (d *activityData) UsersByIDs(ids []int64) ([]db.User, error) {
	var out []db.User
	for _, id := range ids {
		if id == 7 {
			out = append(out, db.User{ID: 7, Username: "alice"})
		}
	}
	return out, nil
}

func activityEnv(t *testing.T, data *activityData) (module.Env, *[]string) {
	t.Helper()
	env, seen := listEnv(t, data.listData, page.NewContext(hostPage(), hostPage(), nil, nil))
	env.Data = data
	env.Site = &db.Site{ID: 1, Slug: "hub"}
	return env, seen
}

func TestListEditsRendersChanges(t *testing.T) {
	user := int64(7)
	data := &activityData{listData: &listData{}, changes: []db.SiteChange{
		{SiteID: 2, RevNumber: 3, Type: "source", Comment: "fix", CreatedAt: time.Unix(100, 0), UserID: &user,
			ArticleCategory: "_default", ArticleName: "scp-001", ArticleTitle: "SCP-001"},
		{SiteID: 1, RevNumber: 0, Type: "new", CreatedAt: time.Unix(50, 0),
			ArticleCategory: "wiki", ArticleName: "scr", ArticleTitle: ""},
	}}
	env, seen := activityEnv(t, data)

	body := "%%index%% %%wiki_title%% [%%url%% %%title%%] %%author%% %%revision%% %%flags%% %%comment%% %%date|%Y%%"
	if _, err := module.Render(env, "listedits", map[string]string{"limit": "5", "period": "24h", "type": "source,new"}, body); err != nil {
		t.Fatalf("Render(listedits) err = %v, want nil", err)
	}
	want := "1 SCR [https://scr.test/scp-001 SCP-001] [[*user alice]] 3 S fix [[date 100 format=\"%Y\"]]\n" +
		"2 Hub [https://hub.test/wiki:scr wiki:scr] user-system 0 N module-sitechanges-comment-new [[date 50 format=\"%Y\"]]\n"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
	if !slices.Equal(data.sites, []int64{1, 2}) {
		t.Errorf("InstanceChanges sites = %v, want [1 2]", data.sites)
	}
	if !slices.Equal(data.types, []string{"source", "new"}) {
		t.Errorf("InstanceChanges types = %q, want [source new]", data.types)
	}
	if data.period != 24*time.Hour {
		t.Errorf("InstanceChanges period = %v, want 24h", data.period)
	}
	if data.limit != 5 {
		t.Errorf("InstanceChanges limit = %d, want 5", data.limit)
	}
}

func TestListEditsDefaults(t *testing.T) {
	data := &activityData{listData: &listData{}}
	env, _ := activityEnv(t, data)
	if _, err := module.Render(env, "listedits", map[string]string{"site": "."}, "%%title%%"); err != nil {
		t.Fatalf("Render(listedits) err = %v, want nil", err)
	}
	if !slices.Equal(data.sites, []int64{1}) {
		t.Errorf("InstanceChanges sites = %v, want [1]", data.sites)
	}
	if data.period != 0 {
		t.Errorf("InstanceChanges period = %v, want 0", data.period)
	}
	if data.limit != activityLimit {
		t.Errorf("InstanceChanges limit = %d, want %d", data.limit, activityLimit)
	}
}

func TestListPostsRendersPosts(t *testing.T) {
	user := int64(7)
	category := int64(4)
	name, title, cat := "scp-001", "SCP-001", "_default"
	data := &activityData{listData: &listData{}, posts: []db.SitePost{
		{UserPost: db.UserPost{ID: 11, SiteID: 2, Name: "Hello", CreatedAt: time.Unix(200, 0), ThreadID: 5,
			ThreadName: "Welcome", ThreadCategoryID: &category}, AuthorID: &user},
		{UserPost: db.UserPost{ID: 12, SiteID: 1, CreatedAt: time.Unix(150, 0), ThreadID: 6,
			ArticleName: &name, ArticleTitle: &title, ArticleCategory: &cat}},
	}}
	env, seen := activityEnv(t, data)

	body := "%%wiki_slug%% %%title%% %%thread%% %%url%% %%thread_url%% %%author%% %%date%%"
	if _, err := module.Render(env, "listposts", map[string]string{"site": "scr hub"}, body); err != nil {
		t.Fatalf("Render(listposts) err = %v, want nil", err)
	}
	want := "scr Hello Welcome https://scr.test/forum/t-5/welcome#post-11 https://scr.test/forum/t-5/welcome [[*user alice]] [[date 200]]\n" +
		"hub SCP-001 SCP-001 https://hub.test/forum/t-6/scp-001#post-12 https://hub.test/forum/t-6/scp-001 user-system [[date 150]]\n"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
}

func TestParseListActivityRefuses(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]string
		typed  bool
	}{
		{"bad period", map[string]string{"period": "soon"}, true},
		{"zero limit", map[string]string{"limit": "0"}, true},
		{"unknown type", map[string]string{"type": "rename"}, true},
		{"type on posts", map[string]string{"type": "new"}, false},
	}
	for _, c := range cases {
		if _, ok := parseListActivity(c.params, c.typed); ok {
			t.Errorf("parseListActivity(%s) ok = true, want false", c.name)
		}
	}
}

func TestParseListActivityCapsLimit(t *testing.T) {
	list, ok := parseListActivity(map[string]string{"limit": "100000"}, false)
	if !ok || list.limit != 250 {
		t.Errorf("parseListActivity(limit=100000) = %d, %v, want 250, true", list.limit, ok)
	}
}
