package modules

import (
	"errors"
	"strconv"
	"strings"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

func init() { module.Register("comments", renderComments) }

func renderComments(env module.Env, params map[string]string, _ string) (string, error) {
	if env.Page != nil && env.Page.Article == nil && env.Page.Draft {
		return "", nil
	}
	if env.Page == nil || env.Page.Article == nil || env.Data == nil || env.RenderMessage == nil {
		return "", &module.Error{Message: env.Text("module-failed", "name", env.Name)}
	}
	info, err := env.Data.CommentInfo(env.Page.Article.ID)
	if err != nil {
		return "", err
	}

	inner, err := commentsThread(env, info.ThreadID)
	if err != nil {
		var moduleErr *module.Error
		if !errors.As(err, &moduleErr) {
			return "", err
		}
		inner = "\n" + ind12 + `<p>` + escape.HTML(moduleErr.Message) + `</p>`
	}

	hidden := strings.EqualFold(params["hide"], "true")
	showOptions, showThread := ` style="display: none"`, ""
	if hidden {
		showOptions, showThread = "", ` style="display: none"`
	}
	var b strings.Builder
	b.WriteString(`<div class="comments-box">` + "\n" + ind8 +
		`<div class="options" id="comments-options-hidden"` + showOptions + `>` +
		`<a href="javascript:;" onclick="pwikit.comments(event)">` +
		escape.HTML(env.Text("module-comments-show")) +
		`</a></div>` + "\n" + ind8 +
		`<div id="thread-container" class="thread-container"` + showThread + `>` +
		inner + "\n" + ind8 + `</div></div>`)
	return b.String(), nil
}

func commentsThread(env module.Env, threadID int64) (string, error) {
	article := env.Page.Article
	if threadID == 0 {
		object, err := env.Data.ForumThreadObject(&db.ForumThread{ArticleID: &article.ID}, env.User)
		if err != nil {
			return "", err
		}
		subject, err := env.Data.Subject(env.User)
		if err != nil {
			return "", err
		}
		if !perms.Resolve(subject, object).Has(perms.CommentArticles) {
			return "", nil
		}
		form, err := commentsForm(env, nil, article.DisplayName(), article.ID)
		if err != nil {
			return "", err
		}
		return "\n" + ind12 + form, nil
	}

	thread, err := env.Data.ForumThread(threadID)
	if err != nil {
		return "", err
	}
	id := strconv.FormatInt(threadID, 10)
	view, err := buildForumThread(env, thread, page.PathParams{{Key: "t", Value: id}}, map[string]string{})
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("\n" + ind12 + `<div class="options" id="comments-options-shown">` +
		`<a class="btn btn-default btn-small btn-sm" href="javascript:;" onclick="pwikit.hideComments(event)">` +
		escape.HTML(env.Text("module-comments-hide")) + `</a></div>` +
		"\n" + ind12 + `<div class="w-forum-thread" data-forum-thread-inline=""` +
		"\n" + ind17 + `data-forum-thread-path-params="` + escape.HTML(view.pathParams) + `"` +
		"\n" + ind17 + `data-forum-thread-params="` + escape.HTML(view.params) + `">` +
		"\n" + ind16 + `<div id="thread-container-posts">` +
		"\n" + ind20 + view.pagination +
		"\n" + ind20 + forumPostsHTML(view.posts) +
		"\n" + ind20 + view.pagination +
		"\n" + ind16 + `</div>` +
		"\n" + ind12 + `</div>`)
	if view.canReply {
		form, err := commentsForm(env, &threadID, view.name, article.ID)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + ind12 + form)
	}
	return b.String(), nil
}

func commentsForm(env module.Env, threadID *int64, name string, articleID int64) (string, error) {
	viewer, err := forumViewerJSON(env)
	if err != nil {
		return "", err
	}
	var thread any
	if threadID != nil {
		thread = *threadID
	}
	config, err := wikijson.Marshal(wikijson.Object{
		{Key: "threadId", Value: thread},
		{Key: "threadName", Value: name},
		{Key: "articleId", Value: articleID},
		{Key: "user", Value: viewer},
		{Key: "comments", Value: true},
	})
	if err != nil {
		return "", err
	}
	return `<div class="w-forum-new-post" data-config="` + escape.HTML(config) + `"></div>`, nil
}
