package articlepage

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/article"
	"github.com/WikitTeam/ProjectWikit/internal/callbacks"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/escape"
	"github.com/WikitTeam/ProjectWikit/internal/form"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/page"
	"github.com/WikitTeam/ProjectWikit/internal/pageconfig"
	"github.com/WikitTeam/ProjectWikit/internal/pagerender"
	"github.com/WikitTeam/ProjectWikit/internal/perms"
	"github.com/WikitTeam/ProjectWikit/internal/renderer"
	"github.com/WikitTeam/ProjectWikit/internal/repo"
	"github.com/WikitTeam/ProjectWikit/internal/shell"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/timezone"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const (
	templateName = "_template"
	notFoundName = "_404"
	publicName   = "_public"
	excerptLimit = 384
)

type body struct {
	html      string
	status    int
	excerpt   string
	image     string
	title     string
	rev       int
	updatedAt time.Time
	styles    []string
	redirect  string
	noIndex   bool
	dropTheme page.ThemeDrop
}

func (h *Handler) render(req *request) (*result, error) {
	category, _ := wikidot.Split(req.name)
	look, err := h.deps.DB.CategoryLook(req.ctx, req.site.ID, category)
	if err != nil {
		return nil, err
	}
	req.look = look
	var navTop, navSide string
	var topStyles, sideStyles []string
	if !req.print {
		navTop, topStyles, err = h.nav(req, firstNonEmpty(look.NavTop, "nav:top"))
		if err != nil {
			return nil, err
		}
		navSide, sideStyles, err = h.nav(req, firstNonEmpty(look.NavSide, "nav:side"))
		if err != nil {
			return nil, err
		}
	}

	canonical := h.canonicalURL(req)
	out, err := h.body(req, canonical)
	if err != nil {
		return nil, err
	}
	if out.redirect != "" {
		return &result{Status: http.StatusFound, Location: out.redirect}, nil
	}
	out.styles = slices.Concat(topStyles, sideStyles, out.styles)

	var page strings.Builder
	if req.print {
		data, err := h.printData(req, out, canonical)
		if err != nil {
			return nil, err
		}
		if err := h.shell(req.loc).Print(&page, data); err != nil {
			return nil, err
		}
	} else {
		data, err := h.shellData(req, out, canonical, navTop, navSide)
		if err != nil {
			return nil, err
		}
		if err := h.shell(req.loc).Page(&page, data); err != nil {
			return nil, err
		}
	}
	body := page.String()
	res := &result{Status: out.status, Body: body}
	// Only a page that actually put the token in a form gets the cookie, so a
	// plain reader is never handed one they have no use for.
	if req.csrfNew && strings.Contains(body, req.csrf) {
		res.SetCSRF = req.csrf
	}
	return res, nil
}

func (h *Handler) body(req *request, canonical string) (body, error) {
	switch {
	case req.forbidden:
		written, err := h.standInPage(req, publicName, http.StatusForbidden)
		if err != nil || written != nil {
			return derefBody(written), err
		}
		html, err := h.shell(req.loc).Forbidden(req.name)
		return body{html: html, status: http.StatusForbidden}, err
	case req.article != nil:
		return h.articleBody(req, canonical)
	default:
		return h.missingBody(req)
	}
}

