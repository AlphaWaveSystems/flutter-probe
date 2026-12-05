package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// shardPlan is what --shard-split N / --shard-all N asked for: spread the suite over N devices (FP-267). The zero value is "no shard flag".
type shardPlan struct {
	Mode runner.ShardMode
	N    int
}

func (p shardPlan) active() bool { return p.Mode != runner.ShardNone }

// shardPlanFromFlags reads --shard-split and --shard-all. They are Maestro's names for the same two ideas: split gives each test file to one
// of N devices, all gives every file to each of N devices. The flags exclude each other, and also --shard N/M (a process-level split for a CI
// matrix, which would make ${PROBE_SHARD_INDEX} mean two things) and a cloud device farm (which has its own devices).
func shardPlanFromFlags(cmd *cobra.Command) (shardPlan, error) {
	split, _ := cmd.Flags().GetInt("shard-split")
	all, _ := cmd.Flags().GetInt("shard-all")
	splitSet, allSet := cmd.Flags().Changed("shard-split"), cmd.Flags().Changed("shard-all")
	if splitSet && allSet {
		return shardPlan{}, fmt.Errorf("--shard-split and --shard-all cannot be used together: split divides the suite over the devices, all runs the whole suite on each")
	}
	var p shardPlan
	switch {
	case splitSet:
		p = shardPlan{Mode: runner.ShardSplit, N: split}
	case allSet:
		p = shardPlan{Mode: runner.ShardAll, N: all}
	default:
		return shardPlan{}, nil
	}
	if p.N < 1 {
		return shardPlan{}, fmt.Errorf("%s needs a number of devices of 1 or more, got %d", p.Mode, p.N)
	}
	if s, _ := cmd.Flags().GetString("shard"); s != "" {
		return shardPlan{}, fmt.Errorf("%s cannot be combined with --shard %s: --shard N/M splits the files between CI jobs, %s spreads them over devices inside one run", p.Mode, s, p.Mode)
	}
	if cp, _ := cmd.Flags().GetString("cloud-provider"); cp != "" {
		return shardPlan{}, fmt.Errorf("%s needs local devices and cannot be combined with --cloud-provider", p.Mode)
	}
	return p, nil
}

// shardDeviceList is the device list the user gave for a shard run: --devices, or --device holding a comma-separated list (Maestro's
// `--device a,b --shard-split 2`). Both at once is an error. "" means none was given, so the first N connected devices are used.
func shardDeviceList(devicesFlag, deviceFlag string) (string, error) {
	devicesFlag, deviceFlag = strings.TrimSpace(devicesFlag), strings.TrimSpace(deviceFlag)
	if devicesFlag != "" && deviceFlag != "" {
		return "", fmt.Errorf("give the devices of a shard run with --devices or --device, not both")
	}
	if devicesFlag != "" {
		return devicesFlag, nil
	}
	return deviceFlag, nil
}

// shardLanes turns a shard plan into one DeviceRun per device that has files to run, each marked as shard i of N. Like Maestro it needs the
// devices to be running already: with a list the plan needs exactly N of them, all connected; without one it takes the first N connected
// devices, and fewer than N is an error. A device the split leaves with no file (fewer files than devices) is not started and is named in
// idle; the shard numbers of the others keep their place.
func shardLanes(p shardPlan, connected []device.Device, devicesFlag, deviceFlag, app string, files []string) (lanes []runner.DeviceRun, idle []string, err error) {
	list, err := shardDeviceList(devicesFlag, deviceFlag)
	if err != nil {
		return nil, nil, err
	}
	var runs []runner.DeviceRun
	if list != "" {
		if runs, err = devicesFlagRuns(list, app, connected); err != nil {
			return nil, nil, err
		}
		if len(runs) != p.N {
			return nil, nil, fmt.Errorf("%s %d needs %d devices, but the device list names %d", p.Mode, p.N, p.N, len(runs))
		}
		seen := map[string]bool{}
		for _, r := range runs {
			if seen[r.DeviceID] {
				return nil, nil, fmt.Errorf("the device list names %s twice: each shard needs its own device", r.DeviceID)
			}
			seen[r.DeviceID] = true
		}
	} else {
		if len(connected) < p.N {
			return nil, nil, fmt.Errorf("%s %d needs %d running devices, found %d: start more or lower the number (probe device list shows them)", p.Mode, p.N, p.N, len(connected))
		}
		for _, d := range connected[:p.N] {
			runs = append(runs, runner.DeviceRun{DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, AppID: runner.ResolveAppID(app, d.Platform)})
		}
	}
	buckets := runner.SplitSuite(files, p.N, p.Mode)
	for i := range runs {
		runs[i].Files = buckets[i]
		runs[i].ShardIndex, runs[i].ShardCount = i+1, p.N
		if len(runs[i].Files) == 0 {
			idle = append(idle, runs[i].DeviceID)
			continue
		}
		lanes = append(lanes, runs[i])
	}
	return lanes, idle, nil
}
