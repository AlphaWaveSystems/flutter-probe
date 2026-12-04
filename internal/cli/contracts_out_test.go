package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// `probe test` has --contracts-out; without it nothing is collected, with it the consumer is the project name, then the app id.
func TestContractsOutFlag(t *testing.T) {
	if testCmd.Flags().Lookup("contracts-out") == nil {
		t.Fatal("probe test has no --contracts-out")
	}
	tests := []struct {
		name         string
		dir          string
		cfg          config.Config
		wantNil      bool
		wantConsumer string
	}{
		{"flag not set", "", config.Config{}, true, ""},
		{"blank flag", "  ", config.Config{}, true, ""},
		{"project name", "out", config.Config{Project: config.ProjectConfig{Name: "Shop", App: "com.example.shop"}}, false, "Shop"},
		{"app id when there is no name", "out", config.Config{Project: config.ProjectConfig{App: "com.example.shop"}}, false, "com.example.shop"},
		{"neither", "out", config.Config{}, false, "app"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			testCmd.Flags().Set("contracts-out", c.dir)
			t.Cleanup(func() { testCmd.Flags().Set("contracts-out", "") })
			co := newContractsOut(testCmd, &c.cfg)
			if (co == nil) != c.wantNil {
				t.Fatalf("contractsOut = %v", co)
			}
			if c.wantNil {
				if co.Builder() != nil || co.Write(&bytes.Buffer{}) != nil {
					t.Error("a nil contractsOut must do nothing")
				}
				return
			}
			co.Builder().Add(probelink.HTTPEntry{Method: "GET", URL: "https://api.example.com/x", Status: 200}, nil)
			files, _ := co.Builder().Files()
			if !strings.HasPrefix(files[0].Name, strings.NewReplacer("/", "-").Replace(c.wantConsumer)+"-") {
				t.Errorf("file %s does not name the consumer %s", files[0].Name, c.wantConsumer)
			}
		})
	}
}

// Write says what it wrote and what it left out, and says so plainly when there was nothing to write.
func TestContractsOutWriteReports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pacts")
	co := &contractsOut{dir: dir}
	testCmd.Flags().Set("contracts-out", dir)
	t.Cleanup(func() { testCmd.Flags().Set("contracts-out", "") })
	co = newContractsOut(testCmd, &config.Config{Project: config.ProjectConfig{Name: "shop"}})

	var out bytes.Buffer
	if err := co.Write(&out); err != nil || !strings.Contains(out.String(), "no pact was written") {
		t.Fatalf("empty run: %v %q", err, out.String())
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("nothing recorded must not create the folder")
	}
	mocked := probelink.HTTPEntry{Method: "GET", URL: "https://api.example.com/m", Status: 200, Mocked: true}
	real := probelink.HTTPEntry{Method: "GET", URL: "https://api.example.com/r", Status: 200, ResponseBody: `{"a":1}`, ResponseBytes: 7}
	co.Builder().Add(mocked, nil)
	co.Builder().Add(real, nil)
	out.Reset()
	if err := co.Write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pact (v3.0.0) written", "shop-api.example.com.json", "1 interaction(s)", "1 mocked"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "shop-api.example.com.json")); err != nil {
		t.Error(err)
	}
}
