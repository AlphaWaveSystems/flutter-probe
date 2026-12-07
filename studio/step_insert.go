package main

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// The device pane puts one step at the editor cursor, and before the editor changes Studio compares what the parser reads in the text before and
// after. A count of steps is not enough for that: a step written between the line that opens a block (`if`, `repeat`, `else`) and the block's body
// leaves the count one higher while the block has lost its body and the old body is read as something else. So the comparison is of the whole
// outline: every test, recipe, hook and step, with its kind, its place (which body of which step it is in, and how deep) and its own text.

// outlineEntry is one node of what the parser read: the program, a test, a recipe, a hook, a composite test or a step.
type outlineEntry struct {
	Depth int    // 0 for the program, 1 for a test, a recipe, a hook or a composite test, then one more for each body
	Role  string // the field of the parent that holds it: Tests, Body, Then, Else, Step, Inner, ...
	Kind  string // the Go type of the node in the parser's tree
	Sig   string // the node's own fields, without its line number and without the steps it holds
}

var stepType = reflect.TypeOf((*parser.Step)(nil)).Elem()

type outliner struct{ entries []outlineEntry }

// holdsSteps says whether a struct type has a body: a field that is a step or a list of steps.
func holdsSteps(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		ft := t.Field(i).Type
		if ft == stepType || (ft.Kind() == reflect.Slice && ft.Elem() == stepType) {
			return true
		}
	}
	return false
}

// node adds the entry of one struct of the tree (v) and, after it, the entries of everything it holds.
func (o *outliner) node(v reflect.Value, depth int, role string) {
	at := len(o.entries)
	o.entries = append(o.entries, outlineEntry{Depth: depth, Role: role, Kind: v.Type().Name()})
	var sig strings.Builder
	o.fields(v, depth, &sig)
	o.entries[at].Sig = sig.String()
}

// fields writes the fields of a struct to sig. A step, a list of steps, and a list of structs that hold steps (the tests of a program) are not
// written: each becomes an entry of its own, one level deeper. The line number is left out everywhere, because every line below an insert moves.
func (o *outliner) fields(v reflect.Value, depth int, sig *strings.Builder) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f, fv := t.Field(i), v.Field(i)
		switch {
		case f.Name == "Line" && f.Type.Kind() == reflect.Int:
		case f.Type == stepType:
			if !fv.IsNil() {
				o.child(fv.Elem(), depth+1, f.Name)
			}
		case f.Type.Kind() == reflect.Slice && f.Type.Elem() == stepType:
			for j := 0; j < fv.Len(); j++ {
				if e := fv.Index(j); !e.IsNil() {
					o.child(e.Elem(), depth+1, f.Name)
				}
			}
		case f.Type.Kind() == reflect.Slice && holdsSteps(f.Type.Elem()):
			for j := 0; j < fv.Len(); j++ {
				o.node(fv.Index(j), depth+1, f.Name)
			}
		default:
			sig.WriteString(f.Name)
			sig.WriteByte('=')
			o.value(fv, depth, sig)
			sig.WriteByte(';')
		}
	}
}

// child adds a step: the parser's steps are structs, or pointers to structs.
func (o *outliner) child(v reflect.Value, depth int, role string) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		o.entries = append(o.entries, outlineEntry{Depth: depth, Role: role, Kind: v.Type().String(), Sig: fmt.Sprint(v)})
		return
	}
	o.node(v, depth, role)
}

// value writes any value that is not a step in a form that two equal values share and two different ones do not.
func (o *outliner) value(v reflect.Value, depth int, sig *strings.Builder) {
	switch v.Kind() {
	case reflect.String:
		sig.WriteString(strconv.Quote(v.String()))
	case reflect.Struct:
		sig.WriteByte('{')
		o.fields(v, depth, sig)
		sig.WriteByte('}')
	case reflect.Slice, reflect.Array:
		sig.WriteByte('[')
		for i := 0; i < v.Len(); i++ {
			o.value(v.Index(i), depth, sig)
			sig.WriteByte(',')
		}
		sig.WriteByte(']')
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			sig.WriteString("nil")
			return
		}
		sig.WriteByte('&')
		o.value(v.Elem(), depth, sig)
	case reflect.Map:
		keys := make([]string, 0, v.Len())
		byKey := map[string]reflect.Value{}
		for _, k := range v.MapKeys() {
			var ks strings.Builder
			o.value(k, depth, &ks)
			keys = append(keys, ks.String())
			byKey[ks.String()] = v.MapIndex(k)
		}
		sort.Strings(keys)
		sig.WriteString("map[")
		for _, k := range keys {
			sig.WriteString(k)
			sig.WriteByte(':')
			o.value(byKey[k], depth, sig)
			sig.WriteByte(',')
		}
		sig.WriteByte(']')
	default:
		fmt.Fprint(sig, v)
	}
}

