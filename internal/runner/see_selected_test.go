package runner

import (
	"context"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// `see X is selected` reaches the agent as the check word "selected"; `see appearance dark` as check "appearance" with the mode and no selector.
func TestSeeSelectedAndAppearanceAreSentAsChecks(t *testing.T) {
	cases := []struct {
		src      string
		check    string
		checkVal string
		negated  bool
		selText  string
	}{
		{`see "Home" is selected`, "selected", "", false, "Home"},
		{`don't see #tab_home is selected`, "selected", "", true, "#tab_home"},
		{`see appearance dark`, "appearance", "dark", false, ""},
		{`don't see appearance light`, "appearance", "light", true, ""},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + c.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			client := &recordSeeClient{}
			e := &Executor{client: client, vars: map[string]string{}}
			if err := e.runAssert(context.Background(), prog.Tests[0].Body[0].(parser.AssertStep)); err != nil {
				t.Fatalf("runAssert: %v", err)
			}
			if len(client.got) != 1 {
				t.Fatalf("the agent got %d requests; want 1", len(client.got))
			}
			p := client.got[0]
			if p.Check != c.check || p.CheckVal != c.checkVal || p.Negated != c.negated || p.Pattern != "" {
				t.Errorf("sent check %q value %q negated %v pattern %q; want %q %q %v", p.Check, p.CheckVal, p.Negated, p.Pattern, c.check, c.checkVal, c.negated)
			}
			if p.Selector != (probelink.SelectorParam{}) && p.Selector.Text != c.selText {
				t.Errorf("selector text %q; want %q", p.Selector.Text, c.selText)
			}
			if c.check == "appearance" && p.Selector != (probelink.SelectorParam{}) {
				t.Errorf("appearance carries a selector %+v; it is a fact about the device", p.Selector)
			}
		})
	}
}

// The step reads as what it asserts in a report, and an appearance step is not a selector step (no implicit wait, no failed-selector hint).
func TestSeeAppearanceStepDescription(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  see appearance dark\n  don't see appearance light\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{vars: map[string]string{}}
	for i, want := range []string{"see appearance dark", "don't see appearance light"} {
		if got := e.stepDescription(prog.Tests[0].Body[i]); got != want {
			t.Errorf("step %d described %q; want %q", i, got, want)
		}
	}
}
