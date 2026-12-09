package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSetPageFieldValuesWritesOneRevision(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := scratchSite(t, d)
	article := scratchSiteArticle(t, d, site)
	key := "probe_" + time.Now().Format("150405000000")
	id, err := d.SavePageField(ctx, site, PageField{Key: key, Label: "Item name"})
	if err != nil {
		t.Fatalf("SavePageField() err = %v, want nil", err)
	}
	t.Cleanup(func() { d.DeletePageField(context.Background(), site, id) })
	field, err := d.PageField(ctx, site, id)
	if err != nil {
		t.Fatalf("PageField(%d) err = %v, want nil", id, err)
	}

	at := time.Now().UTC()
	if _, err := d.SetPageFieldValues(ctx, article, []PageFieldChange{{Field: *field, Value: "Spear"}}, nil, at); err != nil {
		t.Fatalf("SetPageFieldValues(set) err = %v, want nil", err)
	}
	rev, err := d.SetPageFieldValues(ctx, article, []PageFieldChange{{Field: *field, Prev: "Spear", Value: ""}}, nil, at)
	if err != nil {
		t.Fatalf("SetPageFieldValues(clear) err = %v, want nil", err)
	}
	values, err := d.PageFieldValues(ctx, article)
	if err != nil {
		t.Fatalf("PageFieldValues() err = %v, want nil", err)
	}
	if value, ok := values[key]; ok {
		t.Errorf("PageFieldValues()[%q] = %q, want absent", key, value)
	}

	var kind, meta string
	if err := d.pool.QueryRow(ctx, `SELECT type, meta::text FROM web_articlelogentry WHERE id = $1`, rev.EntryID).Scan(&kind, &meta); err != nil {
		t.Fatalf("read log entry err = %v, want nil", err)
	}
	if kind != LogFields {
		t.Errorf("log type = %q, want %q", kind, LogFields)
	}
	var decoded struct {
		Fields []map[string]string `json:"fields"`
	}
	if err := json.Unmarshal([]byte(meta), &decoded); err != nil || len(decoded.Fields) != 1 {
		t.Fatalf("log meta = %s, want one field", meta)
	}
	if got := decoded.Fields[0]["prev"]; got != "Spear" {
		t.Errorf("log meta prev = %q, want %q", got, "Spear")
	}
	if got := decoded.Fields[0]["label"]; got != "Item name" {
		t.Errorf("log meta label = %q, want %q", got, "Item name")
	}
}

func scratchSiteArticle(t *testing.T, d *DB, site int64) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := d.pool.QueryRow(ctx, `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($1, '_default', 'probe-fields', 'Probe', false, now(), now(), 'probe-fields')
RETURNING id`, site).Scan(&id)
	if err != nil {
		t.Fatalf("insert scratch article err = %v, want nil", err)
	}
	t.Cleanup(func() {
		clean := context.Background()
		for _, sql := range []string{
			`DELETE FROM web_articlelogentry WHERE article_id = $1`,
			`DELETE FROM web_article WHERE id = $1`,
		} {
			if _, err := d.pool.Exec(clean, sql, id); err != nil {
				t.Errorf("clean up article %d err = %v, want nil", id, err)
			}
		}
	})
	return id
}

func TestPageFieldKeyIgnoresCase(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := scratchSite(t, d)
	if _, err := d.SavePageField(ctx, site, PageField{Key: "entry_name"}); err != nil {
		t.Fatalf("SavePageField() err = %v, want nil", err)
	}
	taken, err := d.PageFieldKeyTaken(ctx, site, "ENTRY_NAME", 0)
	if err != nil || !taken {
		t.Errorf("PageFieldKeyTaken(ENTRY_NAME) = %v, %v, want true, nil", taken, err)
	}
}

func TestPageFieldAppliesTo(t *testing.T) {
	cases := []struct {
		field    PageField
		category string
		tags     []string
		want     bool
	}{
		{PageField{}, "_default", nil, true},
		{PageField{Categories: []string{"scp"}}, "SCP", nil, true},
		{PageField{Categories: []string{"scp"}}, "_default", []string{"scp"}, false},
		{PageField{Tags: []string{"scp"}}, "_default", []string{"Tale", "SCP"}, true},
		{PageField{Tags: []string{"scp"}}, "_default", []string{"tale"}, false},
	}
	for _, c := range cases {
		if got := c.field.AppliesTo(c.category, c.tags); got != c.want {
			t.Errorf("%+v.AppliesTo(%q, %q) = %v, want %v", c.field, c.category, c.tags, got, c.want)
		}
	}
}
