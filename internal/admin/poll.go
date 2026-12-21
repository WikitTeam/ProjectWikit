package admin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/site"
)

const pollSlug = "polls"

func init() {
	register(screen{slug: pollSlug, label: "admin.polls", need: perms.ManagePolls, serve: (*Handler).polls})
}

var (
	pollResults = []string{"voted", "always", "closed"}
	pollVoters  = []string{"hidden", "staff", "shown"}
	pollDone    = []string{"saved", "closed", "reopened", "released", "cleared", "approved"}
)

type pollOptionRow struct {
	Text   string
	Votes  int
	Voters []string
}

type pollRoleRow struct {
	Role    db.RoleChoice
	Checked bool
}

func pollState(p *db.Poll, now time.Time) string {
	switch {
	case p.ClosesAt != nil && !now.Before(*p.ClosesAt):
		return "closed"
	case p.OpensAt != nil && now.Before(*p.OpensAt):
		return "notopen"
	}
	return "open"
}

func (h *Handler) polls(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix+pollSlug), "/")
	ctx := r.Context()
	now := time.Now()

	if rest == "" {
		if r.Method == http.MethodPost {
			if !h.verified(w, r) {
				return nil
			}
			on := r.PostFormValue("polls_by_members") != ""
			if err := h.deps.DB.SetPollsByMembers(ctx, siteID(ctx), on); err != nil {
				return err
			}
			h.note(r, db.AdminChanged, pollSlug, "", loc.T("admin.f-polls-by-members"))
			redirect(w, Prefix+pollSlug+"/?done=saved")
			return nil
		}
		page := max(atoi(r.URL.Query().Get("page")), 1)
		found, total, err := h.deps.DB.SitePolls(ctx, siteID(ctx), perPage, (page-1)*perPage)
		if err != nil {
			return err
		}
		states := make([]string, len(found))
		for i := range found {
			states[i] = pollState(&found[i].Poll, now)
		}
		current := site.FromContext(ctx)
		return h.page(w, r, loc, loc.T("admin.polls"), "poll_list.html", map[string]any{
			"ByMembers": current == nil || current.PollsByMembers,
			"Saved":     r.URL.Query().Get("done") == "saved",
			"CSRF":      csrf.Issue(w, r),
			"Polls":     found,
			"States":    states,
			"Base":      Prefix + pollSlug + "/",
			"Page":      page,
			"Pages":     (total + perPage - 1) / perPage,
			"Total":     total,
		})
	}

	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		notFound(w)
		return nil
	}
	p, err := h.deps.DB.SitePoll(ctx, siteID(ctx), id)
	if errors.Is(err, db.ErrNotFound) {
		notFound(w)
		return nil
	}
	if err != nil {
		return err
	}
	allRoles, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	here := Prefix + pollSlug + "/" + rest

	problem, done := "", ""
	if r.Method == http.MethodPost {
		if !h.verified(w, r) {
			return nil
		}
		label := p.PageName() + " " + p.Name
		switch r.PostFormValue("do") {
		case "save":
			next := p.Poll
			zone := editorZone(r)
			next.OpensAt = optionalTime(r.PostFormValue("opens"), zone)
			next.ClosesAt = optionalTime(r.PostFormValue("closes"), zone)
			if results := r.PostFormValue("results"); slices.Contains(pollResults, results) {
				next.Results = results
			}
			if voters := r.PostFormValue("voters"); slices.Contains(pollVoters, voters) {
				next.Voters = voters
			}
			next.RoleIDs = nil
			for _, role := range allRoles {
				if r.PostFormValue("role_"+strconv.FormatInt(role.ID, 10)) != "" {
					next.RoleIDs = append(next.RoleIDs, role.ID)
				}
			}
			if next.OpensAt != nil && next.ClosesAt != nil && !next.OpensAt.Before(*next.ClosesAt) {
				problem = loc.T("admin.poll-bad-times")
				p.Poll = next
				break
			}
			if err := h.deps.DB.ManagePoll(ctx, siteID(ctx), &next); err != nil {
				return err
			}
			h.noteID(r, db.AdminChanged, pollSlug, p.ID, label)
			done = "saved"
		case "close":
			at := now.UTC()
			if err := h.deps.DB.SetPollCloses(ctx, siteID(ctx), p.ID, &at); err != nil {
				return err
			}
			h.noteID(r, db.AdminChanged, pollSlug, p.ID, label)
			done = "closed"
		case "reopen":
			if err := h.deps.DB.SetPollCloses(ctx, siteID(ctx), p.ID, nil); err != nil {
				return err
			}
			h.noteID(r, db.AdminChanged, pollSlug, p.ID, label)
			done = "reopened"
		case "approve":
			if err := h.deps.DB.ApprovePoll(ctx, siteID(ctx), p.ID); err != nil {
				return err
			}
			h.noteID(r, db.AdminChanged, pollSlug, p.ID, label)
			done = "approved"
		case "release":
			if err := h.deps.DB.ReleasePoll(ctx, siteID(ctx), p.ID); err != nil {
				return err
			}
			h.noteID(r, db.AdminChanged, pollSlug, p.ID, label)
			done = "released"
		case "clear-user":
			name := strings.TrimSpace(r.PostFormValue("username"))
			user, err := h.deps.DB.UserByUsername(ctx, name)
			if errors.Is(err, db.ErrNotFound) {
				problem = loc.T("admin.poll-no-user", "name", name)
				break
			}
			if err != nil {
				return err
			}
			cleared, err := h.deps.DB.ClearPollVotes(ctx, siteID(ctx), p.ID, &user.ID)
			if err != nil {
				return err
			}
			if cleared == 0 {
				problem = loc.T("admin.poll-no-votes-of", "name", name)
				break
			}
			h.noteID(r, db.AdminDeleted, pollSlug, p.ID, label+" "+user.Username)
			done = "cleared"
		case "clear-all":
			if _, err := h.deps.DB.ClearPollVotes(ctx, siteID(ctx), p.ID, nil); err != nil {
				return err
			}
			h.noteID(r, db.AdminDeleted, pollSlug, p.ID, label)
			done = "cleared"
		}
		if problem == "" {
			redirect(w, here+"?done="+done)
			return nil
		}
	}

	counts, _, err := h.deps.DB.PollCounts(ctx, p.ID)
	if err != nil {
		return err
	}
	var voters []db.PollVoter
	if p.Voters != "hidden" {
		if voters, err = h.deps.DB.PollVoters(ctx, p.ID); err != nil {
			return err
		}
	}
	options := make([]pollOptionRow, len(p.Options))
	for i, text := range p.Options {
		options[i].Text = text
		for _, c := range counts {
			if c.Choice == text {
				options[i].Votes = c.Votes
			}
		}
		for _, v := range voters {
			if v.Choice == text {
				options[i].Voters = append(options[i].Voters, v.User.Username)
			}
		}
	}
	roles := make([]pollRoleRow, len(allRoles))
	for i, role := range allRoles {
		roles[i] = pollRoleRow{Role: role, Checked: slices.Contains(p.RoleIDs, role.ID)}
	}
	// Even here the voter list may only become more private once people have
	// voted, since they voted under the promise the poll made them.
	choices := pollVoters
	if p.Voted > 0 {
		choices = pollVoters[:slices.Index(pollVoters, p.Voters)+1]
	}
	if got := r.URL.Query().Get("done"); r.Method != http.MethodPost && slices.Contains(pollDone, got) {
		done = got
	}
	return h.page(w, r, loc, loc.T("admin.polls"), "poll_form.html", map[string]any{
		"Poll":         p,
		"State":        pollState(&p.Poll, now),
		"Options":      options,
		"Roles":        roles,
		"Results":      pollResults,
		"VoterChoices": choices,
		"Zone":         site.Zone(ctx),
		"ZoneName":     site.Zone(ctx).String(),
		"CSRF":         csrf.Issue(w, r),
		"Error":        problem,
		"Done":         done,
		"Action":       here,
		"Back":         Prefix + pollSlug + "/",
	})
}