func (h *Handler) articleBody(req *request, canonical string) (body, error) {
	source, templated, err := h.source(req)
	if err != nil {
		return body{}, err
	}
	var templateIncludes []string
	if templated {
		templateIncludes = page.IncludesOutsideModules(source, module.HasItemBody)
	}
	vars := h.vars(req, req.article)
	source = page.OutsideModules(source, module.HasItemBody, func(s string) string {
		return page.PageVars(s, vars, 1, 1)
	})
	source = page.ApplyTemplate(source, article.ThisPage(req.params, canonical))
	// The field definitions are read by the variables, not by the reader, so
	// they never reach the renderer even on the template's own page.
	source = form.Strip(source)
	source = page.PreRender(source, vars)

	info, err := h.pageInfo(req, req.article)
	if err != nil {
		return body{}, err
	}

	pc := h.context(req, req.article)
	cb := h.callbacks(req, vars, pc)
	cb.SetTemplateIncludes(templateIncludes)
	html, err := h.env(req).HTML(source, info, cb, renderer.ModeArticle)
	if err != nil {
		return body{}, err
	}

	req.params = pc.PathParams

	textPC := h.context(req, req.article)
	textCB := h.callbacks(req, vars, textPC)
	textCB.SetTemplateIncludes(templateIncludes)
	text, err := h.env(req).Text(source, info, textCB, renderer.ModeArticle)
	if err != nil {
		return body{}, err
	}
	req.params = textPC.PathParams

	rev, err := h.deps.DB.LatestRevNumber(req.ctx, req.article.ID)
	if err != nil {
		return body{}, err
	}
	out := body{
		html:      html.Body,
		status:    pc.Status,
		excerpt:   excerpt(text.Body),
		title:     pc.Title,
		rev:       rev,
		updatedAt: req.article.UpdatedAt,
		styles:    pc.ComputedStyles,
		redirect:  pc.RedirectTo,
		image:     pc.OGImage,
		noIndex:   pc.NoIndex,
		dropTheme: pc.DropTheme,
	}
	if pc.OGDescription != "" {
		out.excerpt = pc.OGDescription
	}
	if req.article.Name == templateName {
		problem, err := h.formProblem(req)
		if err != nil {
			return body{}, err
		}
		out.html = problem + out.html
	}
	return out, nil
}

