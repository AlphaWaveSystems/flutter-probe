package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run_script takes ProbeScript as text, checks it with the strict parser, saves it as a file inside the workspace and runs it through
// the same path as run_file.

func TestAgentScriptSourceWrapsChecksAndRefuses(t *testing.T) {
	cases := []struct {
		name    string
		script  string
		want    string // the file text; "" with wantErr
		wantErr string
	}{
		{"bare steps are wrapped in a test", "tap on \"Login\"\nsee \"Welcome\"", "test \"agent script\"\n  tap on \"Login\"\n  see \"Welcome\"\n", ""},
		{"a test block is used as sent", "test \"mine\"\n  tap on \"Go\"\n", "test \"mine\"\n  tap on \"Go\"\n", ""},
		{"a test block without a final newline gets one", "test \"mine\"\n  tap on \"Go\"", "test \"mine\"\n  tap on \"Go\"\n", ""},
		{"windows line ends", "tap on \"Go\"\r\nsee \"Done\"\r\n", "test \"agent script\"\n  tap on \"Go\"\n  see \"Done\"\n", ""},
		{"empty", "  \n ", "", "at least one step"},
		{"a step the parser refuses", "swipe sideways", "", "does not parse"},
		{"too long", strings.Repeat("tap on \"a\"\n", maxAgentScriptBytes), "", "the most run_script takes"},
	}
	for _, c := range cases {
		got, err := agentScriptSource(c.script)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: err %v; want one containing %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestWriteAgentScriptSavesInsideTheFirstRootAndIsStable(t *testing.T) {
	ws, _ := filepath.EvalSymlinks(t.TempDir())
	other, _ := filepath.EvalSymlinks(t.TempDir())
	roots := []string{ws, other}
	p1, err := writeAgentScript(roots, "tap on \"Go\"")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p1) != filepath.Join(ws, agentScriptDir) || !strings.HasSuffix(p1, ".probe") {
		t.Errorf("saved at %s; want a .probe file in %s", p1, filepath.Join(ws, agentScriptDir))
	}
	if raw, _ := os.ReadFile(p1); string(raw) != "test \"agent script\"\n  tap on \"Go\"\n" {
		t.Errorf("file holds %q", raw)
	}
	if p2, err := writeAgentScript(roots, "tap on \"Go\""); err != nil || p2 != p1 {
		t.Errorf("the same script: %s, %v; want the same file %s", p2, err, p1)
	}
	if p3, err := writeAgentScript(roots, "tap on \"Stop\""); err != nil || p3 == p1 {
		t.Errorf("another script: %s, %v; want another file, never an overwrite of %s", p3, err, p1)
	}
	if _, err := writeAgentScript(nil, "tap on \"Go\""); err == nil || !strings.Contains(err.Error(), "no folder is open") {
		t.Errorf("no root: %v", err)
	}
}

// A .probe-agent folder that is a link to somewhere else is not followed out of the workspace.
func TestWriteAgentScriptDoesNotFollowALinkOutOfTheRoot(t *testing.T) {
	ws, _ := filepath.EvalSymlinks(t.TempDir())
	outside, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.Symlink(outside, filepath.Join(ws, agentScriptDir)); err != nil {
		t.Skip("symlinks are not available here")
	}
	if _, err := writeAgentScript([]string{ws}, "tap on \"Go\""); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Errorf("err %v; want the outside-the-folders refusal", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("something was written outside the workspace: %v", entries)
	}
}

func TestRunScriptRPCRunsTheSavedFileLikeRunFile(t *testing.T) {
	s, fb, _ := startTest(t)
	ws, _ := filepath.EvalSymlinks(t.TempDir())
	fb.roots = []string{ws}

	_, out := rpc(t, s, s.token, "run_script", map[string]string{"script": "tap on \"Login\"\nsee \"Welcome\""}, nil)
	if out["error"] != nil {
		t.Fatalf("run_script: %s", out["error"])
	}
	var res struct {
		Started bool   `json:"started"`
		Path    string `json:"path"`
	}
	_ = json.Unmarshal(out["result"], &res)
	if !res.Started || res.Path == "" || fb.ran != res.Path || fb.scope != (RunScope{}) {
		t.Fatalf("result %+v, backend ran %q with scope %+v", res, fb.ran, fb.scope)
	}
	if !strings.HasPrefix(res.Path, filepath.Join(ws, agentScriptDir)+string(filepath.Separator)) {
		t.Errorf("ran %s; want a file under %s", res.Path, filepath.Join(ws, agentScriptDir))
	}
	if raw, _ := os.ReadFile(res.Path); !strings.Contains(string(raw), "see \"Welcome\"") {
		t.Errorf("the run file holds %q", raw)
	}
	// The run can be read back like any other: the file is where run_file would put it, so read_file and run_state name it.
	if _, out := rpc(t, s, s.token, "read_file", map[string]string{"path": res.Path}, nil); out["error"] != nil {
		t.Errorf("the saved script must be readable through automation: %s", out["error"])
	}
}

func TestRunScriptRPCRefusals(t *testing.T) {
	s, fb, _ := startTest(t)
	ws, _ := filepath.EvalSymlinks(t.TempDir())
	fb.roots = []string{ws}
	cases := []struct {
		name   string
		params map[string]string
		runErr error
		want   string
	}{
		{"no script", map[string]string{}, nil, "run_script needs"},
		{"a script that does not parse", map[string]string{"script": "swipe sideways"}, nil, "does not parse"},
		{"not connected", map[string]string{"script": "tap on \"Go\""}, errNotConnected, "not connected"},
		{"a run in progress", map[string]string{"script": "tap on \"Go\""}, errRunInProgress, "already"},
	}
	for _, c := range cases {
		fb.runErr, fb.ran = c.runErr, ""
		_, out := rpc(t, s, s.token, "run_script", c.params, nil)
		if out["error"] == nil || !strings.Contains(string(out["error"]), c.want) {
			t.Errorf("%s: %s; want an error containing %q", c.name, out["error"], c.want)
		}
		if fb.ran != "" {
			t.Errorf("%s: a run was started", c.name)
		}
	}
	// A bad script is refused before anything is written.
	if _, err := os.Stat(filepath.Join(ws, agentScriptDir)); err == nil {
		entries, _ := os.ReadDir(filepath.Join(ws, agentScriptDir))
		for _, e := range entries {
			if strings.Contains(e.Name(), "sideways") {
				t.Errorf("a refused script was saved: %s", e.Name())
			}
		}
	}
	// With no root there is nowhere to save it.
	fb.roots = nil
	fb.runErr = nil
	if _, out := rpc(t, s, s.token, "run_script", map[string]string{"script": "tap on \"Go\""}, nil); out["error"] == nil || !strings.Contains(string(out["error"]), "no folder is open") {
		t.Errorf("no root: %s", out["error"])
	}
}
