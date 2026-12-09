//go:build darwin || linux

package runner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// What PullArtifacts copied is recorded on the result, and a step's picture is found through it: a step whose file was refused shows nothing even when the
// file that was copied has the same name.
func TestPullArtifactsRecordsWhatItCopiedForTheSteps(t *testing.T) {
	localDir, _, sims := pullSetup(t)
	pulledShot := filepath.Join(sims, simUDID, "data", "a", "shot.png")
	refusedShot := filepath.Join(t.TempDir(), "b", "shot.png") // outside the folders the run writes to and the simulator's data folder
	for _, p := range []string{pulledShot, refusedShot} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, pngMagic, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	results := []TestResult{{
		TestName:  "t",
		Artifacts: []string{pulledShot, refusedShot},
		Steps: []StepRecord{
			{Description: "first", Status: StepPassed, Artifacts: []string{pulledShot}},
			{Description: "second", Status: StepPassed, Artifacts: []string{refusedShot}},
		},
	}}
	PullArtifacts(context.Background(), results, iosDC(), localDir)

	kept, err := filepath.Abs(filepath.Join(localDir, "shot.png"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{kept}; !reflect.DeepEqual(results[0].Artifacts, want) {
		t.Fatalf("artifacts = %v, want %v", results[0].Artifacts, want)
	}
	if want := map[string]string{pulledShot: kept}; !reflect.DeepEqual(results[0].Pulled, want) {
		t.Fatalf("pulled = %v, want %v", results[0].Pulled, want)
	}
	got := ReportSteps(results[0], localDir)
	if want := []string{"shot.png"}; !reflect.DeepEqual(got[0].Artifacts, want) {
		t.Errorf("step 1 artifacts = %v, want %v", got[0].Artifacts, want)
	}
	if len(got[1].Artifacts) != 0 {
		t.Errorf("step 2 shows %v: its file was refused", got[1].Artifacts)
	}
}

// A result PullArtifacts handled always carries a record, empty when nothing was copied, so a step of it is never matched by name.
func TestPullArtifactsRecordIsSetWhenNothingWasCopied(t *testing.T) {
	localDir, victim, _ := pullSetup(t)
	results := []TestResult{{Artifacts: []string{victim}}}
	PullArtifacts(context.Background(), results, iosDC(), localDir)
	if results[0].Pulled == nil || len(results[0].Pulled) != 0 {
		t.Errorf("pulled = %#v, want an empty record", results[0].Pulled)
	}
}

// The same when the folder the copies would go to is refused.
func TestPullArtifactsRecordIsSetWhenTheFolderIsRefused(t *testing.T) {
	_, _, _ = pullSetup(t)
	home, files := hostileFolder(t)
	t.Chdir(home)
	results := []TestResult{{Artifacts: append([]string{}, files...)}}
	PullArtifacts(context.Background(), results, iosDC(), ".")
	if results[0].Pulled == nil || len(results[0].Pulled) != 0 {
		t.Errorf("pulled = %#v, want an empty record", results[0].Pulled)
	}
}
