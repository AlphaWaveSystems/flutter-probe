package runner

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

func saveRunSettings(t *testing.T) {
	t.Helper()
	l, w, c, s := LooseMatching(), WholeMatching(), CloseKeyboardBeforeAction(), ScreenshotSource()
	t.Cleanup(func() {
		SetLooseMatching(l)
		SetWholeMatching(w)
		SetCloseKeyboardBeforeAction(c)
		_ = SetScreenshotSource(s)
	})
}

func TestApplyRunSettingsTable(t *testing.T) {
	saveRunSettings(t)
	for _, c := range []struct {
		name             string
		d                config.DefaultsConfig
		f                RunSettingFlags
		loose, whole, kb bool
		source           string
		errText          string
	}{
		{name: "nothing set", source: "auto"},
		{name: "the file: loose", d: config.DefaultsConfig{Match: "loose"}, loose: true, source: "auto"},
		{name: "the file: whole, any case", d: config.DefaultsConfig{Match: "Whole"}, whole: true, source: "auto"},
		{name: "the file: exact is the default mode", d: config.DefaultsConfig{Match: "exact"}, source: "auto"},
		{name: "a flag wins where the file says nothing", f: RunSettingFlags{MatchLoose: true, CloseKeyboard: true}, loose: true, kb: true, source: "auto"},
		{name: "the file's keyboard rule", d: config.DefaultsConfig{CloseKeyboard: true}, kb: true, source: "auto"},
		{name: "the flag's source wins over the file's", d: config.DefaultsConfig{ScreenshotSource: "device"}, f: RunSettingFlags{ScreenshotSrc: "app"}, source: "app"},
		{name: "the file's source", d: config.DefaultsConfig{ScreenshotSource: "Device"}, source: "device"},
		{name: "a bad source from the file", d: config.DefaultsConfig{ScreenshotSource: "both"}, errText: "defaults.screenshot_source"},
		{name: "a bad source from the flag", f: RunSettingFlags{ScreenshotSrc: "screen"}, errText: "use auto, device or app"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// start from the opposite of everything, so a setting that is not written is seen
			SetLooseMatching(!c.loose)
			SetWholeMatching(!c.whole)
			SetCloseKeyboardBeforeAction(!c.kb)
			_ = SetScreenshotSource("device")
			err := ApplyRunSettings(c.d, c.f)
			if c.errText != "" {
				if err == nil || !strings.Contains(err.Error(), c.errText) {
					t.Fatalf("err = %v; want %q", err, c.errText)
				}
				// the settings are still what the test put them at: the opposite of the case's, and "device"
				if LooseMatching() != !c.loose || WholeMatching() != !c.whole || CloseKeyboardBeforeAction() != !c.kb || ScreenshotSource() != "device" {
					t.Errorf("a refused call changed a setting: loose %v whole %v kb %v source %q", LooseMatching(), WholeMatching(), CloseKeyboardBeforeAction(), ScreenshotSource())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if LooseMatching() != c.loose || WholeMatching() != c.whole || CloseKeyboardBeforeAction() != c.kb || ScreenshotSource() != c.source {
				t.Errorf("got loose %v whole %v kb %v source %q; want %v %v %v %q", LooseMatching(), WholeMatching(), CloseKeyboardBeforeAction(), ScreenshotSource(), c.loose, c.whole, c.kb, c.source)
			}
		})
	}
}
