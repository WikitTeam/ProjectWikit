package modules

import "testing"

func TestChatHeightStyle(t *testing.T) {
	cases := map[string]string{
		"":      "",
		"300":   ` style="height: 300px"`,
		"300px": ` style="height: 300px"`,
		"20":    ` style="height: 150px"`,
		"99999": ` style="height: 2000px"`,
		"100%":  ` style="height: 100%"`,
		"150%":  ` style="height: 100%"`,
		"0%":    "",
		"auto":  "",
	}
	for in, want := range cases {
		if got := chatHeightStyle(in); got != want {
			t.Errorf("chatHeightStyle(%q) = %q, want %q", in, got, want)
		}
	}
}
