package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

const chatroomSlug = "chatrooms"

func init() {
	register(screen{slug: chatroomSlug, label: "admin.chatrooms", need: perms.ManageSite, serve: (*Handler).chatrooms})
}

const (
	chatNone  = ""
	chatView  = "view"
	chatSpeak = "speak"
)

type chatRoleRow struct {
	Role  db.RoleChoice
	Level string
}

func (h *Handler) chatrooms(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) error {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix+chatroomSlug), "/")
	ctx := r.Context()

	if rest == "" && r.Method != http.MethodPost {
		found, err := h.deps.DB.ChatRooms(ctx, siteID(ctx))
		if err != nil {
			return err
		}
		return h.page(w, r, loc, loc.T("admin.chatrooms"), "chatroom_list.html", map[string]any{
			"Rooms": found,
			"New":   Prefix + chatroomSlug + "/new",
			"Base":  Prefix + chatroomSlug + "/",
		})
	}

	room := db.ChatRoom{}
	if rest != "new" {
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			notFound(w)
			return nil
		}
		found, err := h.deps.DB.ChatRoom(ctx, siteID(ctx), id)
		if errors.Is(err, db.ErrNotFound) {
			notFound(w)
			return nil
		}
		if err != nil {
			return err
		}
		room = *found
	}
	allRoles, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}

	problem := ""
	if r.Method == http.MethodPost {
		if !h.verified(w, r) {
			return nil
		}
		if r.PostFormValue("delete") != "" && room.ID != 0 {
			if err := h.deps.DB.DeleteChatRoom(ctx, siteID(ctx), room.ID); err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
			h.noteID(r, db.AdminDeleted, chatroomSlug, room.ID, room.Name)
			redirect(w, Prefix+chatroomSlug+"/")
			return nil
		}
		room.Name = strings.TrimSpace(r.PostFormValue("name"))
		room.Title = strings.TrimSpace(r.PostFormValue("title"))
		room.RetentionDays = max(atoi(r.PostFormValue("retention_days")), 0)
		room.Roles = nil
		for _, role := range allRoles {
			switch r.PostFormValue("access_" + strconv.FormatInt(role.ID, 10)) {
			case chatView:
				room.Roles = append(room.Roles, db.ChatRoomRole{RoleID: role.ID})
			case chatSpeak:
				room.Roles = append(room.Roles, db.ChatRoomRole{RoleID: role.ID, MaySpeak: true})
			}
		}
		taken, err := h.deps.DB.ChatRoomNameTaken(ctx, siteID(ctx), room.Name, room.ID)
		if err != nil {
			return err
		}
		switch {
		case room.Name == "":
			problem = loc.T("admin.forum-no-name")
		case taken:
			problem = loc.T("admin.chat-name-taken")
		default:
			did := db.AdminChanged
			if room.ID == 0 {
				did = db.AdminCreated
			}
			id, err := h.deps.DB.SaveChatRoom(ctx, siteID(ctx), room, time.Now().UTC())
			if errors.Is(err, db.ErrNotFound) {
				notFound(w)
				return nil
			}
			if err != nil {
				return err
			}
			h.noteID(r, did, chatroomSlug, id, room.Name)
			redirect(w, Prefix+chatroomSlug+"/")
			return nil
		}
	}

	rows := make([]chatRoleRow, 0, len(allRoles))
	for _, role := range allRoles {
		row := chatRoleRow{Role: role, Level: chatNone}
		for _, granted := range room.Roles {
			if granted.RoleID == role.ID {
				row.Level = chatView
				if granted.MaySpeak {
					row.Level = chatSpeak
				}
			}
		}
		rows = append(rows, row)
	}
	return h.page(w, r, loc, loc.T("admin.chatrooms"), "chatroom_form.html", map[string]any{
		"Room":   room,
		"Roles":  rows,
		"CSRF":   csrf.Issue(w, r),
		"Error":  problem,
		"Action": Prefix + chatroomSlug + "/" + rest,
		"Back":   Prefix + chatroomSlug + "/",
	})
}
