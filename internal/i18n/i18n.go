package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/language"
)

//go:embed locales/*.json
var embedded embed.FS

const (
	DefaultLanguage  = "zh-hans"
	InstanceLanguage = "en"
	FallbackLanguage = "en"
	embeddedDir      = "locales"
	fileSuffix       = ".json"
)

type Bundle struct {
	catalogs map[string]map[string]string
	tagged   []string
	matcher  language.Matcher
}

func Load(overrideDir string) (*Bundle, error) {
	b := &Bundle{catalogs: make(map[string]map[string]string)}
	if err := b.merge(embedded, embeddedDir); err != nil {
		return nil, err
	}
	if overrideDir != "" {
		if err := b.merge(os.DirFS(overrideDir), "."); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if len(b.catalogs[DefaultLanguage]) == 0 {
		return nil, fmt.Errorf("catalog for default language %q is empty", DefaultLanguage)
	}
	if err := b.buildMatcher(); err != nil {
		return nil, err
	}
	return b, nil
}

// Goldens rendered with this bundle pin which message lands where without
// pinning its wording, so a rewording does not force every golden to be redone.
func LoadKeys() (*Bundle, error) {
	b, err := Load("")
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(b.catalogs[DefaultLanguage]))
	for id, text := range b.catalogs[DefaultLanguage] {
		keys[id] = "[" + id + placeholderList(text) + "]"
	}
	b.catalogs = map[string]map[string]string{DefaultLanguage: keys}
	if err := b.buildMatcher(); err != nil {
		return nil, err
	}
	return b, nil
}

var placeholder = regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)

func placeholderList(text string) string {
	var out strings.Builder
	var seen []string
	for _, p := range placeholder.FindAllString(text, -1) {
		if slices.Contains(seen, p) {
			continue
		}
		seen = append(seen, p)
		out.WriteString(" " + strings.Trim(p, "{}") + "=" + p)
	}
	return out.String()
}

func (b *Bundle) merge(fsys fs.FS, dir string) error {
	names, err := fs.Glob(fsys, path.Join(dir, "*"+fileSuffix))
	if err != nil {
		return err
	}
	for _, name := range names {
		lang := Normalize(strings.TrimSuffix(path.Base(name), fileSuffix))
		if lang == "" {
			return fmt.Errorf("catalog %s: filename is not a language tag", name)
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		var entries map[string]string
		if err := json.Unmarshal(raw, &entries); err != nil {
			return fmt.Errorf("parse catalog %s: %w", name, err)
		}
		catalog, ok := b.catalogs[lang]
		if !ok {
			catalog = make(map[string]string, len(entries))
			b.catalogs[lang] = catalog
		}
		for id, text := range entries {
			catalog[id] = text
		}
	}
	return nil
}

func (b *Bundle) Languages() []string {
	langs := make([]string, 0, len(b.catalogs))
	for lang := range b.catalogs {
		langs = append(langs, lang)
	}
	slices.Sort(langs)
	return langs
}

func (b *Bundle) Has(lang string) bool {
	_, ok := b.catalogs[Normalize(lang)]
	return ok
}

func (b *Bundle) Localizer(lang string) *Localizer {
	lang = Normalize(lang)
	if !b.Has(lang) {
		lang = DefaultLanguage
	}
	return &Localizer{bundle: b, lang: lang}
}

type Localizer struct {
	bundle *Bundle
	lang   string
}

func (l *Localizer) Lang() string { return l.lang }

func (l *Localizer) T(id string, args ...any) string {
	// An unfinished translation is filled in from English before Chinese, since
	// more of its readers can follow English.
	for _, lang := range []string{l.lang, FallbackLanguage, DefaultLanguage} {
		if text, ok := l.bundle.catalogs[lang][id]; ok {
			return expand(text, args)
		}
	}
	return id
}

func (l *Localizer) Has(id string) bool {
	for _, lang := range []string{l.lang, FallbackLanguage, DefaultLanguage} {
		if _, ok := l.bundle.catalogs[lang][id]; ok {
			return true
		}
	}
	return false
}

func Normalize(lang string) string {
	return strings.ToLower(strings.TrimSpace(lang))
}

func expand(text string, args []any) string {
	if len(args) < 2 || !strings.Contains(text, "{") {
		return text
	}
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		name, ok := args[i].(string)
		if !ok {
			continue
		}
		pairs = append(pairs, "{"+name+"}", fmt.Sprint(args[i+1]))
	}
	if len(pairs) == 0 {
		return text
	}
	return strings.NewReplacer(pairs...).Replace(text)
}
