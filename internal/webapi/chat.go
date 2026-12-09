package webapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/chat"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/inbox"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const (
	ChatPrefix     = "/pw-api/chat/"
	ChatStreamPath = "/pw-api/chat-stream"
)

const (
	chatPage       = 50
	chatRefreshCap = 500
)

type Chat struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*Chat)(nil)

func NewChat(d Deps, next http.Handler) *Chat {
	return &Chat{deps: d, next: next}
}

type chatVisit struct {
	room    *db.ChatRoom
	subject perms.Subject
	speak   bool
}

func (h *Chat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	loc := h.deps.Bundle.For(r.Context())
	user := auth.FromContext(r.Context())
	if r.URL.Path == ChatStreamPath {
		if r.Method != http.MethodGet || h.deps.Rooms == nil {
			h.next.ServeHTTP(w, r)
			return
		}
		h.stream(w, r, loc, user)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, ChatPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	head, tail, _ := strings.Cut(rest, "/")
	roomID, err := strconv.ParseInt(head, 10, 64)
	if err != nil {
		h.next.ServeHTTP(w, r)
		return
	}
	var answer func(chatVisit) (string, int, error)
	writes := true
	switch {
	case tail == "" && r.Method == http.MethodGet:
		writes = false
		answer = func(v chatVisit) (string, int, error) { return h.messages(r, user, v) }
	case tail == "" && r.Method == http.MethodPost:
		answer = func(v chatVisit) (string, int, error) { return h.send(r, loc, user, v) }
	case tail != "" && r.Method == http.MethodDelete:
		answer = func(v chatVisit) (string, int, error) { return h.remove(r, loc, user, v, tail) }
	default:
		h.next.ServeHTTP(w, r)
		return
	}
	if writes {
		if user == nil {
			writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
			return
		}
		current := site.FromContext(r.Context())
		if current == nil || csrf.Verify(r, []string{current.Domain}) != nil {
			refuseCSRF(w, r, loc)
			return
		}
	}
	visit, err := h.visit(r, user, roomID)
	if err != nil {
		h.fail(w, r, loc, err)
		return
	}
	body, status, err := answer(visit)
	if err != nil {
		h.fail(w, r, loc, err)
		return
	}
	writeJSON(w, status, body)
}

func (h *Chat) fail(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, err error) {
	var denied *denial
	switch {
	case errors.As(err, &denied):
		writeJSON(w, denied.status, field("error", denied.message))
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("chat-room-not-found")))
	default:
		h.deps.log().Error("chat api", "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

func (h *Chat) visit(r *http.Request, user *db.User, roomID int64) (chatVisit, error) {
	ctx := r.Context()
	room, err := h.deps.DB.ChatRoom(ctx, siteID(ctx), roomID)
	if err != nil {
		return chatVisit{}, err
	}
	subject, err := repo.NewPerms(ctx, h.deps.DB).Subject(user, time.Now())
	if err != nil {
		return chatVisit{}, err
	}
	view, speak := chat.Access(subject, room)
	if !view {
		loc := h.deps.Bundle.For(ctx)
		return chatVisit{}, deny(http.StatusForbidden, loc.T("chat-no-access"))
	}
	return chatVisit{room: room, subject: subject, speak: speak}, nil
}

func queryID(r *http.Request, key string) int64 {
	id, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return max(id, 0)
}

// A page that already holds messages asks again from its oldest one, so an
// edit or a removal anywhere in what it shows reaches it with the new ones.
func (h *Chat) messages(r *http.Request, user *db.User, v chatVisit) (string, int, error) {
	ctx := r.Context()
	before, from := queryID(r, "before"), queryID(r, "from")
	limit := chatPage
	if from > 0 && before == 0 {
		limit = chatRefreshCap
	}
	found, err := h.deps.DB.ChatMessages(ctx, v.room.ID, before, from, limit)
	if err != nil {
		return "", 0, err
	}
	list, err := h.messageList(r, found)
	if err != nil {
		return "", 0, err
	}
	var me any
	var mention int64
	if user != nil {
		me = wikijson.Object{{Key: "id", Value: user.ID}, {Key: "username", Value: strings.ToLower(user.Username)}}
		if mention, err = h.deps.DB.LastChatMention(ctx, v.room.ID, user.ID); err != nil {
			return "", 0, err
		}
	}
	moderate := perms.Resolve(v.subject, nil).Has(perms.ManageSite)
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "room", Value: wikijson.Object{
			{Key: "id", Value: v.room.ID},
			{Key: "title", Value: v.room.Label()},
			{Key: "speak", Value: v.speak},
			{Key: "moderate", Value: moderate},
		}},
		{Key: "me", Value: me},
		{Key: "more", Value: len(found) == limit},
		{Key: "last_mention", Value: mention},
		{Key: "messages", Value: list},
	})
	return body, http.StatusOK, err
}

