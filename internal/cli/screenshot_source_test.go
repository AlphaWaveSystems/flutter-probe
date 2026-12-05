package cli

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-278: --screenshot-source wins over defaults.screenshot_source, an unknown value is refused, and the default is auto.
func TestApplyScreenshotSource(t *testing.T) {
	flag := testCmd.Flags().Lookup("screenshot-source")
	if flag == nil {
		t.Fatal("the test command has no --screenshot-source flag")
	}
	t.Cleanup(func() {
		_ = flag.Value.Set("")
		flag.Changed = false
		_ = runner.SetScreenshotSource("auto")
	})
	for _, c := range []struct {
		name, flag, file, want, errText string
	}{
		{name: "neither: auto", want: "auto"},
		{name: "the file", file: "device", want: "device"},
		{name: "the flag wins over the file", flag: "app", file: "device", want: "app"},
		{name: "the flag alone", flag: "device", want: "device"},
		{name: "a bad flag is refused", flag: "screen", errText: "use auto, device or app"},
		{name: "a bad file value is refused", file: "both", errText: "defaults.screenshot_source"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_ = runner.SetScreenshotSource("auto")
			if err := testCmd.Flags().Set("screenshot-source", c.flag); err != nil {
				t.Fatal(err)
			}
			cfg := &config.Config{}
			cfg.Defaults.ScreenshotSource = c.file
			err := applyScreenshotSource(testCmd, cfg)
			if c.errText != "" {
				if err == nil || !strings.Contains(err.Error(), c.errText) {
					t.Fatalf("err = %v; want it to contain %q", err, c.errText)
				}
				return
			}
			if err != nil || runner.ScreenshotSource() != c.want {
				t.Fatalf("source = %q, err %v; want %q", runner.ScreenshotSource(), err, c.want)
			}
		})
	}
}
