package db

import (
	"context"
	"fmt"
	"slices"
	"time"
)

const (
	NotifyWelcome            = "welcome"
	NotifyNewPostReply       = "new_post_reply"
	NotifyNewThreadPost      = "new_thread_post"
	NotifyNewArticleRevision = "new_article_revision"
	NotifyForumMention       = "forum_mention"
	NotifyChatMention        = "chat_mention"
	NotifyDirectMessage      = "direct_message"
	NotifyPostLike           = "post_like"
	NotifyReleaseAvailable   = "release_available"
	NotifyUpdateRolledBack   = "update_rolled_back"
	NotifyNewTicket          = "new_ticket"
	NotifyPageDeleted        = "page_deleted"
	NotifyExternal           = "external"
	NotifyRoleGranted        = "role_granted"
	NotifyRoleRevoked        = "role_revoked"
	NotifySanctioned         = "sanctioned"
	NotifySanctionLifted     = "sanction_lifted"
	NotifyUsernameLock       = "username_lock"
)

// Every kind outside these, bar direct messages, is a notice.
var CommentKinds = []string{NotifyNewPostReply, NotifyNewThreadPost, NotifyForumMention, NotifyPostLike}

// A deletion notice carries the only copy of the source, and tickets and
// welcomes need to be seen, so none of those can be turned off.
var MutableKinds = []string{NotifyNewArticleRevision, NotifyNewPostReply, NotifyNewThreadPost, NotifyForumMention, NotifyChatMention, NotifyPostLike, NotifyExternal}

const NotifySection = "notify"

var (
	qMutedRecipients = register("MutedRecipients", `
SELECT instance_id
FROM dynamic_preferences_users_userpreferencemodel
WHERE section = 'notify' AND name = $1 AND raw_value = 'False' AND instance_id = ANY($2::bigint[])`)

	qInsertNotification = register("InsertNotification", `
INSERT INTO web_usernotification (type, meta, created_at, site_id)
VALUES ($1, $2, $3, NULLIF($4::bigint, 0))
RETURNING id`)

	qInsertNotificationMappings = register("InsertNotificationMappings", `
INSERT INTO web_usernotificationmapping (notification_id, recipient_id, is_viewed)
SELECT $1, recipient, false
FROM unnest($2::bigint[]) AS recipient`)
)

// The notification and the rows naming its readers go in together, so nobody
// ends up with a notification that reaches no one.
func (d *DB) SendNotification(ctx context.Context, siteID int64, kind, meta string, recipients []int64, at time.Time) error {
	recipients, err := d.withoutMuted(ctx, kind, recipients)
	if err != nil || len(recipients) == 0 {
		return err
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin notification: %w", err)
	}
	defer tx.Rollback(ctx)

	var id int64
	if err := tx.QueryRow(ctx, qInsertNotification, kind, meta, at, siteID).Scan(&id); err != nil {
		return fmt.Errorf("write notification %q: %w", kind, err)
	}
	if _, err := tx.Exec(ctx, qInsertNotificationMappings, id, recipients); err != nil {
		return fmt.Errorf("write recipients of notification %d: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit notification %q: %w", kind, err)
	}
	return nil
}

var qReleaseAudience = register("ReleaseAudience", `
SELECT u.id
FROM web_user u
WHERE CASE WHEN u.inactive_until IS NULL THEN u.is_active ELSE u.inactive_until < now() END
  AND (u.is_superuser OR EXISTS (
	SELECT 1
	FROM web_user_roles ur
	JOIN web_role r ON r.id = ur.role_id
	WHERE ur.user_id = u.id AND r.is_staff)
	OR EXISTS (SELECT 1 FROM pwikit_site_superuser ss WHERE ss.user_id = u.id))
ORDER BY u.id`)

