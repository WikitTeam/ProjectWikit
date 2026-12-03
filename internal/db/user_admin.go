package db

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
)

type AdminUserRow struct {
	ID              int64
	Type            string
	Username        string
	WikidotUsername string
	DisplayName     string
	Email           string
	Bio             string
	Avatar          string
	APIKey          string

	IsActive           bool
	InactiveUntil      *time.Time
	IsForumActive      bool
	ForumInactiveUntil *time.Time
	CanSendDM          bool
	DMUntil            *time.Time
	IsSuperuser        bool
	SiteSuperuser      bool
	BotOfSite          bool
	Unclaimed          bool
	Banned             bool

	OperationIndex int
	Roles          []int64
}

func (u AdminUserRow) Label() string {
	return (&User{Type: u.Type, Username: u.Username, WikidotUsername: u.WikidotUsername, DisplayName: u.DisplayName}).DisplayLabel()
}

func (u AdminUserRow) Handle() string {
	return (&User{Type: u.Type, Username: u.Username, WikidotUsername: u.WikidotUsername}).URLName()
}

func (u AdminUserRow) ProfileHref() string {
	return "/-/users/" + url.PathEscape(u.Handle())
}

const adminUserColumns = `id, type, username, coalesce(wikidot_username, ''), coalesce(display_name, ''),
	coalesce(email, ''), coalesce(bio, ''), coalesce(avatar, ''), coalesce(api_key, ''),
	is_active, inactive_until, is_forum_active, forum_inactive_until,
	can_send_direct_messages, direct_messages_until, is_superuser,
	password LIKE '!%' AND type <> 'bot'`

const adminUserBanned = `(
	(type <> 'wikidot' AND CASE WHEN inactive_until IS NULL THEN NOT is_active ELSE inactive_until > now() END)
	OR EXISTS (SELECT 1 FROM pwikit_member_sanction s
		WHERE s.site_id = $4 AND s.user_id = web_user.id AND s.kind = 'ban' AND (s.until IS NULL OR s.until > now())))`

var adminUserWhere = `
WHERE ($1 = '' OR username ILIKE '%' || $1 || '%' OR wikidot_username ILIKE '%' || $1 || '%'
	OR display_name ILIKE '%' || $1 || '%' OR ($6::boolean AND email ILIKE '%' || $1 || '%'))
	AND ($2 = '' OR type = $2)
	AND ($3::bigint = 0 OR EXISTS (SELECT 1 FROM web_user_roles ur WHERE ur.user_id = web_user.id AND ur.role_id = $3))
	AND (NOT $5::boolean OR ` + adminUserBanned + `)
	AND (NOT $7::boolean OR ` + siteMember("web_user.id", "$4") + `)`

var qAdminUsers = register("AdminUsers", `
SELECT `+adminUserColumns+`, `+adminUserBanned+`,
	EXISTS (SELECT 1 FROM pwikit_site_superuser ss WHERE ss.site_id = $4 AND ss.user_id = web_user.id)
FROM web_user`+adminUserWhere+`
ORDER BY CASE WHEN type = 'wikidot' THEN wikidot_username ELSE username END, id
LIMIT $8 OFFSET $9`)

var qAdminUserCount = register("AdminUserCount", `
SELECT count(*) FROM web_user`+adminUserWhere)

func (u AdminUserRow) ActiveAt(now time.Time) bool {
	return flagAt(u.IsActive, u.InactiveUntil, now)
}

func (u AdminUserRow) ForumActiveAt(now time.Time) bool {
	return flagAt(u.IsForumActive, u.ForumInactiveUntil, now)
}

func (u AdminUserRow) MessagesAt(now time.Time) bool {
	return flagAt(u.CanSendDM, u.DMUntil, now)
}

func flagAt(flag bool, until *time.Time, now time.Time) bool {
	if until == nil {
		return flag
	}
	return now.After(*until)
}

func scanAdminUser(row pgx.Row, u *AdminUserRow) error {
	return row.Scan(&u.ID, &u.Type, &u.Username, &u.WikidotUsername, &u.DisplayName,
		&u.Email, &u.Bio, &u.Avatar, &u.APIKey, &u.IsActive, &u.InactiveUntil,
		&u.IsForumActive, &u.ForumInactiveUntil, &u.CanSendDM, &u.DMUntil, &u.IsSuperuser, &u.Unclaimed)
}

