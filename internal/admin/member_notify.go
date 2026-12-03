package admin

import (
	"context"
	"slices"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

func (h *Handler) tellMember(ctx context.Context, to int64, by *int64, kind string, meta wikijson.Object) {
	if by != nil && *by == to {
		return
	}
	body, err := wikijson.Marshal(meta)
	if err == nil {
		err = h.deps.DB.SendNotification(ctx, siteID(ctx), kind, body, []int64{to}, time.Now().UTC())
	}
	if err != nil {
		h.deps.logger().Error("tell a member", "kind", kind, "user", to, "err", err)
	}
}

func (h *Handler) tellRoleChanges(ctx context.Context, to int64, by *int64, before, after []int64, roles []db.RoleChoice) {
	var added, removed wikijson.Array
	for _, role := range assignableRoles(roles) {
		had, has := slices.Contains(before, role.ID), slices.Contains(after, role.ID)
		switch {
		case has && !had:
			added = append(added, role.Label())
		case had && !has:
			removed = append(removed, role.Label())
		}
	}
	if len(added) > 0 {
		h.tellMember(ctx, to, by, db.NotifyRoleGranted, wikijson.Object{{Key: "roles", Value: added}})
	}
	if len(removed) > 0 {
		h.tellMember(ctx, to, by, db.NotifyRoleRevoked, wikijson.Object{{Key: "roles", Value: removed}})
	}
}
