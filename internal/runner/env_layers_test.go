package runner

import (
	"context"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// ${NAME} is looked up in this order: probe test -e, the process environment, the probe.yaml environment: block, the built-ins (FP-246).
func TestExpandEnvPrecedence(t *testing.T) {
	tests := []struct {
		name   string
		layers EnvLayers
		osEnv  map[string]string
		in     string
		want   string
	}{
		{"flag only", EnvLayers{Flag: map[string]string{"FP246_A": "flag"}}, nil, "${FP246_A}", "flag"},
		{"file only", EnvLayers{File: map[string]string{"FP246_A": "file"}}, nil, "${FP246_A}", "file"},
		{"os only", EnvLayers{}, map[string]string{"FP246_A": "os"}, "${FP246_A}", "os"},
		{"flag beats os and file", EnvLayers{Flag: map[string]string{"FP246_A": "flag"}, File: map[string]string{"FP246_A": "file"}}, map[string]string{"FP246_A": "os"}, "${FP246_A}", "flag"},
		{"os beats file", EnvLayers{File: map[string]string{"FP246_A": "file"}}, map[string]string{"FP246_A": "os"}, "${FP246_A}", "os"},
		{"flag may be empty and still wins", EnvLayers{Flag: map[string]string{"FP246_A": ""}}, map[string]string{"FP246_A": "os"}, "[${FP246_A}]", "[]"},
		{"two references", EnvLayers{Flag: map[string]string{"FP246_A": "1", "FP246_B": "2"}}, nil, "${FP246_A}-${FP246_B}", "1-2"},
		{"unset stays as written", EnvLayers{}, nil, "${FP246_UNSET}", "${FP246_UNSET}"},
		{"bare dollar is text", EnvLayers{Flag: map[string]string{"FP246_A": "x"}}, nil, "$FP246_A costs $5", "$FP246_A costs $5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.osEnv {
				t.Setenv(k, v)
			}
			e := newTestExecutor()
			e.SetEnv(tc.layers)
			if got := e.expandEnv(tc.in); got != tc.want {
				t.Errorf("expandEnv(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// ${NAME:-default} takes the default when NAME is unset or empty, in every layer, and keeps the value otherwise.
func TestExpandEnvDefault(t *testing.T) {
	t.Setenv("FP246_EMPTY", "")
	t.Setenv("FP246_SET", "real")
	tests := []struct {
		name   string
		layers EnvLayers
		in     string
		want   string
	}{
		{"unset takes the default", EnvLayers{}, "${FP246_NOPE:-fallback}", "fallback"},
		{"empty takes the default", EnvLayers{}, "${FP246_EMPTY:-fallback}", "fallback"},
		{"set keeps its value", EnvLayers{}, "${FP246_SET:-fallback}", "real"},
		{"flag keeps its value", EnvLayers{Flag: map[string]string{"FP246_NOPE": "flag"}}, "${FP246_NOPE:-fallback}", "flag"},
		{"empty flag takes the default", EnvLayers{Flag: map[string]string{"FP246_NOPE": ""}}, "${FP246_NOPE:-fallback}", "fallback"},
		{"file keeps its value", EnvLayers{File: map[string]string{"FP246_NOPE": "file"}}, "${FP246_NOPE:-fallback}", "file"},
		{"empty default", EnvLayers{}, "[${FP246_NOPE:-}]", "[]"},
		{"default with punctuation", EnvLayers{}, "${FP246_NOPE:-https://example.com:8080/a-b}/x", "https://example.com:8080/a-b/x"},
		{"default with spaces", EnvLayers{}, "hi ${FP246_NOPE:-big wide world}!", "hi big wide world!"},
		{"two defaults", EnvLayers{}, "${FP246_NOPE:-a}${FP246_NOPE2:-b}", "ab"},
		{"mixed with a plain reference", EnvLayers{Flag: map[string]string{"FP246_X": "x"}}, "${FP246_X}-${FP246_NOPE:-d}", "x-d"},
		{"the default is not expanded again", EnvLayers{Flag: map[string]string{"FP246_X": "x"}}, "${FP246_NOPE:-${FP246_X}", "${FP246_X"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutor()
			e.SetEnv(tc.layers)
			if got := e.expandEnv(tc.in); got != tc.want {
				t.Errorf("expandEnv(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseEnvRef(t *testing.T) {
	tests := []struct {
		in      string
		name    string
		def     string
		hasDef  bool
		matches bool
	}{
		{"${A}", "A", "", false, true},
		{"${A:-b}", "A", "b", true, true},
		{"${A:-}", "A", "", true, true},
		{"${A:-x:-y}", "A", "x:-y", true, true},
		{"${_a1}", "_a1", "", false, true},
		{"${1a}", "", "", false, false},
		{"${A:b}", "", "", false, false},
		{"${A-b}", "", "", false, false},
	}
	for _, tc := range tests {
		m := envRef.FindString(tc.in)
		if (m == tc.in) != tc.matches {
			t.Errorf("envRef on %q matched %q, want match=%v", tc.in, m, tc.matches)
			continue
		}
		if !tc.matches {
			continue
		}
		name, def, hasDef := parseEnvRef(m)
		if name != tc.name || def != tc.def || hasDef != tc.hasDef {
			t.Errorf("parseEnvRef(%q) = %q, %q, %v; want %q, %q, %v", tc.in, name, def, hasDef, tc.name, tc.def, tc.hasDef)
		}
	}
}

func TestBuiltInEnv(t *testing.T) {
	e := NewExecutor(nil, &DeviceContext{Serial: "emulator-5554"}, nil, 0, false)
	e.SetEnv(EnvLayers{ShardIndex: 2})
	if got := e.expandEnv("${PROBE_DEVICE_ID}/${PROBE_SHARD_INDEX}"); got != "emulator-5554/2" {
		t.Errorf("built-ins = %q, want emulator-5554/2", got)
	}
	// Not sharded, no device: both stay unset, and a default applies.
	bare := newTestExecutor()
	if got := bare.expandEnv("${PROBE_SHARD_INDEX:-0}|${PROBE_DEVICE_ID:-none}"); got != "0|none" {
		t.Errorf("unset built-ins with defaults = %q, want 0|none", got)
	}
	// A flag or the process environment overrides a built-in.
	e.SetEnv(EnvLayers{Flag: map[string]string{"PROBE_DEVICE_ID": "mine"}, ShardIndex: 2})
	if got := e.expandEnv("${PROBE_DEVICE_ID}"); got != "mine" {
		t.Errorf("a flag must win over a built-in, got %q", got)
	}
}

// An environment: entry of probe.yaml is visible to a test as ${NAME} and <NAME>, in a recipe the test calls too; a -e flag
// wins over it, and the shell's environment sits between them (FP-246 fixture).
func TestConfigEnvironmentVisibleToTestAndRecipe(t *testing.T) {
	const src = `recipe "visit the base"
  open link "${FP246_BASE}/home"

test "uses the environment"
  visit the base
  open link "${FP246_USER:-nobody}/profile"
  open link "<FP246_BASE>/var"
`
	prog, err := parser.ParseFile(src)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		file map[string]string
		flag map[string]string
		os   map[string]string
		want []string
	}{
		{"environment entry", map[string]string{"FP246_BASE": "https://file.example", "FP246_USER": "fileuser"}, nil, nil,
			[]string{"https://file.example/home", "fileuser/profile", "https://file.example/var"}},
		{"flag wins", map[string]string{"FP246_BASE": "https://file.example"}, map[string]string{"FP246_BASE": "https://flag.example"}, nil,
			[]string{"https://flag.example/home", "nobody/profile", "https://flag.example/var"}},
		{"os between flag and file", map[string]string{"FP246_BASE": "https://file.example"}, nil, map[string]string{"FP246_BASE": "https://os.example"},
			[]string{"https://os.example/home", "nobody/profile", "https://file.example/var"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.os {
				t.Setenv(k, v)
			}
			client := &scriptedClient{fakeAIClient: &fakeAIClient{}}
			r := &Runner{cfg: &config.Config{Env: tc.file}, opts: RunOptions{Env: tc.flag}, client: client}
			exec := r.newExecutor()
			for _, rec := range prog.Recipes {
				exec.RegisterRecipe(rec)
			}
			r.seedVars(exec, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := exec.RunBody(ctx, prog.Tests[0].Body); err != nil {
				t.Fatalf("run: %v", err)
			}
			if len(client.openLinkURLs) != len(tc.want) {
				t.Fatalf("opened %q, want %q", client.openLinkURLs, tc.want)
			}
			for i := range tc.want {
				if client.openLinkURLs[i] != tc.want[i] {
					t.Errorf("link %d = %q, want %q", i, client.openLinkURLs[i], tc.want[i])
				}
			}
		})
	}
}

// Lint does not report a ${NAME:-default} as unset, and does report a plain unset one.
func TestUnsetEnvRefsSkipsDefaults(t *testing.T) {
	src := "test \"t\"\n  type \"${FP246_A:-x}\" into \"F\"\n  type \"${FP246_B}\" into \"F\"\n"
	refs, err := UnsetEnvRefs(src, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Name != "FP246_B" {
		t.Errorf("unset refs = %+v, want only FP246_B", refs)
	}
}

// A value from -e is masked in printed text like any ${NAME} value, whether it was expanded or only seeded as <NAME>.
func TestFlagEnvValuesAreMasked(t *testing.T) {
	const secret = "fp246-flag-secret-value"
	e := newTestExecutor()
	e.SetEnv(EnvLayers{Flag: map[string]string{"FP246_API_TOKEN": secret}})
	if got := e.expandEnv("${FP246_API_TOKEN}"); got != secret {
		t.Fatalf("expanded %q, want the value", got)
	}
	if got := sysdialog.ScrubKnown("failed with " + secret); got == "failed with "+secret {
		t.Errorf("a -e value was not masked after expansion: %q", got)
	}

	const seeded = "fp246-seeded-secret-value"
	r := &Runner{cfg: &config.Config{}, opts: RunOptions{Env: map[string]string{"FP246_PASSWORD": seeded}}}
	r.seedVars(newTestExecutor(), nil)
	if got := sysdialog.ScrubKnown("failed with " + seeded); got == "failed with "+seeded {
		t.Errorf("a -e value was not masked after seeding: %q", got)
	}
}
