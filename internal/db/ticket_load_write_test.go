package db

import (
	"context"
	"testing"
	"time"
)

func TestTicketLoadCountsOpenTicketsOfOneKind(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := scratchSite(t, d)
	author := scratchUser(t, d, "probe-ticket-load")
	staff := scratchUser(t, d, "probe-ticket-load-staff")
	now := time.Now().UTC().Truncate(time.Second)

	var ids []int64
	for i, kind := range []string{TicketKind, TicketKind, MembershipApplyKind} {
		id, err := d.CreateTicket(ctx, site, kind, "s", "b", "", author, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatalf("CreateTicket() err = %v, want nil", err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		d.pool.Exec(context.Background(), `DELETE FROM web_userticket WHERE id = ANY($1)`, ids)
	})
	if err := d.ReviewTicket(ctx, site, ids[0], TicketApproved, "", "", staff, nil, now); err != nil {
		t.Fatalf("ReviewTicket() err = %v, want nil", err)
	}

	open, last, err := d.TicketLoad(ctx, site, author, TicketKind)
	if err != nil {
		t.Fatalf("TicketLoad() err = %v, want nil", err)
	}
	if open != 1 {
		t.Errorf("TicketLoad() open = %d, want 1", open)
	}
	if want := now.Add(2 * time.Minute); last == nil || !last.Equal(want) {
		t.Errorf("TicketLoad() last = %v, want %v", last, want)
	}
}

func TestTicketLoadWithNoTickets(t *testing.T) {
	d := writeTestDB(t)
	open, last, err := d.TicketLoad(context.Background(), scratchSite(t, d), scratchUser(t, d, "probe-ticket-load-none"), TicketKind)
	if err != nil {
		t.Fatalf("TicketLoad() err = %v, want nil", err)
	}
	if open != 0 || last != nil {
		t.Errorf("TicketLoad() = %d, %v, want 0, nil", open, last)
	}
}