func (h *Handler) categoryHasForm(req *request, category string) (bool, error) {
	_, name := wikidot.Split(req.name)
	if name == templateName {
		return false, nil
	}
	found, err := h.deps.DB.ArticleByName(req.ctx, req.site.ID, category+":"+templateName)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	source, err := h.deps.DB.LatestSource(req.ctx, found.ID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	def, ok, err := form.Parse(source)
	return err == nil && ok && len(def.Fields) > 0, nil
}

func (h *Handler) formProblem(req *request) (string, error) {
	source, err := h.deps.DB.LatestSource(req.ctx, req.article.ID)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, _, err := form.Parse(source); err != nil {
		return `<div class="error-block"><p>` +
			escape.HTML(req.loc.T("form-definition-invalid", "error", err.Error())) + "</p></div>\n", nil
	}
	return "", nil
}

func (h *Handler) context(req *request, source *db.Article) *page.Context {
	pc := page.NewContext(req.article, source, req.params, req.user)
	pc.CSRF = req.csrf
	return pc
}

// A page named _template is its own content, which is what keeps the template
// from wrapping itself.
func (h *Handler) source(req *request) (string, bool, error) {
	if req.article.Name == templateName {
		return "%%content%%", false, nil
	}
	found, err := h.deps.DB.ArticleByName(req.ctx, req.site.ID, req.article.Category+":"+templateName)
	if errors.Is(err, db.ErrNotFound) {
		return "%%content%%", false, nil
	}
	if err != nil {
		return "", false, err
	}
	source, err := h.deps.DB.LatestSource(req.ctx, found.ID)
	if errors.Is(err, db.ErrNotFound) {
		return "%%content%%", false, nil
	}
	if err != nil {
		return "", false, err
	}
	layout := page.TemplateLayout(source)
	if strings.TrimSpace(form.Strip(layout)) == "" {
		if def, ok, err := form.Parse(source); err == nil && ok && len(def.Fields) > 0 {
			return def.DefaultLayout(), true, nil
		}
	}
	return layout, true, nil
}

func (h *Handler) missingBody(req *request) (body, error) {
	options, err := wikijson.Marshal(wikijson.Object{
		{Key: "page_id", Value: req.name},
		{Key: "pathParams", Value: pathParams(req.params)},
	})
	if err != nil {
		return body{}, err
	}
	category, _ := wikidot.Split(req.name)
	object, err := repo.NewPerms(req.ctx, h.deps.DB).Category(category)
	if err != nil {
		return body{}, err
	}
	subject, err := h.subject(req)
	if err != nil {
		return body{}, err
	}
	allow := wikidot.NameAllowed(req.name) && perms.Resolve(subject, object).Has(perms.CreateArticles)

	written, err := h.standInPage(req, notFoundName, http.StatusNotFound)
	if err != nil {
		return body{}, err
	}
	if written != nil {
		return *written, nil
	}

	html, err := h.shell(req.loc).NotFound(shell.NotFound{
		PageID:      req.name,
		AllowCreate: allow,
		Options:     options,
	})
	return body{html: html, status: http.StatusNotFound}, err
}

func derefBody(b *body) body {
	if b == nil {
		return body{}
	}
	return *b
}

// A site can write the page shown in place of one that is missing or that the
// reader may not see, per category, the way _template works.
func (h *Handler) standInPage(req *request, base string, status int) (*body, error) {
	perm := repo.NewPerms(req.ctx, h.deps.DB)
	subject, err := h.subject(req)
	if err != nil {
		return nil, err
	}

	for _, name := range standInNames(req.name, base) {
		found, err := h.deps.DB.ArticleByName(req.ctx, req.site.ID, name)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// A template the reader may not read would hand out a page they were
		// refused. The _public notice is written for exactly those readers.
		if base != publicName {
			object, err := perm.Article(found, req.user)
			if err != nil {
				return nil, err
			}
			if !perms.Resolve(subject, object).Has(perms.ViewArticles) {
				continue
			}
		}
		source, err := h.deps.DB.LatestSource(req.ctx, found.ID)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out, err := h.renderStandIn(req, found, source, status)
		return &out, err
	}
	return nil, nil
}

// The category's own page comes first so a category can answer differently. A
// page in the default category would ask for the same row twice.
func standInNames(fullName, base string) []string {
	category, _ := wikidot.Split(fullName)
	if category == wikidot.DefaultCategory {
		return []string{base}
	}
	return []string{category + ":" + base, base}
}

// The reader gets nothing of the page they asked for, so it is stood up from
// the name alone. What the template names has to be that page, not the template.
func (h *Handler) renderStandIn(req *request, template *db.Article, source string, status int) (body, error) {
	category, name := wikidot.Split(req.name)
	asked := &db.Article{Category: category, Name: name}

	// The variables answer for the page that was asked for rather than for the
	// template, so a template can name what is missing.
	vars := h.vars(req, asked)
	source = page.PageVars(source, vars, 1, 1)
	source = page.ApplyTemplate(source, missingName(req.name))
	source = page.PreRender(source, vars)
	info, err := h.pageInfo(req, template)
	if err != nil {
		return body{}, err
	}

	pc := page.NewContext(asked, template, req.params, req.user)
	pc.CSRF = req.csrf
	html, err := h.env(req).HTML(source, info, h.callbacks(req, vars, pc), renderer.ModeArticle)
	if err != nil {
		return body{}, err
	}
	req.params = pc.PathParams

	if pc.Status != 0 && pc.Status != http.StatusOK {
		status = pc.Status
	}
	return body{
		html:     html.Body,
		status:   status,
		title:    pc.Title,
		styles:   pc.ComputedStyles,
		redirect: pc.RedirectTo,
	}, nil
}

// Answered on this pass and nowhere else, so a page that exists leaves the
// variable standing instead of naming itself.
func missingName(fullName string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if name == "404_page_name" {
			return fullName, true
		}
		return "", false
	}
}

// nav renders one of the two navigation pages. It gets its own callbacks and
// its own PageInfo, since the page it decorates is a different row.
func (h *Handler) nav(req *request, name string) (string, []string, error) {
	found, err := h.deps.DB.ArticleByName(req.ctx, req.site.ID, name)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	source, err := h.deps.DB.LatestSource(req.ctx, found.ID)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}

	vars := h.vars(req, req.article)
	info, err := h.pageInfo(req, found)
	if err != nil {
		return "", nil, err
	}
	pc := h.context(req, found)
	html, err := h.env(req).HTML(page.PreRender(source, vars), info, h.callbacks(req, vars, pc), renderer.ModeArticle)
	if err != nil {
		return "", nil, err
	}
	return html.Body, pc.ComputedStyles, nil
}

