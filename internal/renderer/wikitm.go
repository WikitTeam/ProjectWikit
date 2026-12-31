package renderer

import (
	"context"
	"fmt"
	"strings"

	wikitm "github.com/WikitTeam/wikit-markup"
)

type Wikitm struct{}

var _ Renderer = Wikitm{}

func (Wikitm) RenderHTML(ctx context.Context, source string, info PageInfo, cb Callbacks, mode Mode) (Result, error) {
	return run(ctx, info, cb, mode, func(o wikitm.Options, a *adapter) Result {
		out := o.RenderAll(source)
		return Result{
			Body:          out.HTML,
			IncludedPages: a.includeNames(out.Includes),
			LinkedPages:   out.Links,
			Code:          codeBlocks(out.Code),
			HTML:          out.HTMLBlocks,
		}
	})
}

func (Wikitm) RenderText(ctx context.Context, source string, info PageInfo, cb Callbacks, mode Mode) (Result, error) {
	return run(ctx, info, cb, mode, func(o wikitm.Options, _ *adapter) Result {
		return Result{Body: o.Text(source)}
	})
}

func (Wikitm) CollectBacklinks(ctx context.Context, source string, info PageInfo, cb Callbacks, mode Mode) (Result, error) {
	return run(ctx, info, cb, mode, func(o wikitm.Options, a *adapter) Result {
		out := o.Collect(source)
		return Result{IncludedPages: a.includeNames(out.Includes), LinkedPages: out.Links}
	})
}

func (Wikitm) CollectCodeAndHTML(ctx context.Context, source string, info PageInfo, cb Callbacks, mode Mode) (Parts, error) {
	// Blocks are looked up by the position and content a reader sees, so this is
	// a plain render and not the pass that keeps every branch.
	result, err := run(ctx, info, cb, mode, func(o wikitm.Options, _ *adapter) Result {
		out := o.RenderAll(source)
		return Result{Code: codeBlocks(out.Code), HTML: out.HTMLBlocks}
	})
	if err != nil {
		return Parts{}, err
	}
	return Parts{Code: result.Code, HTML: result.HTML}, nil
}

func run(ctx context.Context, info PageInfo, cb Callbacks, mode Mode, render func(wikitm.Options, *adapter) Result) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if !mode.Valid() {
		return Result{}, fmt.Errorf("unknown render mode %q", mode)
	}
	a := &adapter{cb: cb, ctx: ctx}
	result := render(a.options(info, mode), a)
	if a.err != nil {
		return Result{}, a.err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return result, nil
}

func codeBlocks(in []wikitm.CodeBlock) []CodeBlock {
	if len(in) == 0 {
		return nil
	}
	out := make([]CodeBlock, len(in))
	for i, c := range in {
		out[i] = CodeBlock{Language: c.Type, Source: c.Text}
	}
	return out
}

// The markup library cannot fail, so the first error any callback hits is kept
// and every later call answers nothing until the render returns.
type adapter struct {
	cb  Callbacks
	ctx context.Context
	err error
}

func (a *adapter) options(info PageInfo, mode Mode) wikitm.Options {
	o := wikitm.Options{
		Page: wikitm.Page{
			FullName:    fullName(info),
			MediaDomain: info.MediaDomain,
			Exists:      info.Exists,
			Tags:        info.Tags,
		},
		Modules:  a,
		HTML:     a,
		Pages:    a,
		Users:    a,
		Messages: a,
		Includes: a,
		Files:    a,
	}
	switch mode {
	case ModeMessage:
		o.Context = wikitm.MessageContext
	case ModeInline:
		o.Context = wikitm.InlineContext
	case ModeSystem:
		o.Modules = nil
	}
	return o
}

func fullName(info PageInfo) string {
	if info.Page == "" {
		return ""
	}
	if info.Category == "" || info.Category == "_default" {
		return info.Page
	}
	return info.Category + ":" + info.Page
}

func (a *adapter) failed(err error) bool {
	if a.err == nil {
		if err == nil {
			err = a.ctx.Err()
		}
		a.err = err
	}
	return a.err != nil
}

func (a *adapter) RenderModule(name string, params map[string]string, body string) string {
	if a.failed(nil) {
		return ""
	}
	out, err := a.cb.RenderModule(name, params, body)
	if a.failed(err) {
		return ""
	}
	return out
}

func (a *adapter) ModuleHasBody(name string) bool {
	ok, err := a.cb.ModuleHasBody(name)
	return !a.failed(err) && ok
}

func (a *adapter) ModuleIsInline(name string) bool {
	ok, err := a.cb.ModuleIsInline(name)
	return !a.failed(err) && ok
}

func (a *adapter) InjectedCode(id string) string {
	out, err := a.cb.GetHTMLInjectedCode(id)
	if a.failed(err) {
		return ""
	}
	return wikitm.FrameScript(id) + out
}

func (a *adapter) PageName(written string) string {
	name, err := a.cb.NormalizePageName(written)
	if a.failed(err) {
		return ""
	}
	return name
}

func (a *adapter) PageTitles(names []string) map[string]string {
	if a.failed(nil) || len(names) == 0 {
		return nil
	}
	infos, err := a.cb.GetPageInfo(names)
	if a.failed(err) {
		return nil
	}
	out := make(map[string]string, len(infos))
	for _, info := range infos {
		if !info.Exists {
			continue
		}
		title := ""
		if info.Title != nil {
			title = *info.Title
		}
		out[info.FullName] = title
	}
	return out
}

func (a *adapter) RenderUser(name string, avatar bool) string {
	if a.failed(nil) {
		return ""
	}
	out, err := a.cb.RenderUser(name, avatar)
	if a.failed(err) {
		return ""
	}
	return out
}

func (a *adapter) Message(id string) string {
	out, err := a.cb.GetI18nMessage(id)
	if a.failed(err) {
		return ""
	}
	return out
}

// includeName is the name a written include is fetched and filed under. A
// prefix naming another wiki is kept, since only the host can say what it means.
func (a *adapter) includeName(written string) string {
	if rest, ok := strings.CutPrefix(written, ":"); ok {
		if slug, page, found := strings.Cut(rest, ":"); found && slug != "" {
			return ":" + strings.ToLower(slug) + ":" + a.PageName(page)
		}
	}
	return a.PageName(written)
}

func (a *adapter) includeNames(written []string) []string {
	if len(written) == 0 {
		return nil
	}
	out := make([]string, 0, len(written))
	seen := make(map[string]bool, len(written))
	for _, name := range written {
		if name = a.includeName(name); name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func (a *adapter) IncludeSources(names []string) map[string]string {
	if a.failed(nil) || len(names) == 0 {
		return nil
	}
	asked := make([]string, len(names))
	for i, name := range names {
		asked[i] = a.includeName(name)
	}
	fetched, err := a.cb.IncludePages(asked)
	if a.failed(err) {
		return nil
	}
	byName := make(map[string]string, len(fetched))
	for _, page := range fetched {
		if page.Content != nil {
			byName[page.FullName] = *page.Content
		}
	}
	out := make(map[string]string, len(names))
	for i, name := range names {
		if source, ok := byName[asked[i]]; ok {
			out[name] = source
		}
	}
	return out
}

func (a *adapter) IncludeError(name string) string {
	if a.failed(nil) {
		return ""
	}
	out, err := a.cb.NoSuchInclude(a.includeName(name))
	if a.failed(err) {
		return ""
	}
	return out
}

func (a *adapter) Images(page string) []string {
	if a.failed(nil) {
		return nil
	}
	out, err := a.cb.PageImages(page)
	if a.failed(err) {
		return nil
	}
	return out
}
