package parser_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// The lines in testdata/selector-injection.json are what the device view
// inserts for a selected element (VS Code extension and Studio use the same
// rule). Widget text comes from the device screen, so each generated line must
// parse as exactly one action step, whatever the text contains. The TS tests
// assert the same table against the TypeScript implementations.
func TestSelectorInjectionFixtureParsesAsOneStep(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/selector-injection.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string  `json:"name"`
		Key  *string `json:"key"`
		Line *string `json:"line"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatalf("fixture too small: %d cases", len(cases))
	}
	checked := 0
	for _, c := range cases {
		if c.Line == nil {
			continue // refused by the extension, nothing is inserted
		}
		checked++
		t.Run(c.Name, func(t *testing.T) {
			if strings.ContainsAny(*c.Line, "\n\r  ") {
				t.Fatalf("line contains a line break: %q", *c.Line)
			}
			prog, err := parser.ParseFile("test \"t\"\n  " + *c.Line + "\n")
			if err != nil {
				t.Fatalf("parse error for %q: %v", *c.Line, err)
			}
			if len(prog.Tests) != 1 || len(prog.Tests[0].Body) != 1 {
				t.Fatalf("want one test with one step for %q, got %+v", *c.Line, prog.Tests)
			}
			a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
			if !ok {
				t.Fatalf("step is %T, want ActionStep, for %q", prog.Tests[0].Body[0], *c.Line)
			}
			if a.Verb != parser.VerbTap {
				t.Fatalf("verb %v, want tap, for %q", a.Verb, *c.Line)
			}
			// FP-292: a line that names an #id must read back as that id, whole. A key such as login-button, a.b or row:3 is one id; a
			// lexer that stopped at the separator would leave a shorter id and a stray token.
			if strings.HasPrefix(*c.Line, "tap #") {
				want := strings.TrimPrefix(*c.Line, "tap #")
				if a.Sel == nil || a.Sel.Kind != parser.SelectorID || strings.TrimPrefix(a.Sel.Text, "#") != want {
					t.Fatalf("the id of %q read back as %+v, want the whole id %q", *c.Line, a.Sel, want)
				}
				if c.Key == nil || *c.Key != want {
					t.Fatalf("the id %q of %q is not the key of the case (%v)", want, *c.Line, c.Key)
				}
				// FP-292: the engine of the chip and Go's unicode tables disagree about which non-ASCII characters are letters and digits (U+0558 is a
				// letter to one and not to the other), so the chip writes an #id only for a key that is ASCII throughout.
				for _, r := range want {
					if r > unicode.MaxASCII {
						t.Fatalf("the id %q of %q has a non-ASCII character: the chip must fall back to the text", want, *c.Line)
					}
				}
			} else if a.Sel == nil || a.Sel.Kind == parser.SelectorID {
				t.Fatalf("%q must read back as a quoted text or type, got %+v", *c.Line, a.Sel)
			}
		})
	}
	if checked < 10 {
		t.Fatalf("only %d lines checked", checked)
	}
}

// FP-292: the device view writes #key only for a key the lexer reads as one whole id: letters, digits and underscores, joined by single - . or :
// separators, each followed by a name character. For the keys it refuses, writing #key anyway would not give the id the user clicked: the
// lexer drops the separator or leaves a second statement. This pins why the refusal is right.
func TestSelectorChipRefusedKeysAreNotOneID(t *testing.T) {
	for _, key := range []string{"a-", "a.", "row:", "a--b", "a-.b", "-a", ".a", ":a"} {
		prog, err := parser.ParseFile("test \"t\"\n  tap #" + key + "\n")
		if err != nil {
			continue // a parse error is not one whole id either
		}
		body := prog.Tests[0].Body
		if len(body) != 1 {
			continue // a second statement is not one whole id either
		}
		a, ok := body[0].(parser.ActionStep)
		if ok && a.Sel != nil && a.Sel.Kind == parser.SelectorID && strings.TrimPrefix(a.Sel.Text, "#") == key {
			t.Errorf("#%s reads back as the whole id %q: the device view may write it", key, key)
		}
	}
}
