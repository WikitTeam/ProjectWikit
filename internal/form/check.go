package form

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	ProblemRequired = "required"
	ProblemShort    = "short"
	ProblemLong     = "long"
	ProblemMatch    = "match"
	ProblemURL      = "url"
)

type Problem struct {
	Kind  string
	Count int
}

func (f Field) WithSchema(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "://") || strings.HasPrefix(value, "mailto:") {
		return value
	}
	schema := f.DefaultSchema
	if schema == "" {
		schema = "http://"
	}
	return schema + value
}

func linkable(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme != "" && (u.Host != "" || u.Scheme == "mailto") &&
		!strings.ContainsAny(raw, " \t\r\n[]|")
}

func pattern(spec string) (*regexp.Regexp, bool) {
	spec = strings.TrimSpace(spec)
	end := strings.LastIndex(spec, "/")
	if !strings.HasPrefix(spec, "/") || end < 1 {
		re, err := regexp.Compile(spec)
		return re, err == nil
	}
	body, flags := spec[1:end], ""
	for _, c := range spec[end+1:] {
		if strings.ContainsRune("imsU", c) {
			flags += string(c)
		}
	}
	if flags != "" {
		body = "(?" + flags + ")" + body
	}
	re, err := regexp.Compile(body)
	return re, err == nil
}

func (f Field) Check(value string) (Problem, bool) {
	switch f.Type {
	case TypeStatic, TypeHidden, TypeCheckbox:
		return Problem{}, true
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		if f.Required {
			return Problem{Kind: ProblemRequired}, false
		}
		return Problem{}, true
	}
	if f.Type == TypeText || f.Type == TypeWiki {
		count := utf8.RuneCountInString(trimmed)
		if f.MinLength > 0 && count < f.MinLength {
			return Problem{Kind: ProblemShort, Count: f.MinLength}, false
		}
		if f.MaxLength > 0 && count > f.MaxLength {
			return Problem{Kind: ProblemLong, Count: f.MaxLength}, false
		}
	}
	if f.Type == TypeURL && !linkable(f.WithSchema(trimmed)) {
		return Problem{Kind: ProblemURL}, false
	}
	if f.Match != "" {
		if re, ok := pattern(f.Match); ok && !re.MatchString(value) {
			return Problem{Kind: ProblemMatch}, false
		}
	}
	return Problem{}, true
}
