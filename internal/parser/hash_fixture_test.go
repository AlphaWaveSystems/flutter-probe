package parser_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// testdata/probescript-hash.json is the table of what a # means on a ProbeScript line: a comment, or the start of an #id. The lexer is the truth
// for what runs; the Studio editor's highlighter (studio/frontend/probescript-tests/hash-selector.test.ts) reads the same table, so the two cannot
// drift. For each line: "ids" are the #id tokens the lexer emits, and "comment", when set, is the text from the # that starts the comment to the end
// of the line. Everything from there on must add nothing to the tokens of the line.
type hashCase struct {
	Name    string   `json:"name"`
	Line    string   `json:"line"`
	IDs     []string `json:"ids"`
	Comment *string  `json:"comment"`
}

func lexLine(t *testing.T, line string) []parser.Token {
	t.Helper()
	toks, err := parser.NewLexer("test \"t\"\n" + line + "\n").Tokenize()
	if err != nil {
		t.Fatalf("lex %q: %v", line, err)
	}
	return toks
}

func tokenKeys(toks []parser.Token) []string {
	out := make([]string, len(toks))
	for i, tk := range toks {
		out[i] = fmt.Sprintf("%v:%s", tk.Type, tk.Literal)
	}
	return out
}

func TestLexerReadsHashTheWayTheHighlighterDoes(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/probescript-hash.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []hashCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 30 {
		t.Fatalf("table too small: %d cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			toks := lexLine(t, c.Line)
			var ids []string
			for _, tk := range toks {
				if tk.Type == parser.TOKEN_ID {
					ids = append(ids, tk.Literal)
				}
			}
			if strings.Join(ids, " ") != strings.Join(c.IDs, " ") {
				t.Fatalf("%q: the lexer emits ids %v, the table says %v", c.Line, ids, c.IDs)
			}
			if c.Comment != nil {
				at := strings.Index(c.Line, *c.Comment)
				if at < 0 {
					t.Fatalf("%q does not contain its comment %q", c.Line, *c.Comment)
				}
				before := tokenKeys(lexLine(t, c.Line[:at]))
				all := tokenKeys(toks)
				if strings.Join(before, "|") != strings.Join(all, "|") {
					t.Fatalf("%q: the text from %q on is not all comment; tokens %v, without it %v", c.Line, *c.Comment, all, before)
				}
			}
		})
	}
}
