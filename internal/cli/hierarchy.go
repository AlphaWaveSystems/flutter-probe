package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/widgettree"
	"github.com/spf13/cobra"
)

var hierarchyCmd = &cobra.Command{
	Use:   "hierarchy",
	Short: "Print the widget tree of the running app (text, or --format json)",
	Long: `Print the live widget tree of the app on a device, like 'maestro hierarchy', to find the selectors a test needs.

The app must be running with the probe agent. The text format is the agent's dump, one widget per line as
Type(key=...), two spaces per level. --format json prints the same tree as {"widgets":[{"type","key","children"}]}.
It runs a 'dump widget tree' step through 'probe test', so --config and --device work as they do there.`,
	Example: `  probe hierarchy --device emulator-5554
  probe hierarchy --format json --device <udid> | jq '.widgets[0].children'`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, _ := cmd.Flags().GetString("format")
		if format != "text" && format != "json" {
			return fmt.Errorf("--format must be text or json, got %q", format)
		}
		dev, _ := cmd.Flags().GetString("device")
		cfg, _ := cmd.Flags().GetString("config")

		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("finding the probe binary: %w", err)
		}
		tmp, err := os.CreateTemp("", "probe-hierarchy-*.probe")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.WriteString("test \"hierarchy\"\n  dump widget tree\n"); err != nil {
			return err
		}
		tmp.Close()

		testArgs := []string{"test", tmp.Name()}
		if cfg != "" {
			testArgs = append(testArgs, "--config", cfg)
		}
		if dev != "" {
			testArgs = append(testArgs, "--device", dev)
		}
		out, runErr := exec.CommandContext(cmd.Context(), exe, testArgs...).CombinedOutput()
		text, err := renderHierarchy(string(out), runErr, format)
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), text)
		return nil
	},
}

// renderHierarchy turns the output of the `probe test` run that dumped the tree into what `probe hierarchy` prints.
func renderHierarchy(out string, runErr error, format string) (string, error) {
	tree := widgettree.Extract(out)
	if tree == "" {
		msg := strings.TrimSpace(out)
		if runErr != nil {
			return "", fmt.Errorf("no widget tree: is the app running with the probe agent?\n%s", msg)
		}
		return "", fmt.Errorf("no widget tree in the output of probe test:\n%s", msg)
	}
	if format == "json" {
		return widgettree.JSON(tree)
	}
	return tree, nil
}

func init() {
	hierarchyCmd.Flags().String("format", "text", "output format: text | json")
	hierarchyCmd.Flags().String("device", "", "device serial or UDID (default: the first available)")
	rootCmd.AddCommand(hierarchyCmd)
}
