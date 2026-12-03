package i18n

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeCatalog(t *testing.T, dir, lang string, entries map[string]string) {
	t.Helper()
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("Marshal() err = %v, want nil", err)
	}
	if err := os.WriteFile(filepath.Join(dir, lang+fileSuffix), raw, 0o644); err != nil {
		t.Fatalf("WriteFile() err = %v, want nil", err)
	}
}

func load(t *testing.T, overrideDir string) *Bundle {
	t.Helper()
	b, err := Load(overrideDir)
	if err != nil {
		t.Fatalf("Load(%q) err = %v, want nil", overrideDir, err)
	}
	return b
}

func TestLoadReadsEmbeddedCatalog(t *testing.T) {
	l := load(t, "").Localizer(DefaultLanguage)
	if got := l.T("button-copy-clipboard"); got != "复制" {
		t.Errorf("T(%q) = %q, want %q", "button-copy-clipboard", got, "复制")
	}
}

func TestTReturnsIDWhenMissing(t *testing.T) {
	l := load(t, "").Localizer(DefaultLanguage)
	if got := l.T("no-such-id"); got != "no-such-id" {
		t.Errorf("T(%q) = %q, want %q", "no-such-id", got, "no-such-id")
	}
}

func TestTFallsBackToEnglish(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, "fr", map[string]string{"toc-open": "Déplier"})
	l := load(t, dir).Localizer("fr")
	if got := l.T("toc-open"); got != "Déplier" {
		t.Errorf("T(%q) = %q, want %q", "toc-open", got, "Déplier")
	}
	want := load(t, "").Localizer(FallbackLanguage).T("toc-close")
	if got := l.T("toc-close"); got != want {
		t.Errorf("T(%q) = %q, want %q", "toc-close", got, want)
	}
}

func TestTFallsBackToDefaultLanguageAfterEnglish(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, "fr", map[string]string{"toc-open": "Déplier"})
	writeCatalog(t, dir, DefaultLanguage, map[string]string{"only-source": "仅中文"})
	l := load(t, dir).Localizer("fr")
	if got := l.T("only-source"); got != "仅中文" {
		t.Errorf("T(%q) = %q, want %q", "only-source", got, "仅中文")
	}
}

func TestTSubstitutesNamedArgs(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, DefaultLanguage, map[string]string{"greet": "{who} 有 {count} 条消息"})
	l := load(t, dir).Localizer(DefaultLanguage)

	if got := l.T("greet", "who", "Kakushi", "count", 3); got != "Kakushi 有 3 条消息" {
		t.Errorf("T(greet) = %q, want %q", got, "Kakushi 有 3 条消息")
	}
}

func TestTLeavesUnsuppliedPlaceholders(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, DefaultLanguage, map[string]string{"greet": "{who} 有 {count} 条消息"})
	l := load(t, dir).Localizer(DefaultLanguage)

	if got := l.T("greet", "who", "Kakushi"); got != "Kakushi 有 {count} 条消息" {
		t.Errorf("T(greet) = %q, want %q", got, "Kakushi 有 {count} 条消息")
	}
}

func TestTIgnoresTrailingOddArg(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, DefaultLanguage, map[string]string{"greet": "{who} 来了"})
	l := load(t, dir).Localizer(DefaultLanguage)

	if got := l.T("greet", "who", "Kakushi", "count"); got != "Kakushi 来了" {
		t.Errorf("T(greet) = %q, want %q", got, "Kakushi 来了")
	}
}

func TestLoadMergesOverrideDir(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, DefaultLanguage, map[string]string{"toc-open": "打开"})
	l := load(t, dir).Localizer(DefaultLanguage)

	if got := l.T("toc-open"); got != "打开" {
		t.Errorf("T(%q) = %q, want override %q", "toc-open", got, "打开")
	}
	if got := l.T("toc-close"); got != "收起" {
		t.Errorf("T(%q) = %q, want builtin %q", "toc-close", got, "收起")
	}
}

func TestLoadIgnoresMissingOverrideDir(t *testing.T) {
	l := load(t, filepath.Join(t.TempDir(), "missing")).Localizer(DefaultLanguage)
	if got := l.T("toc-close"); got != "收起" {
		t.Errorf("T(%q) = %q, want %q", "toc-close", got, "收起")
	}
}

func TestLoadRejectsBadJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "en"+fileSuffix), []byte("{"), 0o644); err != nil {
		t.Fatalf("WriteFile() err = %v, want nil", err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("Load() err = nil, want non-nil")
	}
}

func TestLocalizerFallsBackForUnknownLanguage(t *testing.T) {
	l := load(t, "").Localizer("de")
	if l.Lang() != DefaultLanguage {
		t.Errorf("Lang() = %q, want %q", l.Lang(), DefaultLanguage)
	}
}

func TestLocalizerNormalizesLanguageTag(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, "en", map[string]string{"toc-open": "Expand"})
	b := load(t, dir)

	if got := b.Localizer(" EN ").Lang(); got != "en" {
		t.Errorf("Localizer(%q).Lang() = %q, want %q", " EN ", got, "en")
	}
}

func TestBundleLanguages(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, "en", map[string]string{"toc-open": "Expand"})
	got := load(t, dir).Languages()

	if !slices.Equal(got, []string{"en", "zh-hans"}) {
		t.Errorf("Languages() = %v, want %v", got, []string{"en", "zh-hans"})
	}
}

func TestLoadKeysRendersIDAndArgs(t *testing.T) {
	b, err := LoadKeys()
	if err != nil {
		t.Fatalf("LoadKeys() err = %v, want nil", err)
	}
	l := b.Localizer(DefaultLanguage)
	if got, want := l.T("button-copy-clipboard"), "[button-copy-clipboard]"; got != want {
		t.Errorf("T(%q) = %q, want %q", "button-copy-clipboard", got, want)
	}
	if got, want := l.T("module-forum-title-named", "name", "Chat"), "[module-forum-title-named name=Chat]"; got != want {
		t.Errorf("T(%q, name, Chat) = %q, want %q", "module-forum-title-named", got, want)
	}
	if got, want := l.T("no-such-id"), "no-such-id"; got != want {
		t.Errorf("T(%q) = %q, want %q", "no-such-id", got, want)
	}
}

func TestLoadKeysDropsOtherLanguages(t *testing.T) {
	b, err := LoadKeys()
	if err != nil {
		t.Fatalf("LoadKeys() err = %v, want nil", err)
	}
	if got := b.Languages(); !slices.Equal(got, []string{DefaultLanguage}) {
		t.Errorf("Languages() = %v, want %v", got, []string{DefaultLanguage})
	}
}

func readEmbeddedCatalogs(t *testing.T) map[string]map[string]string {
	t.Helper()
	names, err := fs.Glob(embedded, embeddedDir+"/*"+fileSuffix)
	if err != nil {
		t.Fatalf("Glob() err = %v, want nil", err)
	}
	out := map[string]map[string]string{}
	for _, name := range names {
		raw, err := fs.ReadFile(embedded, name)
		if err != nil {
			t.Fatalf("ReadFile(%s) err = %v, want nil", name, err)
		}
		var entries map[string]string
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("Unmarshal(%s) err = %v, want nil", name, err)
		}
		out[Normalize(strings.TrimSuffix(path.Base(name), fileSuffix))] = entries
	}
	return out
}

func placeholderSet(text string) []string {
	found := placeholder.FindAllString(text, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

func TestEveryCatalogMatchesTheDefault(t *testing.T) {
	catalogs := readEmbeddedCatalogs(t)
	base, ok := catalogs[DefaultLanguage]
	if !ok {
		t.Fatalf("catalogs[%q] missing, want it embedded", DefaultLanguage)
	}
	for lang, catalog := range catalogs {
		if lang == DefaultLanguage {
			continue
		}
		for id, text := range catalog {
			want, ok := base[id]
			if !ok {
				t.Errorf("%s[%q] exists, want no id the default catalog lacks", lang, id)
				continue
			}
			if got, want := placeholderSet(text), placeholderSet(want); !slices.Equal(got, want) {
				t.Errorf("placeholders of %s[%q] = %v, want %v", lang, id, got, want)
			}
		}
		for id := range base {
			if _, ok := catalog[id]; !ok {
				t.Errorf("%s[%q] missing, want a translation", lang, id)
			}
		}
	}
}
