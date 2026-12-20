package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// simulatorPort decides which port the CLI dials for the app in an iOS simulator. configured is the port the run was given, explicit says that the person chose it
// (--port, --agent-port or agent.port in probe.yaml, with a value other than 0), and written is the port the app's agent wrote beside its token, or 0 when it wrote none, the
// file is no port or the file does not match its token file.
//
// The app's port is fixed when it is built: a Flutter app takes it from --dart-define=PROBE_PORT=<n>, and without that define its agent starts at 48686 and moves up when
// that is taken (several simulators share the Mac's loopback). So a flag cannot move an iOS app. A port the person chose that the app does not listen on is an error that
// says so; with the default port the run follows the app to the port it really took, and note says so.
func simulatorPort(configured int, explicit bool, written int) (port int, note string, err error) {
	if written == 0 || written == configured {
		return configured, "", nil
	}
	if explicit {
		return 0, "", fmt.Errorf("agent port %d was set, but the app in the simulator listens on %d: an iOS app takes its port when it is built, so it was built without --dart-define=PROBE_PORT=%d. Rebuild it with that define, or drop the port from the command line and probe.yaml", configured, written, configured)
	}
	return written, fmt.Sprintf("the app's agent listens on port %d, not %d (it moves up when the port is taken): connecting to %d", written, configured, written), nil
}

// simulatorDialHint is added to the error of a dial to an iOS device's agent when the device is a simulator, the port was chosen by the person and so the app may have
// been built without it. A physical iPhone is dialed through iproxy or its address, not by the app's own port, so it gets no hint.
func simulatorDialHint(physical, explicit bool, port int) string {
	if physical || !explicit {
		return ""
	}
	return fmt.Sprintf(" (the port is %d, which was set: an iOS app listens on the port it was built with, --dart-define=PROBE_PORT=<n>, else from 48686)", port)
}

// agentPortFromFlags is the agent port the flags give (--port, else --agent-port; 0 when neither does) and whether the person chose the port: a non-zero flag, or a
// non-zero agent.port in probe.yaml (configSet). A 0 is "not set", also when the flag was written (--agent-port 0), as everywhere else the port is read.
func agentPortFromFlags(cmd *cobra.Command, configSet bool) (port int, explicit bool) {
	port, _ = cmd.Flags().GetInt("port")
	if port == 0 {
		port, _ = cmd.Flags().GetInt("agent-port")
	}
	return port, port != 0 || configSet
}
