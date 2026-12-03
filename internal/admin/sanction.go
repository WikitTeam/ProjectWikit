package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

// Every sanction a site can put on a member, in the order the screen shows
// them. A ban already carries the other three, which is why it comes first.
var sanctionKinds = []struct {
	Kind perms.Sanction
	Need string
	Text string
}{
	{perms.SanctionBan, perms.BanMembers, "admin.sanction-ban"},
	{perms.SanctionMute, perms.MuteMembers, "admin.sanction-mute"},
	{perms.SanctionEdit, perms.RestrictMemberEditing, "admin.sanction-edit"},
	{perms.SanctionRating, perms.RestrictMemberRating, "admin.sanction-rating"},
}

type sanctionRow struct {
	Kind    string
	Label   string
	InForce bool
	Until   *time.Time
	Reason  string
	SetAt   time.Time
}

func sanctionRows(stored []db.MemberSanction, granted perms.Set) []sanctionRow {
	held := make(map[string]db.MemberSanction, len(stored))
	for _, one := range stored {
		held[one.Kind] = one
	}
	out := make([]sanctionRow, 0, len(sanctionKinds))
	for _, kind := range sanctionKinds {
		if !granted.Has(kind.Need) {
			continue
		}
		row := sanctionRow{Kind: string(kind.Kind), Label: kind.Text}
		if one, ok := held[string(kind.Kind)]; ok {
			row.InForce, row.Until, row.Reason, row.SetAt = true, one.Until, one.Reason, one.SetAt
		}
		out = append(out, row)
	}
	return out
}

func neededForAction(what string) string {
	if what == actionBot {
		return perms.ManageBots
	}
	return perms.InviteMembers
}

func (h *Handler) allowed(w http.ResponseWriter, r *http.Request, need string) bool {
	if grantsFrom(r.Context()).Has(need) {
		return true
	}
	http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	return false
}

// A sanction the operator was never shown is left alone rather than lifted. One
// saved again unchanged keeps its date, so the member is not told about it twice.
func (h *Handler) saveSanctions(r *http.Request, target int64) error {
	ctx := r.Context()
	granted := grantsFrom(ctx)
	var by *int64
	if mine := auth.FromContext(ctx); mine != nil {
		by = &mine.ID
	}
	zone := editorZone(r)
	now := time.Now().UTC()

	stored, err := h.deps.DB.MemberSanctions(ctx, siteID(ctx), target)
	if err != nil {
		return err
	}
	held := make(map[string]db.MemberSanction, len(stored))
	for _, one := range stored {
		held[one.Kind] = one
	}

	for _, kind := range sanctionKinds {
		if !granted.Has(kind.Need) {
			continue
		}
		name := string(kind.Kind)
		before, had := held[name]
		if r.PostFormValue("sanction_"+name) == "" {
			if !had {
				continue
			}
			if err := h.deps.DB.ClearSanction(ctx, siteID(ctx), target, name); err != nil {
				return err
			}
			h.tellMember(ctx, target, by, db.NotifySanctionLifted, wikijson.Object{{Key: "kind", Value: name}})
			continue
		}
		until := optionalTime(r.PostFormValue("sanction_"+name+"_until"), zone)
		reason := r.PostFormValue("sanction_" + name + "_reason")
		if had && sameMinute(before.Until, until) && sameText(before.Reason, reason) {
			continue
		}
		if err := h.deps.DB.SetSanction(ctx, siteID(ctx), target, name, until, reason, by, now); err != nil {
			return err
		}
		var ends any
		if until != nil {
			ends = until.UTC().Format(time.RFC3339)
		}
		h.tellMember(ctx, target, by, db.NotifySanctioned, wikijson.Object{
			{Key: "kind", Value: name},
			{Key: "until", Value: ends},
			{Key: "reason", Value: reason},
		})
	}
	return nil
}

// The form shows the end only to the minute, so finer differences are not a
// change the operator made.
func sameMinute(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Truncate(time.Minute).Equal(b.Truncate(time.Minute))
}

func sameText(a, b string) bool {
	clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return clean(a) == clean(b)
}
