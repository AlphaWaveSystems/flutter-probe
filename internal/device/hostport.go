package device

// The host port of the agent connection (FP-281).
//
// Every iOS simulator shares the Mac's loopback with every other simulator and with every adb forward, so "the agent port" is a host resource that two devices (and two
// sessions) can fight for. Two parts keep them apart without a manual port:
//
//   - Android: the CLI chooses the host side of the adb forward. When agent.port is left at its default, ResolveAndroidHostPort takes the first free host port from the
//     default upwards (and gives back an own stale forward of the same device first), instead of failing with "Address already in use" because a simulator holds 48686.
//   - iOS simulator: the app picks its own port (the agent moves to the next free one when its port is taken) and writes it next to its token; ReadSimulatorPort reads it
//     (see internal/ios) so the CLI dials the port of ITS simulator. Nothing here is needed for that: the helpers below only serve the Android side and the parallel lanes.
//
// An explicit agent.port, --agent-port or --port is never changed: a port the person chose that is busy is an error that names the holder.

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// HostPortRange is how many host ports from the default are tried before giving up.
const HostPortRange = 20

// HostPortFree reports whether nothing listens on 127.0.0.1:port (and not on [::1]:port either: adb forward binds both on some hosts). An address family the host does not
// have is not a reason to call the port busy.
func HostPortFree(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	for _, addr := range []string{"127.0.0.1", "::1"} {
		ln, err := net.Listen("tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
		if err != nil {
			if isAddrInUse(err) {
				return false
			}
			continue // no such family on this host: say nothing about it
		}
		_ = ln.Close()
	}
	return true
}

func isAddrInUse(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "address already in use")
}

// PickHostPort returns the first port in [base, base+HostPortRange) that free reports free and that is not in taken (the ports already given to other lanes of this run).
// The error names the range, so the person knows what to free or which port to pass.
func PickHostPort(base int, taken map[int]bool, free func(int) bool) (int, error) {
	for p := base; p < base+HostPortRange && p <= 65535; p++ {
		if taken[p] || !free(p) {
			continue
		}
		return p, nil
	}
	return 0, fmt.Errorf("no free host port in %d-%d for the agent: stop what holds them (lsof -nP -iTCP:%d -sTCP:LISTEN) or pass --agent-port <free port>", base, base+HostPortRange-1, base)
}

// ownForwardPorts returns the host ports of the adb forwards of serial that lead to devicePort, in the text of `adb forward --list` ("<serial> tcp:<host> tcp:<device>").
// Only this device's own rules are listed, so another device's forward (or another session's) is never touched.
func ownForwardPorts(list, serial string, devicePort int) []int {
	var ports []int
	want := "tcp:" + strconv.Itoa(devicePort)
	for _, line := range strings.Split(list, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != serial || f[2] != want || !strings.HasPrefix(f[1], "tcp:") {
			continue
		}
		p, err := strconv.Atoi(strings.TrimPrefix(f[1], "tcp:"))
		if err == nil && p > 0 && p <= 65535 {
			ports = append(ports, p)
		}
	}
	return ports
}

// ClaimAndroidHostPort chooses and creates the adb forward from a free host port to devicePort on serial, and returns the host port. With auto false (the person set a
// port) it returns base unchanged and creates nothing: the caller forwards it as before. With auto true it first removes this device's own earlier forwards to devicePort
// in [base, base+HostPortRange) (a run that was killed leaves one behind; they are this device's, and nothing else is removed), then walks the range for a port that nothing
// holds and that is not in taken, and forwards it with --no-rebind: a port that another session took in between is refused by adb, never rebound over the other forward,
// and the next one is tried.
func ClaimAndroidHostPort(ctx context.Context, runner AdbRunner, serial string, base, devicePort int, auto bool, taken map[int]bool, free func(int) bool) (int, error) {
	if !auto {
		return base, nil
	}
	if out, err := runner.RunArgs(ctx, "-s", serial, "forward", "--list"); err == nil {
		for _, p := range ownForwardPorts(string(out), serial, devicePort) {
			if p >= base && p < base+HostPortRange && !taken[p] {
				_, _ = runner.RunArgs(ctx, "-s", serial, "forward", "--remove", "tcp:"+strconv.Itoa(p))
			}
		}
	}
	tried := map[int]bool{}
	for k := range taken {
		tried[k] = true
	}
	for {
		p, err := PickHostPort(base, tried, free)
		if err != nil {
			return 0, err
		}
		tried[p] = true
		_, err = runner.RunArgs(ctx, "-s", serial, "forward", "--no-rebind", "tcp:"+strconv.Itoa(p), "tcp:"+strconv.Itoa(devicePort))
		if err == nil {
			return p, nil
		}
		if isAddrInUse(err) {
			continue // another forward took it between the check and the claim
		}
		return 0, fmt.Errorf("adb forward tcp:%d to the device: %w", p, err)
	}
}

// ClaimAndroidHostPort is the package function with the real adb and the real port check.
func (m *Manager) ClaimAndroidHostPort(ctx context.Context, serial string, base, devicePort int, auto bool, taken map[int]bool) (int, error) {
	return ClaimAndroidHostPort(ctx, m.adb, serial, base, devicePort, auto, taken, HostPortFree)
}