// stepOutline is the outline of a ProbeScript text, or false when the text does not parse.
func stepOutline(content string) ([]outlineEntry, bool) {
	prog, err := parser.ParseFile(content)
	if err != nil || prog == nil {
		return nil, false
	}
	o := &outliner{}
	o.node(reflect.ValueOf(*prog), 0, "")
	return o.entries, true
}

// Why a step is not inserted (StepInsertVerdict.Why).
const (
	insertNotAStep      = "not-a-step"       // the step's own text is not exactly one step without a body
	insertFileUnparsed  = "file-unparsed"    // the file did not parse before the insert and does not with it
	insertBreaksParse   = "breaks-parse"     // the file parsed before the insert and does not with it
	insertNotOneNewStep = "not-one-new-step" // the file with the step is not the file before plus exactly that one step
)

// StepInsertVerdict is the answer of CheckStepInsert: OK, or why not.
type StepInsertVerdict struct {
	OK  bool   `json:"ok"`
	Why string `json:"why"`
}

// CheckStepInsert says whether the text `after` is the text `before` with exactly the one step `step` added: everything the parser read before is
// still read, in the same order, of the same kind, in the same body at the same depth and with the same content, and there is one entry more, which
// is the step (as the parser reads it alone in a test) and holds nothing. It reads nothing and runs nothing. The device pane asks it before it changes
// the editor, so a step that would land outside every body (dropped by the parser without an error), take a block's body away, split a block in two
// or be read as two steps is not written. A file that did not parse before is not refused for that when it parses with the step and the step is in it.
func (a *App) CheckStepInsert(before, after, step string) StepInsertVerdict {
	if strings.ContainsAny(step, "\r\n") {
		return StepInsertVerdict{Why: insertNotAStep}
	}
	alone, ok := stepOutline("test \"t\"\n  " + step + "\n")
	// alone is the program, the test and the step: three entries when the text is one step that holds nothing.
	if !ok || len(alone) != 3 {
		return StepInsertVerdict{Why: insertNotAStep}
	}
	want := alone[2]
	is := func(e outlineEntry) bool { return e.Kind == want.Kind && e.Sig == want.Sig }

	was, parsedBefore := stepOutline(before)
	now, parsedAfter := stepOutline(after)
	switch {
	case !parsedAfter && !parsedBefore:
		return StepInsertVerdict{Why: insertFileUnparsed}
	case !parsedAfter:
		return StepInsertVerdict{Why: insertBreaksParse}
	case !parsedBefore:
		// Nothing to compare with: the step must at least be there, as a step of a body, holding nothing.
		for i, e := range now {
			if is(e) && (i+1 == len(now) || now[i+1].Depth <= e.Depth) {
				return StepInsertVerdict{OK: true}
			}
		}
		return StepInsertVerdict{Why: insertNotOneNewStep}
	}
	if len(now) != len(was)+1 {
		return StepInsertVerdict{Why: insertNotOneNewStep}
	}
	// The new entry is at an index i where now without it is was: i is not after the first difference from the start, and not before the last one from the end.
	prefix := 0
	for prefix < len(was) && was[prefix] == now[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(was) && was[len(was)-1-suffix] == now[len(now)-1-suffix] {
		suffix++
	}
	for i := len(was) - suffix; i <= prefix; i++ {
		e := now[i]
		if is(e) && (i+1 == len(now) || now[i+1].Depth <= e.Depth) {
			return StepInsertVerdict{OK: true}
		}
	}
	return StepInsertVerdict{Why: insertNotOneNewStep}
}
