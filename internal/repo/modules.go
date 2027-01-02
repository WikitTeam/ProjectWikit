package repo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/form"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/printuser"
	"github.com/WikitTeam/ProjectWikit/internal/quiz"
	"github.com/WikitTeam/ProjectWikit/internal/roles"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

type moduleData struct{ repo *Repository }

func (m moduleData) TagCategory(slug string) (db.TagCategory, error) {
	return m.repo.db.TagCategoryBySlug(m.repo.ctx, m.repo.siteID(), slug)
}

func (m moduleData) TagArticles(categorySlug, name string, hidden []string) ([]db.Article, error) {
	return m.repo.db.ArticlesByTag(m.repo.ctx, m.repo.siteID(), categorySlug, name, hidden)
}

func (m moduleData) HiddenCategories(user *db.User) ([]string, error) {
	return HiddenCategories(m.repo.ctx, m.repo.db, user)
}

func HiddenCategories(ctx context.Context, d *db.DB, user *db.User) ([]string, error) {
	return HiddenCategoriesOn(ctx, d, site.FromContext(ctx), user)
}

func HiddenCategoriesOn(ctx context.Context, d *db.DB, s *db.Site, user *db.User) ([]string, error) {
	var siteID int64
	if s != nil {
		siteID = s.ID
	}
	names, err := d.CategoryNames(ctx, siteID)
	if err != nil {
		return nil, err
	}
	resolver := NewPermsOn(ctx, d, s)
	subject, err := resolver.Subject(user, time.Now())
	if err != nil {
		return nil, err
	}

	var hidden []string
	for _, name := range names {
		object, err := resolver.Category(name)
		if err != nil {
			return nil, err
		}
		if !perms.Resolve(subject, object).Has(perms.ViewArticles) {
			hidden = append(hidden, name)
		}
	}
	return hidden, nil
}

func Hides(hidden []string, category string) bool {
	return slices.ContainsFunc(hidden, func(name string) bool { return strings.EqualFold(name, category) })
}

func (m moduleData) TagIDsByName(categorySlug, name string) ([]int64, error) {
	return m.repo.db.TagIDsByName(m.repo.ctx, m.repo.siteID(), categorySlug, name)
}

func (m moduleData) ArticleTagIDs(articleID int64) ([]int64, error) {
	return m.repo.db.ArticleTagIDs(m.repo.ctx, articleID)
}

func (m moduleData) ArticleByRef(ref string) (*db.Article, error) {
	return m.repo.db.ArticleByName(m.repo.ctx, m.repo.siteID(), ref)
}

func (m moduleData) MaxNumberedName(category string) (int64, error) {
	return m.repo.db.MaxNumberedName(m.repo.ctx, m.repo.siteID(), category)
}

func (m moduleData) ForumThreadsInCategories(categoryIDs []int64, offset, limit int) ([]db.ForumThread, error) {
	return m.repo.db.ForumThreadsInCategories(m.repo.ctx, categoryIDs, offset, limit)
}

func (m moduleData) ForumFirstPosts(threadIDs []int64) (map[int64]db.ForumThreadPost, error) {
	return m.repo.db.ForumFirstPosts(m.repo.ctx, threadIDs)
}

func (m moduleData) ForumThreadPostCounts(threadIDs []int64) (map[int64]int, error) {
	return m.repo.db.ForumThreadPostCounts(m.repo.ctx, threadIDs)
}

func (m moduleData) LatestSource(articleID int64) (string, error) {
	return m.repo.db.LatestSource(m.repo.ctx, articleID)
}

func (m moduleData) CategoryForm(category string) (*form.Definition, error) {
	return m.repo.forms.CategoryForm(category)
}

func (m moduleData) UserByUsername(name string) (*db.User, error) {
	return m.repo.db.UserByUsername(m.repo.ctx, name)
}

func (m moduleData) UserByWikidotName(name string) (*db.User, error) {
	return m.repo.db.UserByWikidotName(m.repo.ctx, name)
}

func (m moduleData) SiteRatingMode() (string, error) {
	if m.repo.opts.Site == nil {
		return "", db.ErrNotFound
	}
	return m.repo.db.SiteRatingMode(m.repo.ctx, m.repo.opts.Site.ID)
}

