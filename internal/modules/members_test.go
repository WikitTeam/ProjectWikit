package modules

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/listpages"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/roles"
)

type memberData struct {
	module.Data
	all       []db.Member
	role      *roles.Role
	roleErr   error
	lastRole  *int64
	lastAll   bool
	lastUsers bool
	newest    bool
	offset    int
	limit     int
}

func (d *memberData) Members(all bool, roleID *int64, usersOnly, newest bool, offset, limit int) ([]db.Member, error) {
	d.lastAll, d.lastRole, d.lastUsers, d.newest, d.offset, d.limit = all, roleID, usersOnly, newest, offset, limit
	if offset >= len(d.all) {
		return nil, nil
	}
	return d.all[offset:min(offset+limit, len(d.all))], nil
}

func (d *memberData) MemberCount(all bool, roleID *int64, usersOnly bool) (int, error) {
	d.lastAll, d.lastRole, d.lastUsers = all, roleID, usersOnly
	return len(d.all), nil
}

func (d *memberData) RoleByRef(string) (*roles.Role, error) { return d.role, d.roleErr }

func (d *memberData) RenderUser(u db.User) (string, error) {
	return `<span class="printuser">` + u.Username + `</span>`, nil
}

func membersEnv(t *testing.T, data *memberData) module.Env {
	t.Helper()
	env := forumEnv(t)
	env.Data = data
	env.Render = func(source string, _ *page.Context) (string, error) { return source, nil }
	return env
}

func someMembers(n int) []db.Member {
	out := make([]db.Member, n)
	for i := range out {
		out[i] = db.Member{
			User:     db.User{ID: int64(i + 1), Username: "user" + strconv.Itoa(i+1)},
			JoinedAt: time.Unix(int64(1700000000+i), 0),
		}
	}
	return out
}

func TestMembersNumbersRowsAcrossPages(t *testing.T) {
	data := &memberData{all: someMembers(250)}
	env := membersEnv(t, data)
	env.Page = page.NewContext(nil, nil, page.PathParams{{Key: "p", Value: "2"}}, nil)

	got, err := renderMembers(env, nil, "%%index%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if !strings.Contains(got, "\n101\n") {
		t.Errorf("renderMembers(%%%%index%%%%) page 2 = %q, want it to start at 101", got)
	}
	if data.offset != 100 {
		t.Errorf("Members() offset = %d, want %d", data.offset, 100)
	}
}

