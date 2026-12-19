package db

import (
	"context"
	"slices"
	"testing"
)

func TestAnnouncementAudienceNarrowsToRoles(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	writer := scratchUser(t, d, "probe-audience-writer")
	reader := scratchUser(t, d, "probe-audience-reader")
	if _, err := d.pool.Exec(ctx, `UPDATE web_user SET password = 'x' WHERE id = ANY($1)`, []int64{writer, reader}); err != nil {
		t.Fatalf("set password err = %v, want nil", err)
	}
	site := scratchSite(t, d)
	writers := scratchRole(t, d, site)
	var readers int64
	if err := d.pool.QueryRow(ctx, qInsertBuiltInRole, site, "probe-readers", 98, "", false, "hidden").Scan(&readers); err != nil {
		t.Fatalf("insert role err = %v, want nil", err)
	}
	for _, grant := range []struct{ user, role int64 }{{writer, writers}, {reader, readers}} {
		if err := d.GrantRole(ctx, site, grant.user, grant.role); err != nil {
			t.Fatalf("GrantRole() err = %v, want nil", err)
		}
	}

	all, err := d.AnnouncementAudience(ctx, &site, nil)
	if err != nil {
		t.Fatalf("AnnouncementAudience(no roles) err = %v, want nil", err)
	}
	if !slices.Contains(all, writer) || !slices.Contains(all, reader) {
		t.Errorf("AnnouncementAudience(no roles) = %v, want %d and %d among them", all, writer, reader)
	}
	some, err := d.AnnouncementAudience(ctx, &site, []int64{writers})
	if err != nil {
		t.Fatalf("AnnouncementAudience(writers) err = %v, want nil", err)
	}
	if !slices.Equal(some, []int64{writer}) {
		t.Errorf("AnnouncementAudience(writers) = %v, want [%d]", some, writer)
	}
}
