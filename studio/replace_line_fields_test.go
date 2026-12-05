package main

import (
	"reflect"
	"strings"
	"testing"

	pp "github.com/alphawavesystems/flutter-probe/internal/parser"
)

// A replacement may change what a step looks for, never how it acts or how it matches. The parser kept gaining fields for that (a repeat, a point,
// `exact`, a state, a scope) and the profile did not know them, so a replacement could drop one without a word.

func TestReplaceLineKeepsTheFieldsTheProfileDidNotKnow(t *testing.T) {
	body := strings.Join([]string{`test "t"`, `  open the app`, `  STEP`, ``}, "\n")
	for _, c := range []struct{ orig, kept, dropped string }{
		{`tap "Add" 3 times every 200 ms`, `tap "Add now" 3 times every 200 ms`, `tap "Add now"`},
		{`tap "Add" 3 times`, `tap "Add now" 3 times`, `tap "Add now" 4 times`},
		{`tap exact "Add"`, `tap exact "Add now"`, `tap "Add now"`},
		{`tap "Add" enabled`, `tap "Add now" enabled`, `tap "Add now"`},
		{`tap "Add" in "Cart"`, `tap "Add now" in "Cart"`, `tap "Add now"`},
		{`tap "Add" in "Cart"`, `tap "Add" in "Basket"`, `tap "Add" in "Cart" in "Page"`},
		{`tap at 50%,50%`, `tap at 50%,50%`, `tap at 40%,50%`},
		{`see exact "Welcome"`, `see exact "Welcome back"`, `see "Welcome back"`},
		{`see "Welcome" enabled`, `see "Welcome back" enabled`, `see "Welcome back"`},
		{`wait until "Done" appears optional`, `wait until "Done now" appears optional`, `wait until "Done now" appears`},
	} {
		src := strings.Replace(body, "STEP", c.orig, 1)
		if _, err := stepsOf(src); err != nil {
			t.Fatalf("%q does not parse: %v", c.orig, err)
		}
		line := "  " + c.orig
		if got := replaceAt(src, 3, line, c.dropped); got.OK {
			t.Errorf("%q was replaced by %q, which drops or changes a field: %+v", c.orig, c.dropped, got)
		}
		if c.kept != c.orig {
			if got := replaceAt(src, 3, line, c.kept); !got.OK {
				t.Errorf("%q was refused for %q, which keeps every field: %+v", c.orig, c.kept, got)
			}
		}
	}
}

// Every field of the steps and the selector a replacement may touch is classified: in the profile (a change is refused), free (what the
// fix is for), or a step with it set is not on the closed list. A field the parser gains later fails this test until it is classified on purpose.
var fieldClass = map[string]string{
	// ActionStep
	"ActionStep.Verb": "profile", "ActionStep.Sel": "profile", "ActionStep.Text": "profile", "ActionStep.Optional": "profile", "ActionStep.IfVisible": "profile",
	"ActionStep.At": "profile", "ActionStep.EndAt": "profile", "ActionStep.DurationMs": "profile", "ActionStep.Repeat": "profile", "ActionStep.EveryMs": "profile",
	"ActionStep.StartPercent": "profile",
	"ActionStep.Direction":    "denied", "ActionStep.Percent": "denied", "ActionStep.DirectionWord": "denied", "ActionStep.Name": "denied", "ActionStep.To": "denied",
	"ActionStep.Until": "denied", "ActionStep.AppID": "denied", "ActionStep.Args": "denied", "ActionStep.DeepLink": "denied", "ActionStep.WebView": "denied",
	"ActionStep.BaselinePath": "denied", "ActionStep.MatchPercent": "denied", "ActionStep.Count": "denied",
	"ActionStep.Line": "free",
	// AssertStep
	"AssertStep.Negated": "profile", "AssertStep.Count": "profile", "AssertStep.Check": "profile", "AssertStep.CheckVal": "profile", "AssertStep.Pattern": "profile",
	"AssertStep.Optional": "profile", "AssertStep.Any": "profile", "AssertStep.Sel": "profile",
	"AssertStep.WithAI": "denied", "AssertStep.Native": "denied", "AssertStep.WebView": "denied", "AssertStep.Appearance": "denied",
	"AssertStep.Line": "free",
	// WaitStep
	"WaitStep.Kind": "profile", "WaitStep.Pattern": "profile", "WaitStep.Any": "profile", "WaitStep.Optional": "profile",
	"WaitStep.Duration": "denied", "WaitStep.WebView": "denied", "WaitStep.Target": "free", "WaitStep.Line": "free",
	// Selector: the text, the id and the names of the scopes are what a fix changes; the rest is shape
	"Selector.Kind": "profile", "Selector.Relation": "profile", "Selector.Match": "profile", "Selector.State": "profile", "Selector.Ancestors": "profile", "Selector.Also": "profile",
	"Selector.Text": "free", "Selector.Ordinal": "free", "Selector.Container": "free", "Selector.Anchor": "free", "Selector.TargetID": "free", "Selector.RefID": "free",
}

