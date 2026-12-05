package device

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// PermAction is what a permission step does: allow (grant), deny (revoke) or unset (back to "not asked yet", so the OS prompts again).
type PermAction string

const (
	PermAllow PermAction = "allow"
	PermDeny  PermAction = "deny"
	PermUnset PermAction = "unset"
)

// AndroidPermissions maps human-readable names to Android manifest permission strings.
var AndroidPermissions = map[string][]string{
	"notifications": {"android.permission.POST_NOTIFICATIONS"},
	"camera":        {"android.permission.CAMERA"},
	"location":      {"android.permission.ACCESS_FINE_LOCATION", "android.permission.ACCESS_COARSE_LOCATION"},
	"microphone":    {"android.permission.RECORD_AUDIO"},
	"storage":       {"android.permission.READ_EXTERNAL_STORAGE", "android.permission.WRITE_EXTERNAL_STORAGE", "android.permission.READ_MEDIA_IMAGES", "android.permission.READ_MEDIA_VIDEO"},
	"medialibrary":  {"android.permission.READ_MEDIA_AUDIO", "android.permission.READ_MEDIA_IMAGES", "android.permission.READ_MEDIA_VIDEO"},
	"contacts":      {"android.permission.READ_CONTACTS", "android.permission.WRITE_CONTACTS"},
	"phone":         {"android.permission.READ_PHONE_STATE", "android.permission.CALL_PHONE"},
	"calendar":      {"android.permission.READ_CALENDAR", "android.permission.WRITE_CALENDAR"},
	"sms":           {"android.permission.READ_SMS", "android.permission.SEND_SMS"},
	"bluetooth":     {"android.permission.BLUETOOTH_CONNECT", "android.permission.BLUETOOTH_SCAN"},
}

// androidBackgroundLocation is the extra permission behind `location always` on Android.
const androidBackgroundLocation = "android.permission.ACCESS_BACKGROUND_LOCATION"

// IOSPrivacyServices maps human-readable names to simctl privacy service names.
// NOTE: "notifications" is intentionally excluded — xcrun simctl privacy does
// not support granting notification permission (it requires the native
// UNUserNotificationCenter prompt). Apps should check
// bool.fromEnvironment('PROBE_AGENT') and skip the notification request when
// running under FlutterProbe.
var IOSPrivacyServices = map[string]string{
	"camera":       "camera",
	"location":     "location",
	"microphone":   "microphone",
	"photos":       "photos",
	"contacts":     "contacts-limited",
	"calendar":     "calendar",
	"medialibrary": "media-library",
	"motion":       "motion",
	"reminders":    "reminders",
	"siri":         "siri",
}

// MaestroPermissionNames is every permission name the Maestro permissions page lists (docs.maestro.dev, flow-control-and-logic/permissions),
// checked by a test against the two tables above: each one either resolves or is refused with a message that says which platform lacks it.
var MaestroPermissionNames = []string{
	"bluetooth", "calendar", "camera", "contacts", "health", "homekit", "location", "medialibrary", "microphone", "motion",
	"notifications", "phone", "photos", "reminders", "siri", "sms", "speech", "storage", "usertracking",
}

// unsupportedOnAndroid and unsupportedOnIOS say why a Maestro permission name has no setting on that platform.
var unsupportedOnAndroid = map[string]string{
	"photos":       `"photos" is an iOS permission; on Android use "storage" or "medialibrary"`,
	"motion":       `"motion" is an iOS permission (Android grants motion sensors without a prompt)`,
	"reminders":    `"reminders" is an iOS permission`,
	"siri":         `"siri" is an iOS permission`,
	"homekit":      `"homekit" is an iOS permission`,
	"speech":       `"speech" is an iOS permission (speech recognition)`,
	"usertracking": `"usertracking" is an iOS permission (App Tracking Transparency)`,
	"health":       `"health" cannot be set from outside the app on Android or iOS`,
}