func TestMembersDefaultsToOneHundredPerPage(t *testing.T) {
	data := &memberData{all: someMembers(150)}
	env := membersEnv(t, data)

	if _, err := renderMembers(env, nil, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if data.limit != 100 {
		t.Errorf("Members() limit = %d, want %d", data.limit, 100)
	}
}

func TestMembersPerPageParam(t *testing.T) {
	data := &memberData{all: someMembers(150)}
	env := membersEnv(t, data)

	if _, err := renderMembers(env, map[string]string{"perpage": "25"}, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if data.limit != 25 {
		t.Errorf("Members() limit = %d, want %d", data.limit, 25)
	}
}

func TestMembersPerPageIsCapped(t *testing.T) {
	data := &memberData{all: someMembers(10)}
	env := membersEnv(t, data)

	if _, err := renderMembers(env, map[string]string{"perpage": "9000"}, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if data.limit != listpages.MaxPerPage {
		t.Errorf("Members() limit = %d, want %d", data.limit, listpages.MaxPerPage)
	}
}

func TestMembersFiltersByRole(t *testing.T) {
	data := &memberData{all: someMembers(3), role: &roles.Role{ID: 42, Slug: "staff"}}
	env := membersEnv(t, data)

	if _, err := renderMembers(env, map[string]string{"role": "staff"}, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if data.lastRole == nil || *data.lastRole != 42 {
		t.Errorf("Members() roleID = %v, want 42", data.lastRole)
	}
}

func TestMembersReportsAnUnknownRole(t *testing.T) {
	data := &memberData{all: someMembers(3), roleErr: db.ErrNotFound}
	env := membersEnv(t, data)

	_, err := renderMembers(env, map[string]string{"role": "nope"}, "%%id%%")
	var moduleErr *module.Error
	if !asModuleError(err, &moduleErr) {
		t.Fatalf("renderMembers() err = %v, want a module error", err)
	}
	if !strings.Contains(moduleErr.Message, "nope") {
		t.Errorf("renderMembers() message = %q, want it to name %q", moduleErr.Message, "nope")
	}
}

func TestMembersRendersTheUserChip(t *testing.T) {
	data := &memberData{all: someMembers(1)}
	env := membersEnv(t, data)

	got, err := renderMembers(env, nil, "%%members%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if want := `<span class="printuser">user1</span>`; !strings.Contains(got, want) {
		t.Errorf("renderMembers(%%%%members%%%%) = %q, want it to contain %q", got, want)
	}
}

func TestMembersTimeIsTheJoinDate(t *testing.T) {
	data := &memberData{all: someMembers(1)}
	env := membersEnv(t, data)

	got, err := renderMembers(env, nil, "%%time%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if want := `data-timestamp="1700000000000"`; !strings.Contains(got, want) {
		t.Errorf("renderMembers(%%%%time%%%%) = %q, want it to contain %q", got, want)
	}
	if want := "data-ago-tip"; !strings.Contains(got, want) {
		t.Errorf("renderMembers(%%%%time%%%%) = %q, want it to contain %q", got, want)
	}
}

func TestMembersOrdersByUserNumber(t *testing.T) {
	data := &memberData{all: someMembers(3)}
	env := membersEnv(t, data)

	got, err := renderMembers(env, nil, "%%id%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if want := "1\n2\n3"; !strings.Contains(got, want) {
		t.Errorf("renderMembers(%%%%id%%%%) = %q, want it to contain %q", got, want)
	}
}

func TestMembersHasNoPagerOnASinglePage(t *testing.T) {
	data := &memberData{all: someMembers(3)}
	env := membersEnv(t, data)

	got, err := renderMembers(env, nil, "%%id%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if strings.Contains(got, `class="pager"`) {
		t.Errorf("renderMembers() = %q, want no pager", got)
	}
}

func TestMembersPagerLinksToTheHostPage(t *testing.T) {
	data := &memberData{all: someMembers(250)}
	env := membersEnv(t, data)
	env.Page = page.NewContext(&db.Article{Category: "_default", Name: "roster"}, nil, nil, nil)

	got, err := renderMembers(env, nil, "%%id%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if want := `href="/roster/p/2"`; !strings.Contains(got, want) {
		t.Errorf("renderMembers() = %q, want it to contain %q", got, want)
	}
}

func TestMembersHeaderAndFooter(t *testing.T) {
	data := &memberData{all: someMembers(2)}
	params := map[string]string{"prependline": "||~ Who||", "appendline": "%%total%% in all"}
	got, err := renderMembers(membersEnv(t, data), params, "||%%name%%||")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if want := "||~ Who||\n||user1||\n||user2||\n2 in all"; !strings.Contains(got, want) {
		t.Errorf("renderMembers() = %q, want it to contain %q", got, want)
	}
}

func TestMembersListsThisSiteByDefault(t *testing.T) {
	data := &memberData{all: someMembers(3)}
	if _, err := renderMembers(membersEnv(t, data), nil, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if data.lastAll {
		t.Errorf("Members() all = true, want false")
	}
}

func TestMembersAllListsTheInstance(t *testing.T) {
	data := &memberData{all: someMembers(3)}
	if _, err := renderMembers(membersEnv(t, data), map[string]string{"all": "true"}, "%%id%%"); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if !data.lastAll {
		t.Errorf("Members() all = false, want true")
	}
}

func TestMembersCountRendersOnlyTheTotal(t *testing.T) {
	data := &memberData{all: someMembers(3)}
	got, err := renderMembers(membersEnv(t, data), map[string]string{"count": "true", "perpage": "1"}, "%%id%%")
	if err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if got != "3" {
		t.Errorf("renderMembers(count) = %q, want %q", got, "3")
	}
	if data.limit != 0 {
		t.Errorf("Members() limit = %d, want no call", data.limit)
	}
}

func TestMembersCountKeepsTheFilters(t *testing.T) {
	data := &memberData{all: someMembers(2), role: &roles.Role{ID: 42, Slug: "staff"}}
	params := map[string]string{"count": "true", "all": "true", "role": "staff"}
	if _, err := renderMembers(membersEnv(t, data), params, ""); err != nil {
		t.Fatalf("renderMembers() err = %v, want nil", err)
	}
	if !data.lastAll {
		t.Errorf("MemberCount() all = false, want true")
	}
	if data.lastRole == nil || *data.lastRole != 42 {
		t.Errorf("MemberCount() roleID = %v, want 42", data.lastRole)
	}
}

func TestMembersUsersParam(t *testing.T) {
	cases := []struct {
		params map[string]string
		want   bool
	}{
		{map[string]string{"all": "true"}, false},
		{map[string]string{"all": "true", "users": "true"}, true},
		{map[string]string{"users": "TRUE", "count": "true"}, true},
	}
	for _, c := range cases {
		data := &memberData{all: someMembers(2)}
		if _, err := renderMembers(membersEnv(t, data), c.params, "%%id%%"); err != nil {
			t.Fatalf("renderMembers(%v) err = %v, want nil", c.params, err)
		}
		if data.lastUsers != c.want {
			t.Errorf("renderMembers(%v) usersOnly = %v, want %v", c.params, data.lastUsers, c.want)
		}
	}
}

func TestMembersOrderParam(t *testing.T) {
	cases := map[string]bool{"": false, "newest": true, "NEWEST": true, "oldest": false}
	for order, want := range cases {
		data := &memberData{all: someMembers(2)}
		if _, err := renderMembers(membersEnv(t, data), map[string]string{"order": order}, "%%id%%"); err != nil {
			t.Fatalf("renderMembers(order=%q) err = %v, want nil", order, err)
		}
		if data.newest != want {
			t.Errorf("renderMembers(order=%q) newest = %v, want %v", order, data.newest, want)
		}
	}
}
