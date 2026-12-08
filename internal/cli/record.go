package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/netredact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/record"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/alphawavesystems/flutter-probe/internal/scriptgen"
	"github.com/spf13/cobra"
)

var recordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record gestures and interactions, then generate a .probe file",
	Long: `Record user interactions on a running Flutter app and generate a
ProbeScript (.probe) test file from them. Tap, type, swipe, and scroll
events are captured in real time via the ProbeAgent and translated to
natural-language test steps.`,
	Example: `  probe record --output tests/flow.probe
  probe record --device emulator-5554 --output tests/onboarding.probe
  probe record --port 9999 --token-timeout 60s`,
	RunE: runRecord,
}

func init() {
	f := recordCmd.Flags()
	f.StringP("output", "o", "tests/recorded.probe", "output .probe file path")
	f.String("device", "", "target device serial or UDID (default: first available)")
	f.Duration("timeout", 5*time.Minute, "maximum recording duration")
	f.Int("port", 0, "ProbeAgent WebSocket port (default: 48686)")
	f.Int("agent-port", 0, "alias for --port")
	f.Duration("token-timeout", 0, "max time to wait for agent auth token (default: 30s)")
	f.Bool("keep-pauses", false, "write the idle gaps between your actions as `wait N seconds` (default: a pause writes nothing, or `wait until \"X\" appears` before a tap on X); same as defaults.record_keep_pauses in probe.yaml")
	rootCmd.AddCommand(recordCmd)
}

// recordedEvent captures a single action during recording.
type recordedEvent struct {
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
	At     time.Time              `json:"at"`
}

// checkRecordAgent refuses an agent whose version does not match this CLI, and prints the version warning to w. probe
// record runs it before recording starts.
func checkRecordAgent(ctx context.Context, client probelink.ProbeClient, cliVersion string, w io.Writer) error {
	_, warning, err := probelink.CheckHandshakeVersion(ctx, client, cliVersion)
	if err != nil {
		return fmt.Errorf("agent handshake failed: %w", err)
	}
	if warning != "" {
		printAgentWarning(w, warning)
	}
	return nil
}

func runRecord(cmd *cobra.Command, args []string) error {
	ctx := context.Background()
	outFile, _ := cmd.Flags().GetString("output")
	deviceSerial, _ := cmd.Flags().GetString("device")
	timeout, _ := cmd.Flags().GetDuration("timeout")
	portFlag, _ := cmd.Flags().GetInt("port")
	if portFlag == 0 {
		portFlag, _ = cmd.Flags().GetInt("agent-port")
	}
	tokenTimeout, _ := cmd.Flags().GetDuration("token-timeout")

	// Load config (respects --config flag for platform-specific configs)
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}

	// Apply CLI overrides
	if portFlag != 0 {
		cfg.Agent.Port = portFlag
	}
	if tokenTimeout != 0 {
		cfg.Agent.TokenReadTimeout = tokenTimeout
	}

	// Connect to device
	dm := device.NewManager()
	platform := device.Platform(cfg.Defaults.Platform)
	if deviceSerial == "" {
		devices, err := dm.List(ctx)
		if err != nil || len(devices) == 0 {
			return fmt.Errorf("no connected devices — start an emulator first")
		}
		deviceSerial = devices[0].ID
		platform = devices[0].Platform
	} else {
		// Detect platform from device list
		devices, _ := dm.List(ctx)
		for _, d := range devices {
			if d.ID == deviceSerial {
				platform = d.Platform
				break
			}
		}
	}

	agentPort := cfg.Agent.Port
	dialOpts := probelink.DialOptions{
		Host:        "127.0.0.1",
		Port:        agentPort,
		DialTimeout: cfg.Agent.DialTimeout,
	}

	if platform == device.PlatformIOS {
		// iOS: simulators share host loopback — no port forwarding needed
		fmt.Println("  Waiting for ProbeAgent token (iOS)...")
		token, err := dm.ReadTokenIOS(ctx, deviceSerial, cfg.Agent.TokenReadTimeout)
		if err != nil {
			return fmt.Errorf("agent token: %w — is the app running with probe_agent?", err)
		}
		dialOpts.Token = token
	} else {
		// Android: forward port via ADB
		if err := dm.ForwardPort(ctx, deviceSerial, agentPort, cfg.Agent.AgentDevicePort()); err != nil {
			return fmt.Errorf("port forward: %w", err)
		}
		defer dm.RemoveForward(ctx, deviceSerial, agentPort) //nolint:errcheck

		fmt.Println("  Waiting for ProbeAgent token...")
		token, err := dm.ReadToken(ctx, deviceSerial, cfg.Agent.TokenReadTimeout)
		if err != nil {
			return fmt.Errorf("agent token: %w — is the app running with probe_agent?", err)
		}
		dialOpts.Token = token
	}

	client, err := probelink.DialWithOptions(ctx, dialOpts)
	if err != nil {
		return fmt.Errorf("connecting to agent: %w", err)
	}
	defer client.Close()

	// The obscured-field flag keeps a typed password out of a recording, and an agent built before it does not send
	// the flag. Refuse a mismatched agent before recording starts, as test does.
	if err := checkRecordAgent(ctx, client, cfg.CLIVersion, os.Stdout); err != nil {
		return err
	}

	var events []recordedEvent

	// Subscribe to recording notifications from the agent
	client.SetOnNotify(func(method string, params json.RawMessage) {
		if method == probelink.NotifyRecordedEvent {
			var p map[string]interface{}
			if err := json.Unmarshal(params, &p); err == nil {
				ev := recordedEvent{
					Method: method,
					Params: p,
					At:     time.Now(),
				}
				events = append(events, ev)
				printRecordedEvent(ev)
			}
		}
	})

	// Tell the agent to enter recording mode
	recCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	_, err = client.Call(recCtx, probelink.MethodStartRecording, nil)
	if err != nil {
		return fmt.Errorf("start recording: %w", err)
	}

	fmt.Printf("\n  \033[32m●\033[0m  Recording on %s — interact with your app\n", device.CleanOneLine(deviceSerial, 80))
	fmt.Println("  Press Ctrl+C or wait for timeout to stop and save.")

	// Wait for timeout or interrupt
	select {
	case <-recCtx.Done():
		// timeout
	case <-waitForInterrupt():
		// Ctrl+C
	}

	// Stop recording
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	_, _ = client.Call(ctx2, probelink.MethodStopRecording, nil)

	// Generate .probe file
	keepPauses, _ := cmd.Flags().GetBool("keep-pauses")
	probe := generateProbeScript(events, keepPausesFor(keepPauses, cfg))
	if err := os.MkdirAll(filepath.Dir(outFile), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(outFile, []byte(probe), 0644); err != nil {
		return err
	}

	statusOK(os.Stdout, "Recorded %d events → %s", len(events), outFile)
	return nil
}

