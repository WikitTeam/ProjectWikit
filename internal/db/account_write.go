package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var qCreateUser = register("CreateUser", `
INSERT INTO web_user (password, is_superuser, first_name, last_name, email, date_joined,
	username, display_name, type, bio, is_forum_active, is_active, can_send_direct_messages,
	pending_email, previous_email)
VALUES ($1, false, '', '', '', $2, $3, $4, $5, '', true, $6, true, '', '')
RETURNING id`)

func (d *DB) CreateUser(ctx context.Context, username, displayName, hash string, active bool, at time.Time) (int64, error) {
	return d.CreateTypedUser(ctx, username, displayName, hash, UserTypeNormal, active, at)
}

func (d *DB) CreateTypedUser(ctx context.Context, username, displayName, hash, kind string, active bool, at time.Time) (int64, error) {
	var display *string
	if displayName != "" {
		display = &displayName
	}
	var id int64
	err := d.pool.QueryRow(ctx, qCreateUser, hash, at, username, display, kind, active).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create user %q: %w", username, err)
	}
	return id, nil
}

var qCreateBot = register("CreateBot", `
WITH bot AS (
	INSERT INTO web_user (password, is_superuser, first_name, last_name, email, date_joined,
		username, display_name, type, api_key, bio, is_forum_active, is_active,
		can_send_direct_messages, pending_email, previous_email)
	VALUES ('!', false, '', '', '', $1, $2, NULL, 'bot', $3, '', true, true, true, '', '')
	RETURNING id
), owner AS (
	INSERT INTO pwikit_bot_site (user_id, site_id) SELECT id, $4 FROM bot
)
SELECT id FROM bot`)

// A bot signs in with its key rather than a password, so the password column
// holds the marker that makes every comparison fail.
func (d *DB) CreateBot(ctx context.Context, siteID int64, username, apiKey string, at time.Time) (int64, error) {
	var id int64
	if err := d.pool.QueryRow(ctx, qCreateBot, at, username, apiKey, siteID).Scan(&id); err != nil {
		return 0, fmt.Errorf("create bot %q: %w", username, err)
	}
	return id, nil
}

var qUsernameTaken = register("UsernameTaken", `
SELECT EXISTS (SELECT 1 FROM web_user WHERE username = $1 OR wikidot_username = $1)
	OR EXISTS (SELECT 1 FROM pwikit_account_deletion WHERE username = $1)
	OR EXISTS (SELECT 1 FROM pwikit_username_lock WHERE username = $1)
	OR $1 ~* '^deleted-[0-9]+$'`)

func (d *DB) UsernameTaken(ctx context.Context, name string) (bool, error) {
	var taken bool
	if err := d.pool.QueryRow(ctx, qUsernameTaken, name).Scan(&taken); err != nil {
		return false, fmt.Errorf("check name %q: %w", name, err)
	}
	return taken, nil
}

var qRenameUser = register("RenameUser", `
UPDATE web_user
SET username = $2, display_name = $3
WHERE id = $1`)

func (d *DB) RenameUser(ctx context.Context, id int64, username, displayName string) error {
	var display *string
	if displayName != "" {
		display = &displayName
	}
	if _, err := d.pool.Exec(ctx, qRenameUser, id, username, display); err != nil {
		return fmt.Errorf("rename user %d: %w", id, err)
	}
	return nil
}

var qActivateUser = register("ActivateUser", `
UPDATE web_user
SET username = $2, display_name = COALESCE($3, display_name), type = $4,
	password = $5, is_active = true
WHERE id = $1`)

func (d *DB) ActivateUser(ctx context.Context, id int64, username string, displayName *string, hash string) error {
	if _, err := d.pool.Exec(ctx, qActivateUser, id, username, displayName, UserTypeNormal, hash); err != nil {
		return fmt.Errorf("activate user %d: %w", id, err)
	}
	return nil
}

var qGrantRole = register("GrantRole", `
INSERT INTO web_user_roles (user_id, role_id)
SELECT $1, $2
WHERE EXISTS (SELECT 1 FROM web_role WHERE id = $2 AND site_id = $3 AND slug NOT IN ('everyone', 'registered'))
  AND NOT EXISTS (
	SELECT 1 FROM web_user_roles WHERE user_id = $1 AND role_id = $2)`)

func (d *DB) GrantRole(ctx context.Context, siteID, userID, roleID int64) error {
	if _, err := d.pool.Exec(ctx, qGrantRole, userID, roleID, siteID); err != nil {
		return fmt.Errorf("grant role %d to user %d: %w", roleID, userID, err)
	}
	return nil
}

