package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-267: the built-in parameters Maestro sets on a shard become the built-ins `probe test` sets.
func TestConvertYAML_ShardBuiltins(t *testing.T) {
	for _, tc := range []struct {
		name     string
		yaml     string
		want     string // must appear in the ProbeScript
		notWant  string // must not appear
		wantWarn string // a warning containing it; "" = none about shards
	}{
		{
			name: "MAESTRO_SHARD_ID is the 1-based shard",
			yaml: "- takeScreenshot: \"Login-shard_${MAESTRO_SHARD_ID}\"\n",
			want: `take screenshot "Login-shard_${PROBE_SHARD_INDEX:-1}"`, notWant: "MAESTRO_",
		},
		{
			name: "MAESTRO_SHARD_INDEX counts from 0 there: mapped, with a warning",
			yaml: "- takeScreenshot: \"Login-shard_${MAESTRO_SHARD_INDEX}\"\n",
			want: `take screenshot "Login-shard_${PROBE_SHARD_INDEX:-1}"`, notWant: "MAESTRO_", wantWarn: "counts from 0",
		},
		{
			name: "MAESTRO_DEVICE_UDID is the device",
			yaml: "- takeScreenshot: \"Home-device_${MAESTRO_DEVICE_UDID}\"\n",
			want: `take screenshot "Home-device_${PROBE_DEVICE_ID}"`, notWant: "MAESTRO_",
		},
		{
			name: "both in one name, as the Maestro docs write it",
			yaml: "- takeScreenshot: \"LoginScreen-shard_${MAESTRO_SHARD_INDEX}-device_${MAESTRO_DEVICE_UDID}.png\"\n",
			want: `${PROBE_SHARD_INDEX:-1}-device_${PROBE_DEVICE_ID}`, notWant: "MAESTRO_", wantWarn: "counts from 0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output lacks %q:\n%s", tc.want, out)
			}
			if strings.Contains(out, tc.notWant) {
				t.Errorf("output still has %q:\n%s", tc.notWant, out)
			}
			if _, perr := parser.ParseFile(out); perr != nil {
				t.Errorf("the output does not parse: %v\n%s", perr, out)
			}
			joined := strings.Join(warns, "\n")
			if tc.wantWarn != "" && !strings.Contains(joined, tc.wantWarn) {
				t.Errorf("warnings lack %q: %v", tc.wantWarn, warns)
			}
			if tc.wantWarn == "" && (strings.Contains(joined, "PROBE_") || strings.Contains(joined, "env variables")) {
				t.Errorf("a built-in is reported as a variable to export: %v", warns)
			}
		})
	}
}
