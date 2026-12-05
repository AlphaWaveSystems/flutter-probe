package mcp

import (
	"reflect"
	"strings"
	"testing"
)

// run_tests and start_tests tell an agent about --shard-split and --shard-all, and the placeholders a test reads (FP-267).
func TestRunTestsDescribesShardSplitAndAll(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "run_tests" {
			continue
		}
		text := tool.Description
		for _, p := range tool.InputSchema.Properties {
			text += "\n" + p.Description
		}
		for _, want := range []string{"--shard-split 2", "--shard-all 2", "PROBE_SHARD_INDEX", "PROBE_SHARD_COUNT", "--devices a,b"} {
			if !strings.Contains(text, want) {
				t.Errorf("run_tests does not mention %q", want)
			}
		}
		return
	}
	t.Fatal("run_tests is not in tools")
}

// The flags and the device list reach `probe test` as their own arguments, in run_tests and start_tests alike (both build through buildTestArgs).
func TestBuildTestArgsPassesShardFlags(t *testing.T) {
	tests := []struct {
		name string
		in   map[string]string
		want []string
	}{
		{"split over named devices", map[string]string{"paths": "tests/", "flags": "--shard-split 2", "device": "emulator-5554,emulator-5556"},
			[]string{"test", "tests/", "--shard-split", "2", "--device", "emulator-5554,emulator-5556"}},
		{"all, devices in flags", map[string]string{"paths": "tests/", "flags": "--shard-all 3 --devices a,b,c"},
			[]string{"test", "tests/", "--shard-all", "3", "--devices", "a,b,c"}},
		{"split with the structured format", map[string]string{"paths": "tests/", "flags": "--shard-split 2", "format": "json"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := buildTestArgs(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != nil {
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("args = %q, want %q", got, tc.want)
				}
				return
			}
			joined := strings.Join(got, " ")
			if !strings.Contains(joined, "--shard-split 2") || !strings.Contains(joined, "json") {
				t.Errorf("args = %q, want --shard-split 2 and the json format", got)
			}
		})
	}
}

// A --shard-all result says which device ran it, in the structured result run_tests returns.
func TestStructuredResultCarriesTheShard(t *testing.T) {
	report := `{"generated_at":"2026-12-04T10:00:00Z","total_tests":2,"passed":2,"failed":0,"skipped":0,"results":[` +
		`{"name":"login","file":"a.probe","passed":true,"device_name":"Pixel 1","shard":1},` +
		`{"name":"login","file":"a.probe","passed":true,"device_name":"Pixel 2","shard":2}]}`
	res := structuredRun(report, 0, nil)
	results, _ := res["results"].([]map[string]any)
	if len(results) != 2 {
		t.Fatalf("results = %v", res["results"])
	}
	for i, r := range results {
		if r["shard"] != i+1 {
			t.Errorf("result %d: shard = %v, want %d (device %v)", i, r["shard"], i+1, r["device"])
		}
	}
}