var qUserByEmail = register("UserByEmail", `
SELECT `+userColumns+`
FROM web_user
WHERE lower(email) = lower($1) AND email <> ''
ORDER BY id
LIMIT 1`)

func (d *DB) UserByEmail(ctx context.Context, email string) (*User, error) {
	return d.scanUser(ctx, qUserByEmail, email)
}

// Only a verified address is trusted with a way into the account.
var qUserByVerifiedEmail = register("UserByVerifiedEmail", `
SELECT `+userColumns+`
FROM web_user
WHERE lower(email) = lower($1) AND email <> '' AND email_verified_at IS NOT NULL
ORDER BY id
LIMIT 1`)

func (d *DB) UserByVerifiedEmail(ctx context.Context, email string) (*User, error) {
	return d.scanUser(ctx, qUserByVerifiedEmail, email)
}

var qSetEmail = register("SetEmail", `UPDATE web_user SET email = $2, email_verified_at = NULL WHERE id = $1`)

func (d *DB) SetEmail(ctx context.Context, id int64, email string) error {
	if _, err := d.pool.Exec(ctx, qSetEmail, id, email); err != nil {
		return fmt.Errorf("store email of user %d: %w", id, err)
	}
	return nil
}

var qResetFields = register("ResetFields", `
SELECT password, last_login, email
FROM web_user
WHERE id = $1`)

func (d *DB) ResetFields(ctx context.Context, id int64) (string, *time.Time, string, error) {
	var (
		hash  string
		last  *time.Time
		email string
	)
	err := d.pool.QueryRow(ctx, qResetFields, id).Scan(&hash, &last, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, "", ErrNotFound
	}
	if err != nil {
		return "", nil, "", fmt.Errorf("read reset fields of user %d: %w", id, err)
	}
	return hash, last, email, nil
}

var qSetUserPreference = register("SetUserPreference", `
INSERT INTO dynamic_preferences_users_userpreferencemodel (instance_id, section, name, raw_value)
VALUES ($1, $2, $3, $4)
ON CONFLICT (instance_id, section, name) DO UPDATE SET raw_value = EXCLUDED.raw_value`)

func (d *DB) SetUserPreference(ctx context.Context, userID int64, section, name, raw string) error {
	if _, err := d.pool.Exec(ctx, qSetUserPreference, userID, section, name, raw); err != nil {
		return fmt.Errorf("store preference %s.%s of user %d: %w", section, name, userID, err)
	}
	return nil
}

var qCreateInvitedUser = register("CreateInvitedUser", `
INSERT INTO web_user (password, is_superuser, first_name, last_name, email, date_joined,
	username, type, bio, is_forum_active, is_active, can_send_direct_messages,
	pending_email, previous_email)
VALUES ('!', false, '', '', $1::text, $2, 'invite-' || md5($1::text), $3, '', true, false, true, '', '')
RETURNING id`)

var qNameInvitedUser = register("NameInvitedUser", `
UPDATE web_user SET username = 'user-' || id WHERE id = $1`)

func (d *DB) CreateInvitedUser(ctx context.Context, email string, at time.Time) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin invited user: %w", err)
	}
	defer tx.Rollback(ctx)

	var id int64
	if err := tx.QueryRow(ctx, qCreateInvitedUser, email, at, UserTypeNormal).Scan(&id); err != nil {
		return 0, fmt.Errorf("create invited user %q: %w", email, err)
	}
	if _, err := tx.Exec(ctx, qNameInvitedUser, id); err != nil {
		return 0, fmt.Errorf("name invited user %d: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit invited user: %w", err)
	}
	return id, nil
}

var qTokenUsed = register("TokenUsed", `
SELECT EXISTS (
	SELECT 1 FROM web_usedtoken
	WHERE (is_case_sensitive AND token = $1)
		OR (NOT is_case_sensitive AND upper(token) = upper($1)))`)

func (d *DB) TokenUsed(ctx context.Context, token string) (bool, error) {
	var used bool
	if err := d.pool.QueryRow(ctx, qTokenUsed, token).Scan(&used); err != nil {
		return false, fmt.Errorf("check token: %w", err)
	}
	return used, nil
}

var qMarkTokenUsed = register("MarkTokenUsed", `
INSERT INTO web_usedtoken (token, is_case_sensitive) VALUES ($1, $2)`)

func (d *DB) MarkTokenUsed(ctx context.Context, token string, caseSensitive bool) error {
	if _, err := d.pool.Exec(ctx, qMarkTokenUsed, token, caseSensitive); err != nil {
		return fmt.Errorf("mark token used: %w", err)
	}
	return nil
}

