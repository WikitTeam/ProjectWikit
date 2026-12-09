package chat

import (
	"reflect"
	"testing"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

var room = &db.ChatRoom{Roles: []db.ChatRoomRole{{RoleID: 1}, {RoleID: 2, MaySpeak: true}}}

func TestAccessViewOnlyRole(t *testing.T) {
	view, speak := Access(perms.Subject{Roles: []perms.Role{{ID: 1}}}, room)
	if !view || speak {
		t.Errorf("Access(view role) = %v, %v, want true, false", view, speak)
	}
}

func TestAccessSpeakRole(t *testing.T) {
	view, speak := Access(perms.Subject{Roles: []perms.Role{{ID: 2}}}, room)
	if !view || !speak {
		t.Errorf("Access(speak role) = %v, %v, want true, true", view, speak)
	}
}

func TestAccessNoRole(t *testing.T) {
	view, speak := Access(perms.Subject{Roles: []perms.Role{{ID: 3}}}, room)
	if view || speak {
		t.Errorf("Access(other role) = %v, %v, want false, false", view, speak)
	}
}

func TestAccessAnonymousNeverSpeaks(t *testing.T) {
	_, speak := Access(perms.Subject{Anonymous: true, Roles: []perms.Role{{ID: 2}}}, room)
	if speak {
		t.Error("Access(anonymous with speak role) speak = true, want false")
	}
}

func TestAccessMutedNeverSpeaks(t *testing.T) {
	_, speak := Access(perms.Subject{Roles: []perms.Role{{ID: 2}}, Sanctions: []perms.Sanction{perms.SanctionMute}}, room)
	if speak {
		t.Error("Access(muted) speak = true, want false")
	}
}

func TestAccessUnverifiedNeverSpeaks(t *testing.T) {
	_, speak := Access(perms.Subject{Unverified: true, Roles: []perms.Role{{ID: 2}}}, room)
	if speak {
		t.Error("Access(unverified) speak = true, want false")
	}
}

func TestAccessSuperuser(t *testing.T) {
	view, speak := Access(perms.Subject{Superuser: true}, &db.ChatRoom{})
	if !view || !speak {
		t.Errorf("Access(superuser) = %v, %v, want true, true", view, speak)
	}
}

func TestMentions(t *testing.T) {
	got := Mentions("hi @Test1 and @test2. also @TEST1 mail a@b")
	want := []string{"test1", "test2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Mentions = %q, want %q", got, want)
	}
}
