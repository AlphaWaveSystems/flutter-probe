package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestParser_CopyTextOfWidget(t *testing.T) {
	for _, tc := range []struct {
		src  string
		kind parser.SelectorKind
		text string
	}{
		{`copy text of #orderId to clipboard`, parser.SelectorID, "#orderId"},
		{`copy text of "Order id" to clipboard`, parser.SelectorText, "Order id"},
		{`copy the text of "Order id" to the clipboard`, parser.SelectorText, "Order id"},
		{`copy #orderId to clipboard`, parser.SelectorID, "#orderId"},
		{`copy text of #orderId`, parser.SelectorID, "#orderId"},
	} {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Verb != parser.VerbCopyText || a.Sel == nil || a.Sel.Kind != tc.kind || a.Sel.Text != tc.text {
			t.Errorf("%q parsed as %+v", tc.src, prog.Tests[0].Body[0])
		}
	}
}

// `copy "literal" to clipboard` keeps its meaning.
func TestParser_CopyLiteralUnchanged(t *testing.T) {
	prog, err := parser.ParseFile(testBody(`copy "hello" to clipboard`))
	if err != nil {
		t.Fatal(err)
	}
	a := prog.Tests[0].Body[0].(parser.ActionStep)
	if a.Verb != parser.VerbCopyClipboard || a.Text != "hello" || a.Sel != nil {
		t.Errorf("parsed as %+v", a)
	}
}

func TestParser_CopyTextErrors(t *testing.T) {
	for src, want := range map[string]string{
		`copy text of`:                         "needs a selector",
		`copy text of #id somewhere else`:      "only \"to clipboard\"",
		`copy #id to clipboard and then paste`: "only \"to clipboard\"",
	} {
		_, err := parser.ParseFile(testBody(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v; want it to contain %q", src, err, want)
		}
	}
}

func TestParser_EraseCharacters(t *testing.T) {
	for _, tc := range []struct {
		src   string
		count int
	}{
		{`erase 5 characters`, 5},
		{`erase 1 character`, 1},
		{`erase 100 chars`, 100},
		{`erase characters`, parser.DefaultEraseCount},
		{`ERASE 7 Characters`, 7},
	} {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Verb != parser.VerbErase || a.Count != tc.count || a.Sel != nil {
			t.Errorf("%q parsed as %+v", tc.src, prog.Tests[0].Body[0])
		}
	}
}

func TestParser_EraseLimits(t *testing.T) {
	for _, src := range []string{`erase 0 characters`, `erase 101 characters`} {
		if _, err := parser.ParseFile(testBody(src)); err == nil || !strings.Contains(err.Error(), "1 to 100") {
			t.Errorf("%q: error %v; want the 1 to 100 limit", src, err)
		}
	}
}

// A recipe whose name starts with erase keeps working: only the exact step forms are claimed.
func TestParser_EraseRecipeNamesKeepWorking(t *testing.T) {
	for _, src := range []string{`erase the cart`, `erase everything now`, `erase 5 items`} {
		prog, err := parser.ParseFile(testBody(src))
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if _, ok := prog.Tests[0].Body[0].(parser.RecipeCall); !ok {
			t.Errorf("%q parsed as %+v; want a recipe call", src, prog.Tests[0].Body[0])
		}
	}
}
