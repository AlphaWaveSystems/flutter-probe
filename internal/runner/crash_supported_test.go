package runner

import (
	"context"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// CrashEvidenceSupported is the one rule about which device and app the engine collects crash evidence from, and both collectors use it: for every device it
// names as supported a collector with the opt-in on looks at the device, and for every one it does not, no collector makes a call. Studio's hint to turn
// evidence on is shown by the same function, so a hint is never shown for a device where turning evidence on would collect nothing.
func TestCrashEvidenceSupportedIsTheRuleBothCollectorsUse(t *testing.T) {
	dir := t.TempDir()
	csReport(t, dir, csBundle, csUDID, time.Now())
	android := func(mod func(*DeviceContext)) (*DeviceContext, func() int) {
		a := &ceAdb{date: "2026-11-15 19:31:12", pidof: []string{""}, exit: []string{ceSample(t, "exit-java.txt")}, buf: ceSample(t, "crashbuf-java.txt")}
		e := ceExecutor(a, true)
		mod(e.deviceCtx)
		return e.deviceCtx, func() int {
			e.collectCrashOnce(context.Background())
			return len(a.calls)
		}
	}
	ios := func(mod func(*DeviceContext)) (*DeviceContext, func() int) {
		h := &csHost{pids: []string{"-"}}
		e := csExecutor(h, dir, false)
		mod(e.deviceCtx)
		return e.deviceCtx, func() int {
			e.collectCrashOnce(context.Background())
			return len(h.calls)
		}
	}
	none := func(*DeviceContext) {}
	for _, tc := range []struct {
		name string
		make func(func(*DeviceContext)) (*DeviceContext, func() int)
		mod  func(*DeviceContext)
		want bool
	}{
		{"android", android, none, true},
		{"android, a physical phone", android, func(dc *DeviceContext) { dc.IsPhysical = true }, true},
		{"android, no app id", android, func(dc *DeviceContext) { dc.AppID = "" }, false},
		{"android, an app id that is not a package name", android, func(dc *DeviceContext) { dc.AppID = "not a package; rm -rf" }, false},
		{"android, a blank serial", android, func(dc *DeviceContext) { dc.Serial = " " }, false},
		{"ios simulator", ios, none, true},
		{"ios simulator, no app id", ios, func(dc *DeviceContext) { dc.AppID = "" }, false},
		{"ios simulator, a blank app id", ios, func(dc *DeviceContext) { dc.AppID = "  " }, false},
		{"ios, a physical device", ios, func(dc *DeviceContext) { dc.IsPhysical = true }, false},
		{"ios, a serial that is not a simulator's", ios, func(dc *DeviceContext) { dc.Serial = "booted" }, false},
		{"ios, a WiFi address as the serial", ios, func(dc *DeviceContext) { dc.Serial = "192.168.1.20:48686" }, false},
		{"a platform that is neither", ios, func(dc *DeviceContext) { dc.Platform = device.Platform("web") }, false},
	} {
		dc, collect := tc.make(tc.mod)
		if got := CrashEvidenceSupported(dc); got != tc.want {
			t.Errorf("%s: CrashEvidenceSupported = %v, want %v", tc.name, got, tc.want)
		}
		if calls := collect(); (calls > 0) != tc.want {
			t.Errorf("%s: the collector made %d calls, want some = %v", tc.name, calls, tc.want)
		}
	}
	if CrashEvidenceSupported(nil) {
		t.Error("no device context is supported")
	}
}
