package repo

import (
	"slices"
	"sync"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
)

// A hub page showing the busiest wikis is read far more often than the figures
// move, and each read counts through every wiki's history.
const wikisFresh = time.Minute

type wikisEntry struct {
	at    time.Time
	wikis []db.Wiki
}

var wikisCache = struct {
	sync.Mutex
	byPeriod map[time.Duration]wikisEntry
}{byPeriod: map[time.Duration]wikisEntry{}}

func since(period time.Duration) *time.Time {
	if period <= 0 {
		return nil
	}
	at := time.Now().Add(-period)
	return &at
}

func (m moduleData) Wikis(period time.Duration) ([]db.Wiki, error) {
	wikisCache.Lock()
	entry, ok := wikisCache.byPeriod[period]
	wikisCache.Unlock()
	if ok && time.Since(entry.at) < wikisFresh {
		return slices.Clone(entry.wikis), nil
	}
	wikis, err := m.repo.db.Wikis(m.repo.ctx, since(period))
	if err != nil {
		return nil, err
	}
	wikisCache.Lock()
	wikisCache.byPeriod[period] = wikisEntry{at: time.Now(), wikis: wikis}
	wikisCache.Unlock()
	return slices.Clone(wikis), nil
}

func (m moduleData) UserCount(period time.Duration) (int, error) {
	return m.repo.db.UserCount(m.repo.ctx, since(period))
}

func (m moduleData) AccountCount() (int, error) { return m.repo.db.AccountCount(m.repo.ctx) }

func (m moduleData) WikiMemberCount(sites []int64) (int, error) {
	return m.repo.db.WikiMemberCount(m.repo.ctx, sites)
}

func (m moduleData) Sites() ([]db.Site, error) { return m.repo.db.Sites(m.repo.ctx) }

func (m moduleData) sitesNamed(ids []int64) ([]db.Site, error) {
	all, err := m.repo.db.Sites(m.repo.ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(s db.Site) bool { return !slices.Contains(ids, s.ID) }), nil
}

// Each wiki hides what its own rules keep from this reader, so one list across
// wikis never shows a page or post the wiki itself would not.
func (m moduleData) InstanceChanges(sites []int64, types []string, period time.Duration, limit int) ([]db.SiteChange, error) {
	on, err := m.sitesNamed(sites)
	if err != nil || len(on) == 0 {
		return nil, err
	}
	filter := db.SiteChangeFilter{AllSites: true, Types: types, From: since(period), HiddenBySite: map[int64][]string{}}
	for i := range on {
		filter.Sites = append(filter.Sites, on[i].ID)
		if filter.HiddenBySite[on[i].ID], err = HiddenCategoriesOn(m.repo.ctx, m.repo.db, &on[i], m.repo.opts.User); err != nil {
			return nil, err
		}
	}
	return m.repo.db.SiteChanges(m.repo.ctx, filter, 0, limit)
}

func (m moduleData) InstancePosts(sites []int64, period time.Duration, limit int) ([]db.SitePost, error) {
	on, err := m.sitesNamed(sites)
	if err != nil || len(on) == 0 {
		return nil, err
	}
	categories, comments, err := ReadablePosts(m.repo.ctx, m.repo.db, on, m.repo.opts.User)
	if err != nil {
		return nil, err
	}
	return m.repo.db.SitePosts(m.repo.ctx, categories, comments, since(period), limit)
}
