package runner

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func suiteFiles(n int) []string {
	var files []string
	for i := 1; i <= n; i++ {
		files = append(files, fmt.Sprintf("tests/f%d.probe", i))
	}
	return files
}

// SplitSuite is pure: the table is the contract of --shard-split and --shard-all (FP-267).
func TestSplitSuite(t *testing.T) {
	f := suiteFiles
	tests := []struct {
		name  string
		files []string
		n     int
		mode  ShardMode
		want  [][]string
	}{
		{"split 6 files over 2 devices is 3 and 3", f(6), 2, ShardSplit,
			[][]string{{"tests/f1.probe", "tests/f3.probe", "tests/f5.probe"}, {"tests/f2.probe", "tests/f4.probe", "tests/f6.probe"}}},
		{"all 6 files on both devices", f(6), 2, ShardAll,
			[][]string{f(6), f(6)}},
		{"split 7 over 3: 3, 2, 2 (first lanes take the extra)", f(7), 3, ShardSplit,
			[][]string{{"tests/f1.probe", "tests/f4.probe", "tests/f7.probe"}, {"tests/f2.probe", "tests/f5.probe"}, {"tests/f3.probe", "tests/f6.probe"}}},
		{"split 2 files over 3 leaves the last lane empty", f(2), 3, ShardSplit,
			[][]string{{"tests/f1.probe"}, {"tests/f2.probe"}, {}}},
		{"all with 3 devices", f(2), 3, ShardAll,
			[][]string{f(2), f(2), f(2)}},
		{"split over 1 device is everything in order", f(3), 1, ShardSplit, [][]string{f(3)}},
		{"all over 1 device is everything in order", f(3), 1, ShardAll, [][]string{f(3)}},
		{"no files: empty lanes", nil, 2, ShardSplit, [][]string{{}, {}}},
		{"no files, all: empty lanes", nil, 2, ShardAll, [][]string{{}, {}}},
		{"no mode is one lane with every file", f(3), 4, ShardNone, [][]string{f(3)}},
		{"zero devices is one lane", f(3), 0, ShardSplit, [][]string{f(3)}},
		{"negative devices is one lane", f(3), -2, ShardAll, [][]string{f(3)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitSuite(tc.files, tc.n, tc.mode)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("SplitSuite(%d files, %d, %v) = %v, want %v", len(tc.files), tc.n, tc.mode, got, tc.want)
			}
		})
	}
}

// Whatever the sizes, a split is a disjoint cover of the suite with lanes at most one file apart, and an "all" gives each lane the
// whole suite in the order given.
func TestSplitSuiteProperties(t *testing.T) {
	for files := 0; files <= 13; files++ {
		for n := 1; n <= 5; n++ {
			suite := suiteFiles(files)
			lanes := SplitSuite(suite, n, ShardSplit)
			if len(lanes) != n {
				t.Fatalf("%d files, %d lanes: got %d lanes", files, n, len(lanes))
			}
			var all []string
			min, max := files+1, -1
			for _, l := range lanes {
				all = append(all, l...)
				if len(l) < min {
					min = len(l)
				}
				if len(l) > max {
					max = len(l)
				}
			}
			if max-min > 1 {
				t.Errorf("%d files over %d: lanes differ by %d", files, n, max-min)
			}
			sort.Strings(all)
			want := append([]string{}, suite...)
			sort.Strings(want)
			if !reflect.DeepEqual(append([]string{}, all...), append([]string{}, want...)) && !(len(all) == 0 && len(want) == 0) {
				t.Errorf("%d files over %d: lanes hold %v, want each file once", files, n, all)
			}
			for _, l := range SplitSuite(suite, n, ShardAll) {
				if !reflect.DeepEqual(append([]string{}, l...), append([]string{}, suite...)) && !(len(l) == 0 && len(suite) == 0) {
					t.Errorf("all, %d files, %d devices: a lane holds %v", files, n, l)
				}
			}
			if !reflect.DeepEqual(SplitSuite(suite, n, ShardSplit), lanes) {
				t.Errorf("the split of %d files over %d changes between calls", files, n)
			}
		}
	}
}

// A lane is its own slice: changing one never changes another lane or the caller's list.
func TestSplitSuiteLanesDoNotShareMemory(t *testing.T) {
	suite := suiteFiles(4)
	for _, mode := range []ShardMode{ShardSplit, ShardAll} {
		lanes := SplitSuite(suite, 2, mode)
		lanes[0][0] = "changed"
		if suite[0] != "tests/f1.probe" || (len(lanes[1]) > 0 && lanes[1][0] == "changed") {
			t.Errorf("%v: a lane shares memory (suite %v, lanes %v)", mode, suite, lanes)
		}
	}
}

