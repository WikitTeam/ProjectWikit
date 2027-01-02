// Package perms answers what one user may do to one page or forum object.
package perms

import "sort"

const (
	ViewArticles         = "view_articles"
	RateArticles         = "rate_articles"
	CreateArticles       = "create_articles"
	EditArticles         = "edit_articles"
	TagArticles          = "tag_articles"
	MoveArticles         = "move_articles"
	LockArticles         = "lock_articles"
	ManageArticleFiles   = "manage_article_files"
	DeleteArticles       = "delete_articles"
	ResetArticleVotes    = "reset_article_votes"
	CommentArticles      = "comment_articles"
	ViewArticleComments  = "view_article_comments"
	ManageArticleAuthors = "manage_article_authors"

	ViewForumPosts      = "view_forum_posts"
	CreateForumPosts    = "create_forum_posts"
	EditForumPosts      = "edit_forum_posts"
	DeleteForumPosts    = "delete_forum_posts"
	ViewForumThreads    = "view_forum_threads"
	CreateForumThreads  = "create_forum_threads"
	EditForumThreads    = "edit_forum_threads"
	PinForumThreads     = "pin_forum_threads"
	LockForumThreads    = "lock_forum_threads"
	MoveForumThreads    = "move_forum_threads"
	ViewForumSections   = "view_forum_sections"
	ViewForumCategories = "view_forum_categories"

	ViewVotesTimestamp = "view_votes_timestamp"

	SendDirectMessage = "send_direct_message"
	ViewUserReports   = "view_user_reports"
	ViewSensitiveInfo = "view_sensitive_info"
	ManageUsers       = "manage_users"

	ManageSite                   = "manage_site"
	ManageRoles                  = "manage_roles"
	ManagePermissions            = "manage_permissions"
	ManageTags                   = "manage_tags"
	ManageCategories             = "manage_categories"
	ManageForum                  = "manage_forum"
	ManagePolls                  = "manage_polls"
	ManagePages                  = "manage_pages"
	ReviewMembershipApplications = "review_membership_applications"
	ViewActionsLog               = "view_actions_log"
	ViewUserTickets              = "view_user_tickets"

	BanMembers            = "ban_members"
	MuteMembers           = "mute_members"
	RestrictMemberEditing = "restrict_member_editing"
	RestrictMemberRating  = "restrict_member_rating"
	ResetMemberVotes      = "reset_member_votes"
	InviteMembers         = "invite_members"
	ManageBots            = "manage_bots"
)

// A ban covers the other three, so it is the only one that has to be given
// alone.
type Sanction string

const (
	SanctionBan    Sanction = "ban"
	SanctionMute   Sanction = "mute"
	SanctionEdit   Sanction = "edit"
	SanctionRating Sanction = "rating"
)

func ValidSanction(kind Sanction) bool {
	switch kind {
	case SanctionBan, SanctionMute, SanctionEdit, SanctionRating:
		return true
	}
	return false
}

var muted = append([]string{CreateForumThreads}, silenced...)

var editRestricted = []string{
	CreateArticles, EditArticles, TagArticles, MoveArticles, LockArticles,
	DeleteArticles, ManageArticleFiles, ManageArticleAuthors, ResetArticleVotes,
}

var ratingRestricted = []string{RateArticles}

func sanctioned(kind Sanction) []string {
	switch kind {
	case SanctionMute:
		return muted
	case SanctionEdit:
		return editRestricted
	case SanctionRating:
		return ratingRestricted
	case SanctionBan:
		out := append([]string{}, muted...)
		out = append(out, editRestricted...)
		return append(out, ratingRestricted...)
	}
	return nil
}

var AuthorGrantable = []string{EditArticles, TagArticles, MoveArticles, ManageArticleFiles, DeleteArticles}

// lockable is what a locked page takes away from anyone who cannot unlock it.
var lockable = []string{EditArticles, ManageArticleAuthors, ManageArticleFiles, TagArticles, MoveArticles, DeleteArticles}

// Commenting on an article is in this list because an article's comments are
// forum posts underneath.
var silenced = []string{CommentArticles, CreateForumPosts, EditForumPosts, DeleteForumPosts, EditForumThreads, PinForumThreads, MoveForumThreads}

var unverified = []string{
	RateArticles, CreateArticles, EditArticles, TagArticles, MoveArticles, LockArticles,
	ManageArticleFiles, DeleteArticles, ResetArticleVotes, CommentArticles, ManageArticleAuthors,
	CreateForumPosts, EditForumPosts, DeleteForumPosts,
	CreateForumThreads, EditForumThreads, PinForumThreads, LockForumThreads, MoveForumThreads,
	SendDirectMessage,
}

// Set answers one question at a time. A superuser gets a set that says yes to
// every name before any rule runs.
type Set struct {
	all   bool
	named map[string]bool
}

func (s Set) Has(name string) bool { return s.all || s.named[name] }

func (s Set) All() bool { return s.all }

// Names is for tests and for anything that prints a whole answer.
func (s Set) Names() []string {
	out := make([]string, 0, len(s.named))
	for name := range s.named {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

type Role struct {
	ID           int64
	Permissions  []string
	Restrictions []string
}

// Override is one of a category's overrides. A role reads only the first one
// carrying its own id.
type Override struct {
	RoleID       int64
	Permissions  []string
	Restrictions []string
	Withheld     []string
}

// Subject is the user asking. Roles arrive already assembled: the default role
// first, then the registered one and the user's own.
type Subject struct {
	Anonymous   bool
	Active      bool
	ForumActive bool
	Unverified  bool
	Superuser   bool
	Roles       []Role
	// Sanctions are the ones this site has in force against the subject now.
	Sanctions []Sanction
}

type Kind int

const (
	KindArticle Kind = iota
	KindForumSection
	KindForumThread
	KindForumPost
)

// Object is the thing being asked about. A category fills in Overrides alone,
// which is why the article kind is the zero value.
type Object struct {
	Overrides []Override
	Kind      Kind

	Locked       bool
	Author       bool
	AuthorGrants []string

	Thread *Object
}

// Resolve answers for one user against one object. A nil object is the
// site-wide question, which no override reaches.
func Resolve(s Subject, o *Object) Set {
	if s.Active && s.Superuser {
		return Set{all: true}
	}
	// An anonymous visitor is never inactive, so the flag does not apply.
	if !s.Active && !s.Anonymous {
		return Set{named: map[string]bool{}}
	}
	e := prepare(s, o)
	// Only a name some role allows, or one authorship hands out, can come out
	// allowed, so nothing else needs deciding.
	candidates := map[string]bool{ManageArticleAuthors: true, EditForumThreads: true, EditForumPosts: true}
	if o != nil && o.Author {
		for _, name := range o.AuthorGrants {
			candidates[name] = true
		}
	}
	for _, role := range e.roles {
		for name, v := range role.base {
			if v == Allow {
				candidates[name] = true
			}
		}
		for name, v := range role.override {
			if v == Allow {
				candidates[name] = true
			}
		}
	}
	granted := make(map[string]bool)
	for name := range candidates {
		if e.decide(name, nil) {
			granted[name] = true
		}
	}
	return Set{named: granted}
}
