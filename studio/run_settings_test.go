package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-284: a Studio run applies the workspace's probe.yaml run settings (defaults.match, defaults.close_keyboard_before_action,
// defaults.screenshot_source) the way `probe test` does, and a workspace without them puts them back at the defaults.

type runSettingsState struct {
	loose, whole, closeKeyboard bool
	source                      string
}

func currentRunSettings() runSettingsState {
	return runSettingsState{runner.LooseMatching(), runner.WholeMatching(), runner.CloseKeyboardBeforeAction(), runner.ScreenshotSource()}
}

func restoreRunSettings(t *testing.T) {
	t.Helper()
	was := currentRunSettings()
	t.Cleanup(func() {
		runner.SetLooseMatching(was.loose)
		runner.SetWholeMatching(was.whole)
		runner.SetCloseKeyboardBeforeAction(was.closeKeyboard)
		_ = runner.SetScreenshotSource(was.source)
	})
}

// settingsWorkspace writes a probe.yaml with body and a test file, and returns an App connected (a fake client) to a workspace that has them.
func settingsWorkspace(t *testing.T, a *App, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "a.probe")
	if err := os.WriteFile(file, []byte("test \"t\"\n  log \"hi\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Defaults.Timeout = 2 * time.Second
	a.mu.Lock()
	a.workspace = dir
	a.conn = &connection{client: &runFake{}, cfg: cfg}
	a.mu.Unlock()
	return file
}

func runIn(t *testing.T, a *App, file string) error {
	t.Helper()
	_, err := a.executeRun(context.Background(), file, runSelection{}, RunPlan{})
	return err
}

func newSettingsApp() *App { return &App{ctx: context.Background(), hub: newEventHub()} }

func TestAStudioRunAppliesTheWorkspaceRunSettings(t *testing.T) {
	restoreRunSettings(t)
	runner.SetLooseMatching(false)
	runner.SetWholeMatching(false)
	runner.SetCloseKeyboardBeforeAction(false)
	_ = runner.SetScreenshotSource("auto")
	a := newSettingsApp()
	file := settingsWorkspace(t, a, "defaults:\n  match: whole\n  close_keyboard_before_action: true\n  screenshot_source: app\n")
	if err := runIn(t, a, file); err != nil {
		t.Fatal(err)
	}
	if got, want := currentRunSettings(), (runSettingsState{whole: true, closeKeyboard: true, source: "app"}); got != want {
		t.Errorf("after a run in a workspace with the three keys: %+v; want %+v", got, want)
	}
}

func TestAStudioRunWithMatchLooseTurnsLooseOnAndWholeOff(t *testing.T) {
	restoreRunSettings(t)
	runner.SetWholeMatching(true) // left from an earlier workspace
	a := newSettingsApp()
	file := settingsWorkspace(t, a, "defaults:\n  match: loose\n")
	if err := runIn(t, a, file); err != nil {
		t.Fatal(err)
	}
	if !runner.LooseMatching() || runner.WholeMatching() {
		t.Errorf("match: loose gave loose %v, whole %v", runner.LooseMatching(), runner.WholeMatching())
	}
}

// The next workspace has none of the keys: the settings of the last one must not stay on.
func TestTheRunSettingsResetWhenTheNextWorkspaceLacksTheKeys(t *testing.T) {
	restoreRunSettings(t)
	a := newSettingsApp()
	first := settingsWorkspace(t, a, "defaults:\n  match: whole\n  close_keyboard_before_action: true\n  screenshot_source: device\n")
	if err := runIn(t, a, first); err != nil {
		t.Fatal(err)
	}
	if got := currentRunSettings(); !got.whole || !got.closeKeyboard || got.source != "device" {
		t.Fatalf("the first workspace's settings were not applied: %+v", got)
	}
	for name, body := range map[string]string{"no probe.yaml": "", "a probe.yaml without them": "defaults:\n  timeout: 5s\n"} {
		second := settingsWorkspace(t, a, body)
		if err := runIn(t, a, second); err != nil {
			t.Fatal(name, err)
		}
		if got, want := currentRunSettings(), (runSettingsState{source: "auto"}); got != want {
			t.Errorf("%s: %+v; want the defaults %+v", name, got, want)
		}
		_ = runIn(t, a, first) // back to the settings, for the next case
		runner.SetWholeMatching(true)
		runner.SetCloseKeyboardBeforeAction(true)
	}
}

// An unknown screenshot_source stops the run before it starts, says which setting it is, and changes nothing.
func TestAnUnknownScreenshotSourceStopsTheRunAndChangesNothing(t *testing.T) {
	restoreRunSettings(t)
	runner.SetWholeMatching(true)
	_ = runner.SetScreenshotSource("device")
	a := newSettingsApp()
	file := settingsWorkspace(t, a, "defaults:\n  match: loose\n  screenshot_source: both\n")
	err := runIn(t, a, file)
	if err == nil || !strings.Contains(err.Error(), "defaults.screenshot_source") {
		t.Fatalf("err = %v; want one naming defaults.screenshot_source", err)
	}
	if got, want := currentRunSettings(), (runSettingsState{whole: true, source: "device"}); got != want {
		t.Errorf("a refused run changed the settings: %+v; want %+v", got, want)
	}
}

func TestLooseMatchingFromOneWorkspaceIsOffInTheNext(t *testing.T) {
	restoreRunSettings(t)
	a := newSettingsApp()
	if err := runIn(t, a, settingsWorkspace(t, a, "defaults:\n  match: loose\n")); err != nil {
		t.Fatal(err)
	}
	if !runner.LooseMatching() {
		t.Fatal("match: loose did not turn loose matching on")
	}
	if err := runIn(t, a, settingsWorkspace(t, a, "")); err != nil {
		t.Fatal(err)
	}
	if runner.LooseMatching() {
		t.Error("loose matching stayed on in a workspace that does not ask for it")
	}
}
