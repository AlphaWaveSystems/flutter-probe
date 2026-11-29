package cli

import (
	"os"

	"github.com/alphawavesystems/flutter-probe/internal/ide"
	"github.com/spf13/cobra"
)

var ideCmd = &cobra.Command{
	Use:   "ide",
	Short: "Editor integration (for editor extensions)",
	Long: `Commands an editor extension runs. They are for tools, not for people: the output is
machine-readable, and nothing here changes a file or a device.`,
}

var ideServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Answer editor requests on stdin and stdout (JSON-RPC 2.0, one request per line)",
	Long: `Read JSON-RPC 2.0 requests, one JSON object per line, from stdin and write one response
line to stdout for each request that has an id. It stops when stdin closes.

Methods (read-only):
  lint_text     {"root": "<workspace folder>", "path": "<file>", "text": "<buffer>"}
                -> {"findings": [{"line": N, "severity": "error|warning", "message": "..."}]}
  list_devices  {} -> {"devices": [{"id", "name", "platform", "state", ...}]}

The protocol, its errors and what it will never do are in the editor transport page of the
documentation. Nothing is printed to stdout except responses.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return ide.Serve(os.Stdin, os.Stdout)
	},
}

func init() {
	ideCmd.AddCommand(ideServeCmd)
	rootCmd.AddCommand(ideCmd)
}

// isIDEServe reports whether the command line is `probe ide serve`. Like setsPrefs, it finds the command the way cobra does.
func isIDEServe(args []string) bool {
	cmd, _, err := rootCmd.Find(args)
	return err == nil && cmd.Name() == "serve" && cmd.Parent() != nil && cmd.Parent().Name() == "ide"
}