func (h *Handler) env(req *request) *pagerender.Env {
	return pagerender.Deps{DB: h.deps.DB, Engine: h.deps.Engine, Icons: h.deps.Icons}.
		Env(req.ctx, req.loc, req.site, req.user)
}

func (h *Handler) callbacks(req *request, vars *page.Vars, pc *page.Context) *callbacks.Callbacks {
	return h.env(req).Callbacks(vars, pc)
}

func (h *Handler) license(req *request) (string, error) {
	source := strings.TrimSpace(req.site.FooterLicense)
	if source == "" {
		return "", nil
	}
	pc := page.NewContext(nil, nil, nil, req.user)
	// This text is site configuration rather than an article, so it does not get
	// to reach the whole module set.
	pc.OnlyModules = []string{"time"}
	info, err := h.pageInfo(req, nil)
	if err != nil {
		return "", err
	}
	html, err := h.env(req).HTML(source, info, h.callbacks(req, nil, pc), renderer.ModeSystemWithModules)
	if err != nil {
		return "", err
	}
	// The licence area holds a single line, so the paragraphs come back off.
	return unwrapParagraphs(html.Body), nil
}

func unwrapParagraphs(html string) string {
	out := strings.ReplaceAll(html, "<p>", "")
	out = strings.ReplaceAll(out, "</p>", "")
	return strings.TrimSpace(out)
}

func (h *Handler) vars(req *request, of *db.Article) *page.Vars {
	return h.env(req).Vars(of)
}

func (h *Handler) pageInfo(req *request, source *db.Article) (renderer.PageInfo, error) {
	return h.env(req).PageInfo(source)
}

func (h *Handler) subject(req *request) (perms.Subject, error) {
	return repo.NewPerms(req.ctx, h.deps.DB).Subject(req.user, h.now())
}

var newlines = regexp.MustCompile(`\n+`)

// excerpt trims every line and collapses the blank ones, which is the shape
// og:description carries.
func excerpt(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	joined := newlines.ReplaceAllString(strings.Join(lines, "\n"), "\n")
	runes := []rune(joined)
	if len(runes) > excerptLimit {
		return string(runes[:excerptLimit]) + "..."
	}
	return joined
}

