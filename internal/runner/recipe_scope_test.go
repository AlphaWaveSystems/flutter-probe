package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// run parses src, registers its recipes and runs the first test, returning the executor so a test can read the variables left behind.
func runScopeScript(t *testing.T, src string) (*Executor, error) {
	t.Helper()
	prog, err := parser.ParseFile(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	e := newTestExecutor()
	for _, r := range prog.Recipes {
		e.RegisterRecipe(r)
	}
	return e, e.RunBody(context.Background(), prog.Tests[0].Body)
}

// Two recipes with a parameter of the same name do not collide, and a recipe does not change a variable of its caller (FP-260; before, the test's own
// <name> was "b" after the calls).
func TestRecipeParametersAreScopedToTheCall(t *testing.T) {
	e, err := runScopeScript(t, `recipe "first" (name)
  store "<name>-1" as seen1

recipe "second" (name)
  store "<name>-2" as seen2

test "t"
  store "mine" as name
  first "a"
  second "b"
`)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"name": "mine", "seen1": "a-1", "seen2": "b-2"} {
		if got := e.vars[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

// A parameter that did not exist before the call does not exist after it, and a recipe that fails still puts the caller's variables back.
func TestRecipeParametersAreRemovedAfterTheCallEvenOnError(t *testing.T) {
	e, _ := runScopeScript(t, `recipe "boom" (token)
  store "<token>" as kept
  fail "stop"

test "t"
  store "outer" as other
  boom "x"
`)
	if _, ok := e.vars["token"]; ok {
		t.Errorf("token still set after a failed call: %q", e.vars["token"])
	}
	if e.vars["kept"] != "x" || e.vars["other"] != "outer" {
		t.Errorf("kept=%q other=%q", e.vars["kept"], e.vars["other"])
	}
}

// A recipe that passes its own parameter on to another recipe with a parameter of the same name hands over the value, not the placeholder.
func TestRecipeArgumentIsReadInTheCallersScope(t *testing.T) {
	e, err := runScopeScript(t, `recipe "inner" (user)
  store "inner:<user>" as innerSeen

recipe "outer" (user)
  inner "<user>"
  store "outer:<user>" as outerSeen

test "t"
  outer "ana"
`)
	if err != nil {
		t.Fatal(err)
	}
	if e.vars["innerSeen"] != "inner:ana" || e.vars["outerSeen"] != "outer:ana" {
		t.Errorf("innerSeen=%q outerSeen=%q", e.vars["innerSeen"], e.vars["outerSeen"])
	}
}

// A generator in an argument is read once per call, so the parameter has one value wherever the recipe uses it (before, the recipe saw the text
// "<random.uuid>").
func TestRecipeArgumentGeneratorIsReadOnceAtTheCall(t *testing.T) {
	e, err := runScopeScript(t, `recipe "mail" (addr)
  store "<addr>" as one
  store "<addr>" as two

test "t"
  mail "<random.uuid>"
`)
	if err != nil {
		t.Fatal(err)
	}
	first, second := e.vars["one"], e.vars["two"]
	if first == "" || strings.Contains(first, "<random.") || first != second {
		t.Errorf("first=%q second=%q, want one generated value", first, second)
	}
}

// Named arguments bind a parameter by name, in any order, override a positional one, and bind any other name as a variable of the call.
func TestNamedRecipeArguments(t *testing.T) {
	tests := []struct {
		name string
		call string
		want map[string]string
	}{
		{"by name, any order", `sign in with password="pw" email="a@b.co"`, map[string]string{"seen": "a@b.co/pw"}},
		{"by name after a positional one", `sign in "a@b.co" with password="pw"`, map[string]string{"seen": "a@b.co/pw"}},
		{"a named argument wins over the positional one", `sign in "x" with email="a@b.co" password="pw"`, map[string]string{"seen": "a@b.co/pw"}},
		{"a name that is no parameter is a variable of the call", `sign in "a@b.co" "pw" with region="eu"`, map[string]string{"seen": "a@b.co/pw", "regionSeen": "eu"}},
		{"a number", `sign in "a@b.co" with password=42`, map[string]string{"seen": "a@b.co/42"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, err := runScopeScript(t, `recipe "sign in" (email, password)
  store "<email>/<password>" as seen
  store "<region>" as regionSeen

test "t"
  `+tc.call+"\n")
			if err != nil {
				t.Fatal(err)
			}
			for k, want := range tc.want {
				if got := e.vars[k]; got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			for _, k := range []string{"email", "password", "region"} {
				if _, ok := e.vars[k]; ok {
					t.Errorf("%s leaked out of the call", k)
				}
			}
		})
	}
}

// ${NAME} inside a recipe sees the named arguments of the call first, then the outer environment; after the call it is the outer value again, and a
// nested call sees its own.
func TestNamedArgumentsAreVisibleAsEnvironmentValues(t *testing.T) {
	t.Setenv("FP260_USER", "from-os")
	prog, err := parser.ParseFile(`recipe "login"
  store "${FP260_USER}" as seenInside
  nested with FP260_USER="deep"
  store "${FP260_USER}" as afterNested

recipe "nested"
  store "${FP260_USER}" as seenNested

test "t"
  login with FP260_USER="ana"
  store "${FP260_USER}" as seenOutside
`)
	if err != nil {
		t.Fatal(err)
	}
	e := newTestExecutor()
	for _, r := range prog.Recipes {
		e.RegisterRecipe(r)
	}
	if err := e.RunBody(context.Background(), prog.Tests[0].Body); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"seenInside": "ana", "seenNested": "deep", "afterNested": "ana", "seenOutside": "from-os"} {
		if got := e.vars[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if len(e.callEnv) != 0 {
		t.Errorf("callEnv not empty after the calls: %v", e.callEnv)
	}
}

// A value of a named argument that names a variable or an environment value of the caller is read in the caller's scope, so a recipe can be handed
// ${USER} under the name USER.
func TestNamedArgumentValueIsReadInTheCallersScope(t *testing.T) {
	t.Setenv("FP260_SECRET", "s3cret-value")
	e, err := runScopeScript(t, `recipe "login" (who)
  store "<who>|${FP260_SECRET}|<FP260_SECRET>" as seen

test "t"
  store "ana" as me
  login with who="<me>" FP260_SECRET="${FP260_SECRET}"
`)
	if err != nil {
		t.Fatal(err)
	}
	// the value of ${FP260_SECRET} is handed on under the same name without looping on itself
	if got := e.vars["seen"]; got != "ana|s3cret-value|s3cret-value" {
		t.Errorf("seen = %q", got)
	}
}

// A tainted value stays tainted when it goes through a parameter, and the flag goes with the call.
func TestRecipeParameterCarriesTaintAndRestoresIt(t *testing.T) {
	prog, err := parser.ParseFile(`recipe "pass" (v)
  store "<v>" as dup

test "t"
  pass "<page>"
`)
	if err != nil {
		t.Fatal(err)
	}
	e := newTestExecutor()
	e.RegisterRecipe(prog.Recipes[0])
	e.setVar("page", "from a page", true)
	e.setVar("v", "clean", false)
	if err := e.RunBody(context.Background(), prog.Tests[0].Body); err != nil {
		t.Fatal(err)
	}
	if !e.tainted["dup"] {
		t.Error("the value stored inside the recipe lost the taint of the page value")
	}
	if e.tainted["v"] || e.vars["v"] != "clean" {
		t.Errorf("v = %q tainted=%v, want the clean value back", e.vars["v"], e.tainted["v"])
	}
}