// Matching on email is a lookup by email, so it is only done for someone who may
// see the addresses anyway.
func (d *DB) AdminUsers(ctx context.Context, siteID int64, query, kind string, roleID int64, bannedOnly, byEmail, siteOnly bool, limit, offset int) ([]AdminUserRow, int, error) {
	var total int
	if err := d.pool.QueryRow(ctx, qAdminUserCount, query, kind, roleID, siteID, bannedOnly, byEmail, siteOnly).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}
	rows, err := d.pool.Query(ctx, qAdminUsers, query, kind, roleID, siteID, bannedOnly, byEmail, siteOnly, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var out []AdminUserRow
	for rows.Next() {
		var u AdminUserRow
		if err := rows.Scan(&u.ID, &u.Type, &u.Username, &u.WikidotUsername, &u.DisplayName,
			&u.Email, &u.Bio, &u.Avatar, &u.APIKey, &u.IsActive, &u.InactiveUntil,
			&u.IsForumActive, &u.ForumInactiveUntil, &u.CanSendDM, &u.DMUntil, &u.IsSuperuser,
			&u.Unclaimed, &u.Banned, &u.SiteSuperuser); err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

var qAdminUser = register("AdminUser", `SELECT `+adminUserColumns+` FROM web_user WHERE id = $1`)

var qBotOfSite = register("BotOfSite", `
SELECT EXISTS (SELECT 1 FROM pwikit_bot_site WHERE site_id = $1 AND user_id = $2)`)

var qAdminUserRoles = register("AdminUserRoles", `
SELECT ur.role_id FROM web_user_roles ur
JOIN web_role r ON r.id = ur.role_id
WHERE ur.user_id = $1 AND r.site_id = $2`)

func (d *DB) AdminUser(ctx context.Context, siteID, id int64) (AdminUserRow, error) {
	var u AdminUserRow
	err := scanAdminUser(d.pool.QueryRow(ctx, qAdminUser, id), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminUserRow{}, ErrNotFound
	}
	if err != nil {
		return AdminUserRow{}, fmt.Errorf("read user %d: %w", id, err)
	}

	rows, err := d.pool.Query(ctx, qAdminUserRoles, id, siteID)
	if err != nil {
		return AdminUserRow{}, fmt.Errorf("read the roles of user %d: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var roleID int64
		if err := rows.Scan(&roleID); err != nil {
			return AdminUserRow{}, err
		}
		u.Roles = append(u.Roles, roleID)
	}
	if err := rows.Err(); err != nil {
		return AdminUserRow{}, err
	}
	if u.SiteSuperuser, err = d.IsSiteSuperuser(ctx, siteID, id); err != nil {
		return AdminUserRow{}, err
	}
	if err := d.pool.QueryRow(ctx, qBotOfSite, siteID, id).Scan(&u.BotOfSite); err != nil {
		return AdminUserRow{}, fmt.Errorf("read the site of bot %d: %w", id, err)
	}
	u.OperationIndex, err = d.OperationIndex(ctx, siteID, id)
	return u, err
}

var (
	qUpdateAdminUser = register("UpdateAdminUser", `
UPDATE web_user SET username=$2, wikidot_username=$3, display_name=$4, email=$5::text, bio=$6,
	email_verified_at = CASE WHEN email IS NOT DISTINCT FROM $5::text THEN email_verified_at
		WHEN $5::text = '' THEN NULL ELSE now() END,
	is_active=$7, inactive_until=$8, is_forum_active=$9, forum_inactive_until=$10,
	can_send_direct_messages=$11, direct_messages_until=$12
WHERE id=$1`)

	qSetSuperuser  = register("SetSuperuser", `UPDATE web_user SET is_superuser = $2 WHERE id = $1`)
	qClearUserRole = register("ClearUserRoles", `
DELETE FROM web_user_roles ur USING web_role r
WHERE ur.role_id = r.id AND ur.user_id = $1 AND r.site_id = $2`)
	qAddUserRole = register("AddUserRoles", `
INSERT INTO web_user_roles (user_id, role_id)
SELECT $1, r.id FROM web_role r WHERE r.id = ANY($2) AND r.slug <> ALL($3) AND r.site_id = $4`)
)

func (d *DB) SaveAdminUser(ctx context.Context, siteID int64, u AdminUserRow, builtin []string, withRoles, withSuperuser bool) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin saving user %d: %w", u.ID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	_, err = tx.Exec(ctx, qUpdateAdminUser, u.ID, u.Username, nullable(u.WikidotUsername),
		nullable(u.DisplayName), u.Email, u.Bio, u.IsActive, u.InactiveUntil,
		u.IsForumActive, u.ForumInactiveUntil, u.CanSendDM, u.DMUntil)
	if err != nil {
		return fmt.Errorf("save user %d: %w", u.ID, err)
	}
	if withSuperuser {
		if _, err := tx.Exec(ctx, qSetSuperuser, u.ID, u.IsSuperuser); err != nil {
			return fmt.Errorf("set the superuser flag on %d: %w", u.ID, err)
		}
	}
	if withRoles {
		if _, err := tx.Exec(ctx, qClearUserRole, u.ID, siteID); err != nil {
			return err
		}
		if len(u.Roles) > 0 {
			if _, err := tx.Exec(ctx, qAddUserRole, u.ID, u.Roles, builtin, siteID); err != nil {
				return fmt.Errorf("give roles to user %d: %w", u.ID, err)
			}
		}
	}
	return tx.Commit(ctx)
}

var qResetUserVotes = register("ResetUserVotes", `
WITH gone AS (
	DELETE FROM web_vote v
	USING web_article a
	WHERE a.id = v.article_id AND v.user_id = $1 AND a.site_id = $2
	RETURNING v.article_id, v.user_id, v.rate)
INSERT INTO pwikit_vote_event (article_id, user_id, old_rate, new_rate, at)
SELECT article_id, user_id, rate, NULL, now() FROM gone`)

func (d *DB) ResetUserVotes(ctx context.Context, siteID, userID int64) (int64, error) {
	tag, err := d.pool.Exec(ctx, qResetUserVotes, userID, siteID)
	if err != nil {
		return 0, fmt.Errorf("reset votes of user %d: %w", userID, err)
	}
	return tag.RowsAffected(), nil
}

var qUnclaimedWikidotUsers = register("UnclaimedWikidotUsers", `
SELECT id, coalesce(wikidot_username, '')
FROM web_user
WHERE type = 'wikidot' AND NOT is_active
ORDER BY wikidot_username, id`)

type UserChoice struct {
	ID   int64
	Name string
}

func (d *DB) UnclaimedWikidotUsers(ctx context.Context) ([]UserChoice, error) {
	rows, err := d.pool.Query(ctx, qUnclaimedWikidotUsers)
	if err != nil {
		return nil, fmt.Errorf("list unclaimed wikidot users: %w", err)
	}
	defer rows.Close()

	var out []UserChoice
	for rows.Next() {
		var one UserChoice
		if err := rows.Scan(&one.ID, &one.Name); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}
