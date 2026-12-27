package modules

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

func init() {
	module.Register("poll", renderPoll)
	module.RegisterAPI("poll", "get", pollGet)
	module.RegisterWriteAPI("poll", "vote", pollVote)
}

const (
	pollMaxOptions  = 50
	pollMaxOption   = 200
	pollResultsVote = "voted"
	pollResultsAll  = "always"
	pollResultsEnd  = "closed"

	pollVotersHidden = "hidden"
	pollVotersStaff  = "staff"
	pollVotersShown  = "shown"
)

var pollName = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,64}$`)

type pollSource struct {
	question string
	options  []string
}

func parsePollBody(body string) pollSource {
	var out pollSource
	var question []string
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if option, ok := strings.CutPrefix(trimmed, "* "); ok {
			out.options = append(out.options, strings.TrimSpace(option))
			continue
		}
		if len(out.options) == 0 {
			question = append(question, line)
		}
	}
	out.question = strings.TrimSpace(strings.Join(question, "\n"))
	return out
}

var pollZone = regexp.MustCompile(`(?i)\s+(?:(?:UTC|GMT)\s*(?:([+-])(\d{1,2})(?::(\d{2}))?)?|([+-])(\d{1,2})(?::(\d{2}))?)$`)

func parsePollTime(raw string, zone *time.Location, endOfDay bool) (*time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	if m := pollZone.FindStringSubmatch(raw); m != nil {
		sign, hours, minutes := m[1], m[2], m[3]
		if m[4] != "" {
			sign, hours, minutes = m[4], m[5], m[6]
		}
		offset := 0
		if hours != "" {
			h, _ := strconv.Atoi(hours)
			mins := 0
			if minutes != "" {
				mins, _ = strconv.Atoi(minutes)
			}
			if h > 14 || mins > 59 {
				return nil, false
			}
			offset = h*3600 + mins*60
			if sign == "-" {
				offset = -offset
			}
		}
		zone = time.FixedZone("", offset)
		raw = strings.TrimSpace(raw[:len(raw)-len(m[0])])
	}
	if at, err := time.ParseInLocation("2006-01-02 15:04", raw, zone); err == nil {
		return &at, true
	}
	day, err := time.ParseInLocation("2006-01-02", raw, zone)
	if err != nil {
		return nil, false
	}
	if endOfDay {
		day = day.AddDate(0, 0, 1).Add(-time.Second)
	}
	return &day, true
}

func parsePollOpen(raw string, zone *time.Location) (*time.Time, bool) {
	return parsePollTime(raw, zone, false)
}

func parsePollClose(raw string, zone *time.Location) (*time.Time, bool) {
	return parsePollTime(raw, zone, true)
}

func pollDefinition(env module.Env, params map[string]string, body string) (*db.Poll, string, error) {
	bad := func(id string, args ...any) (*db.Poll, string, error) {
		return nil, "", &module.Error{Message: env.Text(id, args...)}
	}
	name := strings.TrimSpace(params["name"])
	if !pollName.MatchString(name) {
		return bad("poll-no-name")
	}
	src := parsePollBody(body)
	if len(src.options) < 2 {
		return bad("poll-few-options")
	}
	if len(src.options) > pollMaxOptions {
		return bad("poll-many-options", "max", pollMaxOptions)
	}
	for i, option := range src.options {
		if option == "" || len([]rune(option)) > pollMaxOption {
			return bad("poll-bad-option", "max", pollMaxOption)
		}
		if slices.Contains(src.options[:i], option) {
			return bad("poll-same-option", "option", option)
		}
	}
	p := &db.Poll{Name: name, Question: src.question, Options: src.options, MaxChoices: 1, Results: pollResultsVote,
		Voters: pollVotersHidden}
	if raw := strings.TrimSpace(params["choices"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > len(src.options) {
			return bad("poll-bad-params")
		}
		p.MaxChoices = n
	}
	closes, ok := parsePollClose(params["closes"], siteZone(env))
	if !ok {
		return bad("poll-bad-params")
	}
	p.ClosesAt = closes
	opens, ok := parsePollOpen(params["opens"], siteZone(env))
	if !ok || (opens != nil && closes != nil && !opens.Before(*closes)) {
		return bad("poll-bad-params")
	}
	p.OpensAt = opens
	switch results := strings.ToLower(strings.TrimSpace(params["results"])); results {
	case "", pollResultsVote:
	case pollResultsAll, pollResultsEnd:
		p.Results = results
	default:
		return bad("poll-bad-params")
	}
	switch voters := strings.ToLower(strings.TrimSpace(params["voters"])); voters {
	case "", pollVotersHidden:
	case pollVotersStaff, pollVotersShown:
		p.Voters = voters
	default:
		return bad("poll-bad-params")
	}
	return p, src.question, nil
}

func renderPoll(env module.Env, params map[string]string, body string) (string, error) {
	if env.Data == nil {
		return "", &module.Error{Message: env.Text("module-failed", "name", "poll")}
	}
	p, question, err := pollDefinition(env, params, body)
	if err != nil {
		return "", err
	}
	if p.RoleIDs, err = pollRoles(env, params["roles"]); err != nil {
		return "", err
	}
	saved := env.Page != nil && env.Page.Article != nil && !env.Page.Preview
	if env.Page != nil && env.Page.Article != nil &&
		!env.Page.Claim("poll:"+strconv.FormatInt(env.Page.Article.ID, 10)+":"+strings.ToLower(p.Name)) {
		return "", &module.Error{Message: env.Text("poll-same-name", "name", p.Name)}
	}
	want := *p
	if saved {
		p.Approved = env.Site == nil || env.Site.PollsByMembers
		if !p.Approved {
			if p.Approved, err = env.Data.MayStartPoll(env.Page.Article); err != nil {
				return "", err
			}
		}
		p.ArticleID = env.Page.Article.ID
		if err := env.Data.SavePoll(p); err != nil {
			return "", err
		}
	}

	questionHTML := ""
	if question != "" && env.Render != nil {
		if questionHTML, err = env.Render(question, env.Page); err != nil {
			return "", err
		}
	}
	options, err := json.Marshal(p.Options)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	page := ""
	if env.Page != nil && env.Page.Article != nil {
		page = env.Page.Article.FullName()
	}
	b.WriteString(`<div class="w-poll" data-name="` + escape.HTML(p.Name) + `" data-page="` + escape.HTML(page) +
		`" data-options="` + escape.HTML(string(options)) + `"`)
	if !saved {
		b.WriteString(` data-preview="true"`)
	}
	rulesKept := !sameTime(want.OpensAt, p.OpensAt) || !sameTime(want.ClosesAt, p.ClosesAt) ||
		!slices.Equal(want.RoleIDs, p.RoleIDs) || want.Results != p.Results
	switch {
	case p.Managed && (rulesKept || want.Voters != p.Voters):
		b.WriteString(` data-rules-kept="managed"`)
	case rulesKept:
		b.WriteString(` data-rules-kept="votes"`)
	}
	if !p.Managed && want.Voters != p.Voters {
		b.WriteString(` data-voters-kept="true"`)
	}
	b.WriteString(`><div class="w-poll-question">` + questionHTML + `</div><ul class="w-poll-static">`)
	for _, option := range p.Options {
		b.WriteString(`<li>` + escape.HTML(option) + `</li>`)
	}
	b.WriteString(`</ul></div>`)
	return b.String(), nil
}