func fieldsOf(v any) []string {
	rt := reflect.TypeOf(v)
	var out []string
	for i := 0; i < rt.NumField(); i++ {
		out = append(out, rt.Name()+"."+rt.Field(i).Name)
	}
	return out
}

func TestEveryStepAndSelectorFieldIsClassified(t *testing.T) {
	have := map[string]bool{}
	for _, v := range []any{pp.ActionStep{}, pp.AssertStep{}, pp.WaitStep{}, pp.Selector{}} {
		for _, f := range fieldsOf(v) {
			have[f] = true
			if fieldClass[f] == "" {
				t.Errorf("the parser has the field %s, which Replace the line has not classified: add it to fieldClass in replace_line_fields_test.go and, if it is how the step acts or matches, to fixProfile or selectorShape", f)
			}
		}
	}
	for f := range fieldClass {
		if !have[f] {
			t.Errorf("%s is classified but the parser no longer has it", f)
		}
	}
}

// The classification is what the code does: changing a "profile" field changes the profile, and setting a "denied" one takes the step off the list.
func TestTheFieldClassificationMatchesTheProfile(t *testing.T) {
	sel := &pp.Selector{Kind: pp.SelectorText, Text: "Add"}
	bases := map[string]pp.Step{
		"ActionStep": pp.ActionStep{Verb: pp.VerbTap, Sel: sel},
		"AssertStep": pp.AssertStep{Sel: *sel},
		"WaitStep":   pp.WaitStep{Kind: pp.WaitAppears, Target: "Add"},
	}
	sample := func(f reflect.Value) {
		switch f.Kind() {
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int, reflect.Int64:
			f.SetInt(3)
		case reflect.Float64:
			f.SetFloat(3)
		case reflect.String:
			f.SetString("x")
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		case reflect.Ptr:
			f.Set(reflect.New(f.Type().Elem()))
		}
	}
	check := func(name string, base pp.Step, fieldOf func(pp.Step) (reflect.Value, pp.Step)) {
		p0, ok0 := fixProfile(base)
		if !ok0 {
			t.Fatalf("%s: the base step is not on the list", name)
		}
		rt := reflect.TypeOf(base)
		for i := 0; i < rt.NumField(); i++ {
			key := rt.Name() + "." + rt.Field(i).Name
			cp := reflect.New(rt).Elem()
			cp.Set(reflect.ValueOf(base))
			f := cp.Field(i)
			if f.Kind() == reflect.Interface || key == "ActionStep.Verb" || key == "WaitStep.Kind" || key == "AssertStep.Check" || key == "ActionStep.Sel" || key == "AssertStep.Sel" {
				continue // changed by the cases below
			}
			sample(f)
			p1, ok1 := fixProfile(cp.Interface().(pp.Step))
			switch fieldClass[key] {
			case "profile":
				if !ok1 || p1 == p0 {
					t.Errorf("%s is classified as profile but changing it changes nothing (%v, %q)", key, ok1, p1)
				}
			case "denied":
				if ok1 {
					t.Errorf("%s is classified as denied but a step with it set is still on the list", key)
				}
			case "free":
				if !ok1 || p1 != p0 {
					t.Errorf("%s is classified as free but changes the profile or the list (%v)", key, ok1)
				}
			}
		}
		_ = fieldOf
	}
	for name, b := range bases {
		check(name, b, nil)
	}
	// Selector fields, through an action
	s0 := func(mod func(*pp.Selector)) string {
		c := *sel
		mod(&c)
		p, _ := fixProfile(pp.ActionStep{Verb: pp.VerbTap, Sel: &c})
		return p
	}
	base := s0(func(*pp.Selector) {})
	for key, mod := range map[string]func(*pp.Selector){
		"Selector.Kind":      func(s *pp.Selector) { s.Kind = pp.SelectorPositional },
		"Selector.Relation":  func(s *pp.Selector) { s.Kind = pp.SelectorRelational; s.Relation = "below" },
		"Selector.Match":     func(s *pp.Selector) { s.Match = "exact" },
		"Selector.State":     func(s *pp.Selector) { s.State = "enabled" },
		"Selector.Ancestors": func(s *pp.Selector) { s.Ancestors = pp.NewScopeRefs([]pp.ScopeRef{{Text: "a"}}) },
		"Selector.Also":      func(s *pp.Selector) { s.Also = pp.NewScopeRefs([]pp.ScopeRef{{Text: "a"}}) },
		"Selector.Text":      func(s *pp.Selector) { s.Text = "Other" },
		"Selector.Ordinal":   func(s *pp.Selector) { s.Ordinal = 2 },
		"Selector.Container": func(s *pp.Selector) { s.Container = "Cart" },
		"Selector.Anchor":    func(s *pp.Selector) { s.Anchor = "Cart" },
		"Selector.TargetID":  func(s *pp.Selector) { s.TargetID = true },
		"Selector.RefID":     func(s *pp.Selector) { s.RefID = true },
	} {
		changed := s0(mod) != base
		if (fieldClass[key] == "profile") != changed {
			t.Errorf("%s is classified %q but changing it changes the profile: %v", key, fieldClass[key], changed)
		}
	}
}
