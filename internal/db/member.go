package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/roles"
	"github.com/jackc/pgx/v5"
)

type Member struct {
	User
	JoinedAt time.Time
}

// A null role or site means no filter on it, so one statement covers every
// listing rather than several that can drift apart.
var memberFilter = `
WHERE ($1::bigint IS NULL
   OR EXISTS (SELECT 1 FROM web_user_roles ur WHERE ur.user_id = u.id AND ur.role_id = $1))
  AND ($2::bigint IS NULL OR ` + siteMember("u.id", "$2") + `)
  AND (NOT $3::boolean OR ` + realUser + `)`

// Bots, unclaimed imports and disabled accounts hold a row without being anyone
// who uses the instance.
const realUser = `(u.type <> 'bot' AND u.type <> 'system' AND u.password NOT LIKE '!%'
  AND CASE WHEN u.inactive_until IS NULL THEN u.is_active ELSE u.inactive_until <= now() END)`

// Accounts are shared by every site of an instance, so a site's own people are
// the ones holding one of its roles or its superuser grant.
func siteMember(user, site string) string {
	return `(EXISTS (SELECT 1 FROM web_user_roles ur JOIN web_role r ON r.id = ur.role_id
		WHERE ur.user_id = ` + user + ` AND r.site_id = ` + site + ` AND r.slug NOT IN ('everyone', 'registered'))
	OR EXISTS (SELECT 1 FROM pwikit_site_superuser ss WHERE ss.user_id = ` + user + ` AND ss.site_id = ` + site + `))`
}

var qMembers = register("Members", `
SELECT `+prefixed("u", userColumns)+`, u.date_joined
FROM web_user u`+memberFilter+`
ORDER BY u.id
OFFSET $4
LIMIT $5`)

// Imported accounts keep the date they joined the old wiki, so the newest are
// found by that date rather than by the highest numbers.
var qMembersNewest = register("MembersNewest", `
SELECT `+prefixed("u", userColumns)+`, u.date_joined
FROM web_user u`+memberFilter+`
ORDER BY u.date_joined DESC, u.id DESC
OFFSET $4
LIMIT $5`)

var qMemberCount = register("MemberCount", `
SELECT count(*)
FROM web_user u`+memberFilter)

func (d *DB) Members(ctx context.Context, siteID, roleID *int64, usersOnly, newest bool, offset, limit int) ([]Member, error) {
	query := qMembers
	if newest {
		query = qMembersNewest
	}
	rows, err := d.pool.Query(ctx, query, roleID, siteID, usersOnly, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer rows.Close()

	var out []Member
	for rows.Next() {
		var m Member
		dest, finish := userDest(&m.User)
		if err := rows.Scan(append(dest, &m.JoinedAt)...); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		finish()
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return out, nil
}

func (d *DB) MemberCount(ctx context.Context, siteID, roleID *int64, usersOnly bool) (int, error) {
	var total int
	if err := d.pool.QueryRow(ctx, qMemberCount, roleID, siteID, usersOnly).Scan(&total); err != nil {
		return 0, fmt.Errorf("count members: %w", err)
	}
	return total, nil
}

var qRoleByRef = register("RoleByRef", `
SELECT r.id, r.slug, r.name, r.short_name, r.category_id, r.index,
       r.is_staff, r.group_votes, r.inline_visual_mode, r.profile_visual_mode,
       r.color, r.icon, r.badge_text, r.badge_bg, r.badge_text_color, r.badge_show_border
FROM web_role r
WHERE r.site_id = $1 AND (lower(r.slug) = lower($2) OR r.id::text = $2)
ORDER BY r.index, r.id
LIMIT 1`)

func (d *DB) RoleByRef(ctx context.Context, siteID int64, ref string) (*roles.Role, error) {
	var role roles.Role
	err := d.pool.QueryRow(ctx, qRoleByRef, siteID, ref).Scan(
		&role.ID, &role.Slug, &role.Name, &role.ShortName, &role.CategoryID, &role.Index,
		&role.IsStaff, &role.GroupVotes, &role.InlineVisualMode, &role.ProfileVisualMode,
		&role.Color, &role.Icon, &role.BadgeText, &role.BadgeBg, &role.BadgeTextColor,
		&role.BadgeShowBorder,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lookup role %q: %w", ref, err)
	}
	return &role, nil
}
