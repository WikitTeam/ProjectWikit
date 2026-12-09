package modules

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

func init() { module.Register("entrylist", renderEntryList) }

const entryListMax = 5000

var (
	entryNumber  = regexp.MustCompile(`\{n(?::(\d))?\}`)
	entryGroup   = regexp.MustCompile(`(?is)\[\[group]]\n*(.*?)\n*\[\[/group]]`)
	entryFound   = regexp.MustCompile(`(?is)\[\[found]]\n*(.*?)\n*\[\[/found]]`)
	entryMissing = regexp.MustCompile(`(?is)\[\[missing]]\n*(.*?)\n*\[\[/missing]]`)
)

type entryList struct {
	before, after string
	width         int
	from, to      int
	group         int
	groupTemplate string
	found         string
	missing       string
}

func section(pattern *regexp.Regexp, body string) string {
	if m := pattern.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

func parseEntryList(params map[string]string, body string) (entryList, bool) {
	pattern := strings.TrimSpace(params["pattern"])
	at := entryNumber.FindAllStringSubmatchIndex(pattern, -1)
	if len(at) != 1 {
		return entryList{}, false
	}
	list := entryList{before: pattern[:at[0][0]], after: pattern[at[0][1]:]}
	if at[0][2] >= 0 {
		list.width, _ = strconv.Atoi(pattern[at[0][2]:at[0][3]])
	}
	var err error
	if list.from, err = strconv.Atoi(strings.TrimSpace(params["from"])); err != nil || list.from < 0 {
		return entryList{}, false
	}
	if list.to, err = strconv.Atoi(strings.TrimSpace(params["to"])); err != nil || list.to < list.from || list.to-list.from >= entryListMax {
		return entryList{}, false
	}
	if raw := strings.TrimSpace(params["group"]); raw != "" {
		if list.group, err = strconv.Atoi(raw); err != nil || list.group < 1 {
			return entryList{}, false
		}
	}
	list.groupTemplate = section(entryGroup, body)
	list.found = section(entryFound, body)
	list.missing = section(entryMissing, body)
	return list, list.found != ""
}

func (l entryList) number(n int) string {
	digits := strconv.Itoa(n)
	if len(digits) < l.width {
		digits = strings.Repeat("0", l.width-len(digits)) + digits
	}
	return digits
}

func (l entryList) name(n int) string {
	return wikidot.Normalize(l.before + l.number(n) + l.after)
}

func renderEntryList(env module.Env, params map[string]string, body string) (string, error) {
	if env.Render == nil || env.Data == nil {
		return "", &module.Error{Message: env.Text("module-failed", "name", "entrylist")}
	}
	pc := env.Page
	if pc == nil {
		pc = page.NewContext(nil, nil, nil, env.User)
	}
	if pc.Depth >= maxNesting {
		return "", &module.Error{Message: env.Text("module-failed", "name", "entrylist")}
	}
	list, ok := parseEntryList(params, body)
	if !ok {
		return "", &module.Error{Message: env.Text("module-entrylist-bad")}
	}

	pages, err := entryPages(env, list)
	if err != nil {
		return "", err
	}
	var source strings.Builder
	for n := list.from; n <= list.to; n++ {
		if list.group > 0 && list.groupTemplate != "" && (n-list.from)%list.group == 0 {
			last := min(n+list.group-1, list.to)
			source.WriteString(page.ApplyTemplate(list.groupTemplate, func(name string) (string, bool) {
				switch name {
				case "from":
					return list.number(n), true
				case "to":
					return list.number(last), true
				}
				return "", false
			}) + "\n")
		}
		name := list.name(n)
		number := list.number(n)
		template, vars := list.missing, (*page.Vars)(nil)
		if found, ok := pages[name]; ok {
			template, vars = list.found, page.NewVars(found, env.User, env.Vars, env.Loc)
		}
		if template == "" {
			continue
		}
		source.WriteString(page.ApplyTemplate(template, func(key string) (string, bool) {
			switch key {
			case "n":
				return number, true
			case "fullname":
				if vars == nil {
					return name, true
				}
			}
			return vars.Lookup(key)
		}) + "\n")
	}

	common := pc.CloneWith(pc.Article, pc.Article, pc.PathParams, pc.User)
	out, err := env.Render(source.String(), common)
	if err != nil {
		return "", err
	}
	pc.Merge(common)
	return out, nil
}

// One query fetches every page that could fill a slot, under the same rules a
// page listing follows, so a hidden category stays hidden here too.
func entryPages(env module.Env, list entryList) (map[string]*db.Article, error) {
	hidden, err := env.Data.HiddenCategories(env.User)
	if err != nil {
		return nil, err
	}
	category, prefix := wikidot.Split(wikidot.Normalize(list.before + "0"))
	prefix = strings.TrimSuffix(prefix, "0")
	filter := db.ListFilter{Hidden: hidden, Categories: []string{category}}
	if prefix != "" {
		filter.NamePrefix, filter.HasNamePrefix = prefix, true
	}
	found, err := env.Data.ListArticles(filter, 0, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*db.Article, len(found))
	for i := range found {
		out[strings.ToLower(found[i].FullName())] = &found[i]
	}
	return out, nil
}
