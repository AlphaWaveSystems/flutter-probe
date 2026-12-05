package parser

import (
	"strings"
	"testing"
)

// FP-255: set font scale, and the Maestro spellings set dark mode, set orientation and see dark mode / see light mode.

func parseDeviceStateBody(t *testing.T, line string) []Step {
	t.Helper()
	l := NewLexer("test \"t\"\n  " + line + "\n")
	toks, err := l.Tokenize()
	if err != nil {
		t.Fatalf("lex %q: %v", line, err)
	}
	prog, err := NewParser(toks).Parse()
	if err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return prog.Tests[0].Body
}

func parseDeviceStateErr(line string) error {
	toks, err := NewLexer("test \"t\"\n  " + line + "\n").Tokenize()
	if err != nil {
		return err
	}
	_, err = NewParser(toks).Parse()
	return err
}

func TestParser_SetFontScale(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{`set font scale 1.3`, "1.3"},
		{`set font scale 2`, "2"},
		{`set font scale to 0.85`, "0.85"},
		{`set font scale "1.5"`, "1.5"},
		{`set font scale accessibility-large`, "accessibility-large"},
		{`set font scale to "extra-small"`, "extra-small"},
	}
	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			body := parseDeviceStateBody(t, tc.line)
			if len(body) != 1 {
				t.Fatalf("got %d steps, want 1", len(body))
			}
			a, ok := body[0].(ActionStep)
			if !ok || a.Verb != VerbSetFontScale || a.Name != tc.want {
				t.Fatalf("got %#v, want set_font_scale %q", body[0], tc.want)
			}
		})
	}
}

func TestParser_SetFontScaleErrors(t *testing.T) {
	for _, tc := range []struct{ line, wantErr string }{
		{`set font scale`, "after set font scale"},
		{`set font scale 1.3 extra`, ""},
	} {
		t.Run(tc.line, func(t *testing.T) {
			err := parseDeviceStateErr(tc.line)
			if err == nil {
				t.Fatalf("%q parsed; want an error", tc.line)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestParser_SetDarkModeIsSetAppearance(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`set dark mode on`, "dark"},
		{`set dark mode off`, "light"},
		{`set dark mode to on`, "dark"},
		{`set dark mode "off"`, "light"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			a, ok := parseDeviceStateBody(t, tc.line)[0].(ActionStep)
			if !ok || a.Verb != VerbSetAppearance || a.Name != tc.want {
				t.Fatalf("got %#v, want set_appearance %q", a, tc.want)
			}
		})
	}
	for _, line := range []string{`set dark mode`, `set dark mode maybe`, `set dark mode "dark"`} {
		if err := parseDeviceStateErr(line); err == nil || !strings.Contains(err.Error(), "on or off after set dark mode") {
			t.Errorf("%q: error = %v, want 'on or off after set dark mode'", line, err)
		}
	}
}

func TestParser_SetOrientationIsRotate(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`set orientation landscape`, "landscape"},
		{`set orientation to portrait`, "portrait"},
		{`set orientation "Reverse-Portrait"`, "reverse-portrait"},
		{`set orientation reverse-landscape`, "reverse-landscape"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			a, ok := parseDeviceStateBody(t, tc.line)[0].(ActionStep)
			if !ok || a.Verb != VerbRotate || a.Name != tc.want {
				t.Fatalf("got %#v, want rotate %q", a, tc.want)
			}
		})
	}
	if err := parseDeviceStateErr(`set orientation`); err == nil || !strings.Contains(err.Error(), "after set orientation") {
		t.Errorf("a bare set orientation: error = %v", err)
	}
}

func TestParser_SeeDarkAndLightMode(t *testing.T) {
	for _, tc := range []struct {
		line     string
		mode     string
		negated  bool
		optional bool
	}{
		{`see dark mode`, "dark", false, false},
		{`see light mode`, "light", false, false},
		{`don't see dark mode`, "dark", true, false},
		{`see light mode optional`, "light", false, true},
	} {
		t.Run(tc.line, func(t *testing.T) {
			a, ok := parseDeviceStateBody(t, tc.line)[0].(AssertStep)
			if !ok || a.Appearance != tc.mode || a.Negated != tc.negated || a.Optional != tc.optional {
				t.Fatalf("got %#v", a)
			}
		})
	}
	// A quoted text keeps meaning a text on screen.
	a, ok := parseDeviceStateBody(t, `see "dark mode"`)[0].(AssertStep)
	if !ok || a.Appearance != "" || a.Sel.Text != "dark mode" {
		t.Errorf(`see "dark mode" = %#v, want a text selector`, a)
	}
}
