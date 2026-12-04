package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestIfPlatform(t *testing.T) {
	for _, tc := range []struct {
		name, src, plat string
		wantElse        bool
	}{
		{"is android", "if platform is android\n    tap \"A\"\n", "android", false},
		{"no is", "if platform ios\n    tap \"A\"\n", "ios", false},
		{"quoted value", "if platform is \"iOS\"\n    tap \"A\"\n", "ios", false},
		{"upper case", "if platform is ANDROID\n    tap \"A\"\n", "android", false},
		{"otherwise", "if platform is ios\n    tap \"A\"\n  otherwise\n    tap \"B\"\n", "ios", true},
		{"else", "if platform is android\n    tap \"A\"\n  else\n    tap \"B\"\n", "android", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := firstTest(t, "  "+tc.src)
			c, ok := steps[0].(parser.ConditionalStep)
			if !ok || c.Platform != tc.plat || len(c.Then) != 1 || (len(c.Else) == 1) != tc.wantElse {
				t.Fatalf("step = %+v", steps[0])
			}
		})
	}
}

func TestIfPlatformErrorsAndOldFormsUnchanged(t *testing.T) {
	_, err := parser.ParseFile("test \"t\"\n  if platform is web\n    tap \"A\"\n")
	if err == nil || !strings.Contains(err.Error(), "android or ios") {
		t.Fatalf("err = %v", err)
	}
	// A quoted "platform" is still a text condition.
	c := firstTest(t, "  if \"platform\" appears\n    tap \"A\"\n")[0].(parser.ConditionalStep)
	if c.Platform != "" || c.Condition != "platform" {
		t.Fatalf("conditional = %+v", c)
	}
}
