package device

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// hostPortAdb records every adb command line and answers `forward --list` and the forwards from its tables.
type hostPortAdb struct {
	mu      sync.Mutex
	calls   [][]string
	list    string
	busy    map[int]bool // host ports a forward is refused on ("Address already in use")
	failAll error
}

func (f *hostPortAdb) RunArgs(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "forward --list") {
		return []byte(f.list), nil
	}
	if f.failAll != nil {
		return nil, f.failAll
	}
	for i, a := range args {
		if a == "forward" && i+2 < len(args) && args[i+1] == "--no-rebind" {
			p, _ := strconv.Atoi(strings.TrimPrefix(args[i+2], "tcp:"))
			if f.busy[p] {
				return nil, errors.New("adb: error: cannot bind listener: Address already in use")
			}
		}
	}
	return nil, nil
}

func (f *hostPortAdb) commands() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

func freeExcept(busy ...int) func(int) bool {
	return func(p int) bool {
		for _, b := range busy {
			if b == p {
				return false
			}
		}
		return true
	}
}

func TestPickHostPort(t *testing.T) {
	tests := []struct {
		name    string
		base    int
		taken   map[int]bool
		free    func(int) bool
		want    int
		wantErr string
	}{
		{"the base is free", 48686, nil, freeExcept(), 48686, ""},
		{"the base is held", 48686, nil, freeExcept(48686), 48687, ""},
		{"several are held", 48686, nil, freeExcept(48686, 48687, 48688), 48689, ""},
		{"a port given to another lane is skipped", 48686, map[int]bool{48686: true}, freeExcept(), 48687, ""},
		{"held and taken mixed", 48686, map[int]bool{48687: true}, freeExcept(48686), 48688, ""},
		{"none free in the range", 48686, nil, func(int) bool { return false }, 0, "no free host port in 48686-48705"},
		{"the range ends at the highest port", 65530, nil, func(p int) bool { return false }, 0, "no free host port in 65530-65549"},
		{"the highest port is used", 65535, nil, freeExcept(), 65535, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PickHostPort(tc.base, tc.taken, tc.free)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want an error with %q, got %v", tc.wantErr, err)
				}
				if !strings.Contains(err.Error(), "--agent-port") {
					t.Errorf("the error does not say what to do: %v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("got %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestHostPortFreeSeesARealListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if HostPortFree(port) {
		t.Errorf("port %d has a listener and is called free", port)
	}
	ln.Close()
	if !HostPortFree(port) {
		t.Errorf("port %d was released and is called busy", port)
	}
	for _, bad := range []int{0, -1, 65536} {
		if HostPortFree(bad) {
			t.Errorf("%d is not a port and is called free", bad)
		}
	}
}

func TestOwnForwardPorts(t *testing.T) {
	list := strings.Join([]string{
		"emulator-5674 tcp:48686 tcp:48686",
		"emulator-5674 tcp:48690 tcp:48686",
		"emulator-5674 tcp:48691 tcp:9000",    // another device port
		"emulator-5554 tcp:48687 tcp:48686",   // another device's rule
		"emulator-5674 tcp:0 localabstract:x", // not a tcp target
		"emulator-5674 tcp:abc tcp:48686",     // not a number
		"emulator-5674 tcp:48688 tcp:48686 x", // not three fields
		"",
	}, "\n")
	got := ownForwardPorts(list, "emulator-5674", 48686)
	if len(got) != 2 || got[0] != 48686 || got[1] != 48690 {
		t.Errorf("got %v, want [48686 48690]", got)
	}
}

func TestClaimAndroidHostPort(t *testing.T) {
	ctx := context.Background()

	t.Run("a port the person set is not touched", func(t *testing.T) {
		f := &hostPortAdb{}
		p, err := ClaimAndroidHostPort(ctx, f, "emu", 48700, 48700, false, nil, freeExcept(48700))
		if err != nil || p != 48700 {
			t.Fatalf("%d %v", p, err)
		}
		if len(f.calls) != 0 {
			t.Errorf("adb was called for an explicit port: %v", f.commands())
		}
	})

	t.Run("the default is free: it is claimed without rebinding", func(t *testing.T) {
		f := &hostPortAdb{}
		p, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, freeExcept())
		if err != nil || p != 48686 {
			t.Fatalf("%d %v", p, err)
		}
		if !strings.Contains(strings.Join(f.commands(), "\n"), "-s emu forward --no-rebind tcp:48686 tcp:48686") {
			t.Errorf("not claimed with --no-rebind: %v", f.commands())
		}
	})

	t.Run("a simulator holds the default: the next free port is used and forwards to the agent's port", func(t *testing.T) {
		f := &hostPortAdb{}
		p, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, freeExcept(48686))
		if err != nil || p != 48687 {
			t.Fatalf("%d %v", p, err)
		}
		if !strings.Contains(strings.Join(f.commands(), "\n"), "forward --no-rebind tcp:48687 tcp:48686") {
			t.Errorf("host 48687 must lead to device 48686: %v", f.commands())
		}
	})

	t.Run("another forward took the port between the check and the claim: the next one is tried", func(t *testing.T) {
		f := &hostPortAdb{busy: map[int]bool{48687: true}}
		p, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, freeExcept(48686))
		if err != nil || p != 48688 {
			t.Fatalf("%d %v", p, err)
		}
	})

	t.Run("the lanes of one run get different ports", func(t *testing.T) {
		f := &hostPortAdb{}
		taken := map[int]bool{}
		var got []int
		for _, id := range []string{"emu-a", "emu-b", "emu-c"} {
			p, err := ClaimAndroidHostPort(ctx, f, id, 48686, 48686, true, taken, freeExcept(48686))
			if err != nil {
				t.Fatal(err)
			}
			taken[p] = true
			got = append(got, p)
		}
		if got[0] != 48687 || got[1] != 48688 || got[2] != 48689 {
			t.Errorf("got %v", got)
		}
	})

	t.Run("only this device's own earlier forwards are removed", func(t *testing.T) {
		f := &hostPortAdb{list: strings.Join([]string{
			"emu tcp:48688 tcp:48686",   // ours, left by a killed run, inside the range
			"emu tcp:50000 tcp:48686",   // ours, outside the range: left alone
			"other tcp:48689 tcp:48686", // another device's: never touched
			"emu tcp:48690 tcp:7777",    // ours but to another device port: left alone
		}, "\n")}
		if _, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, freeExcept(48686)); err != nil {
			t.Fatal(err)
		}
		cmds := strings.Join(f.commands(), "\n")
		if !strings.Contains(cmds, "-s emu forward --remove tcp:48688") {
			t.Errorf("the stale own forward was not removed: %v", f.commands())
		}
		for _, bad := range []string{"tcp:50000", "tcp:48689", "tcp:48690", "--remove-all"} {
			if strings.Contains(cmds, "--remove "+bad) || strings.Contains(cmds, "--remove-all") {
				t.Errorf("removed %s: %v", bad, f.commands())
			}
		}
	})

	t.Run("no free port: the error says what to do", func(t *testing.T) {
		f := &hostPortAdb{}
		_, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, func(int) bool { return false })
		if err == nil || !strings.Contains(err.Error(), "--agent-port") {
			t.Errorf("%v", err)
		}
	})

	t.Run("a failure that is not 'in use' stops at once and is not hidden", func(t *testing.T) {
		f := &hostPortAdb{failAll: errors.New("adb: device offline")}
		_, err := ClaimAndroidHostPort(ctx, f, "emu", 48686, 48686, true, nil, freeExcept())
		if err == nil || !strings.Contains(err.Error(), "device offline") {
			t.Errorf("%v", err)
		}
		n := 0
		for _, c := range f.commands() {
			if strings.Contains(c, "--no-rebind") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d claims were tried after a failure that is not 'in use'", n)
		}
	})
}
