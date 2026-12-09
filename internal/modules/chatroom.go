package modules

import (
	"errors"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/chat"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/module"
)

func init() { module.Register("chatroom", renderChatroom) }

const (
	chatMinHeight = 150
	chatMaxHeight = 2000
)

func renderChatroom(env module.Env, params map[string]string, _ string) (string, error) {
	if env.Data == nil {
		return "", &module.Error{Message: env.Text("module-failed", "name", "chatroom")}
	}
	name := strings.TrimSpace(params["name"])
	if name == "" {
		return "", &module.Error{Message: env.Text("chat-no-name")}
	}
	room, err := env.Data.ChatRoomByName(name)
	if errors.Is(err, db.ErrNotFound) {
		return "", &module.Error{Message: env.Text("chat-room-unknown", "name", name)}
	}
	if err != nil {
		return "", err
	}
	subject, err := env.Data.Subject(env.User)
	if err != nil {
		return "", err
	}
	if view, _ := chat.Access(subject, room); !view {
		return "", &module.Error{Message: env.Text("chat-no-access")}
	}

	page := ""
	if env.Page != nil && env.Page.Article != nil {
		page = env.Page.Article.FullName()
	}
	return `<div class="w-chatroom" data-room-id="` + strconv.FormatInt(room.ID, 10) +
		`" data-page="` + escape.HTML(page) + `"` + chatHeightStyle(params["height"]) + `></div>`, nil
}

// Without a height the default comes from the stylesheet, so a theme can
// change it. A percentage fills a parent that has a height of its own.
func chatHeightStyle(raw string) string {
	raw = strings.TrimSpace(raw)
	if pct, ok := strings.CutSuffix(raw, "%"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(pct)); err == nil && n > 0 {
			return ` style="height: ` + strconv.Itoa(min(n, 100)) + `%"`
		}
		return ""
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(raw, "px")))
	if err != nil {
		return ""
	}
	return ` style="height: ` + strconv.Itoa(min(max(n, chatMinHeight), chatMaxHeight)) + `px"`
}
