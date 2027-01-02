package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/ios"
)

// A simulator with two tokens is refused as such, and the physical-device fallback (the device log) is not tried for it.
func TestReadTokenIOSSurfacesAnAmbiguousSimulator(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const udid = "00000000-0000-0000-0000-000000000002"
	for _, name := range []string{"container-1", "container-2"} {
		dir := filepath.Join(home, "Library", "Developer", "CoreSimulator", "Devices", udid, "data", "Containers", "Data", "Application", name, "tmp", "probe")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "token"), []byte(name+"-0123456789abcdef"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{simctl: ios.New()}
	_, err := m.ReadTokenIOS(context.Background(), udid, 300*time.Millisecond)
	if !errors.Is(err, ios.ErrAmbiguousToken) {
		t.Fatalf("got %v", err)
	}
}

// The app on a simulator wrote no token: the error is about the simulator and does not name the physical-device log tool. An id simctl does not list is a
// physical device's, and its error still does (#424).
func TestReadTokenIOSNamesTheRightDevice(t *testing.T) {
	const sim, phone = "00000000-0000-0000-0000-000000000003", "00008030-001C2D3E4F50802E"
	t.Setenv("HOME", t.TempDir())
	bin := t.TempDir()
	script := `#!/bin/sh
[ "$1 $2" = "simctl list" ] && echo '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-6":[{"name":"iPhone","udid":"` + sim + `","state":"Booted","isAvailable":true}]}}' && exit 0
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "xcrun"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin) // no idevicesyslog here
	m := &Manager{simctl: ios.New()}

	_, err := m.ReadTokenIOS(context.Background(), sim, 100*time.Millisecond, "com.example.app")
	if err == nil {
		t.Fatal("want an error for the simulator")
	}
	if got := err.Error(); !strings.Contains(got, "may have crashed") || !strings.Contains(got, "xcrun simctl spawn "+sim+" log") || strings.Contains(got, "physical") || strings.Contains(got, "idevicesyslog") {
		t.Errorf("simulator: %v", err)
	}

	_, err = m.ReadTokenIOS(context.Background(), phone, 100*time.Millisecond, "com.example.app")
	if err == nil {
		t.Fatal("want an error for the phone")
	}
	if got := err.Error(); !strings.Contains(got, "idevicesyslog") || strings.Contains(got, "simctl") {
		t.Errorf("phone: %v", err)
	}
}

// A cancelled run says that it was cancelled, not that the token is missing.
func TestReadTokenIOSSaysItWasCancelled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := &Manager{simctl: ios.New()}
	_, err := m.ReadTokenIOS(ctx, "00000000-0000-0000-0000-000000000004", 100*time.Millisecond, "com.example.app")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}