func TestShardModeString(t *testing.T) {
	for mode, want := range map[ShardMode]string{ShardNone: "", ShardSplit: "--shard-split", ShardAll: "--shard-all"} {
		if got := mode.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", mode, got, want)
		}
	}
}

// PROBE_SHARD_COUNT is a built-in beside PROBE_SHARD_INDEX: unset when not sharded, the lane's value when it is.
func TestBuiltInShardCount(t *testing.T) {
	e := NewExecutor(nil, &DeviceContext{Serial: "emulator-5554"}, nil, 0, false)
	e.SetEnv(EnvLayers{ShardIndex: 2, ShardCount: 3})
	if got := e.expandEnv("${PROBE_SHARD_INDEX}/${PROBE_SHARD_COUNT}"); got != "2/3" {
		t.Errorf("shard built-ins = %q, want 2/3", got)
	}
	e.SetEnv(EnvLayers{})
	if got := e.expandEnv("${PROBE_SHARD_COUNT:-1}"); got != "1" {
		t.Errorf("unset PROBE_SHARD_COUNT with a default = %q, want 1", got)
	}
	if !builtinEnvNames["PROBE_SHARD_COUNT"] {
		t.Error("PROBE_SHARD_COUNT is not a built-in name for the lint")
	}
}

// End to end on fake devices: 6 files over 2 lanes. A test reads its own ${PROBE_SHARD_INDEX}, so the taps show which shard ran it, with
// --shard-split each file runs once and with --shard-all every file runs on both lanes.
func TestParallelShardLanesRunTheirFilesWithTheirShardIndex(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for i := 1; i <= 6; i++ {
		files = append(files, writeHarnessFile(t, dir, fmt.Sprintf("f%d.probe", i),
			fmt.Sprintf("test \"t%d\"\n  tap \"f%d-shard${PROBE_SHARD_INDEX}-of${PROBE_SHARD_COUNT}\"\n", i, i)))
	}
	for _, mode := range []ShardMode{ShardSplit, ShardAll} {
		t.Run(mode.String(), func(t *testing.T) {
			lanes := SplitSuite(files, 2, mode)
			h := newHarnessRun(t, harnessConfig(), lanes)
			h.po.opts.ShardAll = mode == ShardAll
			for i := range h.po.devices {
				h.po.devices[i].ShardIndex, h.po.devices[i].ShardCount = i+1, 2
			}
			results, err := h.po.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			wantTaps := [][]string{{}, {}}
			for lane := 0; lane < 2; lane++ {
				for _, f := range lanes[lane] {
					var n int
					fmt.Sscanf(strings.TrimSuffix(f[strings.LastIndex(f, "/f")+2:], ".probe"), "%d", &n)
					wantTaps[lane] = append(wantTaps[lane], fmt.Sprintf("f%d-shard%d-of2", n, lane+1))
				}
				if got := h.taps(lane); !reflect.DeepEqual(got, wantTaps[lane]) {
					t.Errorf("lane %d taps = %v, want %v", lane+1, got, wantTaps[lane])
				}
			}
			wantResults := 6
			if mode == ShardAll {
				wantResults = 12
			}
			if len(results) != wantResults {
				t.Fatalf("%d results, want %d", len(results), wantResults)
			}
			for _, r := range results {
				if !r.Passed {
					t.Errorf("%s failed: %v", r.TestName, r.Error)
				}
				if mode == ShardAll && r.Shard == 0 {
					t.Errorf("%s on %s has no shard in a --shard-all run", r.TestName, r.DeviceID)
				}
				if mode == ShardSplit && r.Shard != 0 {
					t.Errorf("%s has shard %d in a --shard-split run, want none", r.TestName, r.Shard)
				}
			}
			if mode == ShardAll {
				// every (test, shard) pair is its own identity in the reports
				seen := map[string]bool{}
				for _, r := range results {
					k := fmt.Sprintf("%s|%d", r.TestName, r.Shard)
					if seen[k] {
						t.Errorf("two results share the identity %s", k)
					}
					seen[k] = true
				}
			}
		})
	}
}

// A screenshot name can carry the shard and the device, so two devices of a --shard-all run write distinct files (Maestro's own advice for
// its MAESTRO_SHARD_INDEX / MAESTRO_DEVICE_UDID).
func TestScreenshotNameCarriesShardAndDevice(t *testing.T) {
	e := NewExecutor(nil, &DeviceContext{Serial: "emulator-5556"}, nil, 0, false)
	e.SetEnv(EnvLayers{ShardIndex: 2, ShardCount: 2})
	got, err := e.shotName("take screenshot", "Login-shard_${PROBE_SHARD_INDEX}-device_${PROBE_DEVICE_ID}", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Login-shard_2-device_emulator-5556" {
		t.Errorf("screenshot name = %q, want Login-shard_2-device_emulator-5556", got)
	}
}
