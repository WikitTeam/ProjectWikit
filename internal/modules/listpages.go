package modules

import (
	"net/url"
	"slices"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/listpages"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

func init() { module.Register("listpages", renderListPages) }

// The two interfaces are kept apart, and this is what stops them drifting.
var _ listpages.Source = (module.Data)(nil)

// Without a depth cap a page that includes itself would take the whole process
// down rather than the one request.
const maxNesting = 10

func renderListPages(env module.Env, params map[string]string, body string) (string, error) {
	if env.Render == nil || env.Data == nil {
		return "", &module.Error{Message: env.Text("module-failed", "name", "listpages")}
	}
	pc := env.Page
	if pc == nil {
		pc = page.NewContext(nil, nil, nil, env.User)
	}
	if pc.Depth >= maxNesting {
		return "", &module.Error{Message: env.Text("module-failed", "name", "listpages")}
	}

	body = strings.TrimSpace(body)
	params, nullParams := listpages.URLParams(params, pc.PathParams)

	prepend := params["prependline"]
	appendix := params["appendline"]
	separate := module.BoolParam(params, "separate", true)
	wrapper := module.BoolParam(params, "wrapper", true)

	var head, foot string
	if sections := listpages.Split(body); sections.HasBody {
		body, head, foot = sections.Body, sections.Head, sections.Foot
	}

	retireLegacyParams(params)

	query, err := listpages.Parse(env.Data, pc.Article, env.User, siteZone(env), params, pc.PathParams)
	if err != nil {
		return "", err
	}
	result, err := listpages.Run(env.Data, query, env.User, true)
	if err != nil {
		return "", err
	}
	listed := result.Pages
	if module.BoolParam(params, "reverse", false) {
		listed = slices.Clone(listed)
		slices.Reverse(listed)
	}

	feed := feedLink(pc, params)
	if feed != "" && module.BoolParam(params, "rssonly", false) {
		return feed, nil
	}

	common := pc.CloneWith(pc.Article, pc.Article, pc.PathParams, pc.User)
	out, err := renderListed(env, common, listed, body, listEnds{prepend, appendix, head, foot}, result, separate, wrapper,
		tagLinkPrefix(params["tagtarget"]), params["limit"])
	if err != nil {
		return "", err
	}
	pc.Merge(common)

	if !wrapper {
		return feed + out, nil
	}
	wrapped, err := wrap(env, pc, out, result, params, body, nullParams)
	return feed + wrapped, err
}

func feedLink(pc *page.Context, params map[string]string) string {
	title := strings.TrimSpace(params["rss"])
	if title == "" {
		return ""
	}
	query := url.Values{}
	for key, value := range params {
		query.Set(key, value)
	}
	if pc.Article != nil {
		query.Set("page", pc.Article.FullName())
	}
	href := listpages.FeedPath + "?" + query.Encode()
	return `<div class="list-pages-feed"><a href="` + escape.HTML(href) + `" type="application/rss+xml">` +
		`<i class="fas fa-rss"></i> ` + escape.HTML(title) + `</a></div>`
}

var legacyOrder = map[string]string{
	"datecreatedasc":  "created_at",
	"datecreateddesc": "created_at desc",
	"dateeditedasc":   "updated_at",
	"dateediteddesc":  "updated_at desc",
	"titleasc":        "title",
	"titledesc":       "title desc",
	"ratingasc":       "rating",
	"ratingdesc":      "rating desc",
	"pagelengthasc":   "size",
	"pagelengthdesc":  "size desc",
}

// The spellings Wikidot retired are rewritten in place rather than read
// alongside the current ones, so the frontend gets back the query that ran.
func retireLegacyParams(params map[string]string) {
	rename(params, "date", "created_at")
	rename(params, "categories", "category")
	rename(params, "tag", "tags")
	rename(params, "rsstitle", "rss")

	if _, taken := params["range"]; !taken {
		if skip := module.BoolParam(params, "skipcurrent", false); skip {
			params["range"] = "others"
		}
	}
	if order, ok := params["order"]; ok {
		if current, ok := legacyOrder[strings.ToLower(strings.TrimSpace(order))]; ok {
			params["order"] = current
		}
	}
}

func rename(params map[string]string, from, to string) {
	if _, taken := params[to]; taken {
		return
	}
	if value, ok := params[from]; ok {
		params[to] = value
	}
}

func tagLinkPrefix(target string) string {
	target = strings.Trim(strings.TrimSpace(target), "/")
	if target == "" {
		return ""
	}
	return "/" + target + "/tag/"
}

type listEnds struct {
	prependLine, appendLine string
	head, foot              string
}

func renderListed(env module.Env, common *page.Context, listed []db.Article,
	body string, ends listEnds, result listpages.Result, separate, wrapper bool,
	tagPrefix, limit string) (string, error) {

	prepend, appendix := ends.prependLine, ends.appendLine
	index := result.PageIndex
	next := func(a *db.Article) string {
		index++
		vars := page.NewVars(a, env.User, env.Vars, env.Loc)
		vars.SetTagPrefix(tagPrefix)
		return page.ListingVars(body, vars, index, result.Matched, strings.TrimSpace(limit), result.Total)
	}

	// A head block is a paragraph of its own while the rows and the foot share
	// one, so a table head stays a separate table from the rows under it.
	if !separate {
		var source strings.Builder
		switch {
		case ends.head != "":
			source.WriteString(ends.head + "\n\n")
		case prepend != "":
			source.WriteString(prepend + "\n")
		}
		for i := range listed {
			source.WriteString(next(&listed[i]) + "\n")
		}
		if ends.foot != "" {
			appendix = ends.foot
		}
		source.WriteString(appendix)
		return env.Render(source.String(), common)
	}

	var out strings.Builder
	if prepend != "" {
		html, err := env.Render(prepend+"\n", common)
		if err != nil {
			return "", err
		}
		out.WriteString(html)
	}
	for i := range listed {
		source := next(&listed[i])
		nested := common.CloneWith(&listed[i], &listed[i], common.PathParams, common.User)
		html, err := env.Render(source+"\n", nested)
		if err != nil {
			return "", err
		}
		if wrapper {
			html = "<div class=\"list-pages-item\">\n" + html + "\n</div>"
		}
		out.WriteString(html)
		common.Merge(nested)
	}
	if appendix != "" {
		html, err := env.Render(appendix, common)
		if err != nil {
			return "", err
		}
		out.WriteString(html)
	}
	return out.String(), nil
}

func wrap(env module.Env, pc *page.Context, out string, result listpages.Result,
	params map[string]string, body string, nullParams map[string]bool) (string, error) {

	pageID := ""
	basePath := "#"
	pageKey := listpages.PageKey(params)
	if pc.Article != nil {
		pageID = pc.Article.FullName()
		basePath = listpages.KeyedBasePath(pageID, pc.PathParams, pageKey)
	}

	pathJSON, err := wikijson.Marshal(pathParamsObject(pc.PathParams))
	if err != nil {
		return "", err
	}
	paramsJSON, err := wikijson.Marshal(paramsObject(params, nullParams))
	if err != nil {
		return "", err
	}

	pagination := listpages.KeyedPagination(env.Loc, basePath, pageKey, result.Page, result.TotalPages)
	return listpages.KeyedWrap(out, pagination, pathJSON, paramsJSON, wikijson.String(body), pageID, pageKey), nil
}

func pathParamsObject(params page.PathParams) wikijson.Object {
	out := make(wikijson.Object, 0, len(params))
	for _, param := range params {
		var value any
		if !param.Bare {
			value = param.Value
		}
		out = append(out, wikijson.Field{Key: param.Key, Value: value})
	}
	return out
}

// The keys are sorted because the order ftml hands them over in is not stable,
// and an attribute that changes between two renders cannot be compared.
func paramsObject(params map[string]string, null map[string]bool) wikijson.Object {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	out := make(wikijson.Object, 0, len(keys))
	for _, key := range keys {
		var value any
		if !null[key] {
			value = params[key]
		}
		out = append(out, wikijson.Field{Key: key, Value: value})
	}
	return out
}
