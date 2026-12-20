package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check that this project and machine are ready for probe test",
	Long: `doctor checks what a first run needs, and says what is missing and how to fix it: probe.yaml, the tests
folder, the Flutter SDK, the platform tools (adb for Android, xcrun for iOS) and the devices they can see.
When pubspec.yaml uses flutter_probe_annotation or flutter_probe_gen, it also checks the annotation setup: build_runner and the
generator in pubspec.yaml, generated tests under tests/generated/, and a CI step that runs build_runner and (for committed
generated files) fails on a difference. Those are warnings.
It changes nothing. It exits non-zero only when a required check fails: probe.yaml or the tests folder.`,
	Example: `  probe doctor
  probe doctor --config probe.yaml`,
	Args: cobra.NoArgs,
	RunE: runDoctor,
}

func init() {
	doctorCmd.Flags().String("format", "text", "output format: text or json")
	rootCmd.AddCommand(doctorCmd)
}

// doctorCheck is one line of the report. status is "ok", "warn" or "fail"; hint says what to do about a line that
// is not ok.
type doctorCheck struct {
	name   string
	status string
	detail string
	hint   string
}

// doctorEnv is what the checks look at. runDoctor fills it from this machine; the tests fill it with fakes.
type doctorEnv struct {
	goos     string
	stat     func(path string) (os.FileInfo, error)
	load     func() (*config.Config, error)
	lookPath func(file string) (string, error)
	tests    func(dir string) ([]string, error)
	devices  func(ctx context.Context, cfg *config.Config) ([]device.Device, error)
	readFile func(path string) ([]byte, error)                                // pubspec.yaml, .gitignore and CI files, relative to the project
	glob     func(pattern string) ([]string, error)                           // CI files
	chrome   func(ctx context.Context, cfgPath string) (webChromeInfo, error) // the web run's Chrome; nil skips the web checks
	getenv   func(string) string
}

// runDoctorChecks runs every check in order. The checks after probe.yaml still run when it is broken, using the
// defaults, so one run shows everything that is missing.
func runDoctorChecks(ctx context.Context, env doctorEnv, cfgPath string) []doctorCheck {
	path := cfgPath
	if path == "" {
		path = "probe.yaml"
	}
	cfg, cfgCheck := checkConfig(env, path)
	checks := []doctorCheck{cfgCheck, checkTests(env), checkFlutter(env, cfg)}
	checks = append(checks, checkPlatformTools(env, cfg)...)
	checks = append(checks, checkDevices(ctx, env, cfg))
	checks = append(checks, checkWeb(ctx, env, cfg)...)
	return append(checks, checkAnnotations(env)...)
}

// doctorFailures counts the checks that must be fixed before probe test can run.
func doctorFailures(checks []doctorCheck) int {
	n := 0
	for _, c := range checks {
		if c.status == "fail" {
			n++
		}
	}
	return n
}

func checkConfig(env doctorEnv, path string) (*config.Config, doctorCheck) {
	c := doctorCheck{name: "config"}
	if _, err := env.stat(path); err != nil {
		c.status, c.detail = "fail", path+" not found"
		c.hint = "run `probe init` in your Flutter project, or pass --config <file>"
		return nil, c
	}
	cfg, err := env.load()
	if err != nil {
		c.status, c.detail = "fail", fmt.Sprintf("%s does not parse: %v", path, err)
		c.hint = "fix the line the error names, or run `probe init` to start from a valid file"
		return nil, c
	}
	c.status, c.detail = "ok", fmt.Sprintf("%s is valid (platform: %s)", path, platformOf(cfg))
	return cfg, c
}

func checkTests(env doctorEnv) doctorCheck {
	c := doctorCheck{name: "tests"}
	files, err := env.tests("tests")
	if err != nil || len(files) == 0 {
		c.status, c.detail = "fail", "no .probe files under tests/"
		c.hint = "add test files under tests/, or run `probe init` for a sample project"
		return c
	}
	c.status, c.detail = "ok", fmt.Sprintf("%d test file(s) under tests/", len(files))
	return c
}

