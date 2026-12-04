package mcp

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// Main is the one entry point of the MCP server process. `probe mcp`, the standalone `probe-mcp`
// binary and the deprecated `probe mcp-server` all call it, so they serve the same tools the same
// way: stdio by default, HTTP with --http. name is how the command is spelled in messages
// ("probe mcp", "probe-mcp"). args are the arguments after the command name. The return value is the
// process exit code.
//
// The caller sets Version first. Main honours PROBE_PROJECT_DIR (set by .mcpb installs from the
// project directory picker) so tools resolve probe.yaml and tests/ against the user's Flutter
// project rather than the host's working directory.
func Main(name string, args []string, stderr io.Writer) int {
	if dir := os.Getenv("PROBE_PROJECT_DIR"); dir != "" {
		if err := os.Chdir(dir); err != nil {
			fmt.Fprintf(stderr, "%s: PROBE_PROJECT_DIR=%q: %v\n", name, dir, err)
			return 1
		}
	}

	// Take the HTTP token out of the environment on every path: the tools start child processes
	// (probe test, adb), and they have no business with it.
	token := takeToken()

	if code, handled := runArgs(name, args, token, stderr); handled {
		return code
	}

	if err := NewServer().Run(); err != nil {
		fmt.Fprintln(stderr, name+":", err)
		return 1
	}
	return 0
}

// takeToken returns PROBE_MCP_HTTP_TOKEN and removes it from this process's environment, so that
// no child process inherits it.
func takeToken() string {
	token := os.Getenv(TokenEnv)
	_ = os.Unsetenv(TokenEnv)
	return token
}

// usageText is the --help text for the command spelled name.
func usageText(name string) string {
	pad := strings.Repeat(" ", max(0, len("probe-mcp")-len(name)))
	return fmt.Sprintf(`%[1]s is the FlutterProbe MCP server.

  %[1]s%[2]s                         serve MCP over stdio (the default; what MCP clients launch)
  %[1]s%[2]s --http 127.0.0.1:7391   serve the same tools over HTTP at http://127.0.0.1:7391/mcp

`, name, pad) + httpUsage
}

const httpUsage = `HTTP transport:
  --http host:port
        Listen address. Unless --dangerously-allow-non-loopback is given, the host must be
        a loopback address: 127.0.0.1:7391,
        [::1]:7391 (IPv6, in brackets) or localhost:7391 (taken as 127.0.0.1). A host
        name or any other address is refused. Port 0 picks a free port, printed on
        stderr. Every request needs "Authorization: Bearer <token>".
        A new token is made on every start and written to a file only you can read
        (mode 0600); its path is printed on stderr, the token is not. To keep one token
        across starts, set PROBE_MCP_HTTP_TOKEN (at least 43 random characters, at least
        16 different ones) and no file is written.
  --dangerously-allow-non-loopback
        Allow --http on an address other machines can reach. The server runs tests and
        reads and writes files for anyone who holds the token, and the connection is
        not encrypted. Leave this off unless the network is yours alone.

Environment:
  PROBE_PROJECT_DIR      directory to run in (probe.yaml, tests/)
  PROBE_MCP_HTTP_TOKEN   bearer token for --http instead of a generated one
`

func usageLine(name string) string {
	return "usage: " + name + " [--http host:port [--dangerously-allow-non-loopback]]   (" + name + " --help for more)"
}

// knownFlag reports whether a dash-prefixed argument is one of the options.
func knownFlag(arg string) bool {
	name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	return name == "http" || name == "dangerously-allow-non-loopback" || name == "h" || name == "help"
}

// runArgs looks at the arguments. With none, or with words only, it reports handled = false and the
// caller serves stdio, as it always did: an existing client configuration behaves the same. An
// option that is not known (a mistyped --http, say) is an error, exit code 2: starting stdio in its
// place would look like a server that hangs.
func runArgs(name string, args []string, token string, stderr io.Writer) (code int, handled bool) {
	flags := false
	for _, a := range args {
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		if !knownFlag(a) {
			fmt.Fprintf(stderr, "%s: unknown option %s\n%s\n", name, a, usageLine(name))
			return 2, true
		}
		flags = true
	}
	if !flags {
		return 0, false
	}
	return runWithFlags(name, args, token, stderr), true
}

// runWithFlags handles --help and --http and returns the exit code.
func runWithFlags(name string, args []string, token string, stderr io.Writer) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText(name)) }
	addr := fs.String("http", "", "")
	allow := fs.Bool("dangerously-allow-non-loopback", false, "")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *addr == "" {
		fmt.Fprintf(stderr, "%s: --http needs an address before any other word, for example --http 127.0.0.1:7391\n%s\n", name, usageLine(name))
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := RunHTTP(ctx, HTTPOptions{Addr: *addr, AllowNonLoopback: *allow, Token: token, Log: stderr})
	if err != nil {
		fmt.Fprintln(stderr, name+":", err)
		return 1
	}
	return 0
}
