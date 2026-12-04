package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setContractFlag turns --contract on for one test and back off after it: the flag lives on the package-level command.
func setContractFlag(t *testing.T, on bool) {
	t.Helper()
	val := "false"
	if on {
		val = "true"
	}
	if err := lintCmd.Flags().Set("contract", val); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lintCmd.Flags().Set("contract", "false") })
}

// contractProject writes a project folder with the sample contract, a probe.yaml that names it, and a test file with one drifted mock.
func contractProject(t *testing.T, probeYAML string) (dir, script string) {
	t.Helper()
	dir = t.TempDir()
	spec, err := os.ReadFile(filepath.Join("..", "contract", "testdata", "pantry.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api", "pantry.yaml"), spec, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(probeYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	script = filepath.Join(dir, "drift.probe")
	src := "test \"drift\"\n" +
		"  when the app calls GET \"/items/7\"\n" +
		"    respond with 200 and body \"{\\\"id\\\": \\\"7\\\", \\\"name\\\": \\\"Flour\\\", \\\"quantity\\\": 1}\"\n"
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir, script
}

// probe lint --contract fails on a mock that drifted from contracts.openapi, with the file and line, and plain probe lint does not look.
func TestLintContractFlag(t *testing.T) {
	_, script := contractProject(t, "contracts:\n  openapi: api/pantry.yaml\n")

	setContractFlag(t, false)
	if out, err := lintOutput(t, script); err != nil {
		t.Fatalf("without --contract the lint is unchanged: %v\n%s", err, out)
	}

	setContractFlag(t, true)
	out, err := lintOutput(t, script)
	if err == nil || err.Error() != "1 file(s) have errors" {
		t.Fatalf("err = %v, want \"1 file(s) have errors\"\n%s", err, out)
	}
	for _, want := range []string{
		"✗", "drift.probe",
		`line 2: mock GET "/items/7": GET /items/{id} (`,
		"pantry.yaml) at $.id: expected integer, got string \"7\"",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// A mock that matches the contract passes, and a mock for a url the contract does not declare only warns.
func TestLintContractFlagPassesAndWarns(t *testing.T) {
	dir, _ := contractProject(t, "contracts:\n  openapi: [api/pantry.yaml]\n")
	ok := filepath.Join(dir, "ok.probe")
	src := "test \"ok\"\n" +
		"  when the app calls GET \"/items/7\"\n" +
		"    respond with 200 and body \"{\\\"id\\\": 7, \\\"name\\\": \\\"Flour\\\", \\\"quantity\\\": 1}\"\n" +
		"  when the app calls GET \"/other\"\n" +
		"    respond with 200 and body \"{}\"\n"
	if err := os.WriteFile(ok, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	setContractFlag(t, true)
	out, err := lintOutput(t, ok)
	if err != nil {
		t.Fatalf("a warning must not fail lint: %v\n%s", err, out)
	}
	if !strings.Contains(out, "⚠") || !strings.Contains(out, `line 4: mock GET "/other": no operation in the contract matches`) {
		t.Errorf("want the warning for the unknown url:\n%s", out)
	}
	if strings.Contains(out, "/items/7") {
		t.Errorf("the matching mock must not be reported:\n%s", out)
	}
}

// --contract needs a contract to check against, and a contract file that cannot be read is an error, not a pass.
func TestLintContractFlagConfigErrors(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"none configured", "project:\n  app: com.example.app\n", "--contract needs contracts.openapi in probe.yaml"},
		{"a missing file", "contracts:\n  openapi: api/missing.yaml\n", "missing.yaml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, script := contractProject(t, tc.yaml)
			setContractFlag(t, true)
			_, err := lintOutput(t, script)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
