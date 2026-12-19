package modules

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/module"
)

func TestParsePollBody(t *testing.T) {
	got := parsePollBody("++ Best tale?\n\nPick one.\n* Rain\n*  Lighthouse \nstray\n* Platform\n")
	if got.question != "++ Best tale?\n\nPick one." {
		t.Errorf("question = %q, want %q", got.question, "++ Best tale?\n\nPick one.")
	}
	want := []string{"Rain", "Lighthouse", "Platform"}
	if !slices.Equal(got.options, want) {
		t.Errorf("options = %q, want %q", got.options, want)
	}
}

func TestParsePollClose(t *testing.T) {
	zone := time.FixedZone("x", 9*3600)
	at, ok := parsePollClose("2027-01-31", zone)
	if !ok || !at.Equal(time.Date(2027, 1, 31, 23, 59, 59, 0, zone)) {
		t.Errorf("parsePollClose(date) = %v, %v, want end of that day", at, ok)
	}
	at, ok = parsePollClose("2027-01-31 18:30", zone)
	if !ok || !at.Equal(time.Date(2027, 1, 31, 18, 30, 0, 0, zone)) {
		t.Errorf("parsePollClose(datetime) = %v, %v, want 18:30", at, ok)
	}
	if at, ok := parsePollClose("", zone); !ok || at != nil {
		t.Errorf("parsePollClose(\"\") = %v, %v, want nil, true", at, ok)
	}
	if _, ok := parsePollClose("next week", zone); ok {
		t.Error("parsePollClose(\"next week\") ok = true, want false")
	}
}

func TestPollDefinition(t *testing.T) {
	body := "Q?\n* A\n* B\n* C\n"
	p, _, err := pollDefinition(module.Env{}, map[string]string{"name": "q1", "choices": "2", "results": "always", "voters": "shown"}, body)
	if err != nil {
		t.Fatalf("pollDefinition() err = %v, want nil", err)
	}
	if p.MaxChoices != 2 {
		t.Errorf("MaxChoices = %d, want 2", p.MaxChoices)
	}
	if p.Results != pollResultsAll {
		t.Errorf("Results = %q, want %q", p.Results, pollResultsAll)
	}
	if !p.ShowVoters {
		t.Error("ShowVoters = false, want true")
	}
}

func TestPollDefinitionRejects(t *testing.T) {
	cases := map[string]struct {
		params map[string]string
		body   string
		id     string
	}{
		"no name":      {map[string]string{}, "* A\n* B", "poll-no-name"},
		"bad name":     {map[string]string{"name": "a b"}, "* A\n* B", "poll-no-name"},
		"one option":   {map[string]string{"name": "q"}, "* A", "poll-few-options"},
		"same option":  {map[string]string{"name": "q"}, "* A\n* A", "poll-same-option"},
		"too many":     {map[string]string{"name": "q", "choices": "3"}, "* A\n* B", "poll-bad-params"},
		"bad results":  {map[string]string{"name": "q", "results": "never"}, "* A\n* B", "poll-bad-params"},
		"bad closes":   {map[string]string{"name": "q", "closes": "soon"}, "* A\n* B", "poll-bad-params"},
		"bad voters":   {map[string]string{"name": "q", "voters": "all"}, "* A\n* B", "poll-bad-params"},
		"zero choices": {map[string]string{"name": "q", "choices": "0"}, "* A\n* B", "poll-bad-params"},
	}
	for name, c := range cases {
		_, _, err := pollDefinition(module.Env{}, c.params, c.body)
		var me *module.Error
		if !errors.As(err, &me) || me.Message != c.id {
			t.Errorf("%s: pollDefinition() err = %v, want %s", name, err, c.id)
		}
	}
}
