package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const LogFields = "fields"

type PageField struct {
	ID         int64
	Key        string
	Label      string
	Categories []string
	Tags       []string
	Position   int
}

func (f PageField) Name() string {
	if f.Label != "" {
		return f.Label
	}
	return f.Key
}

// A field with neither list belongs to every page, so naming nothing is not a
// way to switch one off. Deleting the field is.
func (f PageField) AppliesTo(category string, tags []string) bool {
	if len(f.Categories) == 0 && len(f.Tags) == 0 {
		return true
	}
	for _, one := range f.Categories {
		if strings.EqualFold(one, category) {
			return true
		}
	}
	for _, one := range f.Tags {
		if slices.ContainsFunc(tags, func(tag string) bool { return strings.EqualFold(tag, one) }) {
			return true
		}
	}
	return false
}

type PageFieldChange struct {
	Field PageField
	Prev  string
	Value string
}

var (
	qPageFields = register("PageFields", `
SELECT id, key, label, categories, tags, position FROM pwikit_page_field
WHERE site_id = $1 ORDER BY position, id`)

	qPageField = register("PageField", `
SELECT id, key, label, categories, tags, position FROM pwikit_page_field
WHERE site_id = $1 AND id = $2`)

	qPageFieldKeyTaken = register("PageFieldKeyTaken", `
SELECT EXISTS (SELECT 1 FROM pwikit_page_field WHERE site_id = $1 AND key = $2 AND id <> $3)`)

	qInsertPageField = register("InsertPageField", `
INSERT INTO pwikit_page_field (site_id, key, label, categories, tags, position)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`)

	qUpdatePageField = register("UpdatePageField", `
UPDATE pwikit_page_field SET key = $3, label = $4, categories = $5, tags = $6, position = $7
WHERE site_id = $1 AND id = $2`)

	qDeletePageField = register("DeletePageField", `
DELETE FROM pwikit_page_field WHERE site_id = $1 AND id = $2`)

	qPageFieldValues = register("PageFieldValues", `
SELECT f.key, v.value FROM pwikit_page_field_value v
JOIN pwikit_page_field f ON f.id = v.field_id
WHERE v.article_id = $1`)

	qSetPageFieldValue = register("SetPageFieldValue", `
INSERT INTO pwikit_page_field_value (article_id, field_id, value) VALUES ($1, $2, $3)
ON CONFLICT (article_id, field_id) DO UPDATE SET value = EXCLUDED.value`)

	qDropPageFieldValue = register("DropPageFieldValue", `
DELETE FROM pwikit_page_field_value WHERE article_id = $1 AND field_id = $2`)
)

func scanPageField(row pgx.Row) (PageField, error) {
	var f PageField
	err := row.Scan(&f.ID, &f.Key, &f.Label, &f.Categories, &f.Tags, &f.Position)
	return f, err
}

func (d *DB) PageFields(ctx context.Context, siteID int64) ([]PageField, error) {
	rows, err := d.pool.Query(ctx, qPageFields, siteID)
	if err != nil {
		return nil, fmt.Errorf("list page fields of site %d: %w", siteID, err)
	}
	defer rows.Close()
	var out []PageField
	for rows.Next() {
		f, err := scanPageField(rows)
		if err != nil {
			return nil, fmt.Errorf("scan page field: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (d *DB) PageField(ctx context.Context, siteID, id int64) (*PageField, error) {
	f, err := scanPageField(d.pool.QueryRow(ctx, qPageField, siteID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read page field %d: %w", id, err)
	}
	return &f, nil
}

func (d *DB) PageFieldKeyTaken(ctx context.Context, siteID int64, key string, except int64) (bool, error) {
	var taken bool
	if err := d.pool.QueryRow(ctx, qPageFieldKeyTaken, siteID, key, except).Scan(&taken); err != nil {
		return false, fmt.Errorf("check page field key %q: %w", key, err)
	}
	return taken, nil
}

func (d *DB) SavePageField(ctx context.Context, siteID int64, f PageField) (int64, error) {
	categories, tags := nonNil(f.Categories), nonNil(f.Tags)
	if f.ID == 0 {
		var id int64
		if err := d.pool.QueryRow(ctx, qInsertPageField, siteID, f.Key, f.Label, categories, tags, f.Position).Scan(&id); err != nil {
			return 0, fmt.Errorf("create page field %q: %w", f.Key, err)
		}
		return id, nil
	}
	tag, err := d.pool.Exec(ctx, qUpdatePageField, siteID, f.ID, f.Key, f.Label, categories, tags, f.Position)
	if err != nil {
		return 0, fmt.Errorf("update page field %d: %w", f.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return f.ID, nil
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func (d *DB) DeletePageField(ctx context.Context, siteID, id int64) error {
	tag, err := d.pool.Exec(ctx, qDeletePageField, siteID, id)
	if err != nil {
		return fmt.Errorf("delete page field %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) PageFieldValues(ctx context.Context, articleID int64) (map[string]string, error) {
	rows, err := d.pool.Query(ctx, qPageFieldValues, articleID)
	if err != nil {
		return nil, fmt.Errorf("read page fields of %d: %w", articleID, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("scan page field value: %w", err)
		}
		out[strings.ToLower(key)] = value
	}
	return out, rows.Err()
}

func PageFieldMeta(changes []PageFieldChange) []map[string]string {
	out := make([]map[string]string, 0, len(changes))
	for _, change := range changes {
		out = append(out, map[string]string{
			"key": change.Field.Key, "label": change.Field.Name(), "prev": change.Prev, "value": change.Value,
		})
	}
	return out
}

func writePageFieldValues(ctx context.Context, tx pgx.Tx, articleID int64, changes []PageFieldChange) error {
	for _, change := range changes {
		var err error
		if change.Value == "" {
			_, err = tx.Exec(ctx, qDropPageFieldValue, articleID, change.Field.ID)
		} else {
			_, err = tx.Exec(ctx, qSetPageFieldValue, articleID, change.Field.ID, change.Value)
		}
		if err != nil {
			return fmt.Errorf("write page field %q of %d: %w", change.Field.Key, articleID, err)
		}
	}
	return nil
}

// A revert writes its own log entry, so this one leaves the log alone.
func (d *DB) RestorePageFieldValues(ctx context.Context, articleID int64, changes []PageFieldChange) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin page fields of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)
	if err := writePageFieldValues(ctx, tx, articleID, changes); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit page fields of %d: %w", articleID, err)
	}
	return nil
}

func (d *DB) SetPageFieldValues(ctx context.Context, articleID int64, changes []PageFieldChange,
	userID *int64, at time.Time) (Revision, error) {

	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return Revision{}, fmt.Errorf("begin page fields of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	if err := writePageFieldValues(ctx, tx, articleID, changes); err != nil {
		return Revision{}, err
	}
	meta, err := json.Marshal(map[string]any{"fields": PageFieldMeta(changes)})
	if err != nil {
		return Revision{}, fmt.Errorf("encode page field meta of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qLockArticleLog, articleID); err != nil {
		return Revision{}, fmt.Errorf("lock article log %d: %w", articleID, err)
	}
	var rev Revision
	if err := tx.QueryRow(ctx, qInsertArticleLog, articleID, userID, LogFields, string(meta), "", at).Scan(&rev.EntryID, &rev.RevNumber); err != nil {
		return Revision{}, fmt.Errorf("write revision of %d: %w", articleID, err)
	}
	if _, err := tx.Exec(ctx, qTouchArticle, articleID, at); err != nil {
		return Revision{}, fmt.Errorf("touch article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, fmt.Errorf("commit page fields of %d: %w", articleID, err)
	}
	return rev, nil
}
