package db

import (
	"context"
	"fmt"
)

var (
	qCategoryAuthorGrants = register("CategoryAuthorGrants", `
SELECT g.codename FROM pwikit_category_author_grant g
JOIN web_category c ON c.id = g.category_id
WHERE c.site_id = $1 AND c.name = $2
ORDER BY g.codename`)
	qAuthorGrantsByID = register("AuthorGrantsByID", `
SELECT codename FROM pwikit_category_author_grant WHERE category_id = $1 ORDER BY codename`)
	qDropAuthorGrants = register("DropAuthorGrants", `
DELETE FROM pwikit_category_author_grant WHERE category_id = $1`)
	qAddAuthorGrant = register("AddAuthorGrant", `
INSERT INTO pwikit_category_author_grant (category_id, codename) VALUES ($1, $2)`)
)

func (d *DB) CategoryAuthorGrants(ctx context.Context, siteID int64, category string) ([]string, error) {
	return d.codenames(ctx, qCategoryAuthorGrants, siteID, category)
}

func (d *DB) AuthorGrantsByID(ctx context.Context, categoryID int64) ([]string, error) {
	return d.codenames(ctx, qAuthorGrantsByID, categoryID)
}

func (d *DB) codenames(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := d.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read author grants %v: %w", args, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (d *DB) SaveAuthorGrants(ctx context.Context, categoryID int64, names []string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin the author grants of category %d: %w", categoryID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	if _, err := tx.Exec(ctx, qDropAuthorGrants, categoryID); err != nil {
		return fmt.Errorf("clear the author grants of category %d: %w", categoryID, err)
	}
	for _, name := range names {
		if _, err := tx.Exec(ctx, qAddAuthorGrant, categoryID, name); err != nil {
			return fmt.Errorf("grant %s to the authors in category %d: %w", name, categoryID, err)
		}
	}
	return tx.Commit(ctx)
}
