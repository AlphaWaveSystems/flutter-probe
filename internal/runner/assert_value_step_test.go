package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestAssertValueSteps(t *testing.T) {
	vars := map[string]string{"a": "hello world", "b": "hello world", "e": "", "n": "42"}
	for _, tc := range []struct {
		src     string
		wantErr string // empty: passes
	}{
		{`assert "<a>" equals "<b>"`, ""},
		{`assert "<a>" equals "hello world"`, ""},
		{`assert "<n>" equals "43"`, `expected "42" to equal "43"`},
		{`assert "<a>" does not equal "<n>"`, ""},
		{`assert "<a>" does not equal "<b>"`, "not to equal"},
		{`assert "<a>" contains "world"`, ""},
		{`assert "<a>" contains "mars"`, "to contain"},
		{`assert "<a>" does not contain "mars"`, ""},
		{`assert "<a>" does not contain "hello"`, "not to contain"},
		{`assert "<e>" is empty`, ""},
		{`assert "<a>" is empty`, "to be empty"},
		{`assert "<a>" is not empty`, ""},
		{`assert "<e>" is not empty`, "not to be empty"},
		{`assert "<e>" is not empty`, "line 2"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			e := &Executor{vars: vars}
			err = e.dispatchStep(context.TODO(), nil, prog.Tests[0].Body[0])
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %v; want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestFailStep(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  fail \"bad <n>\"\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{vars: map[string]string{"n": "7"}}
	err = e.dispatchStep(context.TODO(), nil, prog.Tests[0].Body[0])
	if err == nil || err.Error() != "bad 7" {
		t.Fatalf("error %v; want \"bad 7\"", err)
	}
}

func TestAssertValueDescriptionNeverShowsValues(t *testing.T) {
	prog, _ := parser.ParseFile("test \"t\"\n  assert \"<secret>\" equals \"<other>\"\n")
	e := &Executor{vars: map[string]string{"secret": "hunter2", "other": "x"}}
	got := e.stepDescription(prog.Tests[0].Body[0])
	if strings.Contains(got, "hunter2") || got != `assert "<secret>" equals "<other>"` {
		t.Errorf("described %q", got)
	}
}
