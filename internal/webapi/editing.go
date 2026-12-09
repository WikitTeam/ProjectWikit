package webapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/auth"
	"github.com/WikitTeam/ProjectWikit/internal/csrf"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const tailEditing = "editing"

// An editor pings about once a minute, so one that missed two pings has been
// closed without saying so.
const editingTTL = 150 * time.Second

type editPresence struct {
	mu    sync.Mutex
	pages map[int64]map[int64]*editSession
}

type editSession struct {
	userID  int64
	since   time.Time
	seen    time.Time
	changed bool
}

func newEditPresence() *editPresence {
	return &editPresence{pages: map[int64]map[int64]*editSession{}}
}

func (p *editPresence) touch(articleID, userID int64, changed bool, now time.Time) []editSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	editors := p.pages[articleID]
	if editors == nil {
		editors = map[int64]*editSession{}
		p.pages[articleID] = editors
	}
	if one := editors[userID]; one != nil {
		one.seen, one.changed = now, changed
	} else {
		editors[userID] = &editSession{userID: userID, since: now, seen: now, changed: changed}
	}
	return p.othersLocked(articleID, userID, now)
}

func (p *editPresence) others(articleID, userID int64, now time.Time) []editSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.othersLocked(articleID, userID, now)
}

func (p *editPresence) othersLocked(articleID, userID int64, now time.Time) []editSession {
	editors := p.pages[articleID]
	var others []editSession
	for id, one := range editors {
		if now.Sub(one.seen) > editingTTL {
			delete(editors, id)
			continue
		}
		if id != userID {
			others = append(others, *one)
		}
	}
	sort.Slice(others, func(i, j int) bool { return others[i].since.Before(others[j].since) })
	return others
}

func (p *editPresence) leave(articleID, userID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pages[articleID], userID)
	if len(p.pages[articleID]) == 0 {
		delete(p.pages, articleID)
	}
}

func (h *Articles) editing(r *http.Request, loc *i18n.Localizer, name string) (string, int, error) {
	current := site.FromContext(r.Context())
	if current == nil || (r.Method != http.MethodGet && csrf.Verify(r, []string{current.Domain}) != nil) {
		body, status := csrfRefusal(r, loc)
		return body, status, nil
	}
	user := auth.FromContext(r.Context())
	if user == nil {
		return field("error", loc.T("api-forbidden")), http.StatusForbidden, nil
	}
	article, err := h.article(r, name)
	if err != nil {
		return "", 0, err
	}
	if r.Method == http.MethodDelete {
		h.presence.leave(article.ID, user.ID)
		return "{}", http.StatusOK, nil
	}
	var others []editSession
	if r.Method == http.MethodGet {
		others = h.presence.others(article.ID, user.ID, time.Now())
	} else {
		var body struct {
			Changed bool `json:"changed"`
		}
		if raw, err := readBody(r); err == nil {
			_ = json.Unmarshal(raw, &body)
		}
		others = h.presence.touch(article.ID, user.ID, body.Changed, time.Now())
	}
	ids := make([]int64, 0, len(others))
	for _, one := range others {
		ids = append(ids, one.userID)
	}
	ctx := r.Context()
	users, err := h.deps.DB.UsersByIDs(ctx, ids)
	if err != nil {
		return "", 0, err
	}
	userRoles, err := h.deps.DB.RolesByUsers(ctx, siteID(ctx), ids)
	if err != nil {
		return "", 0, err
	}
	byID := make(map[int64]*db.User, len(users))
	for i := range users {
		byID[users[i].ID] = &users[i]
	}
	list := make(wikijson.Array, 0, len(others))
	for _, one := range others {
		who := byID[one.userID]
		if who == nil {
			continue
		}
		list = append(list, wikijson.Object{
			{Key: "user", Value: pageconfig.SignedInUserJSON(who, userRoles[who.ID], true, false).Object()},
			{Key: "since", Value: one.since.Unix()},
			{Key: "changed", Value: one.changed},
		})
	}
	out, err := wikijson.Marshal(wikijson.Object{{Key: "editors", Value: list}})
	return out, http.StatusOK, err
}
