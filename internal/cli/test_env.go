package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// envFlagName is what a NAME of -e NAME=VALUE may be: the same shape ${NAME} reads.
var envFlagName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// parseEnvFlags turns the values of repeated -e NAME=VALUE flags into a map. The value may be empty or contain "="; a later
// flag for the same NAME wins. A value is never put in an error message (it can be a credential).
func parseEnvFlags(pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		name, value, ok := strings.Cut(p, "=")
		if !ok || !envFlagName.MatchString(name) {
			shown := name
			if !ok {
				shown = "the value"
			}
			return nil, fmt.Errorf("--env: %s is not NAME=VALUE (NAME: letters, digits and _, not starting with a digit)", shown)
		}
		out[name] = value
	}
	return out, nil
}

// testEnvOptions reads --env (-e) and --shard for the ${NAME} lookup: the flag values, and the 1-based shard index for ${PROBE_SHARD_INDEX}
// (0 when the run is not sharded).
func testEnvOptions(cmd *cobra.Command) (env map[string]string, shardIndex int, err error) {
	pairs, _ := cmd.Flags().GetStringArray("env")
	if env, err = parseEnvFlags(pairs); err != nil {
		return nil, 0, err
	}
	if shard, _ := cmd.Flags().GetString("shard"); shard != "" {
		zeroBased, _, perr := runner.ParseShard(shard) // ParseShard counts from 0; the user and ${PROBE_SHARD_INDEX} count from 1, as in N/M
		if perr != nil {
			return nil, 0, perr
		}
		shardIndex = zeroBased + 1
	}
	return env, shardIndex, nil
}