func checkFlutter(env doctorEnv, cfg *config.Config) doctorCheck {
	c := doctorCheck{name: "flutter"}
	bin := "flutter"
	if p, err := configTool(cfg, "flutter", false); err != nil {
		c.status, c.detail = "fail", err.Error()
		c.hint = "probe test refuses this tools.flutter; fix or remove it"
		return c
	} else if p != "" {
		bin = p
	}
	found, err := env.lookPath(bin)
	if err != nil {
		c.status, c.detail = "warn", bin+" not found"
		c.hint = "install the Flutter SDK and put it on PATH, or set tools.flutter in probe.yaml; flutter builds the app that probe tests"
		return c
	}
	c.status, c.detail = "ok", "found at "+found
	return c
}

// checkPlatformTools checks the tools for the platforms the project tests: adb for Android, xcrun for iOS.
func checkPlatformTools(env doctorEnv, cfg *config.Config) []doctorCheck {
	platform := platformOf(cfg)
	var checks []doctorCheck
	if platform == "android" || platform == "both" {
		bin := "adb"
		c := doctorCheck{name: "adb"}
		p, cerr := configTool(cfg, "adb", false)
		if p != "" {
			bin = p
		}
		if cerr != nil {
			c.status, c.detail = "fail", cerr.Error()
			c.hint = "probe test refuses this tools.adb; fix or remove it"
		} else if found, err := env.lookPath(bin); err != nil {
			c.status, c.detail = "warn", bin+" not found (needed for Android)"
			c.hint = "install Android platform-tools, or set tools.adb in probe.yaml"
		} else {
			c.status, c.detail = "ok", "found at "+found
		}
		checks = append(checks, c)
	}
	if platform == "ios" || platform == "both" {
		c := doctorCheck{name: "xcrun"}
		switch {
		case env.goos != "darwin":
			c.status, c.detail = "warn", "iOS testing needs macOS and Xcode (this machine runs "+env.goos+")"
			c.hint = "run iOS tests on a Mac, or set defaults.platform to android in probe.yaml"
		default:
			if found, err := env.lookPath("xcrun"); err != nil {
				c.status, c.detail = "warn", "xcrun not found (needed for iOS)"
				c.hint = "install Xcode and its command line tools: xcode-select --install"
			} else {
				c.status, c.detail = "ok", "found at "+found
			}
		}
		checks = append(checks, c)
	}
	return checks
}

func checkDevices(ctx context.Context, env doctorEnv, cfg *config.Config) doctorCheck {
	c := doctorCheck{name: "devices"}
	devs, err := env.devices(ctx, cfg)
	if err != nil {
		c.status, c.detail = "warn", "could not list devices: "+err.Error()
		c.hint = "fix the platform tool above, then run `probe device list`"
		return c
	}
	if len(devs) == 0 {
		c.status, c.detail = "warn", "no device or simulator is running"
		c.hint = "start an emulator (`emulator -avd <name>`) or a simulator (`xcrun simctl boot <udid>`), then run `probe device list`"
		return c
	}
	// Name the first few devices and count the rest, so a machine with many simulators still gets one short line.
	shown := make([]string, 0, 3)
	for _, d := range devs {
		if len(shown) == 3 {
			break
		}
		if d.Name != "" {
			shown = append(shown, d.Name)
		} else {
			shown = append(shown, d.ID)
		}
	}
	list := strings.Join(shown, ", ")
	if more := len(devs) - len(shown); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	c.status, c.detail = "ok", fmt.Sprintf("%d visible: %s", len(devs), list)
	return c
}

// platformOf is the platform the project tests. Without a probe.yaml it is the default, android.
func platformOf(cfg *config.Config) string {
	if cfg != nil && cfg.Defaults.Platform != "" {
		return cfg.Defaults.Platform
	}
	return "android"
}

