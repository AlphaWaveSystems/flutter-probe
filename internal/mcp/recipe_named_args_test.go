package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-260: write_test's description and mcp.md show a recipe called with named arguments, write_test takes the form end to end and keeps it, and
// migrate_maestro writes it for a runFlow with env.
func TestRecipeNamedArgumentsThroughTheMCP(t *testing.T) {
	for _, tool := range tools {
		switch tool.Name {
		case "write_test":
			for _, w := range []string{`email="a@b.co" password="pw"`, "cannot change a variable of its caller"} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("write_test description does not contain %q", w)
				}
			}
		case "migrate_maestro":
			if !strings.Contains(tool.Description, "named arguments") {
				t.Error("migrate_maestro description does not say runFlow env becomes named arguments")
			}
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`sign in as with email="a@b.co" password="pw" REGION="eu"`, "named arguments of the recipe call"} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("mcp.md does not contain %q", w)
		}
	}

	dir := isolate(t)
	const script = "recipe \"sign in as\" (email, password)\n  type \"<email>\" into \"Email\"\n  type \"<password>\" into \"Password\"\n  type \"${REGION}\" into \"Region\"\n\ntest \"named\"\n  sign in as with email=\"a@b.co\" password=\"pw\" REGION=\"eu\"\n  sign in as \"c@d.co\" with password=\"pw2\"\n"
	path := dir + "/tests/named.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused named arguments: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil || string(written) != script {
		t.Fatalf("the file is %q (%v); want the script as written", written, err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatal(err)
	}
	rc, ok := prog.Tests[0].Body[0].(parser.RecipeCall)
	if !ok || len(rc.Named) != 3 || rc.Named[2] != (parser.NamedArg{Name: "REGION", Value: "eu"}) {
		t.Errorf("the named arguments were lost on the way: %+v", prog.Tests[0].Body[0])
	}
	if text, isErr := annCall(t, "write_test", map[string]any{"path": dir + "/tests/dup.probe", "content": "test \"t\"\n  login with a=\"1\" a=\"2\"\n"}); !isErr || !strings.Contains(text, "given twice") {
		t.Errorf("a name given twice should be refused with a message, got error=%v %q", isErr, text)
	}

	out := migrateText(t, map[string]any{"yaml": "- runFlow:\n    env:\n      USER: bob\n    commands:\n      - tapOn: \"${USER}\"\n"})
	for _, w := range []string{`with USER=\"bob\"`, `recipe \"inline flow 1\"`, `tap on \"${USER}\"`} {
		if !strings.Contains(out, w) {
			t.Errorf("migrate_maestro result does not contain %s:\n%s", w, out)
		}
	}
	if strings.Contains(out, "dropped") {
		t.Errorf("migrate_maestro reported the env as dropped:\n%s", out)
	}
}
