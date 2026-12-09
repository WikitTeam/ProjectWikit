package articlepage

import "testing"

func TestSideName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"nav:scpper", "nav:scpper", true},
		{" Nav:SCPPER ", "nav:scpper", true},
		{"nav:", "", false},
		{"scpper", "", false},
		{"admin:secret", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := sideName(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("sideName(%q) = %q, %v, want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