func (d *DB) ReleaseAudience(ctx context.Context) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qReleaseAudience)
	if err != nil {
		return nil, fmt.Errorf("list release audience: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan release audience: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var qSiteStaff = register("SiteStaff", `
SELECT u.id
FROM web_user u
WHERE CASE WHEN u.inactive_until IS NULL THEN u.is_active ELSE u.inactive_until < now() END
  AND (u.is_superuser OR EXISTS (
	SELECT 1
	FROM web_user_roles ur
	JOIN web_role r ON r.id = ur.role_id
	WHERE ur.user_id = u.id AND r.site_id = $1 AND r.is_staff)
	OR EXISTS (SELECT 1 FROM pwikit_site_superuser ss WHERE ss.user_id = u.id AND ss.site_id = $1))
ORDER BY u.id`)

func (d *DB) SiteStaff(ctx context.Context, siteID int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qSiteStaff, siteID)
	if err != nil {
		return nil, fmt.Errorf("list staff of site %d: %w", siteID, err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan staff of site %d: %w", siteID, err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var qStaffSitesOf = register("StaffSitesOf", `
SELECT site_id FROM (
	SELECT r.site_id
	FROM web_user_roles ur
	JOIN web_role r ON r.id = ur.role_id
	WHERE ur.user_id = $1 AND r.is_staff
	UNION
	SELECT site_id FROM pwikit_site_superuser WHERE user_id = $1
) staff
ORDER BY site_id`)

func (d *DB) StaffSitesOf(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qStaffSitesOf, userID)
	if err != nil {
		return nil, fmt.Errorf("list staff sites of %d: %w", userID, err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan staff site of %d: %w", userID, err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var qArticleSubscribers = register("ArticleSubscribers", `
SELECT subscriber_id
FROM web_usernotificationsubscription
WHERE article_id = $1
ORDER BY subscriber_id`)

func (d *DB) ArticleSubscribers(ctx context.Context, articleID int64) ([]int64, error) {
	return d.subscriberIDs(ctx, qArticleSubscribers, articleID)
}

var qThreadSubscribers = register("ThreadSubscribers", `
SELECT subscriber_id
FROM web_usernotificationsubscription
WHERE forum_thread_id = $1
ORDER BY subscriber_id`)

func (d *DB) ThreadSubscribers(ctx context.Context, threadID int64) ([]int64, error) {
	return d.subscriberIDs(ctx, qThreadSubscribers, threadID)
}

func (d *DB) subscriberIDs(ctx context.Context, sql string, id int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, sql, id)
	if err != nil {
		return nil, fmt.Errorf("list subscribers of %d: %w", id, err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var one int64
		if err := rows.Scan(&one); err != nil {
			return nil, fmt.Errorf("scan subscriber: %w", err)
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list subscribers of %d: %w", id, err)
	}
	return out, nil
}

var qSubscribeToThread = register("SubscribeToThread", `
INSERT INTO web_usernotificationsubscription (subscriber_id, forum_thread_id)
SELECT $1, $2
WHERE NOT EXISTS (
	SELECT 1 FROM web_usernotificationsubscription
	WHERE subscriber_id = $1 AND forum_thread_id = $2)`)

func (d *DB) SubscribeToThread(ctx context.Context, userID, threadID int64) error {
	if _, err := d.pool.Exec(ctx, qSubscribeToThread, userID, threadID); err != nil {
		return fmt.Errorf("subscribe %d to thread %d: %w", userID, threadID, err)
	}
	return nil
}

var qUnsubscribeFromArticle = register("UnsubscribeFromArticle", `
DELETE FROM web_usernotificationsubscription
WHERE subscriber_id = $1 AND article_id = $2`)

func (d *DB) UnsubscribeFromArticle(ctx context.Context, userID, articleID int64) (bool, error) {
	tag, err := d.pool.Exec(ctx, qUnsubscribeFromArticle, userID, articleID)
	if err != nil {
		return false, fmt.Errorf("unsubscribe %d from article %d: %w", userID, articleID, err)
	}
	return tag.RowsAffected() > 0, nil
}

var qUnsubscribeFromThread = register("UnsubscribeFromThread", `
DELETE FROM web_usernotificationsubscription
WHERE subscriber_id = $1 AND forum_thread_id = $2`)

func (d *DB) UnsubscribeFromThread(ctx context.Context, userID, threadID int64) (bool, error) {
	tag, err := d.pool.Exec(ctx, qUnsubscribeFromThread, userID, threadID)
	if err != nil {
		return false, fmt.Errorf("unsubscribe %d from thread %d: %w", userID, threadID, err)
	}
	return tag.RowsAffected() > 0, nil
}

func (d *DB) withoutMuted(ctx context.Context, kind string, recipients []int64) ([]int64, error) {
	if len(recipients) == 0 || !slices.Contains(MutableKinds, kind) {
		return recipients, nil
	}
	rows, err := d.pool.Query(ctx, qMutedRecipients, kind, recipients)
	if err != nil {
		return nil, fmt.Errorf("read who muted %s: %w", kind, err)
	}
	defer rows.Close()
	muted := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan who muted %s: %w", kind, err)
		}
		muted[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(recipients))
	for _, id := range recipients {
		if !muted[id] {
			out = append(out, id)
		}
	}
	return out, nil
}
