package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestParser_AssertValueForms(t *testing.T) {
	for _, tc := range []struct {
		src   string
		op    parser.ValueOp
		left  string
		right string
	}{
		{`assert "<a>" equals "<b>"`, parser.ValueEquals, "<a>", "<b>"},
		{`assert "<a>" is equal "x"`, parser.ValueEquals, "<a>", "x"},
		{`assert "<a>" does not equal "x"`, parser.ValueNotEquals, "<a>", "x"},
		{`assert "<a>" not equals "x"`, parser.ValueNotEquals, "<a>", "x"},
		{`assert "<a>" contains "x"`, parser.ValueContains, "<a>", "x"},
		{`assert "<a>" does not contain "x"`, parser.ValueNotContains, "<a>", "x"},
		{`assert "<a>" does not contains "x"`, parser.ValueNotContains, "<a>", "x"},
		{`assert "<a>" is empty`, parser.ValueEmpty, "<a>", ""},
		{`assert "<a>" is not empty`, parser.ValueNotEmpty, "<a>", ""},
		{`assert "<a>" not empty`, parser.ValueNotEmpty, "<a>", ""},
	} {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		a, ok := prog.Tests[0].Body[0].(parser.AssertValueStep)
		if !ok || a.Op != tc.op || a.Left != tc.left || a.Right != tc.right {
			t.Errorf("%q parsed as %+v", tc.src, prog.Tests[0].Body[0])
		}
	}
}

func TestParser_AssertValueErrors(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`assert "a"`, "expected equals"},
		{`assert "a" equals`, "quoted text to compare"},
		{`assert "a" equals "b" "c"`, "nothing may follow"},
		{`assert "a" is empty "b"`, "nothing may follow"},
		{`assert "a" does "b"`, "not equal"},
		{`assert "a" does not like "b"`, "equal"},
		{`assert "a" not like "b"`, "empty"},
		{`assert no defects`, `requires "with ai"`},
	} {
		_, err := parser.ParseFile(testBody(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: error %v; want it to contain %q", tc.src, err, tc.want)
		}
	}
}

func TestParser_AssertNoDefectsUnchanged(t *testing.T) {
	prog, err := parser.ParseFile(testBody(`assert no visual defects with ai`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := prog.Tests[0].Body[0].(parser.AssertNoDefectsStep); !ok {
		t.Errorf("parsed as %+v", prog.Tests[0].Body[0])
	}
}

func TestParser_Fail(t *testing.T) {
	prog, err := parser.ParseFile(testBody(`fail "stop: <why>"`))
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := prog.Tests[0].Body[0].(parser.FailStep); !ok || f.Message != "stop: <why>" {
		t.Errorf("parsed as %+v", prog.Tests[0].Body[0])
	}
	// anything else that starts with fail stays a recipe call
	for _, src := range []string{`fail`, `fail login`, `fail "a" "b"`} {
		prog, err := parser.ParseFile(testBody(src))
		if err != nil {
			continue
		}
		if _, ok := prog.Tests[0].Body[0].(parser.FailStep); ok {
			t.Errorf("%q parsed as a fail step", src)
		}
	}
}