var unsupportedOnIOS = map[string]string{
	"bluetooth":    `"bluetooth" is an Android permission; simctl has no Bluetooth service`,
	"phone":        `"phone" is an Android permission`,
	"sms":          `"sms" is an Android permission`,
	"storage":      `"storage" is an Android permission; on iOS use "photos" or "medialibrary"`,
	"speech":       `simctl privacy has no speech-recognition service; the alert can be answered with a system dialog step (tap "Allow")`,
	"homekit":      `simctl privacy has no HomeKit service`,
	"usertracking": `simctl privacy has no tracking service; answer the App Tracking Transparency alert with a system dialog step (tap "Allow" or dismiss system dialog)`,
	"health":       `"health" cannot be set from outside the app on Android or iOS`,
}

// rawAndroidID matches a full Android permission id such as android.permission.CAMERA or a custom com.example.permission.FOO.
var rawAndroidID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

// IsAndroidPermissionID reports whether name is a full Android permission id (it has a dot) rather than a short name.
func IsAndroidPermissionID(name string) bool {
	return rawAndroidID.MatchString(name)
}

// SplitPermissionName splits a step's name into the permission and its level: "location always" is ("location", "always"), "camera" is
// ("camera", ""). The name is trimmed, lower-cased (except a raw Android id, whose case matters) and its spaces folded.
func SplitPermissionName(name string) (base, level string) {
	name = strings.TrimSpace(name)
	if IsAndroidPermissionID(name) {
		return name, ""
	}
	f := strings.Fields(strings.ToLower(name))
	switch len(f) {
	case 0:
		return "", ""
	case 1:
		return f[0], ""
	default:
		return f[0], strings.Join(f[1:], " ")
	}
}

// permissionLevels are the levels a name can carry, per permission.
var permissionLevels = map[string]map[string]bool{
	"location": {"always": true, "inuse": true, "never": true},
	"photos":   {"limited": true},
}

// effective applies the level to the action: "location never" is a deny, whatever step names it. A level only makes sense on allow, so
// deny and unset refuse one rather than guess which of the two services it means.
func effective(base, level string, action PermAction) (PermAction, error) {
	if level == "" {
		return action, nil
	}
	if !permissionLevels[base][level] {
		return "", fmt.Errorf("unknown permission %q: %q has no level %q (levels: location always|inuse|never, photos limited)", base+" "+level, base, level)
	}
	if action != PermAllow {
		return "", fmt.Errorf("%q: a level (always, inuse, never, limited) only applies to allow permission; use %q to %s it", base+" "+level, base, action)
	}
	if level == "never" {
		return PermDeny, nil
	}
	return action, nil
}

// ResolveAndroidPermissions returns the Android permission strings for a human-readable name or a raw Android permission id.
func ResolveAndroidPermissions(name string) ([]string, error) {
	perms, _, err := ResolveAndroid(name, PermAllow)
	return perms, err
}

// ResolveAndroid returns the permission strings a step touches and the action to apply to them (a level can turn an allow into a deny:
// `location never`). A raw id such as android.permission.CAMERA, or a custom one, passes through as it is.
func ResolveAndroid(name string, action PermAction) ([]string, PermAction, error) {
	base, level := SplitPermissionName(name)
	if base == "" {
		return nil, "", fmt.Errorf("permission name is empty")
	}
	if IsAndroidPermissionID(base) {
		return []string{base}, action, nil
	}
	if why, ok := unsupportedOnAndroid[base]; ok {
		return nil, "", fmt.Errorf("%s", why)
	}
	perms, ok := AndroidPermissions[base]
	if !ok {
		return nil, "", fmt.Errorf("unknown permission %q — available on Android: %s, or a full id such as android.permission.CAMERA", base, strings.Join(androidNames(), ", "))
	}
	act, err := effective(base, level, action)
	if err != nil {
		return nil, "", err
	}
	if base == "photos" {
		return nil, "", fmt.Errorf("%s", unsupportedOnAndroid["photos"])
	}
	out := append([]string(nil), perms...)
	if base == "location" && level == "always" {
		// always adds the background permission (deny and unset leave it alone: an app that never declared it would only get an error)
		out = append(out, androidBackgroundLocation)
	}
	return out, act, nil
}

