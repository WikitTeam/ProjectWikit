package form

import (
	"strings"
	"testing"
)

func TestReadFieldWikidotProperties(t *testing.T) {
	def, _, err := Parse("[[form]]\nfields:\n  city:\n    label: City\n    width: 20\n  code:\n    join: true\n    before: '+('\n    after: kph\n    match: /^[0-9]+$/\n    match-error: digits only\n  site:\n    type: url\n    required: true\n    default-schema: ftp://\n[[/form]]")
	if err != nil {
		t.Fatalf("Parse err = %v, want nil", err)
	}
	code, _ := def.Field("code")
	if !code.Join {
		t.Errorf("code.Join = false, want true")
	}
	if code.Before != "+(" || code.After != "kph" {
		t.Errorf("code before/after = %q/%q, want %q/%q", code.Before, code.After, "+(", "kph")
	}
	if code.MatchError != "digits only" {
		t.Errorf("code.MatchError = %q, want %q", code.MatchError, "digits only")
	}
	city, _ := def.Field("city")
	if city.Width != 20 {
		t.Errorf("city.Width = %d, want 20", city.Width)
	}
	site, _ := def.Field("site")
	if !site.Required || site.DefaultSchema != "ftp://" {
		t.Errorf("site required/schema = %v/%q, want true/%q", site.Required, site.DefaultSchema, "ftp://")
	}
}

func TestFieldCheck(t *testing.T) {
	cases := []struct {
		field Field
		value string
		want  string
	}{
		{Field{Type: TypeText, Required: true}, "  ", ProblemRequired},
		{Field{Type: TypeText}, "", ""},
		{Field{Type: TypeText, Match: "/^[0-9]+$/"}, "12a", ProblemMatch},
		{Field{Type: TypeText, Match: "/^[0-9]+$/"}, "123", ""},
		{Field{Type: TypeText, Match: "/^abc$/i"}, "ABC", ""},
		{Field{Type: TypeText, Match: "/(?<=x)y/"}, "anything", ""},
		{Field{Type: TypeText, MinLength: 3}, "ab", ProblemShort},
		{Field{Type: TypeURL}, "example.com/a", ""},
		{Field{Type: TypeURL}, "not a url", ProblemURL},
		{Field{Type: TypeCheckbox, Required: true}, "", ""},
	}
	for _, c := range cases {
		p, ok := c.field.Check(c.value)
		if c.want == "" && !ok {
			t.Errorf("Check(%+v, %q) = %q, want ok", c.field, c.value, p.Kind)
		}
		if c.want != "" && p.Kind != c.want {
			t.Errorf("Check(%+v, %q) = %q, want %q", c.field, c.value, p.Kind, c.want)
		}
	}
}

func TestWithSchema(t *testing.T) {
	cases := []struct{ schema, in, want string }{
		{"", "example.com", "http://example.com"},
		{"ftp://", "files.example", "ftp://files.example"},
		{"", "https://a.b", "https://a.b"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := (Field{DefaultSchema: c.schema}).WithSchema(c.in); got != c.want {
			t.Errorf("WithSchema(%q, %q) = %q, want %q", c.schema, c.in, got, c.want)
		}
	}
}

func TestDataURL(t *testing.T) {
	def := &Definition{Fields: []Field{{Name: "site", Type: TypeURL}}}
	got, _ := def.Data(map[string]string{"site": "https://a.example/x"}, "site")
	if want := "[https://a.example/x https://a.example/x]"; got != want {
		t.Errorf("Data(site) = %q, want %q", got, want)
	}
}

func TestDefaultLayout(t *testing.T) {
	def := &Definition{Fields: []Field{
		{Name: "city", Label: "City", Type: TypeText},
		{Name: "code", Label: "Postcode", Type: TypeText, Join: true, After: "kph"},
		{Name: "secret", Type: TypeHidden},
		{Name: "notes", Label: "Notes", Type: TypeWiki},
	}}
	got := def.DefaultLayout()
	for _, want := range []string{
		`[[table class="form-table"]]`,
		`[[row class="form-row row-1"]]`,
		`[[span class="form-label"]]City[[/span]]`,
		` [[span class="form-label"]]Postcode[[/span]] [[span class="form-value field-code"]]%%form_data{code}%% @@kph@@[[/span]]`,
		`[[row class="form-row row-2"]]`,
		"[[div class=\"form-value field-notes\"]]\n%%form_data{notes}%%\n[[/div]]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("DefaultLayout() = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "secret") {
		t.Errorf("DefaultLayout() = %q, want no hidden field", got)
	}
}

func TestParseDashLabelsAndBlockHints(t *testing.T) {
	def, _, err := Parse("[[form]]\nfields:\n  email:\n    label: - 邮箱地址\n    type: text\n    hint: |\n      first\n      label: - kept\n\n      last\n  level:\n    label: 级别\n    type: select\n    values:\n      a: 甲\n      b: 乙\n[[/form]]")
	if err != nil {
		t.Fatalf("Parse err = %v, want nil", err)
	}
	email, _ := def.Field("email")
	if email.Label != "- 邮箱地址" {
		t.Errorf("email.Label = %q, want %q", email.Label, "- 邮箱地址")
	}
	if want := "first\nlabel: - kept\n\nlast\n"; email.Hint != want {
		t.Errorf("email.Hint = %q, want %q", email.Hint, want)
	}
	level, _ := def.Field("level")
	if level.Type != TypeSelect || len(level.Options) != 2 {
		t.Errorf("level = %s with %d options, want select with 2", level.Type, len(level.Options))
	}
}
