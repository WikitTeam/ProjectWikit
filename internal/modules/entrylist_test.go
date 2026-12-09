package modules

import (
	"slices"
	"testing"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
)

const entryBody = `[[group]]
+ %%from%%-%%to%%
[[/group]]
[[found]]
* [[[%%fullname%%|SCP-%%n%%]]] - %%title%%
[[/found]]
[[missing]]
* [[[%%fullname%%|SCP-%%n%%]]] - [ACCESS DENIED]
[[/missing]]`

func TestEntryListFillsEverySlot(t *testing.T) {
	data := &listData{listed: listedArticles("scp-001", "scp-003")}
	ctx := page.NewContext(hostPage(), hostPage(), nil, nil)
	env, seen := listEnv(t, data, ctx)

	params := map[string]string{"pattern": "SCP-{n:3}", "from": "0", "to": "4", "group": "3"}
	if _, err := module.Render(env, "entrylist", params, entryBody); err != nil {
		t.Fatalf("Render(entrylist) err = %v, want nil", err)
	}
	want := "+ 000-002\n" +
		"* [[[scp-000|SCP-000]]] - [ACCESS DENIED]\n" +
		"* [[[scp-001|SCP-001]]] - SCP-001\n" +
		"* [[[scp-002|SCP-002]]] - [ACCESS DENIED]\n" +
		"+ 003-004\n" +
		"* [[[scp-003|SCP-003]]] - SCP-003\n" +
		"* [[[scp-004|SCP-004]]] - [ACCESS DENIED]\n"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Errorf("rendered sources = %q, want [%q]", *seen, want)
	}
	if data.filter.NamePrefix != "scp-" || !data.filter.HasNamePrefix {
		t.Errorf("filter name prefix = %q, %v, want %q, true", data.filter.NamePrefix, data.filter.HasNamePrefix, "scp-")
	}
	if !slices.Equal(data.filter.Categories, []string{db.DefaultCategory}) {
		t.Errorf("filter categories = %q, want [%q]", data.filter.Categories, db.DefaultCategory)
	}
}

func TestEntryListSkipsMissingSlotsWithoutATemplate(t *testing.T) {
	data := &listData{listed: listedArticles("scp-2")}
	ctx := page.NewContext(hostPage(), hostPage(), nil, nil)
	env, seen := listEnv(t, data, ctx)

	params := map[string]string{"pattern": "scp-{n}", "from": "1", "to": "3"}
	if _, err := module.Render(env, "entrylist", params, "[[found]]\n%%n%%\n[[/found]]"); err != nil {
		t.Fatalf("Render(entrylist) err = %v, want nil", err)
	}
	if len(*seen) != 1 || (*seen)[0] != "2\n" {
		t.Errorf("rendered sources = %q, want [%q]", *seen, "2\n")
	}
}

func TestEntryListCategoryPattern(t *testing.T) {
	data := &listData{listed: []db.Article{{ID: 5, Category: "archive", Name: "item-7"}}}
	ctx := page.NewContext(hostPage(), hostPage(), nil, nil)
	env, seen := listEnv(t, data, ctx)

	params := map[string]string{"pattern": "archive:item-{n}", "from": "7", "to": "7"}
	if _, err := module.Render(env, "entrylist", params, "[[found]]\n%%fullname%%\n[[/found]]"); err != nil {
		t.Fatalf("Render(entrylist) err = %v, want nil", err)
	}
	if !slices.Equal(data.filter.Categories, []string{"archive"}) {
		t.Errorf("filter categories = %q, want [archive]", data.filter.Categories)
	}
	if len(*seen) != 1 || (*seen)[0] != "archive:item-7\n" {
		t.Errorf("rendered sources = %q, want [%q]", *seen, "archive:item-7\n")
	}
}

func TestParseEntryListRefuses(t *testing.T) {
	found := "[[found]]\nx\n[[/found]]"
	cases := []struct {
		name   string
		params map[string]string
		body   string
	}{
		{"no number", map[string]string{"pattern": "scp", "from": "1", "to": "2"}, found},
		{"two numbers", map[string]string{"pattern": "{n}-{n}", "from": "1", "to": "2"}, found},
		{"reversed range", map[string]string{"pattern": "scp-{n}", "from": "5", "to": "2"}, found},
		{"too wide", map[string]string{"pattern": "scp-{n}", "from": "0", "to": "5000"}, found},
		{"bad group", map[string]string{"pattern": "scp-{n}", "from": "1", "to": "2", "group": "0"}, found},
		{"no found block", map[string]string{"pattern": "scp-{n}", "from": "1", "to": "2"}, "x"},
	}
	for _, c := range cases {
		if _, ok := parseEntryList(c.params, c.body); ok {
			t.Errorf("parseEntryList(%s) ok = true, want false", c.name)
		}
	}
}
