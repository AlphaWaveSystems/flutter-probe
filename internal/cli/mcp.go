package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/alphawavesystems/flutter-probe/internal/mcp"
	"github.com/spf13/cobra"
)

// runMCP runs the MCP server through the entry point the standalone probe-mcp binary uses
// (mcp.Main), so `probe mcp` and `probe-mcp` serve the same tools the same way. The server's
// arguments (--http, --help, ...) are parsed there, not by cobra: DisableFlagParsing on the
// commands hands them over untouched. Main reports its own errors on stderr (stdout carries the
// JSON-RPC traffic), so the commands are SilenceErrors and only the exit code travels back:
// 2 for a refused command line, 1 for a server error.
func runMCP(name string, args []string) error {
	// The server reports this version in initialize and in update_status, as cmd/probe-mcp does.
	mcp.Version = Version
	switch code := mcp.Main(name, args, os.Stderr); code {
	case 0:
		return nil
	case 2:
		return UsageError{Err: errors.New(name + ": command line refused")}
	default:
		return fmt.Errorf("%s: exit %d", name, code)
	}
}

var mcpServeCmd = &cobra.Command{
	Use:   "mcp [--http host:port]",
	Short: "Start the FlutterProbe MCP server (stdio by default, --http for HTTP)",
	Long: `Start the Model Context Protocol (MCP) server that exposes FlutterProbe
as tools callable by AI agents (Claude, Cursor, and other MCP clients).

This is the supported way to run the MCP server and needs no second binary:
the probe you installed already contains it. Configure your MCP client with:

  {
    "mcpServers": {
      "flutter-probe": {
        "command": "probe",
        "args": ["mcp"]
      }
    }
  }

  probe mcp                         serve MCP over stdio (what MCP clients launch)
  probe mcp --http 127.0.0.1:7391   serve the same tools over HTTP at http://127.0.0.1:7391/mcp

It is the same server as the standalone ` + "`probe-mcp`" + ` binary, which stays as an alias
for existing client configurations and the .mcpb bundle: both answer the same tools/list.
Run ` + "`probe mcp --help`" + ` for the HTTP options and environment variables.`,
	DisableFlagParsing: true,
	SilenceErrors:      true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runMCP("probe mcp", args)
	},
}

var mcpCmd = &cobra.Command{
	Use:   "mcp-server",
	Short: "Deprecated alias of `probe mcp`",
	Long: `DEPRECATED: use ` + "`probe mcp`" + ` instead. ` + "`probe mcp-server`" + ` runs exactly the same
server (stdio by default, --http for HTTP) and will be removed in a future
release.

Update your MCP client configuration:

  {
    "mcpServers": {
      "flutter-probe": {
        "command": "probe",
        "args": ["mcp"]
      }
    }
  }

The standalone ` + "`probe-mcp`" + ` binary keeps working as an alias of ` + "`probe mcp`" + `.`,
	DisableFlagParsing: true,
	// SilenceErrors keeps stdout clean for MCP JSON-RPC traffic; the deprecation
	// notice and any server error go to stderr only.
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Fprintln(os.Stderr,
			"warning: `probe mcp-server` is deprecated and will be removed in a future release. Use `probe mcp` (same server).")
		return runMCP("probe mcp-server", args)
	},
}

func init() {
	rootCmd.AddCommand(mcpServeCmd)
	rootCmd.AddCommand(mcpCmd)
}
