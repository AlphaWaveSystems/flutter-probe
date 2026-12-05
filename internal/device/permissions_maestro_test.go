package device_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// FP-257: the name table against the permissions page of the Maestro docs (flow-control-and-logic/permissions). The two lists below are
// copied from the page's table: a Yes in the Android column, a Yes in the iOS column. A name the page marks No on a platform must be
// refused there with a message that says so, never "unknown permission".
var maestroAndroid = []string{"bluetooth", "calendar", "camera", "contacts", "location", "medialibrary", "microphone", "notifications", "phone", "sms", "storage"}
var maestroIOS = []string{"calendar", "camera", "contacts", "homekit", "location", "medialibrary", "microphone", "motion", "notifications", "photos", "reminders", "siri", "speech", "usertracking"}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestMaestroPermissionNamesAreAllKnown(t *testing.T) {
	for _, name := range device.MaestroPermissionNames {
		if !device.ValidPermissionName(name) {
			t.Errorf("%q is a Maestro permission and must be a known name", name)
		}
		// every name of the page is in the table of one platform or the other
		if !contains(maestroAndroid, name) && !contains(maestroIOS, name) && name != "health" {
			t.Errorf("%q is in MaestroPermissionNames but in neither column of the docs table", name)
		}
	}
}

func TestResolveAndroid_AgainstMaestroNames(t *testing.T) {
	for _, name := range device.MaestroPermissionNames {
		perms, act, err := device.ResolveAndroid(name, device.PermAllow)
		if contains(maestroAndroid, name) {
			if err != nil || len(perms) == 0 || act != device.PermAllow {
				t.Errorf("Android %q: perms %v act %q err %v, want some permissions", name, perms, act, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("Android %q is not available on Android per the docs, got %v", name, perms)
		} else if strings.Contains(err.Error(), "unknown permission") {
			t.Errorf("Android %q: %q must say which platform lacks it, not unknown permission", name, err)
		}
	}
}

func TestResolveIOSPermission_AgainstMaestroNames(t *testing.T) {
	// the Maestro iOS names simctl privacy has no service for
	noService := map[string]bool{"notifications": true, "homekit": true, "speech": true, "usertracking": true}
	for _, name := range device.MaestroPermissionNames {
		ops, err := device.ResolveIOSPermission(name, device.PermAllow)
		switch {
		case !contains(maestroIOS, name):
			if err == nil {
				t.Errorf("iOS %q is not available on iOS per the docs, got %v", name, ops)
			} else if strings.Contains(err.Error(), "unknown permission") {
				t.Errorf("iOS %q: %q must say which platform lacks it, not unknown permission", name, err)
			}
		case noService[name]:
			if err == nil {
				t.Errorf("iOS %q has no simctl service, got %v", name, ops)
			}
		default:
			if err != nil || len(ops) == 0 {
				t.Errorf("iOS %q: ops %v err %v, want a simctl call", name, ops, err)
			}
		}
	}
}

func TestResolveAndroid_RawIDsAndLevels(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		action device.PermAction
		want   []string
		act    device.PermAction
		errHas string
	}{
		{name: "raw id", in: "android.permission.READ_CONTACTS", action: device.PermAllow, want: []string{"android.permission.READ_CONTACTS"}, act: device.PermAllow},
		{name: "raw id keeps case", in: "android.permission.Camera", action: device.PermDeny, want: []string{"android.permission.Camera"}, act: device.PermDeny},
		{name: "custom id", in: "com.example.permission.SYNC", action: device.PermUnset, want: []string{"com.example.permission.SYNC"}, act: device.PermUnset},
		{name: "inuse", in: "location inuse", action: device.PermAllow, want: device.AndroidPermissions["location"], act: device.PermAllow},
		{name: "always adds background", in: "location always", action: device.PermAllow,
			want: append(append([]string{}, device.AndroidPermissions["location"]...), "android.permission.ACCESS_BACKGROUND_LOCATION"), act: device.PermAllow},
		{name: "never is a deny", in: "location never", action: device.PermAllow, want: device.AndroidPermissions["location"], act: device.PermDeny},
		{name: "spaces and case", in: "  Location   Always ", action: device.PermAllow,
			want: append(append([]string{}, device.AndroidPermissions["location"]...), "android.permission.ACCESS_BACKGROUND_LOCATION"), act: device.PermAllow},
		{name: "level on deny", in: "location always", action: device.PermDeny, errHas: "only applies to allow"},
		{name: "level on unset", in: "location never", action: device.PermUnset, errHas: "only applies to allow"},
		{name: "unknown level", in: "location sometimes", action: device.PermAllow, errHas: "no level"},
		{name: "photos limited", in: "photos limited", action: device.PermAllow, errHas: "iOS permission"},
		{name: "unknown", in: "teleport", action: device.PermAllow, errHas: "unknown permission"},
		{name: "empty", in: "", action: device.PermAllow, errHas: "empty"},
		{name: "health", in: "health", action: device.PermAllow, errHas: "cannot be set"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, act, err := device.ResolveAndroid(tt.in, tt.action)
			if tt.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errHas) {
					t.Fatalf("err = %v, want one containing %q", err, tt.errHas)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) || act != tt.act {
				t.Errorf("got %v %q, want %v %q", got, act, tt.want, tt.act)
			}
		})
	}
}