func pollRoles(env module.Env, raw string) ([]int64, error) {
	var names []string
	for _, one := range strings.Split(raw, ",") {
		if one = strings.TrimSpace(one); one != "" {
			names = append(names, one)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	all, err := env.Data.SiteRoles()
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, name := range names {
		i := slices.IndexFunc(all, func(r db.RoleChoice) bool { return r.Slug == name })
		if i < 0 {
			i = slices.IndexFunc(all, func(r db.RoleChoice) bool {
				return strings.EqualFold(r.Name, name) || strings.EqualFold(r.Slug, name)
			})
		}
		if i < 0 {
			return nil, &module.Error{Message: env.Text("poll-unknown-role", "role", name)}
		}
		ids = append(ids, all[i].ID)
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func pollFor(env module.Env, params map[string]string) (*db.Poll, error) {
	if env.Page == nil || env.Page.Article == nil {
		return nil, &module.Error{Message: env.Text("poll-unknown")}
	}
	p, err := env.Data.PollByName(env.Page.Article.ID, strings.TrimSpace(params["name"]))
	if errors.Is(err, db.ErrNotFound) || (err == nil && !p.Present) {
		return nil, &module.Error{Message: env.Text("poll-unknown")}
	}
	return p, err
}

func pollClosed(p *db.Poll, now time.Time) bool {
	return p.ClosesAt != nil && !now.Before(*p.ClosesAt)
}

type pollViewer struct {
	subject perms.Subject
	granted perms.Set
}

func viewPoll(env module.Env) (*pollViewer, error) {
	if env.User == nil {
		return nil, nil
	}
	subject, err := env.Data.Subject(env.User)
	if err != nil {
		return nil, err
	}
	object, err := env.Data.ArticleObject(env.Page.Article, env.User)
	if err != nil {
		return nil, err
	}
	return &pollViewer{subject: subject, granted: perms.Resolve(subject, object)}, nil
}

func (v *pollViewer) manages() bool {
	return v != nil && v.granted.Has(perms.ManagePolls)
}

func pollMayVote(v *pollViewer, p *db.Poll, now time.Time) (bool, string) {
	if !p.Approved {
		return false, "unapproved"
	}
	if pollClosed(p, now) {
		return false, "closed"
	}
	if p.OpensAt != nil && now.Before(*p.OpensAt) {
		return false, "notopen"
	}
	if v == nil {
		return false, "login"
	}
	if v.subject.Unverified {
		return false, "unverified"
	}
	if slices.Contains(v.subject.Sanctions, perms.SanctionBan) || slices.Contains(v.subject.Sanctions, perms.SanctionMute) {
		return false, "forbidden"
	}
	if !v.granted.Has(perms.ViewArticles) {
		return false, "forbidden"
	}
	if len(p.RoleIDs) > 0 && !slices.ContainsFunc(v.subject.Roles, func(r perms.Role) bool {
		return slices.Contains(p.RoleIDs, r.ID)
	}) {
		return false, "role"
	}
	return true, ""
}

func pollState(env module.Env, p *db.Poll) (wikijson.Object, error) {
	now := time.Now()
	closed := pollClosed(p, now)
	viewer, err := viewPoll(env)
	if err != nil {
		return nil, err
	}
	may, reason := pollMayVote(viewer, p, now)
	manager := viewer.manages()
	var mine []string
	if env.User != nil {
		if mine, err = env.Data.PollChoices(p.ID, env.User.ID); err != nil {
			return nil, err
		}
	}
	visible := manager || p.Results == pollResultsAll || closed || (p.Results == pollResultsVote && len(mine) > 0)
	counts, voters, err := env.Data.PollCounts(p.ID)
	if err != nil {
		return nil, err
	}
	byChoice := map[string]int{}
	for _, c := range counts {
		byChoice[c.Choice] = c.Votes
	}
	var who map[string]wikijson.Array
	if visible && (p.Voters == pollVotersShown || (p.Voters == pollVotersStaff && manager)) {
		list, err := env.Data.PollVoters(p.ID)
		if err != nil {
			return nil, err
		}
		who = map[string]wikijson.Array{}
		for i := range list {
			user, err := env.Data.UserJSON(&list[i].User)
			if err != nil {
				return nil, err
			}
			who[list[i].Choice] = append(who[list[i].Choice], user)
		}
	}
	options := make(wikijson.Array, len(p.Options))
	for i, text := range p.Options {
		fields := wikijson.Object{{Key: "text", Value: text}, {Key: "mine", Value: slices.Contains(mine, text)}}
		if visible {
			fields = append(fields, wikijson.Field{Key: "votes", Value: byChoice[text]})
		}
		if who != nil {
			users := who[text]
			if users == nil {
				users = wikijson.Array{}
			}
			fields = append(fields, wikijson.Field{Key: "voters", Value: users})
		}
		options[i] = fields
	}
	var closes, opens any
	if p.ClosesAt != nil {
		closes = p.ClosesAt.UnixMilli()
	}
	if p.OpensAt != nil {
		opens = p.OpensAt.UnixMilli()
	}
	roles := wikijson.Array{}
	if len(p.RoleIDs) > 0 {
		all, err := env.Data.SiteRoles()
		if err != nil {
			return nil, err
		}
		for _, r := range all {
			if !slices.Contains(p.RoleIDs, r.ID) {
				continue
			}
			if r.Name != "" {
				roles = append(roles, r.Name)
			} else {
				roles = append(roles, r.Slug)
			}
		}
	}
	var manage any
	if manager {
		manage = p.ID
	}
	return wikijson.Object{
		{Key: "name", Value: p.Name},
		{Key: "options", Value: options},
		{Key: "maxChoices", Value: p.MaxChoices},
		{Key: "opensAt", Value: opens},
		{Key: "closesAt", Value: closes},
		{Key: "roles", Value: roles},
		{Key: "closed", Value: closed},
		{Key: "results", Value: p.Results},
		{Key: "resultsVisible", Value: visible},
		{Key: "voters", Value: voters},
		{Key: "votersMode", Value: p.Voters},
		{Key: "manage", Value: manage},
		{Key: "voted", Value: len(mine) > 0},
		{Key: "canVote", Value: may},
		{Key: "reason", Value: reason},
	}, nil
}

func pollGet(env module.Env, params map[string]string) (wikijson.Object, error) {
	p, err := pollFor(env, params)
	if err != nil {
		return nil, err
	}
	return pollState(env, p)
}

func pollVote(env module.Env, params map[string]string) (wikijson.Object, error) {
	p, err := pollFor(env, params)
	if err != nil {
		return nil, err
	}
	viewer, err := viewPoll(env)
	if err != nil {
		return nil, err
	}
	if may, reason := pollMayVote(viewer, p, time.Now()); !may {
		switch reason {
		case "closed":
			return nil, &module.Error{Message: env.Text("poll-closed")}
		case "notopen":
			return nil, &module.Error{Message: env.Text("poll-not-open")}
		case "unapproved":
			return nil, &module.Error{Message: env.Text("poll-unapproved")}
		}
		return nil, &module.Error{Message: env.Text("poll-forbidden")}
	}
	var choices []string
	for _, choice := range strings.Split(params["choices"], "\n") {
		if choice == "" {
			continue
		}
		if !slices.Contains(p.Options, choice) || slices.Contains(choices, choice) {
			return nil, &module.Error{Message: env.Text("poll-bad-choice")}
		}
		choices = append(choices, choice)
	}
	if len(choices) > p.MaxChoices {
		return nil, &module.Error{Message: env.Text("poll-many-choices", "max", p.MaxChoices)}
	}
	if err := env.Data.SetPollChoices(p.ID, env.User.ID, choices); err != nil {
		return nil, err
	}
	return pollState(env, p)
}
