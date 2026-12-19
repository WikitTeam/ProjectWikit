package form

import (
	"regexp"
	"strconv"
	"strings"
)

var unsafeClass = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func (d *Definition) DefaultLayout() string {
	var b strings.Builder
	b.WriteString("[[table class=\"form-table\"]]\n")
	row, open := 0, false
	for _, f := range d.Fields {
		if f.Type == TypeHidden {
			continue
		}
		block := f.Type == TypeWiki || f.Type == TypeStatic
		if !f.Join || !open {
			if open {
				b.WriteString("[[/cell]]\n[[/row]]\n")
			}
			row++
			b.WriteString("[[row class=\"form-row row-" + strconv.Itoa(row) + "\"]]\n")
			b.WriteString("[[cell class=\"form-labels\"]]")
			if f.Label != "" {
				b.WriteString("[[span class=\"form-label\"]]" + f.Label + "[[/span]]")
			}
			b.WriteString("[[/cell]]\n[[cell class=\"form-values\"]]\n")
			open = true
		} else if f.Label != "" {
			b.WriteString(" [[span class=\"form-label\"]]" + f.Label + "[[/span]] ")
		}
		class := "form-value field-" + unsafeClass.ReplaceAllString(f.Name, "")
		value := "%%form_data{" + f.Name + "}%%"
		if f.Before != "" {
			value = EscapeMarkup(f.Before) + " " + value
		}
		if f.After != "" {
			value += " " + EscapeMarkup(f.After)
		}
		if block {
			b.WriteString("[[div class=\"" + class + "\"]]\n" + value + "\n[[/div]]\n")
		} else {
			b.WriteString("[[span class=\"" + class + "\"]]" + value + "[[/span]]")
		}
	}
	if open {
		b.WriteString("\n[[/cell]]\n[[/row]]\n")
	}
	b.WriteString("[[/table]]\n")
	return b.String()
}
