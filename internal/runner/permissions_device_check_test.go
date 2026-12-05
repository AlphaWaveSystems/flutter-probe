package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// FP-257 acceptance on a device you created yourself. Skipped unless FP257_ANDROID_SERIAL (an emulator serial) and FP257_APP (an app id
// installed on it that declares the camera permission) are set; FP257_IOS_UDID with FP257_APP does the same on a simulator. The
// steps run through DeviceContext, the code `allow permission`, `deny permission` and `unset permission` use, and the result is read back
// from the device: `dumpsys package` on Android, the TCC database of the simulator on iOS.

func androidGrant(t *testing.T, serial, app, perm string) string {
	t.Helper()
	out, err := exec.Command("adb", "-s", serial, "shell", "dumpsys", "package", app).Output()
	if err != nil {
		t.Fatalf("dumpsys: %v", err)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, perm+": granted=") {
			return strings.TrimSpace(l)
		}
	}
	t.Fatalf("%s not in dumpsys of %s", perm, app)
	return ""
}

func TestPermissionStepsOnAnEmulator(t *testing.T) {
	serial, app := os.Getenv("FP257_ANDROID_SERIAL"), os.Getenv("FP257_APP")
	if serial == "" || app == "" {
		t.Skip("set FP257_ANDROID_SERIAL and FP257_APP to run on an emulator you created")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dc := &DeviceContext{Manager: device.NewManager(), Platform: device.PlatformAndroid, Serial: serial, AppID: app}
	const cam = "android.permission.CAMERA"
	steps := []struct {
		do   func() error
		want []string
		not  []string
	}{
		{func() error { return dc.AllowPermission(ctx, "camera") }, []string{"granted=true"}, nil},
		{func() error { return dc.DenyPermission(ctx, "camera") }, []string{"granted=false"}, nil},
		{func() error { return dc.AllowPermission(ctx, cam) }, []string{"granted=true"}, nil},
		{func() error {
			// what a denial in the system dialog leaves behind
			_ = exec.Command("adb", "-s", serial, "shell", "pm", "set-permission-flags", app, cam, "user-set", "user-fixed").Run()
			return dc.UnsetPermission(ctx, "camera")
		}, []string{"granted=false"}, []string{"USER_SET", "USER_FIXED"}},
	}
	for i, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		got := androidGrant(t, serial, app, cam)
		for _, w := range s.want {
			if !strings.Contains(got, w) {
				t.Errorf("step %d: %q lacks %q", i, got, w)
			}
		}
		for _, n := range s.not {
			if strings.Contains(got, n) {
				t.Errorf("step %d: %q still has %q", i, got, n)
			}
		}
	}
	if err := dc.AllowPermission(ctx, "android.permission.NOT_A_REAL_ONE"); err == nil {
		t.Error("a raw id the app never declared must fail the step")
	}
	if err := dc.AllowPermission(ctx, "photos"); err == nil || !strings.Contains(err.Error(), "iOS") {
		t.Errorf("photos on Android: err = %v, want a message that says it is iOS only", err)
	}
}

func TestPermissionStepsOnASimulator(t *testing.T) {
	udid, app := os.Getenv("FP257_IOS_UDID"), os.Getenv("FP257_APP")
	if udid == "" || app == "" {
		t.Skip("set FP257_IOS_UDID and FP257_APP to run on a simulator you created")
	}
	home, _ := os.UserHomeDir()
	tcc := home + "/Library/Developer/CoreSimulator/Devices/" + udid + "/data/Library/TCC/TCC.db"
	state := func(service string) string {
		out, err := exec.Command("sqlite3", "file:"+tcc+"?mode=ro", "select auth_value from access where client='"+app+"' and service='kTCCService"+service+"'").Output()
		if err != nil {
			t.Fatalf("sqlite3: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dc := &DeviceContext{Manager: device.NewManager(), Platform: device.PlatformIOS, Serial: udid, AppID: app}
	for _, s := range []struct {
		step    func() error
		service string
		want    string // "" = no row: the OS asks again
	}{
		{func() error { return dc.AllowPermission(ctx, "camera") }, "Camera", "2"},
		{func() error { return dc.DenyPermission(ctx, "camera") }, "Camera", "0"},
		{func() error { return dc.UnsetPermission(ctx, "camera") }, "Camera", ""},
		{func() error { return dc.AllowPermission(ctx, "medialibrary") }, "MediaLibrary", "2"},
		{func() error { return dc.UnsetPermission(ctx, "medialibrary") }, "MediaLibrary", ""},
	} {
		if err := s.step(); err != nil {
			t.Fatal(err)
		}
		if got := state(s.service); got != s.want {
			t.Errorf("%s = %q, want %q", s.service, got, s.want)
		}
	}
	if err := dc.AllowPermission(ctx, "photos limited"); err == nil {
		t.Error("photos limited must be refused on a simulator")
	}
}