func (h *Chat) messageList(r *http.Request, found []db.ChatMessage) (wikijson.Array, error) {
	ctx := r.Context()
	var ids []int64
	for _, m := range found {
		if m.AuthorID != nil {
			ids = append(ids, *m.AuthorID)
		}
	}
	authors := map[int64]wikijson.Object{}
	if len(ids) > 0 {
		users, err := h.deps.DB.UsersByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		userRoles, err := h.deps.DB.RolesByUsers(ctx, siteID(ctx), ids)
		if err != nil {
			return nil, err
		}
		for i := range users {
			authors[users[i].ID] = pageconfig.SignedInUserJSON(&users[i], userRoles[users[i].ID], true, false).Object()
		}
	}
	out := make(wikijson.Array, 0, len(found))
	for _, m := range found {
		var author any = pageconfig.SystemUserJSON().Object()
		if m.AuthorID != nil {
			if one, ok := authors[*m.AuthorID]; ok {
				author = one
			}
		}
		mentions := make(wikijson.Array, 0, len(m.Mentions))
		for _, id := range m.Mentions {
			mentions = append(mentions, id)
		}
		out = append(out, wikijson.Object{
			{Key: "id", Value: m.ID},
			{Key: "author", Value: author},
			{Key: "body", Value: m.Body},
			{Key: "mentions", Value: mentions},
			{Key: "created_at", Value: isoTime(m.CreatedAt)},
		})
	}
	return out, nil
}

type chatSendRequest struct {
	Body string `json:"body"`
	Page string `json:"page"`
}

func (h *Chat) send(r *http.Request, loc *i18n.Localizer, user *db.User, v chatVisit) (string, int, error) {
	ctx := r.Context()
	if !v.speak {
		return "", 0, deny(http.StatusForbidden, loc.T("chat-no-speak"))
	}
	raw, err := readBody(r)
	if err != nil {
		return "", 0, deny(http.StatusBadRequest, loc.T("api-bad-request"))
	}
	var input chatSendRequest
	if json.Unmarshal(raw, &input) != nil {
		return "", 0, deny(http.StatusBadRequest, loc.T("api-bad-json"))
	}
	body := strings.TrimSpace(input.Body)
	switch {
	case body == "":
		return "", 0, deny(http.StatusBadRequest, loc.T("chat-empty"))
	case utf8.RuneCountInString(body) > chat.MaxLength:
		return "", 0, deny(http.StatusBadRequest, loc.T("chat-too-long", "max", chat.MaxLength))
	}

	mentioned, err := h.mentioned(r, user, v.room, body)
	if err != nil {
		return "", 0, err
	}
	now := time.Now().UTC()
	authorID := user.ID
	id, err := h.deps.DB.AddChatMessage(ctx, db.ChatMessage{
		RoomID: v.room.ID, AuthorID: &authorID, Body: body, Mentions: mentioned, CreatedAt: now,
	})
	if err != nil {
		return "", 0, err
	}
	h.deps.Rooms.Notify(v.room.ID)
	if err := h.announce(r, user, v.room, id, body, input.Page, mentioned, now); err != nil {
		h.deps.log().Error("announce chat mention", "room", v.room.ID, "message", id, "err", err)
	}
	return field("status", "ok"), http.StatusOK, nil
}