// printRecordedEvent prints a real-time feedback line for a recorded event.
func printRecordedEvent(e recordedEvent) {
	params := scriptgen.Scrub(e.Params)
	action, _ := params["action"].(string)
	sel := scriptgen.Selector(params)

	switch action {
	case "tap":
		if sel == "the element" {
			statusWarn(os.Stdout, "tap not recorded: no selector could be written for it. Add the step by hand.")
			break
		}
		statusOK(os.Stdout, "tap %s", sel)
	case "type":
		sel = scriptgen.TypeTarget(params) // never the typed text
		if scriptgen.Obscured(params) {
			// The agent sends no value for an obscured field, so there is nothing to show or record for it.
			statusWarn(os.Stdout, "type into %s not recorded: the value of an obscured field is not saved. Add type \"${VAR}\" into it by hand.", sel)
			break
		}
		text, _ := params["text"].(string)
		if sel != "the element" && !strings.HasPrefix(sel, "the ") { // a widget type is not a lookup a type step names: the text goes to the focused field
			statusOK(os.Stdout, "type %q into %s", text, sel)
		} else {
			statusOK(os.Stdout, "type %q", text)
		}
	case "swipe":
		dir, _ := params["direction"].(string)
		statusOK(os.Stdout, "swipe %s", dir)
	case "long_press":
		if sel == "the element" {
			statusWarn(os.Stdout, "long press not recorded: no selector could be written for it. Add the step by hand.")
			break
		}
		statusOK(os.Stdout, "long press on %s", sel)
	default:
		statusOK(os.Stdout, "%s", action)
	}
}

// keepPausesFor says whether the recording writes the person's pauses as `wait N seconds`: the flag, or defaults.record_keep_pauses of probe.yaml.
// Off unless one of them is set (FP-318).
func keepPausesFor(flag bool, cfg *config.Config) bool {
	return flag || (cfg != nil && cfg.Defaults.RecordKeepPauses)
}

