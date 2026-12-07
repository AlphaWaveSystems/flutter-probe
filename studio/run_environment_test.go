package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FP-303: a run reads the Environment box (the `environment:` block of probe.yaml) from the open workspace when it starts, as the lint does, and not
// from the config the connection was made with. Without that, a name added to the box after Connect had no lint warning and was still not set in the run.

// envRunFile writes a test whose one step passes only when ${NAME} (or <NAME>) has the value.
func envRunFile(t *testing.T, dir, ref, value string) string {
	t.Helper()
	file := filepath.Join(dir, "env.probe")
	if err := os.WriteFile(file, []byte("test \"t\"\n  assert \""+ref+"\" equals \""+value+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func envWarnings(t *testing.T, a *App, file string) []LintProblem {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.LintProblems(file, string(text))
	if err != nil {
		t.Fatal(err)
	}
	var env []LintProblem
	for _, p := range res.Problems {
		if p.Source == "environment" {
			env = append(env, p)
		}
	}
	return env
}

func TestARunReadsANameAddedToTheEnvironmentBoxAfterConnect(t *testing.T) {
	restoreRunSettings(t)
	const name, value = "FP303_ADDED_AFTER_CONNECT", "from-the-box"
	if _, ok := os.LookupEnv(name); ok {
		t.Skip(name + " is set in the environment of this test")
	}
	for _, ref := range []string{"${" + name + "}", "<" + name + ">"} {
		a := newSettingsApp()
		first := settingsWorkspace(t, a, "") // connected with no environment: block
		dir := filepath.Dir(first)
		a.SetWorkspace(dir) // the lint needs the folder opened the way a person opens it; the connection stays
		file := envRunFile(t, dir, ref, value)

		// before the name is in the box: the lint warns about ${NAME}, and the run uses the text as written
		if strings.HasPrefix(ref, "$") {
			if env := envWarnings(t, a, file); len(env) != 1 || !strings.Contains(env[0].Message, "${"+name+"} is not set") {
				t.Fatalf("%s before the box has it: environment problems = %+v, want one", ref, env)
			}
		}
		res, err := a.executeRun(t.Context(), file, runSelection{}, RunPlan{})
		if err != nil || len(res) != 1 || res[0].Passed {
			t.Fatalf("%s before the box has it: results %+v, err %v; want one failed test", ref, res, err)
		}

		// the person adds the name in the Environment box and saves (the box writes probe.yaml); no new connect
		if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte("environment:\n  "+name+": "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		conn := a.conn
		if env := envWarnings(t, a, file); len(env) != 0 {
			t.Fatalf("%s with the name in the box: environment problems = %+v, want none", ref, env)
		}
		res, err = a.executeRun(t.Context(), file, runSelection{}, RunPlan{})
		if err != nil || len(res) != 1 || !res[0].Passed {
			t.Errorf("%s with the name in the box, same connection: results %+v, err %v; want one passed test (the lint has no warning)", ref, res, err)
		}
		if a.conn != conn || len(conn.cfg.Env) != 0 {
			t.Errorf("%s: the run changed the connection or its config (Env %v)", ref, conn.cfg.Env)
		}

		// the name is taken out of the box again: the next run does not keep it
		if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte("defaults:\n  timeout: 5s\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err = a.executeRun(t.Context(), file, runSelection{}, RunPlan{})
		if err != nil || len(res) != 1 || res[0].Passed {
			t.Errorf("%s after the name left the box: results %+v, err %v; want one failed test", ref, res, err)
		}
	}
}

// A variable of Studio's own environment wins over the box, as in `probe test` (flag, then the process environment, then probe.yaml).
func TestAStudioEnvironmentVariableWinsOverTheEnvironmentBoxInARun(t *testing.T) {
	restoreRunSettings(t)
	const name = "FP303_IN_BOTH"
	t.Setenv(name, "from-the-process")
	a := newSettingsApp()
	first := settingsWorkspace(t, a, "")
	dir := filepath.Dir(first)
	if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte("environment:\n  "+name+": from-the-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := a.executeRun(t.Context(), envRunFile(t, dir, "${"+name+"}", "from-the-process"), runSelection{}, RunPlan{})
	if err != nil || len(res) != 1 || !res[0].Passed {
		t.Errorf("results %+v, err %v; want the process value to win", res, err)
	}
}

// The box of the workspace that is open when the run starts is the one read, on one connection.
func TestTheEnvironmentBoxFollowsTheOpenWorkspaceOnOneConnection(t *testing.T) {
	restoreRunSettings(t)
	const name = "FP303_PER_WORKSPACE"
	if _, ok := os.LookupEnv(name); ok {
		t.Skip(name + " is set in the environment of this test")
	}
	a := newSettingsApp()
	fileA := settingsWorkspace(t, a, "environment:\n  "+name+": a\n") // the connection is made with A's file
	dirA := filepath.Dir(fileA)
	if res, err := a.executeRun(t.Context(), envRunFile(t, dirA, "${"+name+"}", "a"), runSelection{}, RunPlan{}); err != nil || len(res) != 1 || !res[0].Passed {
		t.Fatalf("workspace A: results %+v, err %v", res, err)
	}
	dirB := filepath.Dir(switchWorkspace(t, a, "environment:\n  "+name+": b\n"))
	if res, err := a.executeRun(t.Context(), envRunFile(t, dirB, "${"+name+"}", "b"), runSelection{}, RunPlan{}); err != nil || len(res) != 1 || !res[0].Passed {
		t.Errorf("workspace B on A's connection: results %+v, err %v; want B's value", res, err)
	}
	dirC := filepath.Dir(switchWorkspace(t, a, ""))
	if res, err := a.executeRun(t.Context(), envRunFile(t, dirC, "${"+name+"}", "a"), runSelection{}, RunPlan{}); err != nil || len(res) != 1 || res[0].Passed {
		t.Errorf("a workspace with no box on A's connection: results %+v, err %v; want A's value gone", res, err)
	}
}
