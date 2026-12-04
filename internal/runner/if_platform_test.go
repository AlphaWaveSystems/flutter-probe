package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// `if platform is android|ios` takes its branch from the connected device (FP-174).
func TestIfPlatformPicksTheBranch(t *testing.T) {
	const src = "test \"t\"\n  if platform is android\n    fail \"then\"\n  otherwise\n    fail \"else\"\n"
	for _, tc := range []struct {
		name string
		dc   *DeviceContext
		want string
	}{
		{"android device takes then", &DeviceContext{Platform: device.PlatformAndroid}, "then"},
		{"ios device takes otherwise", &DeviceContext{Platform: device.PlatformIOS}, "else"},
		{"no device is an error, not a silent branch", nil, "no connected device"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseFile(src)
			if err != nil {
				t.Fatal(err)
			}
			e := &Executor{vars: map[string]string{}, deviceCtx: tc.dc}
			err = e.dispatchStep(context.TODO(), nil, prog.Tests[0].Body[0])
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestIfPlatformWithoutOtherwiseSkips(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  if platform is ios\n    fail \"then\"\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{vars: map[string]string{}, deviceCtx: &DeviceContext{Platform: device.PlatformAndroid}}
	if err := e.dispatchStep(context.TODO(), nil, prog.Tests[0].Body[0]); err != nil {
		t.Fatalf("an unmatched platform with no otherwise must do nothing, got %v", err)
	}
}
