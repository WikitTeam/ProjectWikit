package repo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
)

const (
	slugEveryone   = "everyone"
	slugRegistered = "registered"
)

// Perms assembles what internal/perms needs out of the database.
type Perms struct {
	ctx  context.Context
	db   *db.DB
	site *db.Site
}

func NewPerms(ctx context.Context, d *db.DB) *Perms {
	return &Perms{ctx: ctx, db: d, site: site.FromContext(ctx)}
}

// NewPermsOn answers for a site the request is not on, which is what an include
// naming another wiki has to ask before it may read there.
func NewPermsOn(ctx context.Context, d *db.DB, s *db.Site) *Perms {
	return &Perms{ctx: ctx, db: d, site: s}
}

func (p *Perms) siteID() int64 {
	if p.site == nil {
		return 0
	}
	return p.site.ID
}

// Subject collects the roles one visitor carries. A nil user is the anonymous
// visitor, who still holds the default role.
func (p *Perms) Subject(u *db.User, now time.Time) (perms.Subject, error) {
	slugs := []string{slugEveryone}
	if u != nil {
		slugs = append(slugs, slugRegistered)
	}
	bySlug, err := p.db.RoleIDsBySlug(p.ctx, p.siteID(), slugs)
	if err != nil {
		return perms.Subject{}, err
	}

	var ids []int64
	if id, ok := bySlug[slugEveryone]; ok {
		ids = append(ids, id)
	}
	if u != nil {
		if id, ok := bySlug[slugRegistered]; ok {
			ids = append(ids, id)
		}
		own, err := p.db.RoleIDsForUser(p.ctx, p.siteID(), u.ID)
		if err != nil {
			return perms.Subject{}, err
		}
		ids = append(ids, own...)
	}

	roles, err := p.db.RolePermissions(p.ctx, ids)
	if err != nil {
		return perms.Subject{}, err
	}

	subject := perms.Subject{Anonymous: u == nil, Roles: roles}
	if u != nil {
		subject.Active = u.ActiveAt(now)
		subject.ForumActive = u.ForumActiveAt(now)
		subject.Superuser = u.IsSuperuser
		if !subject.Superuser {
			if subject.Superuser, err = p.db.IsSiteSuperuser(p.ctx, p.siteID(), u.ID); err != nil {
				return perms.Subject{}, err
			}
		}
		subject.Unverified = unverified(p.site, u)
		if !subject.Superuser && p.siteID() != 0 {
			kinds, err := p.db.ActiveSanctions(p.ctx, p.siteID(), u.ID, now)
			if err != nil {
				return perms.Subject{}, err
			}
			for _, kind := range kinds {
				subject.Sanctions = append(subject.Sanctions, perms.Sanction(kind))
			}
		}
	}
	return subject, nil
}

