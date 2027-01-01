// Command probe-mcp is the standalone MCP (Model Context Protocol) server
// for FlutterProbe. It speaks JSON-RPC 2.0 over stdio and exposes the same
// tools as `probe mcp`, the supported entry point inside the single `probe`
// binary. probe-mcp stays as an alias for existing client configurations and
// for the .mcpb bundle; both run internal/mcp.Main.
//
// Configure your MCP client (Claude Desktop, Cursor, etc.) to point at this
// binary directly:
//
//	{
//	  "mcpServers": {
//	    "flutter-probe": {
//	      "command": "probe-mcp"
//	    }
//	  }
//	}
//
// When packaged as a Claude Desktop Extension (.mcpb bundle), users select
// their Flutter project directory at install time and the host passes it
// via PROBE_PROJECT_DIR. probe-mcp chdirs into it on startup so tools like
// run_tests, list_files, and get_report find probe.yaml and tests/.
//
// With --http host:port the same tools are served over HTTP instead of stdio
// (see `probe-mcp --help` and internal/mcp/http.go). Without it nothing changes.
package main

import (
	"os"

	"github.com/alphawavesystems/flutter-probe/internal/buildversion"
	"github.com/alphawavesystems/flutter-probe/internal/mcp"
)

// Version is set at build time via -ldflags, e.g.
//
//	go build -ldflags="-X main.Version=0.9.4" ./cmd/probe-mcp
var Version = "dev"

func main() {
	mcp.Version = buildversion.Current(Version)
	os.Exit(mcp.Main("probe-mcp", os.Args[1:], os.Stderr))
}
