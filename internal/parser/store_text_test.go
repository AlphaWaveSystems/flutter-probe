package parser_test

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestParser_StoreTextOfWidget(t *testing.T) {
	for _, tc := range []struct {
		src  string
		kind parser.SelectorKind
		text string
		name string
	}{
		{`store text of #total as amount`, parser.SelectorID, "#total", "amount"},
		{`store text of "Balance" as bal`, parser.SelectorText, "Balance", "bal"},
		{`store the text of "Balance" as bal`, parser.SelectorText, "Balance", "bal"},
	} {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Verb != parser.VerbStoreText || a.Sel == nil || a.Sel.Kind != tc.kind || a.Sel.Text != tc.text || a.Name != tc.name {
			t.Errorf("%q parsed as %+v", tc.src, prog.Tests[0].Body[0])
		}
	}
}

// The older store forms keep their meaning.
func TestParser_StoreTextKeepsOtherForms(t *testing.T) {
	for _, tc := range []struct {
		src  string
		verb parser.ActionVerb
	}{
		{`store "hello" as greeting`, parser.VerbStore},
		{`store text of css:"#total" in webview as t`, parser.VerbStoreWebView},
	} {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		if a := prog.Tests[0].Body[0].(parser.ActionStep); a.Verb != tc.verb {
			t.Errorf("%q verb %q; want %q", tc.src, a.Verb, tc.verb)
		}
	}
}

func TestParser_StoreTextOfWidgetRejected(t *testing.T) {
	for _, src := range []string{
		`store text of #total`,        // no as
		`store text of #total as`,     // no name
		`store text of #total as x y`, // trailing text
	} {
		if _, err := parser.ParseFile(testBody(src)); err == nil {
			t.Errorf("%q parsed without an error", src)
		}
	}
}