// realDoctorEnv looks at this machine and the project in the working directory.
func realDoctorEnv(cmd *cobra.Command) doctorEnv {
	return doctorEnv{
		goos:     runtime.GOOS,
		stat:     os.Stat,
		load:     func() (*config.Config, error) { return loadConfig(cmd) },
		lookPath: exec.LookPath,
		tests:    func(dir string) ([]string, error) { return runner.CollectFiles([]string{dir}) },
		readFile: os.ReadFile,
		glob:     filepath.Glob,
		getenv:   os.Getenv,
		chrome:   realWebChrome,
		devices: func(ctx context.Context, cfg *config.Config) ([]device.Device, error) {
			// The same rule as probe test: a tools.* path from probe.yaml is run only when it passes it.
			paths, err := runToolPaths(cfg, "", "", false)
			if err != nil {
				return nil, err
			}
			if paths.ADB == "" {
				paths.ADB = "adb"
			}
			if paths.Flutter == "" {
				paths.Flutter = "flutter"
			}
			return device.NewManagerWithPaths(paths).List(ctx)
		},
	}
}

// errDoctorFailed means a required check failed. The report has already said what to fix.
var errDoctorFailed = errors.New("required doctor check failed")

// noDeviceError is what `probe test` returns when it needs a device and none is usable. A listing that failed points at
// the platform tools; an empty one points at starting a device. Both point at probe doctor, which checks them.
func noDeviceError(listErr error) error {
	if listErr != nil {
		return fmt.Errorf("no connected devices found: listing them failed: %w. Run 'probe doctor' to check the platform tools", listErr)
	}
	return errors.New("no connected devices found: start an emulator or simulator, then run 'probe doctor' to check what is missing")
}

func runDoctor(cmd *cobra.Command, _ []string) error {
	cfgPath, _ := cmd.Flags().GetString("config")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	format, _ := cmd.Flags().GetString("format")
	if format != "text" && format != "json" {
		return fmt.Errorf("unknown --format %q: use text or json", format)
	}
	checks := runDoctorChecks(ctx, realDoctorEnv(cmd), cfgPath)
	if update, ok := updateDoctorCheck(); ok {
		checks = append(checks, update)
	}
	if format == "json" {
		return printDoctorJSON(cmd, checks)
	}
	return printDoctorReport(cmd, checks)
}

// doctorReport is the JSON form of the doctor report. schema versions the shape for tools that read it.
type doctorReport struct {
	Schema string            `json:"schema"`
	OK     bool              `json:"ok"`
	Checks []doctorJSONCheck `json:"checks"`
}

// doctorJSONCheck is one check in the JSON report. fix says what to do about a check that is not ok.
type doctorJSONCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// printDoctorJSON writes the report as JSON. It returns errDoctorFailed when a required check failed, with the same exit
// status and silenced cobra error as the text report.
func printDoctorJSON(cmd *cobra.Command, checks []doctorCheck) error {
	report := doctorReport{Schema: "probe.doctor/1", OK: doctorFailures(checks) == 0}
	for _, c := range checks {
		report.Checks = append(report.Checks, doctorJSONCheck{Name: c.name, Status: c.status, Detail: c.detail, Fix: c.hint})
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return err
	}
	if !report.OK {
		cmd.SilenceErrors = true
		return errDoctorFailed
	}
	return nil
}

// printDoctorReport prints one line per check and returns errDoctorFailed when a required check failed. cmd's
// SilenceErrors is set only for that case, so cobra does not repeat the problem as "Error:", and a bad argument
// still gets its message.
func printDoctorReport(cmd *cobra.Command, checks []doctorCheck) error {
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, "probe doctor")
	warned := 0
	for _, c := range checks {
		line := fmt.Sprintf("%-10s %s", c.name, c.detail)
		switch c.status {
		case "ok":
			statusOK(w, "%s", line)
		case "warn":
			warned++
			statusWarn(w, "%s", line)
		default:
			statusFail(w, "%s", line)
		}
		if c.status != "ok" && c.hint != "" {
			statusInfo(w, "    fix: %s", c.hint)
		}
	}

	if failed := doctorFailures(checks); failed > 0 {
		fmt.Fprintf(w, "\n%d problem(s) to fix before probe test can run. Fix the lines marked ✗ and run probe doctor again.\n", failed)
		cmd.SilenceErrors = true
		return errDoctorFailed
	}
	if warned > 0 {
		fmt.Fprintf(w, "\nReady to run tests, with %d warning(s) above.\n", warned)
	} else {
		fmt.Fprintln(w, "\nReady to run tests.")
	}
	return nil
}
