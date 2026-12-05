package mcp

import (
	"fmt"
	"sort"
	"strings"
)

// What a permission reset does and does not promise (FP-280). It used to print "reset (the OS asks again)" for every permission, but a
// reset only puts the permission back to "not asked yet": the app is asked the next time it requests the permission, and an app that
// does not declare it never requests it, so nothing will ever ask. Android reports whether the manifest declares it
// (`dumpsys package`); a simulator does not say, so the iOS note states the condition instead.

// declaredPermissions returns the permissions the "requested permissions:" block of `dumpsys package <app>` lists, and false when the
// output has no such block (a package that is not installed, or a format this does not know): then nothing is claimed either way.
func declaredPermissions(dump string) (map[string]bool, bool) {
	lines := strings.Split(dump, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "requested permissions:" {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " \t"))
		out := map[string]bool{}
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" {
				continue
			}
			if len(next)-len(strings.TrimLeft(next, " \t")) <= indent {
				break
			}
			// a line is "android.permission.CAMERA" or, on some versions, "android.permission.CAMERA: restricted=true"
			name, _, _ := strings.Cut(strings.TrimSpace(next), ":")
			out[strings.TrimSpace(name)] = true
		}
		return out, true
	}
	return nil, false
}

// androidResetNote is the text after a reset on Android: what it did, and, for the permissions the manifest does not declare, that
// nothing will ever ask. labels are the permissions as set_permissions reported them (CAMERA, or a full id); dump is the output of
// `dumpsys package <app>`, "" when it could not be read.
func androidResetNote(app string, labels []string, dump string) string {
	note := "Reset puts the permission back to \"not asked yet\": the app is asked the next time it requests it. Nothing prompts by itself."
	declared, known := declaredPermissions(dump)
	if !known {
		return note + " Whether " + app + " declares it was not checked; an app that never requests a permission is never asked."
	}
	var missing []string
	for _, l := range labels {
		full := l
		if !strings.Contains(l, ".") {
			full = "android.permission." + l
		}
		if !declared[full] {
			missing = append(missing, l)
		}
	}
	sort.Strings(missing)
	if len(missing) == 0 {
		return note
	}
	return note + fmt.Sprintf(" %s does not declare %s in its manifest, so it never requests it and the OS will not ask: the reset changed nothing for it.", app, strings.Join(missing, ", "))
}

// iosResetNote is the text after a reset on a simulator. simctl does not say whether the app uses the service.
func iosResetNote(app string) string {
	return "Reset puts the permission back to \"not asked yet\": iOS asks the next time " + app + " requests it, and never if it does not (simctl does not say whether it uses this service)."
}
