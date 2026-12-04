package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

type textReader struct {
	fakeAIClient
	text string
	err  error
	got  []probelink.SelectorParam
}

func (r *textReader) ReadText(_ context.Context, sel probelink.SelectorParam) (string, error) {
	r.got = append(r.got, sel)
	return r.text, r.err
}

func TestStoreTextOfWidget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		text    string
		err     error
		wantVar string
		wantSel probelink.SelectorParam
		wantErr string
	}{
		{name: "by id", src: `store text of #total as amount`, text: "Total: 42", wantVar: "Total: 42", wantSel: probelink.SelectorParam{Kind: "id", Text: "#total"}},
		{name: "by label", src: `store text of "Balance" as amount`, text: "12.50", wantVar: "12.50", wantSel: probelink.SelectorParam{Kind: "text", Text: "Balance"}},
		{name: "an empty text is stored as empty", src: `store text of #total as amount`, text: "", wantVar: ""},
		{name: "an agent error reaches the test", src: `store text of #total as amount`, err: errors.New("Widget not found"), wantErr: "Widget not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			rec := &textReader{text: tc.text, err: tc.err}
			e := &Executor{client: rec, vars: map[string]string{}}
			err = e.runAction(context.Background(), prog.Tests[0].Body[0].(parser.ActionStep))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v; want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := e.vars["amount"]; got != tc.wantVar {
				t.Errorf("amount = %q; want %q", got, tc.wantVar)
			}
			if tc.wantSel.Kind != "" && (len(rec.got) != 1 || rec.got[0].Kind != tc.wantSel.Kind || rec.got[0].Text != tc.wantSel.Text) {
				t.Errorf("asked for %+v; want %+v", rec.got, tc.wantSel)
			}
			if e.resolve("<amount>") != tc.wantVar {
				t.Errorf("<amount> resolves to %q; want %q", e.resolve("<amount>"), tc.wantVar)
			}
		})
	}
}

func TestStoreTextDescription(t *testing.T) {
	prog, _ := parser.ParseFile("test \"t\"\n  store text of #total as amount\n")
	e := &Executor{vars: map[string]string{}}
	if got, want := e.stepDescription(prog.Tests[0].Body[0]), `store text of "#total" as "amount"`; got != want {
		t.Errorf("described %q; want %q", got, want)
	}
}
