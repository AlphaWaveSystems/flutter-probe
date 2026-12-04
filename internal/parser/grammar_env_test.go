package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// ${NAME} and ${NAME:-default} are text of a STRING to the parser (the runtime reads them): the lexer keeps them whole, and grammar.md
// defines them (FP-246).
func TestGrammarEnvReferenceIsStringContent(t *testing.T) {
	for _, text := range []string{
		"${NAME}",
		"${NAME:-default}",
		"${NAME:-}",
		"${A:-x}/${B:-y z}",
		"${BASE_URL:-https://example.com:8080/a-b}/login",
	} {
		toks, err := parser.NewLexer("test \"t\"\n  type \"" + text + "\" into \"Field\"\n").Tokenize()
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		var got []string
		for _, tk := range toks {
			if tk.Type == parser.TOKEN_STRING {
				got = append(got, tk.Literal)
			}
		}
		if len(got) != 3 || got[1] != text {
			t.Errorf("strings of %q = %q, want the reference kept whole as the second string", text, got)
		}
		if _, err := parser.ParseFile("test \"t\"\n  type \"" + text + "\" into \"Field\"\n"); err != nil {
			t.Errorf("%q does not parse: %v", text, err)
		}
	}
}

func TestGrammarPageDefinesEnvReference(t *testing.T) {
	prods := grammarProductions(t, readFile(t, grammarPagePath(t)))
	for _, name := range []string{"env-reference", "env-name", "env-default"} {
		if _, ok := prods[name]; !ok {
			t.Errorf("grammar.md does not define %q", name)
		}
	}
	if rhs := prods["env-reference"]; !strings.Contains(rhs, ":-") {
		t.Errorf("env-reference does not show the :- default form: %q", rhs)
	}
}
