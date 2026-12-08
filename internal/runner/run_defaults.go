package runner

import (
	"fmt"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// RunSettingFlags are the command-line choices that win over probe.yaml for the three process-wide run settings. The zero value says "the
// file decides", which is what a Studio run uses.
type RunSettingFlags struct {
	MatchLoose    bool   // --match-loose
	MatchWhole    bool   // --match-whole
	CloseKeyboard bool   // --close-keyboard-before-action
	ScreenshotSrc string // --screenshot-source ("" = the file's value)
	// RedactShots is --redact-screenshots: the `take screenshot` step saves the picture with the ai.redact regions blacked out (FP-322).
	RedactShots bool
}

// ApplyRunSettings sets the text matching mode, the keyboard rule, the screenshot source and the redaction of `take screenshot` for a run from the file's defaults and the flags,
// the one place `probe test` and a Studio run both read them (FP-284). It sets each of them both ways, on and off: a Studio window runs many
// workspaces in one process, so a setting the next workspace's probe.yaml does not have must be back at its default and not left from the last
// workspace. An unknown screenshot source is an error and nothing is changed.
func ApplyRunSettings(d config.DefaultsConfig, f RunSettingFlags) error {
	src := f.ScreenshotSrc
	if src == "" {
		src = d.ScreenshotSource
	}
	if _, err := ParseShotSource(src); err != nil {
		return fmt.Errorf("screenshot source (--screenshot-source or defaults.screenshot_source): %w", err)
	}
	SetLooseMatching(f.MatchLoose || strings.EqualFold(d.Match, "loose"))
	SetWholeMatching(f.MatchWhole || strings.EqualFold(d.Match, "whole"))
	SetCloseKeyboardBeforeAction(f.CloseKeyboard || d.CloseKeyboard)
	SetRedactScreenshots(f.RedactShots)
	return SetScreenshotSource(src)
}
