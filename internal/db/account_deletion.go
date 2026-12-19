package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const UserTypeDeleted = "deleted"

var (
	ErrAccountGone      = errors.New("account cannot be deleted")
	ErrPendingTickets   = errors.New("account has tickets waiting for staff")
	ErrNothingToRestore = errors.New("no deleted account to restore")
)

type DeletionOverview struct {
	FirstActivity time.Time
	ActiveDays    int
	Sites         int
	Edits         int
	Posts         int
	Votes         int
	Pages         int
}

var qDeletionOverview = register("DeletionOverview", `
SELECT
  (SELECT count(DISTINCT d) FROM (
     SELECT created_at::date AS d FROM web_articlelogentry WHERE user_id = $1
     UNION SELECT at::date FROM pwikit_vote_event WHERE user_id = $1 AND new_rate IS NOT NULL
     UNION SELECT created_at::date FROM web_forumpost WHERE author_id = $1) x),
  (SELECT count(*) FROM web_articlelogentry WHERE user_id = $1),
  (SELECT count(*) FROM web_forumpost WHERE author_id = $1),
  (SELECT count(*) FROM web_vote WHERE user_id = $1),
  (SELECT count(*) FROM web_article_authors WHERE user_id = $1)`)

func (d *DB) DeletionOverview(ctx context.Context, userID int64) (DeletionOverview, error) {
	var o DeletionOverview
	if err := d.pool.QueryRow(ctx, qDeletionOverview, userID).Scan(&o.ActiveDays, &o.Edits, &o.Posts, &o.Votes, &o.Pages); err != nil {
		return o, fmt.Errorf("read deletion overview of %d: %w", userID, err)
	}
	first, err := d.FirstActivity(ctx, userID)
	if err != nil {
		return o, err
	}
	o.FirstActivity = first
	sites, err := d.ActiveSites(ctx, userID)
	if err != nil {
		return o, err
	}
	o.Sites = len(sites)
	return o, nil
}

type AccountDeletion struct {
	UserID     int64
	Username   string
	Email      string
	DeletedAt  time.Time
	PurgeAfter time.Time
	Purged     bool
}

func (a AccountDeletion) Restorable(now time.Time) bool {
	return !a.Purged && now.Before(a.PurgeAfter)
}

const deletionColumns = `user_id, coalesce(username, ''), email, deleted_at, purge_after, purged_at IS NOT NULL`

var (
	qAccountDeletion = register("AccountDeletion", `
SELECT `+deletionColumns+` FROM pwikit_account_deletion WHERE user_id = $1`)

	qDeletedAccountForLogin = register("DeletedAccountForLogin", `
SELECT `+deletionColumns+`, password FROM pwikit_account_deletion WHERE username = $1 AND purged_at IS NULL`)
)

