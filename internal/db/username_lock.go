package db

import (
	"context"
	"fmt"
	"time"
)

type UsernameLock struct {
	Username    string
	Reason      string
	RequestedBy string
	RequestedAt time.Time
	LockedBy    string
	LockedAt    *time.Time
}

var (
	qUsernameLocks = register("UsernameLocks", `
SELECT l.username, l.reason, coalesce(`+userLabel("r")+`, ''), l.requested_at,
	coalesce(`+userLabel("b")+`, ''), l.locked_at
FROM pwikit_username_lock l
LEFT JOIN web_user r ON r.id = l.requested_by
LEFT JOIN web_user b ON b.id = l.locked_by
ORDER BY l.locked_at IS NOT NULL, l.requested_at DESC`)
	qRequestUsernameLock = register("RequestUsernameLock", `
INSERT INTO pwikit_username_lock (username, reason, requested_by, requested_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING`)
	qLockUsername = register("LockUsername", `
INSERT INTO pwikit_username_lock (username, reason, requested_by, requested_at, locked_by, locked_at)
VALUES ($1, $2, $3, $4, $3, $4)
ON CONFLICT (username) DO UPDATE SET locked_by = $3, locked_at = $4,
	reason = CASE WHEN $2 = '' THEN pwikit_username_lock.reason ELSE $2 END`)
	qUnlockUsername = register("UnlockUsername", `
DELETE FROM pwikit_username_lock WHERE username = $1`)
	qSuperusers = register("Superusers", `
SELECT id FROM web_user WHERE is_superuser AND is_active ORDER BY id`)
)

func (d *DB) UsernameLocks(ctx context.Context) ([]UsernameLock, error) {
	rows, err := d.pool.Query(ctx, qUsernameLocks)
	if err != nil {
		return nil, fmt.Errorf("list username locks: %w", err)
	}
	defer rows.Close()
	var out []UsernameLock
	for rows.Next() {
		var l UsernameLock
		if err := rows.Scan(&l.Username, &l.Reason, &l.RequestedBy, &l.RequestedAt, &l.LockedBy, &l.LockedAt); err != nil {
			return nil, fmt.Errorf("scan username lock: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (d *DB) RequestUsernameLock(ctx context.Context, name, reason string, by int64, at time.Time) error {
	if _, err := d.pool.Exec(ctx, qRequestUsernameLock, name, reason, by, at); err != nil {
		return fmt.Errorf("request lock on %q: %w", name, err)
	}
	return nil
}

func (d *DB) LockUsername(ctx context.Context, name, reason string, by int64, at time.Time) error {
	if _, err := d.pool.Exec(ctx, qLockUsername, name, reason, by, at); err != nil {
		return fmt.Errorf("lock %q: %w", name, err)
	}
	return nil
}

func (d *DB) UnlockUsername(ctx context.Context, name string) (bool, error) {
	tag, err := d.pool.Exec(ctx, qUnlockUsername, name)
	if err != nil {
		return false, fmt.Errorf("unlock %q: %w", name, err)
	}
	return tag.RowsAffected() > 0, nil
}

func (d *DB) Superusers(ctx context.Context) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qSuperusers)
	if err != nil {
		return nil, fmt.Errorf("list superusers: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan superuser: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