func (p *Perms) Holders(need string, now time.Time) ([]int64, error) {
	staff, err := p.db.SiteStaff(p.ctx, p.siteID())
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range staff {
		u, err := p.db.UserByID(p.ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		subject, err := p.Subject(u, now)
		if err != nil {
			return nil, err
		}
		if perms.Resolve(subject, nil).Has(need) {
			out = append(out, id)
		}
	}
	return out, nil
}

var reviewPermissions = []string{perms.ViewUserTickets, perms.ReviewMembershipApplications, perms.ViewUserReports}

func ReviewsTickets(ctx context.Context, d *db.DB, u *db.User, now time.Time) (bool, error) {
	if u.IsSuperuser {
		return u.ActiveAt(now), nil
	}
	staffSites, err := d.StaffSitesOf(ctx, u.ID)
	if err != nil || len(staffSites) == 0 {
		return false, err
	}
	sites, err := d.Sites(ctx)
	if err != nil {
		return false, err
	}
	for i := range sites {
		if !slices.Contains(staffSites, sites[i].ID) {
			continue
		}
		subject, err := NewPermsOn(ctx, d, &sites[i]).Subject(u, now)
		if err != nil {
			return false, err
		}
		granted := perms.Resolve(subject, nil)
		if slices.ContainsFunc(reviewPermissions, granted.Has) {
			return true, nil
		}
	}
	return false, nil
}

func unverified(current *db.Site, u *db.User) bool {
	if current == nil || u.EmailVerifiedAt != nil {
		return false
	}
	return current.EmailPolicy == db.EmailRequired
}

// Article is the object side for a page that exists. Its category is the only
// step taken before the page's own overrides.
func (p *Perms) Article(a *db.Article, u *db.User) (*perms.Object, error) {
	overrides, err := p.db.CategoryOverrides(p.ctx, p.siteID(), a.Category)
	if err != nil {
		return nil, err
	}
	object := &perms.Object{Overrides: overrides, Locked: a.Locked}
	if u != nil {
		author, err := p.db.ArticleHasAuthor(p.ctx, a.ID, u.ID)
		if err != nil {
			return nil, err
		}
		object.Author = author
	}
	if object.Author {
		object.AuthorGrants, err = p.db.CategoryAuthorGrants(p.ctx, p.siteID(), a.Category)
		if err != nil {
			return nil, err
		}
	}
	return object, nil
}

// Category is the object side for a page that does not exist. A category with
// no row of its own answers the same as no object at all.
func (p *Perms) Category(name string) (*perms.Object, error) {
	overrides, err := p.db.CategoryOverrides(p.ctx, p.siteID(), name)
	if err != nil {
		return nil, err
	}
	return &perms.Object{Overrides: overrides}, nil
}

func (p *Perms) ViewsCategory(subject perms.Subject, category string) (bool, error) {
	object, err := p.Category(category)
	if err != nil {
		return false, err
	}
	return perms.Resolve(subject, object).Has(perms.ViewArticles), nil
}

func (p *Perms) ViewsPage(u *db.User, fullName string) (bool, error) {
	subject, err := p.Subject(u, time.Now())
	if err != nil {
		return false, err
	}
	category, _ := wikidot.Split(strings.ToLower(fullName))
	return p.ViewsCategory(subject, category)
}

func (p *Perms) ForumSection(s *db.ForumSection) *perms.Object {
	return &perms.Object{Kind: perms.KindForumSection, Overrides: s.Overrides}
}

// A comment thread reads its overrides through the category of the page it is
// under, and a thread of its own through its forum section.
func (p *Perms) ForumThread(t *db.ForumThread, u *db.User) (*perms.Object, error) {
	object := &perms.Object{Kind: perms.KindForumThread, Locked: t.IsLocked}
	if t.ArticleID == nil && t.CategoryID != nil {
		category, err := p.db.ForumCategory(p.ctx, p.siteID(), *t.CategoryID)
		if err != nil {
			return nil, err
		}
		found, err := p.db.ForumSectionOverrides(p.ctx, p.siteID(), []int64{category.SectionID})
		if err != nil {
			return nil, err
		}
		object.Overrides = found[category.SectionID]
	}
	if t.ArticleID != nil {
		article, err := p.db.ArticleByID(p.ctx, p.siteID(), *t.ArticleID)
		if err != nil {
			return nil, err
		}
		overrides, err := p.db.CategoryOverrides(p.ctx, p.siteID(), article.Category)
		if err != nil {
			return nil, err
		}
		object.Overrides = overrides
	}
	if u != nil && t.AuthorID != nil {
		object.Author = *t.AuthorID == u.ID
	}
	return object, nil
}

func (p *Perms) ForumPost(post *db.ForumThreadPost, thread *perms.Object, u *db.User) *perms.Object {
	object := &perms.Object{Kind: perms.KindForumPost, Thread: thread}
	if thread != nil {
		object.Overrides = thread.Overrides
	}
	if u != nil && post.AuthorID != nil {
		object.Author = *post.AuthorID == u.ID
	}
	return object
}

// A request that carries no site resolves no roles, which leaves a caller that
// forgot one with nothing rather than with another site's rows.
func ctxSiteID(ctx context.Context) int64 {
	if current := site.FromContext(ctx); current != nil {
		return current.ID
	}
	return 0
}

func ReadablePosts(ctx context.Context, d *db.DB, sites []db.Site, viewer *db.User) (categoryIDs, commentSites []int64, err error) {
	now := time.Now()
	for i := range sites {
		one := &sites[i]
		resolver := NewPermsOn(ctx, d, one)
		subject, err := resolver.Subject(viewer, now)
		if err != nil {
			return nil, nil, err
		}
		sections, err := d.ForumSections(ctx, one.ID)
		if err != nil {
			return nil, nil, err
		}
		readable := map[int64]bool{}
		for i := range sections {
			granted := perms.Resolve(subject, resolver.ForumSection(&sections[i]))
			readable[sections[i].ID] = granted.Has(perms.ViewForumThreads) && granted.Has(perms.ViewForumPosts)
		}
		sitewide := perms.Resolve(subject, nil).Has(perms.ViewForumCategories)
		categories, err := d.ForumCategories(ctx, one.ID)
		if err != nil {
			return nil, nil, err
		}
		comments := false
		for _, c := range categories {
			if c.IsForComments {
				comments = comments || sitewide
				continue
			}
			if readable[c.SectionID] {
				categoryIDs = append(categoryIDs, c.ID)
			}
		}
		if comments {
			commentSites = append(commentSites, one.ID)
		}
	}
	return categoryIDs, commentSites, nil
}
