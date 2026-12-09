package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type ChatRoom struct {
	ID            int64
	Name          string
	Title         string
	RetentionDays int
	Messages      int
	Roles         []ChatRoomRole
}

type ChatRoomRole struct {
	RoleID   int64
	MaySpeak bool
}

func (r ChatRoom) Label() string {
	if r.Title != "" {
		return r.Title
	}
	return r.Name
}

type ChatMessage struct {
	ID        int64
	RoomID    int64
	AuthorID  *int64
	Body      string
	Mentions  []int64
	CreatedAt time.Time
}

// Expired messages may still be on disk until the next write prunes them, so
// every read leaves them out on its own.
const chatAlive = `(r.retention_days = 0 OR m.created_at >= now() - make_interval(days => r.retention_days))`

var (
	qChatRooms = register("ChatRooms", `
SELECT r.id, r.name, r.title, r.retention_days,
       (SELECT count(*) FROM pwikit_chat_message m WHERE m.chatroom_id = r.id AND `+chatAlive+`)
FROM pwikit_chatroom r
WHERE r.site_id = $1
ORDER BY r.name`)

	qChatRoom = register("ChatRoom", `
SELECT r.id, r.name, r.title, r.retention_days, 0
FROM pwikit_chatroom r
WHERE r.site_id = $1 AND r.id = $2`)

	qChatRoomByName = register("ChatRoomByName", `
SELECT r.id, r.name, r.title, r.retention_days, 0
FROM pwikit_chatroom r
WHERE r.site_id = $1 AND r.name = $2`)

	qChatRoomRoles = register("ChatRoomRoles", `
SELECT role_id, may_speak FROM pwikit_chatroom_role WHERE chatroom_id = $1 ORDER BY role_id`)

	qInsertChatRoom = register("InsertChatRoom", `
INSERT INTO pwikit_chatroom (site_id, name, title, retention_days, created_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id`)

	qUpdateChatRoom = register("UpdateChatRoom", `
UPDATE pwikit_chatroom SET name = $3, title = $4, retention_days = $5
WHERE site_id = $1 AND id = $2`)

	qDropChatRoomRoles = register("DropChatRoomRoles", `
DELETE FROM pwikit_chatroom_role WHERE chatroom_id = $1`)

	qInsertChatRoomRoles = register("InsertChatRoomRoles", `
INSERT INTO pwikit_chatroom_role (chatroom_id, role_id, may_speak)
SELECT $1, role, speak
FROM unnest($2::bigint[], $3::boolean[]) AS t(role, speak)
WHERE role IN (SELECT id FROM web_role WHERE site_id = $4)`)

	qDeleteChatRoom = register("DeleteChatRoom", `
DELETE FROM pwikit_chatroom WHERE site_id = $1 AND id = $2`)

	qChatRoomNameTaken = register("ChatRoomNameTaken", `
SELECT EXISTS (SELECT 1 FROM pwikit_chatroom WHERE site_id = $1 AND name = $2 AND id <> $3)`)

	qChatMessages = register("ChatMessages", `
SELECT m.id, m.chatroom_id, m.author_id, m.body, m.mentions, m.created_at
FROM pwikit_chat_message m
JOIN pwikit_chatroom r ON r.id = m.chatroom_id
WHERE m.chatroom_id = $1 AND ($2::bigint = 0 OR m.id < $2) AND m.id >= $3 AND `+chatAlive+`
ORDER BY m.id DESC
LIMIT $4`)

	qChatMessage = register("ChatMessage", `
SELECT m.id, m.chatroom_id, m.author_id, m.body, m.mentions, m.created_at
FROM pwikit_chat_message m
JOIN pwikit_chatroom r ON r.id = m.chatroom_id
WHERE r.site_id = $1 AND m.id = $2 AND `+chatAlive)

	qLastChatMention = register("LastChatMention", `
SELECT coalesce(max(m.id), 0)
FROM pwikit_chat_message m
JOIN pwikit_chatroom r ON r.id = m.chatroom_id
WHERE m.chatroom_id = $1 AND $2 = ANY (m.mentions) AND `+chatAlive)

	qInsertChatMessage = register("InsertChatMessage", `
INSERT INTO pwikit_chat_message (chatroom_id, author_id, body, mentions, created_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id`)

	qPruneChat = register("PruneChat", `
DELETE FROM pwikit_chat_message m
USING pwikit_chatroom r
WHERE r.id = m.chatroom_id AND r.id = $1 AND r.retention_days > 0
  AND m.created_at < $2::timestamptz - make_interval(days => r.retention_days)`)

	qDeleteChatMessage = register("DeleteChatMessage", `
DELETE FROM pwikit_chat_message WHERE chatroom_id = $1 AND id = $2`)
)

func scanChatRoom(row pgx.Row) (ChatRoom, error) {
	var r ChatRoom
	err := row.Scan(&r.ID, &r.Name, &r.Title, &r.RetentionDays, &r.Messages)
	return r, err
}

func (d *DB) ChatRooms(ctx context.Context, siteID int64) ([]ChatRoom, error) {
	rows, err := d.pool.Query(ctx, qChatRooms, siteID)
	if err != nil {
		return nil, fmt.Errorf("list chat rooms: %w", err)
	}
	defer rows.Close()
	var out []ChatRoom
	for rows.Next() {
		room, err := scanChatRoom(rows)
		if err != nil {
			return nil, fmt.Errorf("scan chat room: %w", err)
		}
		out = append(out, room)
	}
	return out, rows.Err()
}

func (d *DB) ChatRoom(ctx context.Context, siteID, id int64) (*ChatRoom, error) {
	return d.chatRoom(ctx, qChatRoom, siteID, id)
}

