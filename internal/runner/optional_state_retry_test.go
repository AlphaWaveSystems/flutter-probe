package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// stateFake answers See with a state mismatch for the first failN calls, then succeeds; Wait always times out.
type stateFake struct {
	probelink.ProbeClient
	failN int32
	msg   string
	calls atomic.Int32
}

func (f *stateFake) See(_ context.Context, _ probelink.SeeParams) error {
	if f.calls.Add(1) <= f.failN {
		return errors.New(f.msg)
	}
	return nil
}

func (f *stateFake) Wait(_ context.Context, _ probelink.WaitParams) error {
	return errors.New("timed out waiting")
}

func runSrc(t *testing.T, f probelink.ProbeClient, body string) error {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n  " + body + "\n")
	if err != nil {
		t.Fatalf("parse %q: %v", body, err)
	}
	e := NewExecutor(f, nil, nil, 5*time.Second, false)
	return e.RunBody(context.Background(), prog.Tests[0].Body)
}

func TestWithinRetriesAFailingStateCheck(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		msg     string
		failN   int32
		wantErr bool
	}{
		{"enabled turns true inside within", `see "Save" is enabled within 5 seconds`, `"Save" is disabled`, 2, false},
		{"checked turns true inside within", `see "Terms" is checked within 5 seconds`, `"Terms" is not checked`, 2, false},
		{"without within it is evaluated once", `see "Save" is enabled`, `"Save" is disabled`, 2, true},
		{"never turns true: fails when the budget is spent", `see "Save" is enabled within 1 second`, `"Save" is disabled`, 1000, true},
		{"a refusal is not retried", `see "Save" is enabled within 5 seconds`, `"Save" cannot be evaluated: the target holds 2 controls that disagree (is disabled)`, 1000, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &stateFake{failN: c.failN, msg: c.msg}
			start := time.Now()
			err := runSrc(t, f, c.body)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.name == "a refusal is not retried" && f.calls.Load() != 1 {
				t.Errorf("a refusal was retried %d times", f.calls.Load())
			}
			if time.Since(start) > 4*time.Second {
				t.Errorf("took %v", time.Since(start))
			}
		})
	}
}

func TestOptionalWaitAndResponseStepsDoNotFailTheTest(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr bool
		http    bool
	}{
		{"wait until appears optional", `wait until "Never" appears optional within 1 second`, false, false},
		{"wait until appears without optional fails", `wait until "Never" appears within 1 second`, true, false},
		{"wait for response optional", `wait for response "/never" optional within 1 second`, false, true},
		{"wait for response without optional fails", `wait for response "/never" within 1 second`, true, true},
		{"see response optional", `see response "/never" status 200 optional`, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var f probelink.ProbeClient = &stateFake{}
			if c.http {
				f = &httpFake{}
			}
			err := runSrc(t, f, c.body)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}

func TestOptionalParsesOnWaitAIAndResponseSteps(t *testing.T) {
	cases := []struct {
		name string
		body string
		opt  func(parser.Step) bool
	}{
		{"wait until", `wait until "A" appears optional`, func(s parser.Step) bool { return s.(parser.WaitStep).Optional }},
		{"wait until any", `wait until any of "A", "B" appears optional`, func(s parser.Step) bool { return s.(parser.WaitStep).Optional }},
		{"wait seconds", `wait 2 seconds optional`, func(s parser.Step) bool { return s.(parser.WaitStep).Optional }},
		{"wait for response", `wait for response GET "/x" status 200 optional`, func(s parser.Step) bool { return s.(parser.HTTPStep).Optional }},
		{"see response", `see response "/x" status 200 optional`, func(s parser.Step) bool { return s.(parser.HTTPStep).Optional }},
		{"read with ai", `read "the code" with ai into otp optional`, func(s parser.Step) bool { return s.(parser.ActionStep).Optional }},
		{"assert no defects", `assert no defects with ai optional`, func(s parser.Step) bool { return s.(parser.AssertNoDefectsStep).Optional }},
		{"see with ai", `see "looks right" with ai optional`, func(s parser.Step) bool { return s.(parser.AssertStep).Optional }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + c.body + "\n")
			if err != nil {
				t.Fatal(err)
			}
			body := prog.Tests[0].Body
			if len(body) != 1 {
				t.Fatalf("want one step, got %d: %v", len(body), body)
			}
			if !c.opt(body[0]) || !stepIsOptional(body[0]) {
				t.Errorf("optional not set on %T", body[0])
			}
		})
	}
}