// Somebody who cannot read the room is not told they were named in it.
func (h *Chat) mentioned(r *http.Request, user *db.User, room *db.ChatRoom, body string) ([]int64, error) {
	ctx := r.Context()
	names := chat.Mentions(body)
	if len(names) == 0 {
		return nil, nil
	}
	users, err := h.deps.DB.ActiveUsersByNames(ctx, names)
	if err != nil {
		return nil, err
	}
	perm := repo.NewPerms(ctx, h.deps.DB)
	var out []int64
	for i := range users {
		if users[i].ID == user.ID {
			continue
		}
		subject, err := perm.Subject(&users[i], time.Now())
		if err != nil {
			return nil, err
		}
		if view, _ := chat.Access(subject, room); view {
			out = append(out, users[i].ID)
		}
	}
	return out, nil
}

func (h *Chat) announce(r *http.Request, user *db.User, room *db.ChatRoom, id int64, body, page string,
	mentioned []int64, at time.Time) error {

	if len(mentioned) == 0 {
		return nil
	}
	ctx := r.Context()
	actor := user.ID
	readers, err := h.deps.DB.WithoutMuted(ctx, mentioned, nil, nil, &actor)
	if err != nil || len(readers) == 0 {
		return err
	}
	meta, err := wikijson.Marshal(wikijson.Object{
		{Key: "room_id", Value: room.ID},
		{Key: "room_title", Value: room.Label()},
		{Key: "message_id", Value: id},
		{Key: "page", Value: wikidot.Normalize(page)},
		{Key: "sender_id", Value: user.ID},
		{Key: "sender_name", Value: user.DisplayLabel()},
		{Key: "preview", Value: preview(body)},
	})
	if err != nil {
		return err
	}
	return h.deps.DB.SendNotification(ctx, siteID(ctx), db.NotifyChatMention, meta, readers, at)
}

func (h *Chat) remove(r *http.Request, loc *i18n.Localizer, user *db.User, v chatVisit, tail string) (string, int, error) {
	ctx := r.Context()
	id, err := strconv.ParseInt(tail, 10, 64)
	if err != nil {
		return "", 0, db.ErrNotFound
	}
	found, err := h.deps.DB.ChatMessage(ctx, siteID(ctx), id)
	if err != nil {
		return "", 0, err
	}
	if found.RoomID != v.room.ID {
		return "", 0, db.ErrNotFound
	}
	own := found.AuthorID != nil && *found.AuthorID == user.ID
	if !own && !perms.Resolve(v.subject, nil).Has(perms.ManageSite) {
		return "", 0, deny(http.StatusForbidden, loc.T("api-forbidden"))
	}
	if err := h.deps.DB.DeleteChatMessage(ctx, v.room.ID, id); err != nil {
		return "", 0, err
	}
	h.deps.Rooms.Notify(v.room.ID)
	return field("status", "ok"), http.StatusOK, nil
}

// Like the inbox stream, an event only says that the room changed. The page
// asks for the messages through the endpoint that checks who may read them.
func (h *Chat) stream(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, user *db.User) {
	visit, err := h.visit(r, user, queryID(r, "room"))
	if err != nil {
		h.fail(w, r, loc, err)
		return
	}
	changes, leave, err := h.deps.Rooms.Subscribe(visit.room.ID)
	switch {
	case errors.Is(err, inbox.ErrFull):
		w.WriteHeader(http.StatusTooManyRequests)
		return
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer leave()

	ctx := r.Context()
	flusher := http.NewResponseController(w)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprintf(w, "retry: %d\n\n", streamRetry.Milliseconds()); err != nil {
		return
	}
	if flusher.Flush() != nil {
		return
	}
	heartbeat := time.NewTicker(streamHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.deps.Rooms.Done():
			return
		case <-changes:
			if _, err := fmt.Fprint(w, "event: chat\ndata: {}\n\n"); err != nil {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": \n\n"); err != nil {
				return
			}
		}
		if flusher.Flush() != nil {
			return
		}
	}
}
