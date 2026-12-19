package db

import (
	"context"
	"errors"
	"fmt"
)

var ErrLastStaff = errors.New("last staff member of the site")

const onlyStaffWhere = `
FROM web_role r
JOIN web_user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = $1 AND r.is_staff
AND NOT EXISTS (
	SELECT 1 FROM web_user_roles o
	JOIN web_role orr ON orr.id = o.role_id
	JOIN web_user u ON u.id = o.user_id
	WHERE orr.site_id = r.site_id AND orr.is_staff AND o.user_id <> $1 AND u.is_active)`

var (
	qSitesOnlyUserRuns = register("SitesOnlyUserRuns", `SELECT DISTINCT r.site_id`+onlyStaffWhere)
	qOnlyStaffOn       = register("OnlyStaffOn", `SELECT EXISTS (SELECT 1`+onlyStaffWhere+` AND r.site_id = $2)`)
)

func (d *DB) SitesOnlyUserRuns(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qSitesOnlyUserRuns, userID)
	if err != nil {
		return nil, fmt.Errorf("list sites only %d runs: %w", userID, err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan a site only %d runs: %w", userID, err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (d *DB) LeaveSite(ctx context.Context, siteID, userID int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin leaving site %d: %w", siteID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var alone bool
	if err := tx.QueryRow(ctx, qOnlyStaffOn, userID, siteID).Scan(&alone); err != nil {
		return fmt.Errorf("check staff of site %d: %w", siteID, err)
	}
	if alone {
		return ErrLastStaff
	}
	if _, err := tx.Exec(ctx, qClearUserRole, userID, siteID); err != nil {
		return fmt.Errorf("leave site %d as %d: %w", siteID, userID, err)
	}
	return tx.Commit(ctx)
}
