package admin

import (
	"slices"
	"testing"

	"github.com/WikitTeam/ProjectWikit/internal/db"
)

func TestSettableStatusesDropsWithdrawn(t *testing.T) {
	got := settableStatuses(ticketStatuses, db.TicketPending)
	if slices.Contains(got, db.OwnWithdrawn) {
		t.Errorf("settableStatuses(ticketStatuses, %q) = %v, want no %q", db.TicketPending, got, db.OwnWithdrawn)
	}
}

func TestSettableStatusesKeepsCurrentWithdrawn(t *testing.T) {
	got := settableStatuses(reportStatuses, db.OwnWithdrawn)
	if !slices.Contains(got, db.OwnWithdrawn) {
		t.Errorf("settableStatuses(reportStatuses, %q) = %v, want %q", db.OwnWithdrawn, got, db.OwnWithdrawn)
	}
}