func androidNames() []string {
	names := make([]string, 0, len(AndroidPermissions))
	for n := range AndroidPermissions {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func iosNames() []string {
	names := make([]string, 0, len(IOSPrivacyServices))
	for n := range IOSPrivacyServices {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ErrIOSNotificationsUnsupported is returned by ResolveIOSService for the iOS
// "notifications" permission: `xcrun simctl privacy` has no notifications
// service, so it cannot be granted by name. FlutterProbe answers the system
// alert through its iOS system-dialog driver instead (DeviceContext.AllowPermission,
// `--grant notifications`); callers of ResolveIOSService must route
// "notifications" there first.
var ErrIOSNotificationsUnsupported = fmt.Errorf(
	"iOS cannot grant \"notifications\" through simctl; probe answers the system alert via its iOS driver (`allow permission \"notifications\"` or `--grant notifications`, needs Xcode)")

// ResolveIOSService returns the simctl privacy service for a human-readable name.
func ResolveIOSService(name string) (string, error) {
	if name == "notifications" {
		return "", ErrIOSNotificationsUnsupported
	}
	if why, ok := unsupportedOnIOS[name]; ok {
		return "", fmt.Errorf("%s", why)
	}
	svc, ok := IOSPrivacyServices[name]
	if !ok {
		return "", fmt.Errorf("unknown permission %q — available on iOS: %s", name, strings.Join(iosNames(), ", "))
	}
	return svc, nil
}

// IOSPrivacyOp is one `xcrun simctl privacy <udid> <Verb> <Service> <bundle>` call.
type IOSPrivacyOp struct {
	Verb    string // grant, revoke or reset
	Service string
}

// ResolveIOSPermission returns the simctl calls a step makes on a simulator. `location` is the in-use level, `location always` adds
// the always service, and `location never` (or deny) revokes both. `photos limited` has no simctl service and is refused. The
// notifications permission is not here: simctl has no such service (ErrIOSNotificationsUnsupported), the caller answers the alert.
func ResolveIOSPermission(name string, action PermAction) ([]IOSPrivacyOp, error) {
	base, level := SplitPermissionName(name)
	if base == "" {
		return nil, fmt.Errorf("permission name is empty")
	}
	if IsAndroidPermissionID(base) {
		return nil, fmt.Errorf("%q is an Android permission id; iOS has no such permission", base)
	}
	act, err := effective(base, level, action)
	if err != nil {
		return nil, err
	}
	if base == "photos" && level == "limited" {
		return nil, fmt.Errorf(`"photos limited" cannot be set on iOS: simctl privacy only grants full photo access ("photos") or add-only access; limited access is chosen in the system picker`)
	}
	svc, err := ResolveIOSService(base)
	if err != nil {
		return nil, err
	}
	verb := map[PermAction]string{PermAllow: "grant", PermDeny: "revoke", PermUnset: "reset"}[act]
	ops := []IOSPrivacyOp{{Verb: verb, Service: svc}}
	if base == "location" {
		switch {
		case level == "always":
			ops = append(ops, IOSPrivacyOp{Verb: "grant", Service: "location-always"})
		case act != PermAllow:
			ops = append(ops, IOSPrivacyOp{Verb: verb, Service: "location-always"})
		}
	}
	return ops, nil
}

// IOSAllServices is every simctl service `grant all permissions` grants on a simulator, in a stable order.
func IOSAllServices() []string {
	svcs := make([]string, 0, len(IOSPrivacyServices)+1)
	for _, s := range IOSPrivacyServices {
		svcs = append(svcs, s)
	}
	svcs = append(svcs, "location-always")
	sort.Strings(svcs)
	return svcs
}

// ValidPermissionName reports whether name is a permission FlutterProbe knows
// on at least one platform, so a typo in --grant fails before any device work.
func ValidPermissionName(name string) bool {
	if t := strings.TrimSpace(name); !IsAndroidPermissionID(t) && t != strings.ToLower(t) {
		return false // names are lower case; a raw Android id keeps its case
	}
	base, level := SplitPermissionName(name)
	if IsAndroidPermissionID(base) {
		return true
	}
	if level != "" && !permissionLevels[base][level] {
		return false
	}
	if _, ok := AndroidPermissions[base]; ok {
		return true
	}
	if _, ok := IOSPrivacyServices[base]; ok {
		return true
	}
	if _, ok := unsupportedOnAndroid[base]; ok {
		return true
	}
	if _, ok := unsupportedOnIOS[base]; ok {
		return true
	}
	return base == "notifications"
}
