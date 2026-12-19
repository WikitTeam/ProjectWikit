package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDeleteAccountHidesAndRestoreAccountReturns(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchUser(t, d, "probe-delete")
	before, err := d.UserByID(ctx, id)
	if err != nil {
		t.Fatalf("UserByID() err = %v, want nil", err)
	}
	now := time.Now().UTC()

	if err := d.DeleteAccount(ctx, id, "Deleted account", now, now.Add(time.Hour)); err != nil {
		t.Fatalf("DeleteAccount() err = %v, want nil", err)
	}
	gone, err := d.UserByID(ctx, id)
	if err != nil {
		t.Fatalf("UserByID() err = %v, want nil", err)
	}
	if gone.Type != UserTypeDeleted {
		t.Errorf("UserByID().Type = %q, want %q", gone.Type, UserTypeDeleted)
	}
	if want := DeletedUsername(id); gone.Username != want {
		t.Errorf("UserByID().Username = %q, want %q", gone.Username, want)
	}
	if taken, err := d.UsernameTaken(ctx, before.Username); err != nil || !taken {
		t.Errorf("UsernameTaken(%q) = %t, %v, want true, nil", before.Username, taken, err)
	}
	if found, _, err := d.DeletedAccountForLogin(ctx, before.Username); err != nil || found.UserID != id {
		t.Errorf("DeletedAccountForLogin(%q) = %v, %v, want user %d", before.Username, found, err, id)
	}

	if err := d.RestoreAccount(ctx, id, now); err != nil {
		t.Fatalf("RestoreAccount() err = %v, want nil", err)
	}
	back, err := d.UserByID(ctx, id)
	if err != nil {
		t.Fatalf("UserByID() err = %v, want nil", err)
	}
	if back.Username != before.Username {
		t.Errorf("UserByID().Username = %q, want %q", back.Username, before.Username)
	}
	if back.Type != UserTypeNormal {
		t.Errorf("UserByID().Type = %q, want %q", back.Type, UserTypeNormal)
	}
	if _, err := d.AccountDeletion(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("AccountDeletion() err = %v, want ErrNotFound", err)
	}
}

func TestDeleteAccountRefusesAPendingEmail(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchUser(t, d, "probe-delete-pending")
	if err := d.SetPendingEmail(ctx, id, "probe-pending@example.invalid"); err != nil {
		t.Fatalf("SetPendingEmail() err = %v, want nil", err)
	}
	now := time.Now().UTC()
	if err := d.DeleteAccount(ctx, id, "Deleted account", now, now.Add(time.Hour)); !errors.Is(err, ErrAccountGone) {
		t.Errorf("DeleteAccount() err = %v, want ErrAccountGone", err)
	}
}

func TestPurgeDeletedAccountsReleasesTheName(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchUser(t, d, "probe-delete-purge")
	before, err := d.UserByID(ctx, id)
	if err != nil {
		t.Fatalf("UserByID() err = %v, want nil", err)
	}
	now := time.Now().UTC()
	if err := d.DeleteAccount(ctx, id, "Deleted account", now.Add(-2*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatalf("DeleteAccount() err = %v, want nil", err)
	}
	if _, err := d.PurgeDeletedAccounts(ctx, now); err != nil {
		t.Fatalf("PurgeDeletedAccounts() err = %v, want nil", err)
	}
	deletion, err := d.AccountDeletion(ctx, id)
	if err != nil {
		t.Fatalf("AccountDeletion() err = %v, want nil", err)
	}
	if !deletion.Purged {
		t.Errorf("AccountDeletion().Purged = false, want true")
	}
	if deletion.Email != "" {
		t.Errorf("AccountDeletion().Email = %q, want empty", deletion.Email)
	}
	if taken, err := d.UsernameTaken(ctx, before.Username); err != nil || taken {
		t.Errorf("UsernameTaken(%q) = %t, %v, want false, nil", before.Username, taken, err)
	}
	if err := d.RestoreAccount(ctx, id, now); !errors.Is(err, ErrNothingToRestore) {
		t.Errorf("RestoreAccount() err = %v, want ErrNothingToRestore", err)
	}
}

func TestUsernameLockHoldsTheName(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	id := scratchUser(t, d, "probe-lock")
	name := "probe-locked-" + time.Now().Format("150405.000000")
	t.Cleanup(func() { d.UnlockUsername(context.Background(), name) })

	if err := d.RequestUsernameLock(ctx, name, "reason", id, time.Now()); err != nil {
		t.Fatalf("RequestUsernameLock() err = %v, want nil", err)
	}
	if taken, err := d.UsernameTaken(ctx, name); err != nil || !taken {
		t.Errorf("UsernameTaken(%q) = %t, %v, want true, nil", name, taken, err)
	}
	if err := d.LockUsername(ctx, name, "", id, time.Now()); err != nil {
		t.Fatalf("LockUsername() err = %v, want nil", err)
	}
	locks, err := d.UsernameLocks(ctx)
	if err != nil {
		t.Fatalf("UsernameLocks() err = %v, want nil", err)
	}
	found := false
	for _, l := range locks {
		if l.Username == name {
			found = true
			if l.LockedAt == nil {
				t.Errorf("UsernameLocks()[%q].LockedAt = nil, want a time", name)
			}
			if l.Reason != "reason" {
				t.Errorf("UsernameLocks()[%q].Reason = %q, want %q", name, l.Reason, "reason")
			}
		}
	}
	if !found {
		t.Errorf("UsernameLocks() has no %q, want it", name)
	}
	if gone, err := d.UnlockUsername(ctx, name); err != nil || !gone {
		t.Errorf("UnlockUsername(%q) = %t, %v, want true, nil", name, gone, err)
	}
	if taken, err := d.UsernameTaken(ctx, name); err != nil || taken {
		t.Errorf("UsernameTaken(%q) = %t, %v, want false, nil", name, taken, err)
	}
}
