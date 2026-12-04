package parser

import "testing"

// lexLine returns the types and literals of the tokens of src, without NEWLINE/INDENT/EOF noise.
func lexLiterals(t *testing.T, src string) []string {
	t.Helper()
	toks, err := NewLexer(src).Tokenize()
	if err != nil {
		t.Fatalf("lex %q: %v", src, err)
	}
	var out []string
	for _, tk := range toks {
		if tk.Type == TOKEN_ID || (tk.Type == TOKEN_IDENT && len(tk.Literal) > 0 && tk.Literal[0] == '@') {
			out = append(out, tk.Literal)
		}
	}
	return out
}

func TestIDAndTagNames(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"plain id", "tap #submit", []string{"#submit"}},
		{"underscore id", "tap #sign_in_2", []string{"#sign_in_2"}},
		{"kebab id", "tap #submit-btn", []string{"#submit-btn"}},
		{"dotted id", "tap #user.name", []string{"#user.name"}},
		{"colon id", "tap #screen:login", []string{"#screen:login"}},
		{"mixed id", "tap #a-b.c:d_e", []string{"#a-b.c:d_e"}},
		{"trailing dot is punctuation", "tap #submit.", []string{"#submit"}},
		{"trailing colon is punctuation", "tap #submit:", []string{"#submit"}},
		{"trailing hyphen is punctuation", "tap #submit-", []string{"#submit"}},
		{"double dot stops", "tap #a..b", []string{"#a"}},
		{"plain tag", "test \"x\"\n  @smoke\n", []string{"@smoke"}},
		{"kebab tag", "test \"x\"\n  @pull-request @wip\n", []string{"@pull-request", "@wip"}},
		{"tag keeps dot out", "test \"x\"\n  @a.b\n", []string{"@a"}},
		{"tag trailing hyphen", "test \"x\"\n  @smoke-\n", []string{"@smoke"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := lexLiterals(t, c.src)
			if len(got) != len(c.want) {
				t.Fatalf("tokens %v, want %v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("tokens %v, want %v", got, c.want)
				}
			}
		})
	}
}

func TestHyphenatedTagKeepsTheTestBody(t *testing.T) {
	prog, err := ParseFile("test \"login\"\n  @pull-request @smoke\n  tap \"Login\"\n  tap #sign-in.button\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Tests) != 1 {
		t.Fatalf("tests = %d", len(prog.Tests))
	}
	tc := prog.Tests[0]
	if len(tc.Tags) != 2 || tc.Tags[0] != "pull-request" || tc.Tags[1] != "smoke" {
		t.Errorf("tags = %v", tc.Tags)
	}
	if len(tc.Body) != 2 {
		t.Errorf("body steps = %d, want 2", len(tc.Body))
	}
}

func TestOldIDFormsStillParse(t *testing.T) {
	for _, src := range []string{
		"test \"a\"\n  tap #submit\n",
		"test \"a\"\n  tap #\"x.y\"\n",
		"test \"a\"\n  type \"hi\" into #email_field\n",
		"test \"a\"\n  see #title\n",
	} {
		if _, err := ParseFile(src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}
