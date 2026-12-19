package pageconfig

import (
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/printuser"
	"github.com/WikitTeam/ProjectWikit/internal/roles"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const (
	typeAnonymous = "anonymous"
	typeSystem    = "system"
)

type UserJSON struct {
	Type       string
	ID         any
	Name       any
	Username   any
	URLName    any
	IsActive   bool
	Avatar     any
	ShowAvatar bool
	Admin      bool
	Staff      bool
	Editor     any
	Roles      any
}

func (u UserJSON) Object() wikijson.Object {
	return wikijson.Object{
		{Key: "type", Value: u.Type},
		{Key: "id", Value: u.ID},
		{Key: "name", Value: u.Name},
		{Key: "username", Value: u.Username},
		{Key: "urlName", Value: u.URLName},
		{Key: "isActive", Value: u.IsActive},
		{Key: "avatar", Value: u.Avatar},
		{Key: "showAvatar", Value: u.ShowAvatar},
		{Key: "admin", Value: u.Admin},
		{Key: "staff", Value: u.Staff},
		{Key: "editor", Value: u.Editor},
		{Key: "roles", Value: u.Roles},
	}
}

func (u UserJSON) JSON() (string, error) { return wikijson.Marshal(u.Object()) }

func SystemUserJSON() UserJSON {
	return UserJSON{Type: typeSystem, IsActive: true, Editor: false}
}

func AnonymousUserJSON(loc *i18n.Localizer, showAvatar bool) UserJSON {
	return UserJSON{
		Type:       typeAnonymous,
		Name:       loc.T("user-anonymous"),
		IsActive:   true,
		ShowAvatar: showAvatar,
		Editor:     false,
	}
}

func SignedInUserJSON(u *db.User, userRoles []roles.Role, showAvatar, editor bool) UserJSON {
	out := UserJSON{
		Type:       u.Type,
		ID:         u.ID,
		Name:       u.DisplayLabel(),
		Username:   u.Username,
		URLName:    u.URLName(),
		IsActive:   u.IsActive,
		ShowAvatar: showAvatar,
		Admin:      u.IsSuperuser,
		Staff:      IsStaff(u, userRoles),
		Editor:     editor,
		Roles:      visualSlugs(userRoles),
	}
	if u.Avatar != "" {
		out.Avatar = "/local--files/" + u.Avatar
	}
	if u.Deleted() {
		out.Type, out.Avatar = db.UserTypeDeleted, printuser.DeletedAvatar
		out.Roles, out.Staff, out.Admin = []string{}, false, false
	}
	return out
}

// The superuser flag is deliberately not per-site. It belongs to whoever runs
// the server, and every other way into the admin belongs to one site.
func IsStaff(u *db.User, userRoles []roles.Role) bool {
	if u.IsSuperuser {
		return true
	}
	for _, role := range userRoles {
		if role.IsStaff {
			return true
		}
	}
	return false
}

func visualSlugs(userRoles []roles.Role) []string {
	out := []string{}
	for _, role := range userRoles {
		if role.IsVisual() {
			out = append(out, role.Slug)
		}
	}
	return out
}

type LoginStatus struct {
	User              *db.User
	Roles             []roles.Role
	CanEditArticles   bool
	NotificationCount int
	Unread            db.Unread
	SiteSuperuser     bool
	SignupClosed      bool
	Sanctions         []db.MemberSanction
}

func (l LoginStatus) JSON(loc *i18n.Localizer) (string, error) {
	user := AnonymousUserJSON(loc, true)
	if l.User != nil {
		user = SignedInUserJSON(l.User, l.Roles, true, l.CanEditArticles)
		user.Staff = user.Staff || l.SiteSuperuser
	}
	out := wikijson.Object{
		{Key: "user", Value: user.Object()},
		{Key: "notificationCount", Value: l.NotificationCount},
	}
	if l.Unread.Total() > 0 {
		out = append(out, wikijson.Field{Key: "unread", Value: wikijson.Object{
			{Key: "notices", Value: l.Unread.Notices},
			{Key: "comments", Value: l.Unread.Comments},
			{Key: "messages", Value: l.Unread.Messages},
		}})
	}
	if l.SignupClosed {
		out = append(out, wikijson.Field{Key: "signupClosed", Value: true})
	}
	if len(l.Sanctions) > 0 {
		list := make(wikijson.Array, 0, len(l.Sanctions))
		for _, one := range l.Sanctions {
			var until any
			if one.Until != nil {
				until = one.Until.UTC().Format(time.RFC3339)
			}
			list = append(list, wikijson.Object{
				{Key: "kind", Value: one.Kind},
				{Key: "until", Value: until},
				{Key: "reason", Value: one.Reason},
				{Key: "setAt", Value: one.SetAt.UTC().Format(time.RFC3339)},
			})
		}
		out = append(out, wikijson.Field{Key: "sanctions", Value: list})
	}
	return wikijson.Marshal(out)
}
