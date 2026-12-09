package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func scratchChatRoom(t *testing.T, d *DB, retention int) (int64, int64) {
	t.Helper()
	site := scratchSite(t, d)
	id, err := d.SaveChatRoom(context.Background(), site, ChatRoom{Name: "Lobby", RetentionDays: retention}, time.Now().UTC())
	if err != nil {
		t.Fatalf("SaveChatRoom() err = %v, want nil", err)
	}
	return site, id
}

func TestChatRoomNameIgnoresCase(t *testing.T) {
	d := writeTestDB(t)
	site, id := scratchChatRoom(t, d, 0)
	room, err := d.ChatRoomByName(context.Background(), site, "LOBBY")
	if err != nil {
		t.Fatalf("ChatRoomByName(LOBBY) err = %v, want nil", err)
	}
	if room.ID != id {
		t.Errorf("ChatRoomByName(LOBBY).ID = %d, want %d", room.ID, id)
	}
	taken, err := d.ChatRoomNameTaken(context.Background(), site, "lobby", 0)
	if err != nil || !taken {
		t.Errorf("ChatRoomNameTaken(lobby) = %v, %v, want true, nil", taken, err)
	}
}

func TestChatExpiredMessagesAreHiddenThenPruned(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site, room := scratchChatRoom(t, d, 1)
	now := time.Now().UTC()
	old, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: "old", CreatedAt: now.Add(-48 * time.Hour)})
	if err != nil {
		t.Fatalf("AddChatMessage(old) err = %v, want nil", err)
	}
	found, err := d.ChatMessages(ctx, room, 0, 0, 10)
	if err != nil {
		t.Fatalf("ChatMessages() err = %v, want nil", err)
	}
	if len(found) != 0 {
		t.Errorf("len(ChatMessages()) = %d, want 0", len(found))
	}
	if _, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: "new", CreatedAt: now}); err != nil {
		t.Fatalf("AddChatMessage(new) err = %v, want nil", err)
	}
	var left int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM pwikit_chat_message WHERE id = $1`, old).Scan(&left); err != nil {
		t.Fatalf("count old message err = %v, want nil", err)
	}
	if left != 0 {
		t.Errorf("old message rows = %d, want 0", left)
	}
	if _, err := d.ChatMessage(ctx, site, old); !errors.Is(err, ErrNotFound) {
		t.Errorf("ChatMessage(old) err = %v, want ErrNotFound", err)
	}
}

func TestChatMessagesBeforeAndFrom(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	_, room := scratchChatRoom(t, d, 0)
	var ids []int64
	for _, body := range []string{"a", "b", "c", "d"} {
		id, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: body, CreatedAt: time.Now().UTC()})
		if err != nil {
			t.Fatalf("AddChatMessage(%s) err = %v, want nil", body, err)
		}
		ids = append(ids, id)
	}
	latest, err := d.ChatMessages(ctx, room, 0, 0, 2)
	if err != nil {
		t.Fatalf("ChatMessages(latest) err = %v, want nil", err)
	}
	if len(latest) != 2 || latest[0].Body != "c" || latest[1].Body != "d" {
		t.Errorf("ChatMessages(latest 2) = %+v, want c, d", latest)
	}
	older, _ := d.ChatMessages(ctx, room, ids[2], 0, 10)
	if len(older) != 2 || older[0].Body != "a" {
		t.Errorf("ChatMessages(before c) = %+v, want a, b", older)
	}
	from, _ := d.ChatMessages(ctx, room, 0, ids[1], 10)
	if len(from) != 3 || from[0].Body != "b" {
		t.Errorf("ChatMessages(from b) = %+v, want b, c, d", from)
	}
}

func TestLastChatMention(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	_, room := scratchChatRoom(t, d, 0)
	user := scratchUser(t, d, "probe-chat-mention")
	id, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: "hi", Mentions: []int64{user}, CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("AddChatMessage() err = %v, want nil", err)
	}
	if _, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: "later", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("AddChatMessage(later) err = %v, want nil", err)
	}
	got, err := d.LastChatMention(ctx, room, user)
	if err != nil || got != id {
		t.Errorf("LastChatMention() = %d, %v, want %d, nil", got, err, id)
	}
}

func TestChatRoomsStayOnTheirSite(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site, room := scratchChatRoom(t, d, 0)
	other := scratchSite(t, d)
	message, err := d.AddChatMessage(ctx, ChatMessage{RoomID: room, Body: "hi", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("AddChatMessage() err = %v, want nil", err)
	}
	if _, err := d.ChatRoom(ctx, other, room); !errors.Is(err, ErrNotFound) {
		t.Errorf("ChatRoom(other site) err = %v, want ErrNotFound", err)
	}
	if _, err := d.ChatRoomByName(ctx, other, "lobby"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ChatRoomByName(other site) err = %v, want ErrNotFound", err)
	}
	if _, err := d.ChatMessage(ctx, other, message); !errors.Is(err, ErrNotFound) {
		t.Errorf("ChatMessage(other site) err = %v, want ErrNotFound", err)
	}
	if rooms, err := d.ChatRooms(ctx, other); err != nil || len(rooms) != 0 {
		t.Errorf("ChatRooms(other site) = %d rooms, %v, want 0, nil", len(rooms), err)
	}
	if taken, err := d.ChatRoomNameTaken(ctx, other, "lobby", 0); err != nil || taken {
		t.Errorf("ChatRoomNameTaken(other site) = %v, %v, want false, nil", taken, err)
	}
	if _, err := d.SaveChatRoom(ctx, other, ChatRoom{ID: room, Name: "Lobby", Title: "x"}, time.Now().UTC()); err == nil {
		t.Errorf("SaveChatRoom(other site, existing id) err = nil, want an error")
	}
	if err := d.DeleteChatRoom(ctx, other, room); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteChatRoom(other site) err = %v, want ErrNotFound", err)
	}
	if got, err := d.ChatRoom(ctx, site, room); err != nil || got.Title != "" {
		t.Errorf("ChatRoom(own site) = %+v, %v, want untouched room", got, err)
	}
}
