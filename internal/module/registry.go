package module

import (
	"slices"
	"strings"
)

type Info struct {
	Name       string
	HasContent bool
	ItemBody   bool
	Inline     bool
	Removed    bool
}

var registry = map[string]Info{
	"applicationform":      {Name: "applicationform"},
	"button":               {Name: "button", Inline: true},
	"chatroom":             {Name: "chatroom"},
	"poll":                 {Name: "poll", HasContent: true},
	"comments":             {Name: "comments"},
	"countpages":           {Name: "countpages", HasContent: true, ItemBody: true},
	"css":                  {Name: "css", HasContent: true},
	"entrylist":            {Name: "entrylist", HasContent: true, ItemBody: true},
	"files":                {Name: "files"},
	"forumcategory":        {Name: "forumcategory"},
	"forumnewpost":         {Name: "forumnewpost"},
	"forumnewthread":       {Name: "forumnewthread"},
	"forumpost":            {Name: "forumpost"},
	"forumstart":           {Name: "forumstart"},
	"forumthread":          {Name: "forumthread"},
	"frontforum":           {Name: "frontforum", HasContent: true, ItemBody: true},
	"gallery":              {Name: "gallery"},
	"gallerylist":          {Name: "gallerylist", HasContent: true},
	"input":                {Name: "input", HasContent: true},
	"interwiki":            {Name: "interwiki", HasContent: true, Removed: true},
	"listedits":            {Name: "listedits", HasContent: true, ItemBody: true},
	"listpages":            {Name: "listpages", HasContent: true, ItemBody: true},
	"listposts":            {Name: "listposts", HasContent: true, ItemBody: true},
	"listwikis":            {Name: "listwikis", HasContent: true, ItemBody: true},
	"listusers":            {Name: "listusers", HasContent: true, ItemBody: true},
	"members":              {Name: "members", HasContent: true, ItemBody: true},
	"membershipapply":      {Name: "membershipapply"},
	"membershipbypassword": {Name: "membershipbypassword"},
	"membershipquiz":       {Name: "membershipquiz"},
	"authorrank":           {Name: "authorrank", HasContent: true, ItemBody: true},
	"newpage":              {Name: "newpage"},
	"nextpage":             {Name: "nextpage", HasContent: true, ItemBody: true},
	"notheme":              {Name: "notheme"},
	"pagedescription":      {Name: "pagedescription", HasContent: true},
	"pageimage":            {Name: "pageimage"},
	"pagesbytag":           {Name: "pagesbytag"},
	"previouspage":         {Name: "previouspage", HasContent: true, ItemBody: true},
	"rat":                  {Name: "rat", Removed: true},
	"rate":                 {Name: "rate"},
	"recentposts":          {Name: "recentposts"},
	"redirect":             {Name: "redirect"},
	"search":               {Name: "search"},
	"sitechanges":          {Name: "sitechanges"},
	"tagcloud":             {Name: "tagcloud"},
	"themepreviewer":       {Name: "themepreviewer"},
	"time":                 {Name: "time", HasContent: true, ItemBody: true},
	"totalwiki":            {Name: "totalwiki", HasContent: true, ItemBody: true},
	"wantedpages":          {Name: "wantedpages"},
}

func Lookup(name string) (Info, bool) {
	info, ok := registry[strings.ToLower(strings.TrimSpace(name))]
	return info, ok
}

func HasContent(name string) bool {
	info, ok := Lookup(name)
	if !ok && Plugins != nil {
		return Plugins.ModuleHasContent(strings.ToLower(strings.TrimSpace(name)))
	}
	return ok && !info.Removed && info.HasContent
}

func Builtin(name string) bool {
	_, ok := registry[name]
	return ok
}

func HasItemBody(name string) bool {
	info, ok := Lookup(name)
	return ok && !info.Removed && info.HasContent && info.ItemBody
}

// A module that renders a block cannot sit in a paragraph without closing
// it, so only the ones that render a span of their own answer true.
func IsInline(name string) bool {
	info, ok := Lookup(name)
	return ok && !info.Removed && info.Inline
}

// Ported is derived from the renderers that registered themselves, so the list
// cannot drift from the code that answers.
func Ported(name string) bool {
	info, ok := Lookup(name)
	if !ok {
		return false
	}
	_, has := renderers[info.Name]
	return has
}

func All() []Info {
	out := make([]Info, 0, len(registry))
	for _, info := range registry {
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Name, b.Name) })
	return out
}
