package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// FP-308: the MCP tool list_files ran `probe lint <path> --list`, and lint has no --list flag, so the tool failed on every call. The offline sweep of
// internal/mcp calls every tool with a stand-in `probe` that accepts any arguments, so it could not see that. It writes the command lines the tools
// run, with every optional argument, to internal/mcp/testdata/cli_invocations.golden. This test checks each line against the real command set:
//
//   - the first words name a subcommand that exists (not the root command with a stray word, and not a group of commands followed by a word that is none
//     of its subcommands);
//   - every flag exists on that command or is inherited, and takes a value exactly when the real flag does;
//   - the positional arguments pass the command's own Args check.
//
// It does not check a flag's value (its type or range), required flags or flags that exclude each other, because the command's own run does that. What the
// file does not hold is written in its header: tools that do not run the probe CLI.

const mcpInvocationsGolden = "../mcp/testdata/cli_invocations.golden"

// sinkValue accepts any value for a flag of the given type. The real flag values are not used, so checking a line never changes the flags of the real
// commands.
type sinkValue struct{ typ string }

func (v *sinkValue) String() string   { return "" }
func (v *sinkValue) Set(string) error { return nil }
func (v *sinkValue) Type() string     { return v.typ }

// checkInvocation reports why argv is not a valid command line of the probe CLI rooted at root, or nil.
func checkInvocation(root *cobra.Command, argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("an empty command line")
	}
	cmd, rest, err := root.Find(argv)
	if err != nil {
		return err
	}
	if cmd == root {
		return fmt.Errorf("%q is not a probe command", argv[0])
	}
	fs := pflag.NewFlagSet(cmd.CommandPath(), pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	add := func(f *pflag.Flag) {
		if fs.Lookup(f.Name) != nil || (f.Shorthand != "" && fs.ShorthandLookup(f.Shorthand) != nil) {
			return
		}
		fs.AddFlag(&pflag.Flag{Name: f.Name, Shorthand: f.Shorthand, Usage: f.Usage, DefValue: f.DefValue, NoOptDefVal: f.NoOptDefVal, Value: &sinkValue{typ: f.Value.Type()}})
	}
	cmd.LocalFlags().VisitAll(add)
	cmd.InheritedFlags().VisitAll(add)
	if err := fs.Parse(rest); err != nil {
		return fmt.Errorf("%s: %w", cmd.CommandPath(), err)
	}
	// Find stops at a command group when the next word names none of its subcommands (`system-dialog lst`), and a group accepts any words: the real CLI
	// then prints the group's help and exits 0, so nothing of what the tool asked for runs. A group is refused when it cannot run by itself, and when
	// words are left over that it would have to take as a subcommand.
	if cmd.HasSubCommands() {
		if !cmd.Runnable() {
			return fmt.Errorf("%s: a group of commands that does not run by itself; a subcommand is missing or unknown (words left: %q)", cmd.CommandPath(), fs.Args())
		}
		if len(fs.Args()) > 0 {
			return fmt.Errorf("%s: %q is not one of its subcommands", cmd.CommandPath(), fs.Args()[0])
		}
	}
	if err := cmd.ValidateArgs(fs.Args()); err != nil {
		return fmt.Errorf("%s: %w", cmd.CommandPath(), err)
	}
	return nil
}

func TestEveryCommandLineAnMCPToolRunsIsAValidProbeCommand(t *testing.T) {
	f, err := os.Open(mcpInvocationsGolden)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checked := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var argv []string
		if err := json.Unmarshal([]byte(line), &argv); err != nil {
			t.Fatalf("%s: not a JSON array of strings: %q: %v", mcpInvocationsGolden, line, err)
		}
		checked++
		if err := checkInvocation(rootCmd, argv); err != nil {
			t.Errorf("an MCP tool runs `probe %s`, which the CLI refuses: %v", strings.Join(argv, " "), err)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 30 {
		t.Fatalf("only %d command lines in %s: the file is the contract and must not shrink without a reason", checked, mcpInvocationsGolden)
	}
}

// The checker itself: the line that failed for eight months is refused, and so are the other ways a line can be wrong.
func TestTheInvocationCheckRefusesWhatTheCLIRefuses(t *testing.T) {
	refused := map[string][]string{
		"the flag lint never had (FP-308)":                    {"lint", "tests", "--list"},
		"an unknown subcommand":                               {"no-such-command"},
		"a word with no subcommand":                           {"tests"},
		"a flag of another command":                           {"lint", "--device", "x"},
		"a flag that takes a value, without":                  {"test", "tests", "--tag"},
		"a short flag that does not exist":                    {"lint", "-Z"},
		"a positional argument where the command takes none":  {"doctor", "extra"},
		"one positional argument where the command takes two": {"device", "set", "--device", "d", "--", "language"},
		"an empty command line":                               {},
		// A nested subcommand that does not exist: Find stops at the group, and the real CLI prints the group's help and exits 0.
		"a subcommand a group does not have (perf)":          {"perf", "cmp", "a.json", "b.json"},
		"a subcommand a group does not have (system-dialog)": {"system-dialog", "lst"},
		"a subcommand a group does not have (device)":        {"device", "sett", "language", "de"},
		"a subcommand a group does not have (generate)":      {"generate", "promt"},
		"a group without a subcommand":                       {"system-dialog"},
	}
	for name, argv := range refused {
		if err := checkInvocation(rootCmd, argv); err == nil {
			t.Errorf("%s: `probe %s` was accepted", name, strings.Join(argv, " "))
		}
	}
	accepted := map[string][]string{
		"a flag of the command":          {"lint", "tests", "--contract"},
		"a flag inherited from the root": {"lint", "tests", "--config", "probe.yaml"},
		"a flag before the positional":   {"test", "--tag", "smoke", "tests"},
		"a boolean flag without a value": {"system-dialog", "wait", "--gone"},
		"the end of flags":               {"device", "set", "--device", "d", "--", "language", "de"},
		"a short flag":                   {"report", "--input", "a.json", "-o", "out.html"},
	}
	for name, argv := range accepted {
		if err := checkInvocation(rootCmd, argv); err != nil {
			t.Errorf("%s: `probe %s` was refused: %v", name, strings.Join(argv, " "), err)
		}
	}
}