func scanDeletion(row pgx.Row, extra ...any) (*AccountDeletion, error) {
	var a AccountDeletion
	err := row.Scan(append([]any{&a.UserID, &a.Username, &a.Email, &a.DeletedAt, &a.PurgeAfter, &a.Purged}, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (d *DB) AccountDeletion(ctx context.Context, userID int64) (*AccountDeletion, error) {
	a, err := scanDeletion(d.pool.QueryRow(ctx, qAccountDeletion, userID))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("read deletion of %d: %w", userID, err)
	}
	return a, err
}

func (d *DB) DeletedAccountForLogin(ctx context.Context, username string) (*AccountDeletion, string, error) {
	var hash string
	a, err := scanDeletion(d.pool.QueryRow(ctx, qDeletedAccountForLogin, username), &hash)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, "", fmt.Errorf("look up deleted account %q: %w", username, err)
	}
	return a, hash, err
}

var (
	qLockDeletable = register("LockDeletable", `
SELECT type, is_superuser, pending_email, held_until IS NOT NULL AND held_until > $2
FROM web_user WHERE id = $1 FOR UPDATE`)

	qOtherSuperusers = register("OtherSuperusers", `
SELECT count(*) FROM web_user WHERE is_superuser AND id <> $1 AND type <> 'deleted'`)

	qSaveDeletion = register("SaveDeletion", `
INSERT INTO pwikit_account_deletion (user_id, username, deleted_at, purge_after, email, password, saved)
SELECT id, username, $2, $3, email, password, jsonb_build_object(
	'type', type, 'display_name', display_name, 'first_name', first_name, 'last_name', last_name,
	'bio', bio, 'avatar', avatar, 'is_superuser', is_superuser, 'email_verified_at', email_verified_at,
	'api_key', api_key,
	'roles', (SELECT coalesce(jsonb_agg(role_id), '[]') FROM web_user_roles WHERE user_id = $1),
	'site_superuser', (SELECT coalesce(jsonb_agg(site_id), '[]') FROM pwikit_site_superuser WHERE user_id = $1))
FROM web_user WHERE id = $1`)

	qBlankUser = register("BlankUser", `
UPDATE web_user SET type = 'deleted', username = $2, display_name = $3, first_name = '', last_name = '',
	bio = '', avatar = NULL, email = '', email_verified_at = NULL, pending_email = '', previous_email = '',
	password = '!', is_superuser = false, is_active = false, api_key = NULL
WHERE id = $1`)

	qRunsAnySiteAlone  = register("RunsAnySiteAlone", `SELECT EXISTS (SELECT 1`+onlyStaffWhere+`)`)
	qDropUserRoles     = register("DropUserRoles", `DELETE FROM web_user_roles WHERE user_id = $1`)
	qDropSiteSuperuser = register("DropSiteSuperuser", `DELETE FROM pwikit_site_superuser WHERE user_id = $1`)
	qDropUserSessions  = register("DropUserSessions", `DELETE FROM django_session WHERE session_key IN (SELECT session_key FROM pwikit_session_device WHERE user_id = $1)`)
	qDropUserDevices   = register("DropUserDevices", `DELETE FROM pwikit_session_device WHERE user_id = $1`)
)

var qDeletedUsersAmong = register("DeletedUsersAmong", `
SELECT id FROM web_user
WHERE id = ANY($1) AND (type = 'deleted' OR (type = 'wikidot' AND wikidot_username = ''))`)

func (d *DB) DeletedUsersAmong(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.pool.Query(ctx, qDeletedUsersAmong, ids)
	if err != nil {
		return nil, fmt.Errorf("find deleted users: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan deleted user: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func DeletedUsername(id int64) string { return "deleted-" + strconv.FormatInt(id, 10) }

func (d *DB) DeleteAccount(ctx context.Context, userID int64, label string, at, purgeAfter time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin deleting %d: %w", userID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var kind, pending string
	var superuser, held bool
	if err := tx.QueryRow(ctx, qLockDeletable, userID, at).Scan(&kind, &superuser, &pending, &held); err != nil {
		return fmt.Errorf("lock %d for deletion: %w", userID, err)
	}
	if kind != UserTypeNormal || pending != "" || held {
		return ErrAccountGone
	}
	if superuser {
		var others int
		if err := tx.QueryRow(ctx, qOtherSuperusers, userID).Scan(&others); err != nil {
			return fmt.Errorf("count superusers besides %d: %w", userID, err)
		}
		if others == 0 {
			return ErrAccountGone
		}
	}
	var alone bool
	if err := tx.QueryRow(ctx, qRunsAnySiteAlone, userID).Scan(&alone); err != nil {
		return fmt.Errorf("check staff of %d: %w", userID, err)
	}
	if alone {
		return ErrLastStaff
	}
	var waiting int
	if err := tx.QueryRow(ctx, qPendingOwnTickets, userID).Scan(&waiting); err != nil {
		return fmt.Errorf("count pending tickets of %d: %w", userID, err)
	}
	if waiting > 0 {
		return ErrPendingTickets
	}

	steps := []struct {
		sql  string
		args []any
	}{
		{qSaveDeletion, []any{userID, at, purgeAfter}},
		{qBlankUser, []any{userID, DeletedUsername(userID), label}},
		{qDropUserRoles, []any{userID}},
		{qDropSiteSuperuser, []any{userID}},
		{qDropUserSessions, []any{userID}},
		{qDropUserDevices, []any{userID}},
	}
	for _, s := range steps {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			return fmt.Errorf("delete account %d: %w", userID, err)
		}
	}
	return tx.Commit(ctx)
}

var (
	qRestoreUser = register("RestoreUser", `
UPDATE web_user u SET type = s.saved->>'type', username = s.username,
	display_name = s.saved->>'display_name', first_name = s.saved->>'first_name', last_name = s.saved->>'last_name',
	bio = s.saved->>'bio', avatar = s.saved->>'avatar', email = s.email,
	email_verified_at = (s.saved->>'email_verified_at')::timestamptz, password = s.password,
	is_superuser = (s.saved->>'is_superuser')::boolean, is_active = true, api_key = s.saved->>'api_key'
FROM pwikit_account_deletion s
WHERE u.id = $1 AND s.user_id = $1 AND s.purged_at IS NULL AND s.purge_after > $2`)

	qRestoreRoles = register("RestoreRoles", `
INSERT INTO web_user_roles (user_id, role_id)
SELECT $1, r.id FROM web_role r
WHERE r.id IN (SELECT jsonb_array_elements_text(saved->'roles')::bigint FROM pwikit_account_deletion WHERE user_id = $1)`)

	qRestoreSiteSuperuser = register("RestoreSiteSuperuser", `
INSERT INTO pwikit_site_superuser (site_id, user_id)
SELECT s.id, $1 FROM web_site s
WHERE s.id IN (SELECT jsonb_array_elements_text(saved->'site_superuser')::bigint FROM pwikit_account_deletion WHERE user_id = $1)
ON CONFLICT DO NOTHING`)

	qForgetDeletion = register("ForgetDeletion", `DELETE FROM pwikit_account_deletion WHERE user_id = $1`)
)

func (d *DB) RestoreAccount(ctx context.Context, userID int64, now time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin restoring %d: %w", userID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	tag, err := tx.Exec(ctx, qRestoreUser, userID, now)
	if err != nil {
		return fmt.Errorf("restore account %d: %w", userID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNothingToRestore
	}
	for _, q := range []string{qRestoreRoles, qRestoreSiteSuperuser, qForgetDeletion} {
		if _, err := tx.Exec(ctx, q, userID); err != nil {
			return fmt.Errorf("restore account %d: %w", userID, err)
		}
	}
	return tx.Commit(ctx)
}

var (
	qDuePurges = register("DuePurges", `
SELECT user_id FROM pwikit_account_deletion WHERE purged_at IS NULL AND purge_after <= $1 ORDER BY purge_after LIMIT 100`)

	qMarkPurged = register("MarkPurged", `
UPDATE pwikit_account_deletion SET purged_at = $2, username = NULL, email = '', password = '', saved = '{}'
WHERE user_id = $1`)
)

var purgeSteps = []string{
	register("PurgeProfileFields", `DELETE FROM pwikit_profile_field WHERE user_id = $1`),
	register("PurgeProfileLinks", `DELETE FROM pwikit_profile_link WHERE user_id = $1`),
	register("PurgeProfilePins", `DELETE FROM pwikit_profile_pin WHERE user_id = $1`),
	register("PurgeFavouritePlaces", `DELETE FROM pwikit_favourite_place WHERE user_id = $1`),
	register("PurgeFavouriteFolders", `DELETE FROM pwikit_favourite_folder WHERE user_id = $1`),
	register("PurgeMutes", `DELETE FROM pwikit_notify_mute WHERE user_id = $1`),
	register("PurgeAddresses", `DELETE FROM pwikit_user_address WHERE user_id = $1`),
	register("PurgeClaimCodes", `DELETE FROM pwikit_claim_code WHERE user_id = $1`),
	register("PurgePreferences", `DELETE FROM dynamic_preferences_users_userpreferencemodel WHERE instance_id = $1`),
	register("PurgeNotifications", `DELETE FROM web_usernotificationmapping WHERE recipient_id = $1`),
	register("PurgeSubscriptions", `DELETE FROM web_usernotificationsubscription WHERE subscriber_id = $1`),
	register("PurgeBlocks", `DELETE FROM web_directmessageblock WHERE blocker_id = $1`),
}

func (d *DB) PurgeDeletedAccounts(ctx context.Context, now time.Time) (int, error) {
	rows, err := d.pool.Query(ctx, qDuePurges, now)
	if err != nil {
		return 0, fmt.Errorf("list due purges: %w", err)
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, fmt.Errorf("list due purges: %w", err)
	}
	for i, id := range due {
		if err := d.purge(ctx, id, now); err != nil {
			return i, err
		}
	}
	return len(due), nil
}

func (d *DB) purge(ctx context.Context, userID int64, now time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin purging %d: %w", userID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	for _, q := range purgeSteps {
		if _, err := tx.Exec(ctx, q, userID); err != nil {
			return fmt.Errorf("purge account %d: %w", userID, err)
		}
	}
	if _, err := tx.Exec(ctx, qMarkPurged, userID, now); err != nil {
		return fmt.Errorf("purge account %d: %w", userID, err)
	}
	return tx.Commit(ctx)
}
