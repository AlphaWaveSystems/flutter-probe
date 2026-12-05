package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

type clipRecorder struct {
	fakeAIClient
	text      string
	readErr   error
	copyErr   error
	copied    []string
	actions   []string
	actionErr error
	failAt    int // the 1-based action that fails (0 = none)
	sel       []probelink.SelectorParam
}

func (r *clipRecorder) ReadText(_ context.Context, sel probelink.SelectorParam) (string, error) {
	r.sel = append(r.sel, sel)
	return r.text, r.readErr
}
func (r *clipRecorder) CopyToClipboard(_ context.Context, text string) error {
	if r.copyErr == nil {
		r.copied = append(r.copied, text)
	}
	return r.copyErr
}
func (r *clipRecorder) DeviceAction(_ context.Context, action, value string) error {
	r.actions = append(r.actions, action+":"+value)
	if r.failAt > 0 && len(r.actions) == r.failAt {
		return r.actionErr
	}
	return nil
}

func stepOf(t *testing.T, src string) parser.ActionStep {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n  " + src + "\n")
	if err != nil {
		t.Fatal(err)
	}
	return prog.Tests[0].Body[0].(parser.ActionStep)
}

func TestCopyTextOfWidget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		rec     clipRecorder
		wantSel probelink.SelectorParam
		wantErr string
	}{
		{name: "by id", src: `copy text of #orderId to clipboard`, rec: clipRecorder{text: "A-1042"}, wantSel: probelink.SelectorParam{Kind: "id", Text: "#orderId"}},
		{name: "id without the words", src: `copy #orderId to clipboard`, rec: clipRecorder{text: "A-1042"}, wantSel: probelink.SelectorParam{Kind: "id", Text: "#orderId"}},
		{name: "by label", src: `copy text of "Order id" to clipboard`, rec: clipRecorder{text: "A-1042"}, wantSel: probelink.SelectorParam{Kind: "text", Text: "Order id"}},
		{name: "widget not found reaches the test", src: `copy text of #orderId to clipboard`, rec: clipRecorder{readErr: errors.New("Widget not found")}, wantErr: "Widget not found"},
		{name: "a failed copy reaches the test", src: `copy text of #orderId to clipboard`, rec: clipRecorder{text: "x", copyErr: errors.New("no clipboard")}, wantErr: "no clipboard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := tc.rec
			e := &Executor{client: &rec, vars: map[string]string{}}
			err := e.runAction(context.Background(), stepOf(t, tc.src))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v; want it to contain %q", err, tc.wantErr)
				}
				if _, set := e.vars["clipboard"]; set {
					t.Error("<clipboard> was set although the step failed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(rec.sel) != 1 || rec.sel[0].Kind != tc.wantSel.Kind || rec.sel[0].Text != tc.wantSel.Text {
				t.Errorf("asked for %+v; want %+v", rec.sel, tc.wantSel)
			}
			if len(rec.copied) != 1 || rec.copied[0] != rec.text {
				t.Errorf("copied %v; want [%q]", rec.copied, rec.text)
			}
			if got := e.resolve("<clipboard>"); got != rec.text {
				t.Errorf("<clipboard> resolves to %q; want %q", got, rec.text)
			}
			if e.clipboard().get() {
				t.Error("the text of a widget of the app marked the clipboard as tainted")
			}
		})
	}
}

// What a tainted copy left on the clipboard is replaced by a widget's text: the flag goes down.
func TestCopyTextClearsClipboardTaint(t *testing.T) {
	e := &Executor{client: &clipRecorder{text: "A-1"}, vars: map[string]string{}}
	e.clipboard().set(true)
	if err := e.runAction(context.Background(), stepOf(t, `copy text of #orderId to clipboard`)); err != nil {
		t.Fatal(err)
	}
	if e.clipboard().get() {
		t.Error("the clipboard still counts as tainted after a copy of a widget's text")
	}
}

func TestEraseCharacters(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want int
	}{
		{"five", `erase 5 characters`, 5},
		{"one", `erase 1 character`, 1},
		{"the default", `erase characters`, 50},
		{"the cap", `erase 100 characters`, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &clipRecorder{}
			e := &Executor{client: rec, vars: map[string]string{}}
			if err := e.runAction(context.Background(), stepOf(t, tc.src)); err != nil {
				t.Fatal(err)
			}
			if len(rec.actions) != tc.want {
				t.Fatalf("%d key presses; want %d", len(rec.actions), tc.want)
			}
			for _, a := range rec.actions {
				if a != "press_key:backspace" {
					t.Fatalf("pressed %q; want press_key:backspace", a)
				}
			}
		})
	}
}

func TestEraseStopsAtTheFirstError(t *testing.T) {
	rec := &clipRecorder{failAt: 3, actionErr: errors.New("agent lost")}
	e := &Executor{client: rec, vars: map[string]string{}}
	err := e.runAction(context.Background(), stepOf(t, `erase 10 characters`))
	if err == nil || !strings.Contains(err.Error(), "agent lost") || !strings.Contains(err.Error(), "character 3 of 10") {
		t.Fatalf("error %v; want it to name the failed character and the cause", err)
	}
	if len(rec.actions) != 3 {
		t.Errorf("%d presses after the failure; want 3", len(rec.actions))
	}
}

func TestEraseStopsWhenTheRunIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := &clipRecorder{}
	e := &Executor{client: rec, vars: map[string]string{}}
	if err := e.runErase(ctx, parser.ActionStep{Verb: parser.VerbErase, Count: 5}); err == nil {
		t.Error("a cancelled run kept erasing")
	}
	if len(rec.actions) != 0 {
		t.Errorf("%d presses after the cancel; want 0", len(rec.actions))
	}
}

func TestEraseRefusesMoreThanTheCap(t *testing.T) {
	e := &Executor{client: &clipRecorder{}, vars: map[string]string{}}
	if err := e.runErase(context.Background(), parser.ActionStep{Verb: parser.VerbErase, Count: 101}); err == nil {
		t.Error("101 characters was accepted")
	}
}

func TestCopyTextAndEraseDescriptions(t *testing.T) {
	e := &Executor{vars: map[string]string{}}
	for src, want := range map[string]string{
		`copy text of #orderId to clipboard`: `copy text of "#orderId" to clipboard`,
		`erase 5 characters`:                 `erase 5 characters`,
	} {
		prog, err := parser.ParseFile("test \"t\"\n  " + src + "\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := e.stepDescription(prog.Tests[0].Body[0]); got != want {
			t.Errorf("%q described %q; want %q", src, got, want)
		}
	}
}