// generateProbeScript converts recorded events into a .probe file string. The steps are the engine's (internal/scriptgen), the same ones
// Studio's recorder writes; this adds the header, the test and the wait steps for long gaps.
func generateProbeScript(events []recordedEvent, keepPauses bool) string {
	var sb strings.Builder

	// Header comment
	sb.WriteString(fmt.Sprintf("# Recorded on %s\n\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString("test \"recorded flow\"\n")
	sb.WriteString("  open the app\n")

	for i, e := range events {
		// A long gap between actions is the person's pause: nothing is written for it by default, a wait for the element of a tap, or with
		// --keep-pauses the old `wait N seconds` (FP-318).
		if i > 0 {
			if wait := scriptgen.Pause(e.At.Sub(events[i-1].At), e.Params, keepPauses); wait != "" {
				sb.WriteString(wait + "\n")
			}
		}
		for _, line := range scriptgen.Lines(e.Params) {
			sb.WriteString(line + "\n")
		}
	}

	return sb.String()
}

// waitForInterrupt returns a channel that closes on SIGINT/SIGTERM.
func waitForInterrupt() <-chan struct{} {
	ch := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		signal.Stop(sig)
		close(ch)
	}()
	return ch
}

type stepRecording struct{ recorder *record.Recorder }

var _ runner.StepRecorder = (*stepRecording)(nil)

func recordingEvent(ev runner.StepEvent) record.Event {
	result := record.Event{File: ev.File, TestName: ev.TestName, Line: ev.Line, Description: ev.Description, Status: string(ev.Status), Duration: ev.Duration, Attempt: ev.Attempt, Depth: ev.Depth, At: ev.At}
	if ev.Error != nil {
		result.Error = ev.Error.Error()
	}
	if ev.Target != nil {
		result.Target = &record.Target{Verb: ev.Target.Verb, Text: ev.Target.Text, Lookup: ev.Target.Lookup}
	}
	return result
}

func (r *stepRecording) BeginStep(client probelink.ProbeClient, ev runner.StepEvent) error {
	return r.recorder.BeginStep(client, recordingEvent(ev))
}
func (r *stepRecording) EndStep(client probelink.ProbeClient, ev runner.StepEvent) error {
	return r.recorder.EndStep(client, recordingEvent(ev))
}

type deviceRecording struct {
	dir      string
	recorder *record.Recorder
}
type runRecording struct {
	base, runID string
	mu          sync.Mutex
	recorders   []deviceRecording
}

func newRunRecording(base string) *runRecording {
	return &runRecording{base: base, runID: time.Now().UTC().Format("20060102-150405")}
}

// NewDevice starts a recorder for one device whose platform and OS version are not known here.
func (r *runRecording) NewDevice(device string) runner.StepRecorder {
	return r.NewDeviceInfo(device, "", "")
}

// NewDeviceInfo starts a recorder for one device. platform and osVersion come from the run's metadata, the same values
// the report carries, so the manifest and the report agree.
func (r *runRecording) NewDeviceInfo(device, platform, osVersion string) runner.StepRecorder {
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := filepath.Join(r.base, r.runID, deviceSlug(device))
	recorder := record.NewRecorder(record.Options{Dir: dir, RunID: r.runID, Device: device, Platform: platform, OSVersion: osVersion, Screenshots: "every_step", CLIVersion: Version, Exchanges: netredact.ForRecorder()})
	r.recorders = append(r.recorders, deviceRecording{dir, recorder})
	return &stepRecording{recorder: recorder}
}

// compositeRecorder is the recorder factory for a composite run. Each device's recorder takes the platform and OS version
// the composite device list carries, as a single-device run takes them from its run metadata.
func (r *runRecording) compositeRecorder() func(runner.CompositeDevice) runner.StepRecorder {
	return func(d runner.CompositeDevice) runner.StepRecorder {
		return r.NewDeviceInfo(d.DeviceName, string(d.Platform), d.OSVersion)
	}
}

// Finish returns written device directories and advisory warnings, never a run error.
func (r *runRecording) Finish() (dirs, warnings []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[string]bool)
	for _, entry := range r.recorders {
		// Close records its write errors in Warnings as well.
		_ = entry.recorder.Close()
		warnings = append(warnings, entry.recorder.Warnings()...)
		if info, err := os.Stat(entry.dir); err == nil && info.IsDir() && !seen[entry.dir] {
			dirs = append(dirs, entry.dir)
			seen[entry.dir] = true
		}
	}
	r.recorders = nil
	return dirs, warnings
}

func (r *runRecording) printFinish(w io.Writer) {
	dirs, warnings := r.Finish()
	for _, dir := range dirs {
		fmt.Fprintf(w, "Recording written to %s\n", dir)
	}
	for _, warning := range warnings {
		fmt.Fprintf(w, "Recording warning: %s\n", warning)
	}
	if len(dirs) > 0 {
		fmt.Fprintln(w, "Recordings can contain screens and request or response bodies. They stay on this machine; keep them out of version control.")
	}
}

var deviceSlugSeparators = regexp.MustCompile(`[^a-z0-9]+`)

func deviceSlug(device string) string {
	slug := strings.Trim(deviceSlugSeparators.ReplaceAllString(strings.ToLower(device), "-"), "-")
	if slug == "" {
		return "device"
	}
	return slug
}