var qActivateInviteLink = register("ActivateInviteLink", `
UPDATE web_invitelink
SET activated_at = $2, activated_username = $3,
	email = CASE WHEN email = '' THEN $4 ELSE email END
WHERE token = $1 AND activated_at IS NULL`)

func (d *DB) ActivateInviteLink(ctx context.Context, token, username, email string, at time.Time) error {
	if _, err := d.pool.Exec(ctx, qActivateInviteLink, token, at, username, email); err != nil {
		return fmt.Errorf("mark invite link used: %w", err)
	}
	return nil
}

var qCreateInviteLink = register("CreateInviteLink", `
INSERT INTO web_invitelink (kind, delivery, email, wikidot_username, token, uidb64,
	created_at, activated_username, created_by_id, target_id, site_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, '', $8, $9, $10)
RETURNING id`)

func (d *DB) CreateInviteLink(ctx context.Context, siteID int64, kind, delivery, email, wikidotName,
	token, uid string, createdBy *int64, target int64, at time.Time) (int64, error) {

	var id int64
	err := d.pool.QueryRow(ctx, qCreateInviteLink, kind, delivery, email, wikidotName,
		token, uid, at, createdBy, target, siteID).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("write invite link: %w", err)
	}
	return id, nil
}

const (
	TicketKind          = "ticket"
	MembershipApplyKind = "membershipapply"

	TicketPending = "pending"
)

var qCreateTicket = register("CreateTicket", `
INSERT INTO web_userticket (kind, subject, body, source_page, status, admin_notes, created_at, author_id, site_id)
VALUES ($1, $2, $3, $4, $5, '', $6, $7, $8)
RETURNING id`)

func (d *DB) CreateTicket(ctx context.Context, siteID int64, kind, subject, body, page string, authorID int64, at time.Time) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, qCreateTicket, kind, subject, body, page, TicketPending, at, authorID, siteID).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("write ticket by %d: %w", authorID, err)
	}
	return id, nil
}

var qHasPendingTicket = register("HasPendingTicket", `
SELECT EXISTS (SELECT 1 FROM web_userticket WHERE site_id = $1 AND author_id = $2 AND kind = $3 AND status = 'pending')`)

func (d *DB) HasPendingTicket(ctx context.Context, siteID, authorID int64, kind string) (bool, error) {
	var found bool
	if err := d.pool.QueryRow(ctx, qHasPendingTicket, siteID, authorID, kind).Scan(&found); err != nil {
		return false, fmt.Errorf("find pending %s by %d: %w", kind, authorID, err)
	}
	return found, nil
}

var qTicketLoad = register("TicketLoad", `
SELECT count(*) FILTER (WHERE kind = $3 AND status = 'pending'), max(created_at)
FROM web_userticket WHERE site_id = $1 AND author_id = $2`)

func (d *DB) TicketLoad(ctx context.Context, siteID, authorID int64, kind string) (int, *time.Time, error) {
	var open int
	var last *time.Time
	if err := d.pool.QueryRow(ctx, qTicketLoad, siteID, authorID, kind).Scan(&open, &last); err != nil {
		return 0, nil, fmt.Errorf("count tickets by %d: %w", authorID, err)
	}
	return open, last, nil
}

// The name is compared twice because an archive keeps whatever spelling the
// other site displayed, while a local name is already canonical.
var qUserToClaim = register("UserToClaim", `
SELECT `+userColumns+`, password
FROM web_user
WHERE username = $1 OR lower(wikidot_username) = $1 OR lower(wikidot_username) = $2
ORDER BY id
LIMIT 1`)

// The hash comes back because an unusable one is what tells a row waiting to be
// claimed apart from somebody's live account.
func (d *DB) UserToClaim(ctx context.Context, canonical, spelled string) (*User, string, error) {
	var (
		u    User
		hash string
	)
	dest, finish := userDest(&u)
	err := d.pool.QueryRow(ctx, qUserToClaim, canonical, spelled).Scan(append(dest, &hash)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("look up account %q: %w", canonical, err)
	}
	finish()
	return &u, hash, nil
}

func (d *DB) SetSuperuser(ctx context.Context, id int64, on bool) error {
	tag, err := d.pool.Exec(ctx, qSetSuperuser, id, on)
	if err != nil {
		return fmt.Errorf("set superuser on %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var qSuperuserCount = register("SuperuserCount", `SELECT count(*) FROM web_user WHERE is_superuser`)

func (d *DB) SuperuserCount(ctx context.Context) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qSuperuserCount).Scan(&n); err != nil {
		return 0, fmt.Errorf("count superusers: %w", err)
	}
	return n, nil
}
