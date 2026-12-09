// Package chat decides who may read and write in a chat room.
package chat

import (
	"regexp"
	"slices"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
)

const MaxLength = 1000

// A busy room can be open in many tabs at once, far more than one person's
// inbox, but the cap still keeps a single room from holding the server hostage.
const MaxListeners = 2000

func Access(s perms.Subject, room *db.ChatRoom) (view, speak bool) {
	if s.Superuser {
		return true, !s.Anonymous
	}
	for _, role := range s.Roles {
		for _, granted := range room.Roles {
			if granted.RoleID != role.ID {
				continue
			}
			view = true
			if granted.MaySpeak {
				speak = true
			}
		}
	}
	if s.Anonymous || s.Unverified || slices.Contains(s.Sanctions, perms.SanctionBan) || slices.Contains(s.Sanctions, perms.SanctionMute) {
		speak = false
	}
	return view, view && speak
}

// An address like a@b is not a mention, so the @ has to start a word.
var mention = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])@([\p{L}\p{N}_.-]+)`)

const maxMentions = 10

func Mentions(body string) []string {
	var out []string
	for _, m := range mention.FindAllStringSubmatch(body, -1) {
		name := strings.ToLower(strings.TrimRight(m[1], "."))
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
		if len(out) == maxMentions {
			break
		}
	}
	return out
}