func (d *DB) ChatRoomByName(ctx context.Context, siteID int64, name string) (*ChatRoom, error) {
	return d.chatRoom(ctx, qChatRoomByName, siteID, name)
}

func (d *DB) chatRoom(ctx context.Context, query string, siteID int64, key any) (*ChatRoom, error) {
	room, err := scanChatRoom(d.pool.QueryRow(ctx, query, siteID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read chat room %v: %w", key, err)
	}
	rows, err := d.pool.Query(ctx, qChatRoomRoles, room.ID)
	if err != nil {
		return nil, fmt.Errorf("read roles of chat room %d: %w", room.ID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var one ChatRoomRole
		if err := rows.Scan(&one.RoleID, &one.MaySpeak); err != nil {
			return nil, fmt.Errorf("scan role of chat room %d: %w", room.ID, err)
		}
		room.Roles = append(room.Roles, one)
	}
	return &room, rows.Err()
}

func (d *DB) ChatRoomNameTaken(ctx context.Context, siteID int64, name string, except int64) (bool, error) {
	var taken bool
	if err := d.pool.QueryRow(ctx, qChatRoomNameTaken, siteID, name, except).Scan(&taken); err != nil {
		return false, fmt.Errorf("check chat room name %q: %w", name, err)
	}
	return taken, nil
}

func (d *DB) SaveChatRoom(ctx context.Context, siteID int64, room ChatRoom, at time.Time) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin chat room: %w", err)
	}
	defer tx.Rollback(ctx)

	id := room.ID
	if id == 0 {
		if err := tx.QueryRow(ctx, qInsertChatRoom, siteID, room.Name, room.Title, room.RetentionDays, at).Scan(&id); err != nil {
			return 0, fmt.Errorf("create chat room %q: %w", room.Name, err)
		}
	} else {
		tag, err := tx.Exec(ctx, qUpdateChatRoom, siteID, id, room.Name, room.Title, room.RetentionDays)
		if err != nil {
			return 0, fmt.Errorf("update chat room %d: %w", id, err)
		}
		if tag.RowsAffected() == 0 {
			return 0, ErrNotFound
		}
	}
	if _, err := tx.Exec(ctx, qDropChatRoomRoles, id); err != nil {
		return 0, fmt.Errorf("clear roles of chat room %d: %w", id, err)
	}
	roleIDs := make([]int64, 0, len(room.Roles))
	speak := make([]bool, 0, len(room.Roles))
	for _, one := range room.Roles {
		roleIDs = append(roleIDs, one.RoleID)
		speak = append(speak, one.MaySpeak)
	}
	if _, err := tx.Exec(ctx, qInsertChatRoomRoles, id, roleIDs, speak, siteID); err != nil {
		return 0, fmt.Errorf("write roles of chat room %d: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit chat room %d: %w", id, err)
	}
	return id, nil
}

func (d *DB) DeleteChatRoom(ctx context.Context, siteID, id int64) error {
	tag, err := d.pool.Exec(ctx, qDeleteChatRoom, siteID, id)
	if err != nil {
		return fmt.Errorf("delete chat room %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Messages come back oldest first. With more than limit to give, the newest
// are the ones kept.
func (d *DB) ChatMessages(ctx context.Context, roomID, before, from int64, limit int) ([]ChatMessage, error) {
	rows, err := d.pool.Query(ctx, qChatMessages, roomID, before, from, limit)
	if err != nil {
		return nil, fmt.Errorf("list chat messages of room %d: %w", roomID, err)
	}
	defer rows.Close()
	var out []ChatMessage
	for rows.Next() {
		m, err := scanChatMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list chat messages of room %d: %w", roomID, err)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func scanChatMessage(row pgx.Row) (ChatMessage, error) {
	var m ChatMessage
	if err := row.Scan(&m.ID, &m.RoomID, &m.AuthorID, &m.Body, &m.Mentions, &m.CreatedAt); err != nil {
		return m, fmt.Errorf("scan chat message: %w", err)
	}
	return m, nil
}

func (d *DB) ChatMessage(ctx context.Context, siteID, id int64) (*ChatMessage, error) {
	m, err := scanChatMessage(d.pool.QueryRow(ctx, qChatMessage, siteID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (d *DB) LastChatMention(ctx context.Context, roomID, userID int64) (int64, error) {
	var id int64
	if err := d.pool.QueryRow(ctx, qLastChatMention, roomID, userID).Scan(&id); err != nil {
		return 0, fmt.Errorf("find last mention in room %d: %w", roomID, err)
	}
	return id, nil
}

// Expired messages are cleared whenever someone writes, which keeps a room
// nobody uses from needing a background job.
func (d *DB) AddChatMessage(ctx context.Context, m ChatMessage) (int64, error) {
	if m.Mentions == nil {
		m.Mentions = []int64{}
	}
	if _, err := d.pool.Exec(ctx, qPruneChat, m.RoomID, m.CreatedAt); err != nil {
		return 0, fmt.Errorf("prune chat room %d: %w", m.RoomID, err)
	}
	var id int64
	if err := d.pool.QueryRow(ctx, qInsertChatMessage, m.RoomID, m.AuthorID, m.Body, m.Mentions, m.CreatedAt).Scan(&id); err != nil {
		return 0, fmt.Errorf("write chat message in room %d: %w", m.RoomID, err)
	}
	return id, nil
}

func (d *DB) DeleteChatMessage(ctx context.Context, roomID, id int64) error {
	tag, err := d.pool.Exec(ctx, qDeleteChatMessage, roomID, id)
	if err != nil {
		return fmt.Errorf("delete chat message %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