func (m moduleData) CategoryRatingMode(category string) (string, error) {
	return m.repo.db.CategoryRatingMode(m.repo.ctx, m.repo.siteID(), category)
}

func (m moduleData) VoteStats(articleID int64) (db.VoteStats, error) {
	return m.repo.db.VoteStats(m.repo.ctx, articleID)
}

func (m moduleData) HasVoted(articleID int64, userID *int64) (bool, error) {
	return m.repo.db.HasVoted(m.repo.ctx, articleID, userID)
}

// The filter is stamped here rather than where a module builds it, so no
// module can ask for another site's pages by leaving the field alone.
func (m moduleData) ListArticles(f db.ListFilter, offset int, limit *int) ([]db.Article, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.ListArticles(m.repo.ctx, f, offset, limit)
}

func (m moduleData) CountArticles(f db.ListFilter, offset int, limit *int) (int, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.CountArticles(m.repo.ctx, f, offset, limit)
}

func (m moduleData) ArticleByID(id int64) (*db.Article, error) {
	return m.repo.db.ArticleByID(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ArticleAuthors(articleID int64) ([]db.User, error) {
	return m.repo.db.ArticleAuthors(m.repo.ctx, articleID)
}

func (m moduleData) ArticleFiles(articleID int64) ([]db.ArticleFileEntry, error) {
	return m.repo.db.ArticleFiles(m.repo.ctx, articleID)
}

func (m moduleData) CommentInfo(articleID int64) (db.CommentInfo, error) {
	return m.repo.db.CommentInfo(m.repo.ctx, articleID)
}

func (m moduleData) CommentThreadFor(articleID int64) (int64, error) {
	return m.repo.db.CommentThreadFor(m.repo.ctx, m.repo.siteID(), articleID)
}

func (m moduleData) TagCloud(limit *int) ([]db.CloudTag, error) {
	return m.repo.db.TagCloud(m.repo.ctx, m.repo.siteID(), limit)
}

func (m moduleData) WantedLinks(f db.WantedFilter, offset, limit int) ([]db.WantedLink, error) {
	return m.repo.db.WantedLinks(m.repo.ctx, f, offset, limit)
}

func (m moduleData) WantedLinkCount(f db.WantedFilter) (int, error) {
	return m.repo.db.WantedLinkCount(m.repo.ctx, f)
}

func (m moduleData) RenderUser(u db.User) (string, error) {
	return m.repo.renderUser(&u, printuser.Options{Avatar: true, Hover: true})
}

func (m moduleData) RenderUserByID(id *int64) (string, error) {
	if id == nil {
		return m.repo.users.System(printuser.Options{Hover: true}), nil
	}
	user, err := m.repo.db.UserByID(m.repo.ctx, *id)
	if err != nil {
		return "", err
	}
	return m.repo.renderUser(user, printuser.Options{Avatar: true, Hover: true})
}

func (m moduleData) ForumSections() ([]db.ForumSection, error) {
	return m.repo.db.ForumSections(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) ForumSection(id int64) (*db.ForumSection, error) {
	return m.repo.db.ForumSection(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ForumCategories() ([]db.ForumCategory, error) {
	return m.repo.db.ForumCategories(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) ForumCategoryCounts(categoryID int64) (db.ForumCounts, error) {
	return m.repo.db.ForumCategoryCounts(m.repo.ctx, categoryID)
}

func (m moduleData) ForumCommentCounts() (db.ForumCounts, error) {
	return m.repo.db.ForumCommentCounts(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) ForumCategoryLastPost(categoryID int64) (*db.ForumLastPost, error) {
	return m.repo.db.ForumCategoryLastPost(m.repo.ctx, categoryID)
}

func (m moduleData) ForumCommentLastPost() (*db.ForumLastPost, error) {
	return m.repo.db.ForumCommentLastPost(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) Subject(user *db.User) (perms.Subject, error) {
	return NewPerms(m.repo.ctx, m.repo.db).Subject(user, time.Now())
}

func (m moduleData) ForumSectionObject(s *db.ForumSection) *perms.Object {
	return NewPerms(m.repo.ctx, m.repo.db).ForumSection(s)
}

func (m moduleData) ForumCategory(id int64) (*db.ForumCategory, error) {
	return m.repo.db.ForumCategory(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ForumThreads(categoryID int64, sort db.ForumThreadSort, offset, limit int) ([]db.ForumThread, error) {
	return m.repo.db.ForumThreads(m.repo.ctx, categoryID, sort, offset, limit)
}

func (m moduleData) ForumCommentThreads(sort db.ForumThreadSort, offset, limit int) ([]db.ForumThread, error) {
	return m.repo.db.ForumCommentThreads(m.repo.ctx, m.repo.siteID(), sort, offset, limit)
}

func (m moduleData) ForumThreadPostCount(threadID int64) (int, error) {
	return m.repo.db.ForumThreadPostCount(m.repo.ctx, threadID)
}

func (m moduleData) ForumThreadLastPost(threadID int64, count int) (*db.ForumPost, error) {
	return m.repo.db.ForumThreadLastPost(m.repo.ctx, threadID, count)
}

func (m moduleData) ForumThread(id int64) (*db.ForumThread, error) {
	return m.repo.db.ForumThread(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ForumRootPostCount(threadID int64) (int, error) {
	return m.repo.db.ForumRootPostCount(m.repo.ctx, threadID)
}

func (m moduleData) ForumRootPosts(threadID int64, offset, limit int) ([]db.ForumThreadPost, error) {
	return m.repo.db.ForumRootPosts(m.repo.ctx, threadID, offset, limit)
}

func (m moduleData) ForumRootPostIDs(threadID int64) ([]int64, error) {
	return m.repo.db.ForumRootPostIDs(m.repo.ctx, threadID)
}

func (m moduleData) ForumPostReplies(postID int64) ([]db.ForumThreadPost, error) {
	return m.repo.db.ForumPostReplies(m.repo.ctx, postID)
}

func (m moduleData) ForumPost(id int64) (*db.ForumThreadPost, error) {
	return m.repo.db.ForumPost(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ForumPostContents(postIDs []int64) (map[int64]db.ForumPostContent, error) {
	return m.repo.db.ForumPostContents(m.repo.ctx, postIDs)
}

func (m moduleData) RecentPostCount(categoryIDs []int64, comments bool) (int, error) {
	return m.repo.db.RecentPostCount(m.repo.ctx, m.repo.siteID(), categoryIDs, comments)
}

func (m moduleData) RecentPosts(categoryIDs []int64, comments bool, offset, limit int) ([]db.RecentPost, error) {
	return m.repo.db.RecentPosts(m.repo.ctx, m.repo.siteID(), categoryIDs, comments, offset, limit)
}

func (m moduleData) UsernamesLower() (map[string]bool, error) {
	return m.repo.db.UsernamesLower(m.repo.ctx)
}

func (m moduleData) VoteByUser(articleID int64, userID *int64) (float64, bool, error) {
	return m.repo.db.VoteByUser(m.repo.ctx, articleID, userID)
}

func (m moduleData) UserByID(id int64) (*db.User, error) {
	return m.repo.db.UserByID(m.repo.ctx, id)
}

func (m moduleData) ArticleHasAuthor(articleID, userID int64) (bool, error) {
	return m.repo.db.ArticleHasAuthor(m.repo.ctx, articleID, userID)
}

func (m moduleData) RolesByUser(id int64) ([]roles.Role, error) {
	return m.repo.db.RolesByUser(m.repo.ctx, m.repo.siteID(), id)
}

func (m moduleData) ForumThreadObject(t *db.ForumThread, u *db.User) (*perms.Object, error) {
	return NewPerms(m.repo.ctx, m.repo.db).ForumThread(t, u)
}

func (m moduleData) ForumPostObject(p *db.ForumThreadPost, thread *perms.Object, u *db.User) *perms.Object {
	return NewPerms(m.repo.ctx, m.repo.db).ForumPost(p, thread, u)
}

func (m moduleData) ArticleVotes(articleID int64) ([]db.ArticleVote, error) {
	return m.repo.db.ArticleVotes(m.repo.ctx, articleID)
}

func (m moduleData) ReplaceVote(articleID, userID int64, rate *float64, roleID *int64) (*db.Vote, error) {
	return m.repo.db.ReplaceVote(m.repo.ctx, articleID, userID, rate, roleID, time.Now().UTC())
}

func (m moduleData) VoteGroupRole(userID *int64) (*int64, error) {
	return m.repo.db.VoteGroupRole(m.repo.ctx, m.repo.siteID(), userID)
}

func (m moduleData) SeenAddress(user *db.User) error {
	if user == nil {
		return nil
	}
	return m.repo.db.SeenAddress(m.repo.ctx, user.ID, m.repo.opts.ClientIP, time.Now().UTC())
}

func (m moduleData) ArticleObject(article *db.Article, viewer *db.User) (*perms.Object, error) {
	return NewPerms(m.repo.ctx, m.repo.db).Article(article, viewer)
}

func (m moduleData) UserJSON(u *db.User) (wikijson.Object, error) {
	return UserJSON(m.repo.ctx, m.repo.db, u)
}

func UserJSON(ctx context.Context, d *db.DB, u *db.User) (wikijson.Object, error) {
	if u == nil {
		return pageconfig.SystemUserJSON().Object(), nil
	}
	userRoles, err := d.RolesByUser(ctx, ctxSiteID(ctx), u.ID)
	if err != nil {
		return nil, err
	}
	subject, err := NewPerms(ctx, d).Subject(u, time.Now())
	if err != nil {
		return nil, err
	}
	editor := perms.Resolve(subject, nil).Has(perms.EditArticles)
	return pageconfig.SignedInUserJSON(u, userRoles, true, editor).Object(), nil
}

func (m moduleData) SearchArticles(f db.SearchFilter, offset, limit int) ([]db.SearchHit, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.SearchArticles(m.repo.ctx, f, offset, limit)
}

func (m moduleData) SearchCount(f db.SearchFilter) (int, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.SearchCount(m.repo.ctx, f)
}

func (m moduleData) TagIDsByFullName(category, name string) ([]int64, error) {
	return m.repo.db.TagIDsByFullName(m.repo.ctx, m.repo.siteID(), category, name)
}

func (m moduleData) AuthorsOfArticles(ids []int64) (map[int64][]db.User, error) {
	return m.repo.db.AuthorsOfArticles(m.repo.ctx, ids)
}

func (m moduleData) VoteStatsOfArticles(ids []int64) (map[int64]db.VoteStats, error) {
	return m.repo.db.VoteStatsOfArticles(m.repo.ctx, ids)
}

func (m moduleData) CommentCountsOfArticles(ids []int64) (map[int64]int, error) {
	return m.repo.db.CommentCountsOfArticles(m.repo.ctx, ids)
}

func (m moduleData) TagsOfArticles(ids []int64) (map[int64][]db.ArticleTag, error) {
	return m.repo.db.TagsOfArticles(m.repo.ctx, ids)
}

func (m moduleData) UserByDisplayName(name string) (*db.User, error) {
	return m.repo.db.UserByDisplayName(m.repo.ctx, name)
}

func (m moduleData) SiteChanges(f db.SiteChangeFilter, offset, limit int) ([]db.SiteChange, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.SiteChanges(m.repo.ctx, f, offset, limit)
}

func (m moduleData) SiteChangeCount(f db.SiteChangeFilter) (int, error) {
	f.SiteID = m.repo.siteID()
	return m.repo.db.SiteChangeCount(m.repo.ctx, f)
}

func (m moduleData) ArticleCategories(hidden []string) ([]string, error) {
	return m.repo.db.ArticleCategories(m.repo.ctx, m.repo.siteID(), hidden)
}

func (m moduleData) SuggestTags(typed string, limit int) ([]db.Suggestion, error) {
	return m.repo.db.SuggestTags(m.repo.ctx, m.repo.siteID(), typed, limit)
}

func (m moduleData) SuggestCategories(hidden []string, typed string, limit int) ([]db.Suggestion, error) {
	return m.repo.db.SuggestCategories(m.repo.ctx, m.repo.siteID(), hidden, typed, limit)
}

func (m moduleData) SuggestAuthors(typed string, limit int) ([]db.Suggestion, error) {
	return m.repo.db.SuggestAuthors(m.repo.ctx, m.repo.siteID(), typed, limit)
}

func (m moduleData) UserIDsByName(name string, partial bool) ([]int64, error) {
	return m.repo.db.UserIDsByName(m.repo.ctx, name, partial)
}

func (m moduleData) UsersByIDs(ids []int64) ([]db.User, error) {
	return m.repo.db.UsersByIDs(m.repo.ctx, ids)
}

func (m moduleData) Members(all bool, roleID *int64, usersOnly, newest bool, offset, limit int) ([]db.Member, error) {
	return m.repo.db.Members(m.repo.ctx, m.memberSite(all), roleID, usersOnly, newest, offset, limit)
}

func (m moduleData) MemberCount(all bool, roleID *int64, usersOnly bool) (int, error) {
	return m.repo.db.MemberCount(m.repo.ctx, m.memberSite(all), roleID, usersOnly)
}

func (m moduleData) RoleByRef(ref string) (*roles.Role, error) {
	return m.repo.db.RoleByRef(m.repo.ctx, m.repo.siteID(), ref)
}

func (m moduleData) ForumPostVersions(postID int64) ([]db.ForumPostVersion, error) {
	return m.repo.db.ForumPostVersions(m.repo.ctx, postID)
}

func (m moduleData) ForumPostSource(postID int64, at *time.Time) (string, error) {
	return m.repo.db.ForumPostSource(m.repo.ctx, postID, at)
}

func (m moduleData) CreateForumPost(w db.ForumPostWrite) (int64, error) {
	return m.repo.db.CreateForumPost(m.repo.ctx, w)
}

func (m moduleData) CreateForumThread(w db.ForumThreadWrite, source string) (int64, int64, error) {
	return m.repo.db.CreateForumThread(m.repo.ctx, m.repo.siteID(), w, source)
}

func (m moduleData) UpdateForumPost(postID int64, name, source, previous string, authorID *int64) error {
	return m.repo.db.UpdateForumPost(m.repo.ctx, postID, name, source, previous, authorID, time.Now().UTC())
}

func (m moduleData) UpdateForumThread(threadID int64, e db.ForumThreadEdit) error {
	return m.repo.db.UpdateForumThread(m.repo.ctx, threadID, e)
}

func (m moduleData) DeleteForumPost(postID int64) error {
	return m.repo.db.DeleteForumPost(m.repo.ctx, postID)
}

func (m moduleData) SendNotification(kind, meta string, recipients []int64) error {
	return m.repo.db.SendNotification(m.repo.ctx, m.repo.siteID(), kind, meta, recipients, time.Now().UTC())
}

func (m moduleData) ThreadSubscribers(threadID int64) ([]int64, error) {
	return m.repo.db.ThreadSubscribers(m.repo.ctx, threadID)
}

func (m moduleData) SubscribeToThread(userID, threadID int64) error {
	return m.repo.db.SubscribeToThread(m.repo.ctx, userID, threadID)
}

func (m moduleData) ActiveUsersByNames(names []string) ([]db.User, error) {
	return m.repo.db.ActiveUsersByNames(m.repo.ctx, names)
}

func (m moduleData) TagsCategories() ([]db.TagsCategory, error) {
	return m.repo.db.TagsCategories(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) AllTags() ([]db.NamedTag, error) {
	return m.repo.db.AllTags(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) PostLikeCounts(postIDs []int64) (map[int64]int, error) {
	return m.repo.db.PostLikeCounts(m.repo.ctx, postIDs)
}

func (m moduleData) PostsLikedBy(userID int64, postIDs []int64) (map[int64]bool, error) {
	return m.repo.db.PostsLikedBy(m.repo.ctx, userID, postIDs)
}

func (m moduleData) PostLikeCount(postID int64) (int, error) {
	return m.repo.db.PostLikeCount(m.repo.ctx, postID)
}

func (m moduleData) PostLikers(postID int64, offset, limit int) ([]db.User, error) {
	return m.repo.db.PostLikers(m.repo.ctx, postID, offset, limit)
}

func (m moduleData) LikePost(postID, userID int64) (bool, error) {
	return m.repo.db.LikePost(m.repo.ctx, postID, userID, time.Now().UTC())
}

func (m moduleData) UnlikePost(postID, userID int64) error {
	return m.repo.db.UnlikePost(m.repo.ctx, postID, userID)
}

func (m moduleData) ArticleFavouriteCount(articleID int64) (int, error) {
	return m.repo.db.ArticleFavouriteCount(m.repo.ctx, articleID)
}

func (m moduleData) HasFavourited(articleID, userID int64) (bool, error) {
	return m.repo.db.HasFavourited(m.repo.ctx, articleID, userID)
}

func (m moduleData) AddFavourite(articleID, userID int64) error {
	return m.repo.db.AddFavourite(m.repo.ctx, articleID, userID, time.Now().UTC())
}

func (m moduleData) RemoveFavourite(articleID, userID int64) error {
	return m.repo.db.RemoveFavourite(m.repo.ctx, articleID, userID)
}

func (m moduleData) MembershipQuiz() (db.MembershipQuiz, error) {
	return m.repo.db.MembershipQuiz(m.repo.ctx, m.repo.siteID())
}

func (m moduleData) QuizAttempts(userID int64) ([]quiz.Attempt, error) {
	return m.repo.db.QuizAttempts(m.repo.ctx, m.repo.siteID(), userID)
}

func (m moduleData) HasPendingTicket(userID int64, kind string) (bool, error) {
	return m.repo.db.HasPendingTicket(m.repo.ctx, m.repo.siteID(), userID, kind)
}

func (m moduleData) SearchForum(f db.ForumSearchFilter, offset, limit int) ([]db.ForumSearchHit, error) {
	return m.repo.db.SearchForum(m.repo.ctx, m.repo.siteID(), f, offset, limit)
}

func (m moduleData) ChatRoomByName(name string) (*db.ChatRoom, error) {
	return m.repo.db.ChatRoomByName(m.repo.ctx, m.repo.siteID(), name)
}

func (m moduleData) SiteRoles() ([]db.RoleChoice, error) {
	return m.repo.db.AllRoles(m.repo.ctx, m.repo.siteID())
}

// The poll is credited to whoever last saved the page source, since rendering
// runs for a viewer and not for the editor who wrote the poll.
func (m moduleData) MayStartPoll(article *db.Article) (bool, error) {
	editorID, err := m.repo.db.LastSourceEditor(m.repo.ctx, article.ID)
	if err != nil || editorID == nil {
		return false, err
	}
	editor, err := m.repo.db.UserByID(m.repo.ctx, *editorID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p := NewPerms(m.repo.ctx, m.repo.db)
	subject, err := p.Subject(editor, time.Now())
	if err != nil {
		return false, err
	}
	object, err := p.Article(article, editor)
	if err != nil {
		return false, err
	}
	return perms.Resolve(subject, object).Has(perms.ManagePolls), nil
}

func (m moduleData) SavePoll(p *db.Poll) error {
	p.SiteID = m.repo.siteID()
	return m.repo.db.SavePoll(m.repo.ctx, p, time.Now().UTC())
}

func (m moduleData) PollByName(articleID int64, name string) (*db.Poll, error) {
	return m.repo.db.PollByName(m.repo.ctx, articleID, name)
}

func (m moduleData) PollCounts(pollID int64) ([]db.PollCount, int, error) {
	return m.repo.db.PollCounts(m.repo.ctx, pollID)
}

func (m moduleData) PollChoices(pollID, userID int64) ([]string, error) {
	return m.repo.db.PollChoices(m.repo.ctx, pollID, userID)
}

func (m moduleData) PollVoters(pollID int64) ([]db.PollVoter, error) {
	return m.repo.db.PollVoters(m.repo.ctx, pollID)
}

func (m moduleData) SetPollChoices(pollID, userID int64, choices []string) error {
	return m.repo.db.SetPollChoices(m.repo.ctx, pollID, userID, choices, time.Now().UTC())
}

func (m moduleData) WithoutMutes(threadID *int64, actorID *int64, readers []int64) ([]int64, error) {
	return m.repo.db.WithoutMuted(m.repo.ctx, readers, nil, threadID, actorID)
}

func (m moduleData) RatingTrend(articleID int64, average bool) ([]db.TrendPoint, error) {
	return m.repo.db.RatingTrend(m.repo.ctx, m.repo.siteID(), articleID, average)
}

func (m moduleData) AuthorRank(f db.AuthorRankFilter, offset, limit int) ([]db.AuthorRankRow, error) {
	return m.repo.db.AuthorRank(m.repo.ctx, m.repo.siteID(), f, offset, limit)
}

func (m moduleData) AuthorRankOf(f db.AuthorRankFilter, userID int64) (*db.AuthorRankRow, error) {
	return m.repo.db.AuthorRankOf(m.repo.ctx, m.repo.siteID(), f, userID)
}

func (m moduleData) memberSite(all bool) *int64 {
	if all {
		return nil
	}
	id := m.repo.siteID()
	return &id
}
