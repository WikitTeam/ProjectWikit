package db

import (
	"context"
	"fmt"
)

type RoleOverrideEntry struct {
	Kind     string
	OwnerID  int64
	Owner    string
	Codename string
	Effect   string
}

var qRoleOverrideEntries = register("RoleOverrideEntries", `
SELECT 'category', c.id, c.name, p.codename, x.effect
FROM web_category c
JOIN web_category_permissions_override cpo ON cpo.category_id = c.id
JOIN web_rolepermissionsoverride o ON o.id = cpo.rolepermissionsoverride_id
JOIN (`+overrideEntries+`) x ON x.override_id = o.id
JOIN auth_permission p ON p.id = x.permission_id
WHERE c.site_id = $1 AND o.role_id = $2
UNION ALL
SELECT 'section', s.id, s.name, p.codename, x.effect
FROM web_forumsection s
JOIN web_forumsection_permissions_override spo ON spo.forumsection_id = s.id
JOIN web_rolepermissionsoverride o ON o.id = spo.rolepermissionsoverride_id
JOIN (`+overrideEntries+`) x ON x.override_id = o.id
JOIN auth_permission p ON p.id = x.permission_id
WHERE s.site_id = $1 AND o.role_id = $2
ORDER BY 1, 3, 4`)

func (d *DB) RoleOverrideEntries(ctx context.Context, siteID, roleID int64) ([]RoleOverrideEntry, error) {
	rows, err := d.pool.Query(ctx, qRoleOverrideEntries, siteID, roleID)
	if err != nil {
		return nil, fmt.Errorf("list overrides of role %d: %w", roleID, err)
	}
	defer rows.Close()

	var out []RoleOverrideEntry
	for rows.Next() {
		var e RoleOverrideEntry
		if err := rows.Scan(&e.Kind, &e.OwnerID, &e.Owner, &e.Codename, &e.Effect); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
