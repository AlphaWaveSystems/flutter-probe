package parser

import (
	"reflect"
	"strings"
	"testing"
)

// FP-260: NAME="text" and NAME=3 in a recipe call are named arguments; they are not part of the name and not positional.
func TestRecipeCallNamedArguments(t *testing.T) {
	tests := []struct {
		name      string
		line      string
		wantName  string
		wantArgs  []string
		wantNamed []NamedArg
	}{
		{"only named", `sign in as with email="a@b.co" password="pw"`, "sign in as with", nil,
			[]NamedArg{{"email", "a@b.co"}, {"password", "pw"}}},
		{"positional then named", `sign in as "a@b.co" with password="pw"`, "sign in as <arg> with", []string{"a@b.co"},
			[]NamedArg{{"password", "pw"}}},
		{"named first", `login USER="x" "y"`, "login <arg>", []string{"y"},
			[]NamedArg{{"USER", "x"}}},
		{"a number", `pay with amount=42`, "pay with", nil,
			[]NamedArg{{"amount", "42"}}},
		{"a decimal", `pay with amount=4.5`, "pay with", nil,
			[]NamedArg{{"amount", "4.5"}}},
		{"keeps the case of the name", `login with User_Name2="x"`, "login with", nil,
			[]NamedArg{{"User_Name2", "x"}}},
		{"a keyword may be a name", `login with type="x"`, "login with", nil,
			[]NamedArg{{"type", "x"}}},
		{"a placeholder and an environment reference stay in the value", `login with who="<me>" pw="${PW}"`, "login with", nil,
			[]NamedArg{{"who", "<me>"}, {"pw", "${PW}"}}},
		{"an empty value", `login with who=""`, "login with", nil,
			[]NamedArg{{"who", ""}}},
		{"no named argument", `login "a" with "b"`, "login <arg> with <arg>", []string{"a", "b"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + tc.line + "\n")
			if err != nil {
				t.Fatal(err)
			}
			body := prog.Tests[0].Body
			if len(body) != 1 {
				t.Fatalf("want one step, got %d: %+v", len(body), body)
			}
			rc, ok := body[0].(RecipeCall)
			if !ok {
				t.Fatalf("want a recipe call, got %T", body[0])
			}
			if rc.Name != tc.wantName {
				t.Errorf("name = %q, want %q", rc.Name, tc.wantName)
			}
			if !reflect.DeepEqual(rc.Args, tc.wantArgs) && !(len(rc.Args) == 0 && len(tc.wantArgs) == 0) {
				t.Errorf("args = %q, want %q", rc.Args, tc.wantArgs)
			}
			if !reflect.DeepEqual(rc.Named, tc.wantNamed) {
				t.Errorf("named = %+v, want %+v", rc.Named, tc.wantNamed)
			}
		})
	}
}

// A name given twice is an error, with the line.
func TestRecipeCallDuplicateNamedArgument(t *testing.T) {
	_, err := ParseFile("test \"t\"\n  tap \"x\"\n  login with a=\"1\" a=\"2\"\n")
	if err == nil || !strings.Contains(err.Error(), "line 3") || !strings.Contains(err.Error(), "a is given twice") {
		t.Errorf("want an error naming the line and the argument, got %v", err)
	}
}

// An = that is not glued to a name and a value is read as it always was: the = is skipped, so these are the positional calls they were.
func TestEqualsSignElsewhereIsReadAsBefore(t *testing.T) {
	for _, line := range []string{`login a = "x"`, `login a= "x"`, `login a ="x"`, `login a=x`, `login a==`} {
		prog, err := ParseFile("test \"t\"\n  " + line + "\n")
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		rc, ok := prog.Tests[0].Body[0].(RecipeCall)
		if !ok || len(rc.Named) != 0 {
			t.Errorf("%q: want a call without named arguments, got %+v", line, prog.Tests[0].Body[0])
		}
	}
}

// The lexer makes the argument-name token only where a name, an = and a string or number touch.
func TestLexerArgNameToken(t *testing.T) {
	toks, err := NewLexer(`login a="x" b=2 c = "y" a-b="q"` + "\n").Tokenize()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tok := range toks {
		if tok.Type == TOKEN_ARGNAME {
			names = append(names, tok.Literal)
		}
	}
	if strings.Join(names, ",") != "a,b" {
		t.Errorf("argument names = %v, want a,b", names)
	}
}