func pathParams(params article.Params) wikijson.Object {
	out := make(wikijson.Object, 0, len(params))
	for _, param := range params {
		var value any
		if !param.Bare {
			value = param.Value
		}
		out = append(out, wikijson.Field{Key: param.Key, Value: value})
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (h *Handler) shellData(req *request, out body, canonical, navTop, navSide string) (shell.Data, error) {
	theme, err := h.themeURL(req)
	if err != nil {
		return shell.Data{}, err
	}
	indexed, err := h.indexed(req)
	if err != nil {
		return shell.Data{}, err
	}
	crumbs, err := h.breadcrumbs(req)
	if err != nil {
		return shell.Data{}, err
	}
	tags, err := h.tagBlock(req)
	if err != nil {
		return shell.Data{}, err
	}
	login, err := h.loginStatus(req)
	if err != nil {
		return shell.Data{}, err
	}
	options, err := h.options(req)
	if err != nil {
		return shell.Data{}, err
	}

	license, err := h.license(req)
	if err != nil {
		return shell.Data{}, err
	}

	title := firstNonEmpty(out.title, req.site.Title)
	// The site name belongs in the browser tab, not in a share card headline.
	document := documentTitle(title, req.site.Title)
	return shell.Data{
		SiteName:          req.site.Title,
		SiteHeadline:      req.site.Headline,
		SiteTitle:         document,
		SiteIcon:          req.site.Icon,
		License:           license,
		OGTitle:           title,
		OGDescription:     out.excerpt,
		OGImage:           out.image,
		OGURL:             canonical,
		NoIndex:           !indexed || out.noIndex,
		GoogleTagID:       h.deps.GoogleTagID,
		ThemeURL:          keptTheme(theme, out.dropTheme),
		NoBaseStyle:       out.dropTheme >= page.DropAllThemes,
		ComputedStyles:    out.styles,
		NavTop:            navTop,
		NavSide:           navSide,
		Title:             out.title,
		Content:           out.html,
		Breadcrumbs:       crumbs,
		TagCategories:     tags,
		RevNumber:         out.rev,
		UpdatedAt:         out.updatedAt,
		TimeZone:          timezone.Load(req.site.TimeZone),
		LoginStatusConfig: login,
		OptionsConfig:     options,
	}, nil
}

// The printed copy stays out of search results, since the page itself is
// already indexed under its own address.
func (h *Handler) printData(req *request, out body, canonical string) (shell.Data, error) {
	theme, err := h.themeURL(req)
	if err != nil {
		return shell.Data{}, err
	}
	license, err := h.license(req)
	if err != nil {
		return shell.Data{}, err
	}
	return shell.Data{
		SiteName:       req.site.Title,
		SiteTitle:      documentTitle(firstNonEmpty(out.title, req.site.Title), req.site.Title),
		SiteIcon:       req.site.Icon,
		License:        license,
		OGURL:          canonical,
		NoIndex:        true,
		ThemeURL:       keptTheme(theme, out.dropTheme),
		NoBaseStyle:    out.dropTheme >= page.DropAllThemes,
		ComputedStyles: out.styles,
		Title:          out.title,
		Content:        out.html,
	}, nil
}

func documentTitle(title, siteTitle string) string {
	if title != siteTitle && siteTitle != "" {
		return title + " - " + siteTitle
	}
	return title
}

func keptTheme(url string, drop page.ThemeDrop) string {
	if drop >= page.DropSiteTheme {
		return ""
	}
	return url
}

func (h *Handler) themeURL(req *request) (string, error) {
	if req.look.ThemeID != nil {
		return site.ThemeURLByID(req.ctx, h.deps.DB, req.look.ThemeID)
	}
	return site.ThemeURLByID(req.ctx, h.deps.DB, req.site.ThemeID)
}

func (h *Handler) indexed(req *request) (bool, error) {
	category, _ := wikidot.Split(req.name)
	return h.deps.DB.CategoryIndexed(req.ctx, req.site.ID, category)
}

func (h *Handler) breadcrumbs(req *request) ([]shell.Breadcrumb, error) {
	if req.article == nil {
		return nil, nil
	}
	chain, err := h.deps.DB.Breadcrumbs(req.ctx, req.article.ID)
	if err != nil {
		return nil, err
	}
	hidden, err := repo.HiddenCategories(req.ctx, h.deps.DB, req.user)
	if err != nil {
		return nil, err
	}
	out := make([]shell.Breadcrumb, 0, len(chain))
	for i := range chain {
		if repo.Hides(hidden, chain[i].Category) {
			continue
		}
		out = append(out, shell.Breadcrumb{URL: "/" + chain[i].FullName(), Title: chain[i].Title})
	}
	return out, nil
}

func (h *Handler) tagBlock(req *request) ([]shell.TagCategory, error) {
	if req.article == nil {
		return nil, nil
	}
	categories, err := h.deps.DB.ArticleTagCategories(req.ctx, req.article.ID)
	if err != nil {
		return nil, err
	}
	out := make([]shell.TagCategory, 0, len(categories))
	for _, category := range categories {
		one := shell.TagCategory{Name: category.Name}
		for _, tag := range category.Tags {
			one.Tags = append(one.Tags, shell.Tag{Name: tag.Name, FullName: tag.FullName})
		}
		out = append(out, one)
	}
	return out, nil
}

func (h *Handler) loginStatus(req *request) (string, error) {
	status := pageconfig.LoginStatus{User: req.user, SignupClosed: !req.site.SignupOpen}
	if req.user != nil {
		userRoles, err := h.deps.DB.RolesByUser(req.ctx, req.site.ID, req.user.ID)
		if err != nil {
			return "", err
		}
		unread, err := h.deps.DB.UnreadCounts(req.ctx, req.user.ID)
		if err != nil {
			return "", err
		}
		subject, err := h.subject(req)
		if err != nil {
			return "", err
		}
		status.Roles = userRoles
		status.NotificationCount = unread.Total()
		status.Unread = unread
		status.CanEditArticles = perms.Resolve(subject, nil).Has(perms.EditArticles)
		status.SiteSuperuser = subject.Superuser
		sanctions, err := h.deps.DB.MemberSanctions(req.ctx, req.site.ID, req.user.ID)
		if err != nil {
			return "", err
		}
		now := time.Now()
		for _, one := range sanctions {
			if one.Until == nil || one.Until.After(now) {
				status.Sanctions = append(status.Sanctions, one)
			}
		}
	}
	return status.JSON(req.loc)
}

func (h *Handler) options(req *request) (string, error) {
	options := pageconfig.Options{
		PageID:         req.name,
		NormalizedName: req.name,
		HasArticle:     req.article != nil,
		HideToolbar:    req.hideToolbar,
		Anonymous:      req.user == nil,
		Perms:          req.perms,
		PathParams:     req.params,
		Rating:         page.DisabledRating(),
	}

	siteTags, err := h.deps.DB.SiteCanCreateTags(req.ctx, req.site.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	category, _ := wikidot.Split(req.name)
	categoryTags, err := h.deps.DB.CategoryCanCreateTags(req.ctx, req.site.ID, category)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	options.CanCreateTags = db.CreatingTagsAllowed(siteTags, categoryTags)
	if options.IsForm, err = h.categoryHasForm(req, category); err != nil {
		return "", err
	}

	if !req.perms.Has(perms.EditArticles) || !req.perms.Has(perms.CreateArticles) {
		options.EditForbiddenHint, err = h.editForbiddenHint(req)
		if err != nil {
			return "", err
		}
		reason, err := h.editRefusal(req)
		if err != nil {
			return "", err
		}
		if reason != "" {
			options.EditForbiddenHint = `<p class="edit-refusal">` + escape.HTML(req.loc.T(reason)) + `</p>` + options.EditForbiddenHint
		}
	}

	if req.user != nil {
		raw, err := h.deps.DB.UserPreference(req.ctx, req.user.ID,
			pageconfig.PreferenceSection, pageconfig.PreferenceAdvancedSourceEditor)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return "", err
		}
		options.Preferences.AdvancedSourceEditor = pageconfig.PreferenceEnabled(raw)
	}

	if req.article == nil && req.perms.Has(perms.CreateArticles) {
		subject, err := h.subject(req)
		if err != nil {
			return "", err
		}
		if !subject.Superuser {
			roleIDs := make([]int64, len(subject.Roles))
			for i, role := range subject.Roles {
				roleIDs[i] = role.ID
			}
			options.RequiredTags, err = h.deps.DB.RequiredTags(req.ctx, req.site.ID, category, roleIDs)
			if err != nil {
				return "", err
			}
		}
	}

	if req.article != nil {
		rating, err := h.rating(req)
		if err != nil {
			return "", err
		}
		options.Rating = rating

		info, err := h.deps.DB.CommentInfo(req.ctx, req.article.ID)
		if err != nil {
			return "", err
		}
		options.CommentCount = info.Count
		options.CommentThreadID = info.ThreadID
		options.CommentSlug = req.article.FullName()

		watching, err := h.watching(req, info.ThreadID)
		if err != nil {
			return "", err
		}
		options.IsWatching = watching

		favourites, err := h.deps.DB.ArticleFavouriteCount(req.ctx, req.article.ID)
		if err != nil {
			return "", err
		}
		options.Favourites = favourites
		if req.user != nil {
			mine, err := h.deps.DB.HasFavourited(req.ctx, req.article.ID, req.user.ID)
			if err != nil {
				return "", err
			}
			options.IsFavourited = mine
		}
	}
	return options.JSON()
}

// Nearly every reader lacks the right to edit, so the hint is rendered once per
// wording rather than once per page view.
func (h *Handler) editRefusal(req *request) (string, error) {
	need := perms.CreateArticles
	if req.article != nil {
		need = perms.EditArticles
	}
	if req.perms.Has(need) {
		return "", nil
	}
	if req.user == nil {
		return "edit-refusal-sign-in", nil
	}
	perm := repo.NewPerms(req.ctx, h.deps.DB)
	subject, err := perm.Subject(req.user, h.now())
	if err != nil {
		return "", err
	}
	object, _, err := h.permsObject(req, perm)
	if err != nil {
		return "", err
	}
	decision := perms.Explain(subject, object, need)
	for _, c := range decision.Step(perms.StepSanctions).Causes {
		if c.Effect == perms.EffectDeny {
			return "edit-refusal-sanction", nil
		}
	}
	if decision.Step(perms.StepEmail).Effect == perms.EffectDeny {
		return "edit-refusal-unverified", nil
	}
	if object != nil && object.Locked {
		return "edit-refusal-locked", nil
	}
	if req.article != nil && object != nil && !object.Author {
		grants, err := h.deps.DB.CategoryAuthorGrants(req.ctx, req.site.ID, req.article.Category)
		if err != nil {
			return "", err
		}
		if slices.Contains(grants, need) {
			return "edit-refusal-authors", nil
		}
	}
	return "", nil
}

func (h *Handler) editForbiddenHint(req *request) (string, error) {
	source := strings.TrimSpace(req.site.EditForbiddenHint)
	if source == "" {
		return "", nil
	}
	h.hintsMu.Lock()
	cached, ok := h.hints[req.site.ID]
	h.hintsMu.Unlock()
	if ok && cached.source == source {
		return cached.html, nil
	}

	env := h.env(req)
	info, err := env.PageInfo(nil)
	if err != nil {
		return "", err
	}
	out, err := env.HTML(source, info, env.Callbacks(nil, page.NewContext(nil, nil, nil, nil)), renderer.ModeSystem)
	if err != nil {
		return "", err
	}
	h.hintsMu.Lock()
	if h.hints == nil {
		h.hints = map[int64]renderedHint{}
	}
	h.hints[req.site.ID] = renderedHint{source: source, html: out.Body}
	h.hintsMu.Unlock()
	return out.Body, nil
}

func (h *Handler) rating(req *request) (page.Rating, error) {
	siteMode, err := h.deps.DB.SiteRatingMode(req.ctx, req.site.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return page.Rating{}, err
	}
	categoryMode, err := h.deps.DB.CategoryRatingMode(req.ctx, req.site.ID, req.article.Category)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return page.Rating{}, err
	}
	mode := page.RatingMode(siteMode, categoryMode)
	if mode == page.RatingModeDisabled {
		return page.RatingOf(mode, db.VoteStats{}), nil
	}
	stats, err := h.deps.DB.VoteStats(req.ctx, req.article.ID)
	if err != nil {
		return page.Rating{}, err
	}
	return page.RatingOf(mode, stats), nil
}

// watching asks about the page and about the thread the path names. A t that is
// not a number leaves the second question unasked.
func (h *Handler) watching(req *request, threadID int64) (bool, error) {
	if req.user == nil {
		return false, nil
	}
	onArticle, err := h.deps.DB.SubscribedToArticle(req.ctx, req.user.ID, req.article.ID)
	if err != nil {
		return false, err
	}
	if onArticle {
		return true, nil
	}
	fromPath, err := strconv.ParseInt(req.params.Get("t"), 10, 64)
	if err != nil {
		return false, nil
	}
	return h.deps.DB.SubscribedToThread(req.ctx, req.user.ID, fromPath)
}
