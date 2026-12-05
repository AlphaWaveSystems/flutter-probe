package runner

import "fmt"

// ShardMode is how a suite is spread over the devices of a `probe test --shard-split N` / `--shard-all N` run (FP-267).
type ShardMode int

const (
	// ShardNone is a run that is not spread over devices by a shard flag (a plain run, --parallel, or the process-level --shard N/M).
	ShardNone ShardMode = iota
	// ShardSplit gives every test file to exactly one of the N devices (--shard-split N).
	ShardSplit
	// ShardAll gives every test file to every one of the N devices (--shard-all N).
	ShardAll
)

// String is the flag that selects the mode.
func (m ShardMode) String() string {
	switch m {
	case ShardSplit:
		return "--shard-split"
	case ShardAll:
		return "--shard-all"
	}
	return ""
}

// SplitSuite is the file list of each of n lanes (one lane per device), in lane order. Lane i is shard i+1 of n, the value of
// ${PROBE_SHARD_INDEX} on that device.
//
// The unit is the test FILE, not the test: a file's tests, its hooks and the recipes it defines stay together on one device, in file
// order, so a file that builds state in one test and uses it in the next keeps working. Test-level splitting is not offered.
//
//   - ShardSplit deals the files out round-robin in the order given (the order `probe test` collects them: the paths as written, a
//     directory's files in lexical order), so 6 files over 2 devices are 3 and 3, and 7 files over 3 devices are 3, 2 and 2: lane sizes
//     differ by at most one and the first lanes get the extra file. The same suite and the same N always give the same split. A suite with
//     fewer files than lanes leaves the last lanes empty.
//   - ShardAll gives every lane the whole list, in the order given. Each lane gets its own copy of the slice.
//
// ShardNone, or n < 1, returns one lane with all files. A lane never shares its backing array with another or with files.
func SplitSuite(files []string, n int, mode ShardMode) [][]string {
	if mode == ShardNone || n < 1 {
		n = 1
	}
	lanes := make([][]string, n)
	switch {
	case mode == ShardAll:
		for i := range lanes {
			lanes[i] = append([]string{}, files...)
		}
	default:
		for i, f := range files {
			lanes[i%n] = append(lanes[i%n], f)
		}
		for i := range lanes {
			if lanes[i] == nil {
				lanes[i] = []string{}
			}
		}
	}
	return lanes
}

// ShardLaneLabel is "2/3" for lane 2 of 3: the text a printed line and a report call a shard.
func ShardLaneLabel(index, count int) string { return fmt.Sprintf("%d/%d", index, count) }
