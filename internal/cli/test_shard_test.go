package cli

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

func shardCmd(t *testing.T, kv ...string) *cobra.Command {
	t.Helper()
	c := &cobra.Command{Use: "test"}
	c.Flags().Int("shard-split", 0, "")
	c.Flags().Int("shard-all", 0, "")
	c.Flags().String("shard", "", "")
	c.Flags().String("cloud-provider", "", "")
	for i := 0; i+1 < len(kv); i += 2 {
		if err := c.Flags().Set(kv[i], kv[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestShardPlanFromFlags(t *testing.T) {
	tests := []struct {
		name    string
		kv      []string
		want    shardPlan
		wantErr string
	}{
		{"no shard flag", nil, shardPlan{}, ""},
		{"split 2", []string{"shard-split", "2"}, shardPlan{runner.ShardSplit, 2}, ""},
		{"all 3", []string{"shard-all", "3"}, shardPlan{runner.ShardAll, 3}, ""},
		{"split 1 is allowed", []string{"shard-split", "1"}, shardPlan{runner.ShardSplit, 1}, ""},
		{"both flags", []string{"shard-split", "2", "shard-all", "2"}, shardPlan{}, "cannot be used together"},
		{"split 0", []string{"shard-split", "0"}, shardPlan{}, "1 or more"},
		{"all -1", []string{"shard-all", "-1"}, shardPlan{}, "1 or more"},
		{"with --shard N/M", []string{"shard-split", "2", "shard", "1/3"}, shardPlan{}, "cannot be combined with --shard 1/3"},
		{"all with --shard N/M", []string{"shard-all", "2", "shard", "1/3"}, shardPlan{}, "cannot be combined with --shard 1/3"},
		{"with a cloud provider", []string{"shard-all", "2", "cloud-provider", "browserstack"}, shardPlan{}, "--cloud-provider"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := shardPlanFromFlags(shardCmd(t, tc.kv...))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("plan = %+v, want %+v", got, tc.want)
			}
			if got.active() != (tc.want.Mode != runner.ShardNone) {
				t.Errorf("active() = %v", got.active())
			}
		})
	}
}

// The real command has both flags, as integers.
func TestTestCommandHasShardSplitAndAll(t *testing.T) {
	for _, name := range []string{"shard-split", "shard-all"} {
		f := testCmd.Flags().Lookup(name)
		if f == nil || f.Value.Type() != "int" {
			t.Errorf("probe test has no integer --%s flag: %+v", name, f)
		}
	}
}

func connectedDevices(n int) []device.Device {
	var ds []device.Device
	for i := 0; i < n; i++ {
		ds = append(ds, device.Device{ID: fmt.Sprintf("emulator-555%d", 4+2*i), Name: fmt.Sprintf("Pixel %d", i+1), Platform: device.PlatformAndroid})
	}
	return ds
}

func laneFiles(lanes []runner.DeviceRun) [][]string {
	var out [][]string
	for _, l := range lanes {
		out = append(out, l.Files)
	}
	return out
}

func suite(n int) []string {
	var fs []string
	for i := 1; i <= n; i++ {
		fs = append(fs, fmt.Sprintf("tests/f%d.probe", i))
	}
	return fs
}

// 6 files over 2 devices: split is 3/3, all is 6 on both, and each lane knows which shard it is.
func TestShardLanesSplitAndAll(t *testing.T) {
	connected := connectedDevices(3)
	lanes, idle, err := shardLanes(shardPlan{runner.ShardSplit, 2}, connected, "", "", "com.example.app", suite(6))
	if err != nil || len(idle) != 0 {
		t.Fatalf("split: err %v idle %v", err, idle)
	}
	if len(lanes) != 2 || len(lanes[0].Files) != 3 || len(lanes[1].Files) != 3 {
		t.Fatalf("split lanes = %v, want 3 and 3", laneFiles(lanes))
	}
	for i, l := range lanes {
		if l.ShardIndex != i+1 || l.ShardCount != 2 || l.DeviceID != connected[i].ID {
			t.Errorf("lane %d = %+v, want shard %d/2 on %s", i, l, i+1, connected[i].ID)
		}
	}
	lanes, _, err = shardLanes(shardPlan{runner.ShardAll, 2}, connected, "", "", "com.example.app", suite(6))
	if err != nil {
		t.Fatal(err)
	}
	if len(lanes) != 2 || !reflect.DeepEqual(lanes[0].Files, suite(6)) || !reflect.DeepEqual(lanes[1].Files, suite(6)) {
		t.Fatalf("all lanes = %v, want 6 files on both", laneFiles(lanes))
	}
}

func TestShardLanesDeviceSelection(t *testing.T) {
	connected := connectedDevices(3) // emulator-5554, -5556, -5558
	tests := []struct {
		name            string
		p               shardPlan
		devices, device string
		wantIDs         []string
		wantErr         string
	}{
		{"first N connected", shardPlan{runner.ShardSplit, 2}, "", "", []string{"emulator-5554", "emulator-5556"}, ""},
		{"--devices list in the order given", shardPlan{runner.ShardSplit, 2}, "emulator-5558,emulator-5554", "", []string{"emulator-5558", "emulator-5554"}, ""},
		{"--device holds a list, as in Maestro", shardPlan{runner.ShardAll, 2}, "", "emulator-5554,emulator-5558", []string{"emulator-5554", "emulator-5558"}, ""},
		{"one device with --shard-split 1", shardPlan{runner.ShardSplit, 1}, "", "emulator-5556", []string{"emulator-5556"}, ""},
		{"fewer connected than N", shardPlan{runner.ShardSplit, 4}, "", "", nil, "needs 4 running devices, found 3"},
		{"list shorter than N", shardPlan{runner.ShardSplit, 3}, "emulator-5554,emulator-5556", "", nil, "needs 3 devices, but the device list names 2"},
		{"list longer than N", shardPlan{runner.ShardSplit, 2}, "emulator-5554,emulator-5556,emulator-5558", "", nil, "needs 2 devices, but the device list names 3"},
		{"a single --device for N=2", shardPlan{runner.ShardAll, 2}, "", "emulator-5554", nil, "names 1"},
		{"a device that is not connected", shardPlan{runner.ShardSplit, 2}, "emulator-5554,emulator-9999", "", nil, "not connected"},
		{"the same device twice", shardPlan{runner.ShardAll, 2}, "emulator-5554,emulator-5554", "", nil, "twice"},
		{"--devices and --device", shardPlan{runner.ShardSplit, 2}, "emulator-5554,emulator-5556", "emulator-5558", nil, "not both"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lanes, _, err := shardLanes(tc.p, connected, tc.devices, tc.device, "com.example.app", suite(6))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, l := range lanes {
				ids = append(ids, l.DeviceID)
			}
			if !reflect.DeepEqual(ids, tc.wantIDs) {
				t.Errorf("devices = %v, want %v", ids, tc.wantIDs)
			}
		})
	}
}

// Fewer files than devices: the devices with nothing to run are named, not started, and the others keep their shard numbers.
func TestShardLanesIdleDevices(t *testing.T) {
	lanes, idle, err := shardLanes(shardPlan{runner.ShardSplit, 3}, connectedDevices(3), "", "", "com.example.app", suite(2))
	if err != nil {
		t.Fatal(err)
	}
	if len(lanes) != 2 || !reflect.DeepEqual(idle, []string{"emulator-5558"}) {
		t.Fatalf("lanes %d, idle %v; want 2 lanes and emulator-5558 idle", len(lanes), idle)
	}
	if lanes[0].ShardIndex != 1 || lanes[1].ShardIndex != 2 || lanes[1].ShardCount != 3 {
		t.Errorf("shards = %d, %d of %d", lanes[0].ShardIndex, lanes[1].ShardIndex, lanes[1].ShardCount)
	}
	// --shard-all never leaves a device idle while there is a file
	lanes, idle, _ = shardLanes(shardPlan{runner.ShardAll, 3}, connectedDevices(3), "", "", "com.example.app", suite(1))
	if len(lanes) != 3 || len(idle) != 0 {
		t.Errorf("all: %d lanes, idle %v", len(lanes), idle)
	}
}