func TestResolveIOSPermission_ActionsAndLevels(t *testing.T) {
	op := func(verb, svc string) device.IOSPrivacyOp { return device.IOSPrivacyOp{Verb: verb, Service: svc} }
	tests := []struct {
		name   string
		in     string
		action device.PermAction
		want   []device.IOSPrivacyOp
		errHas string
	}{
		{name: "allow camera", in: "camera", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "camera")}},
		{name: "deny camera", in: "camera", action: device.PermDeny, want: []device.IOSPrivacyOp{op("revoke", "camera")}},
		{name: "unset camera", in: "camera", action: device.PermUnset, want: []device.IOSPrivacyOp{op("reset", "camera")}},
		{name: "allow location", in: "location", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "location")}},
		{name: "location inuse", in: "location inuse", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "location")}},
		{name: "location always", in: "location always", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "location"), op("grant", "location-always")}},
		{name: "location never", in: "location never", action: device.PermAllow, want: []device.IOSPrivacyOp{op("revoke", "location"), op("revoke", "location-always")}},
		{name: "deny location revokes both", in: "location", action: device.PermDeny, want: []device.IOSPrivacyOp{op("revoke", "location"), op("revoke", "location-always")}},
		{name: "unset location resets both", in: "location", action: device.PermUnset, want: []device.IOSPrivacyOp{op("reset", "location"), op("reset", "location-always")}},
		{name: "medialibrary", in: "medialibrary", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "media-library")}},
		{name: "motion", in: "motion", action: device.PermUnset, want: []device.IOSPrivacyOp{op("reset", "motion")}},
		{name: "reminders", in: "reminders", action: device.PermDeny, want: []device.IOSPrivacyOp{op("revoke", "reminders")}},
		{name: "siri", in: "siri", action: device.PermAllow, want: []device.IOSPrivacyOp{op("grant", "siri")}},
		{name: "photos limited", in: "photos limited", action: device.PermAllow, errHas: "limited"},
		{name: "level on unset", in: "location always", action: device.PermUnset, errHas: "only applies to allow"},
		{name: "android id", in: "android.permission.CAMERA", action: device.PermAllow, errHas: "Android permission id"},
		{name: "sms is android", in: "sms", action: device.PermAllow, errHas: "Android permission"},
		{name: "usertracking", in: "usertracking", action: device.PermAllow, errHas: "tracking"},
		{name: "notifications are not simctl", in: "notifications", action: device.PermAllow, errHas: "notifications"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := device.ResolveIOSPermission(tt.in, tt.action)
			if tt.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errHas) {
					t.Fatalf("err = %v, want one containing %q", err, tt.errHas)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIOSAllServicesAreSimctlServices(t *testing.T) {
	// the services `xcrun simctl privacy` lists on this Xcode (checked by hand with `simctl privacy` on Xcode 26)
	known := map[string]bool{"calendar": true, "contacts-limited": true, "contacts": true, "location": true, "location-always": true, "photos-add": true,
		"photos": true, "media-library": true, "microphone": true, "motion": true, "reminders": true, "siri": true, "camera": true}
	for _, s := range device.IOSAllServices() {
		if !known[s] {
			t.Errorf("%q is not a simctl privacy service", s)
		}
	}
}
