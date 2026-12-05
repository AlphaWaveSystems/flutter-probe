package runner

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// FP-178: launch arguments, a second app target and the keychain-only reset.

// appIDPattern is what a bundle id or package name looks like (the same rule probe.yaml's project.app is held to).
var appIDPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]*$`)

// androidExtraKey is the key of an Android intent extra: a letter or underscore, then letters, digits, "_" and ".".
var androidExtraKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// ValidAppID reports whether id can name an app: a letter, then letters, digits, "_" and ".".
func ValidAppID(id string) bool { return appIDPattern.MatchString(id) }

// ValidateLaunchArgs refuses a launch argument that is empty or holds a control character (a newline would end the line of a command).
func ValidateLaunchArgs(args []string) error {
	for i, a := range args {
		if a == "" {
			return fmt.Errorf("launch argument %d is empty", i+1)
		}
		if strings.IndexFunc(a, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return fmt.Errorf("launch argument %d holds a control character", i+1)
		}
	}
	return nil
}

// androidLaunchExtras turns launch arguments into `am start` intent extras: "key=value" is a string extra (--es key value) and a bare "key" is a
// true boolean extra (--ez key true). An argument whose key is not a valid extra key is returned in skipped, and not passed.
func androidLaunchExtras(args []string) (extras []string, skipped []string) {
	for _, a := range args {
		key, val, hasVal := strings.Cut(a, "=")
		if !androidExtraKey.MatchString(key) {
			skipped = append(skipped, a)
			continue
		}
		if hasVal {
			extras = append(extras, "--es", key, val)
		} else {
			extras = append(extras, "--ez", key, "true")
		}
	}
	return extras, skipped
}

// allLaunchArgs is the arguments of probe.yaml followed by the ones of one step.
func (dc *DeviceContext) allLaunchArgs(extra []string) []string {
	if len(dc.LaunchArgs) == 0 {
		return extra
	}
	out := append([]string{}, dc.LaunchArgs...)
	return append(out, extra...)
}

// startApp launches the app (no force-stop) with the launch arguments of probe.yaml and extra.
func (dc *DeviceContext) startApp(ctx context.Context, extra []string) error {
	dc.homePressed.Store(false) // a launch puts the app in front
	args := dc.allLaunchArgs(extra)
	switch dc.Platform {
	case device.PlatformAndroid:
		cmd := []string{"am", "start", "-n", dc.Manager.ADB().ResolveLauncherActivity(ctx, dc.Serial, dc.AppID)}
		extras, skipped := androidLaunchExtras(args)
		if len(skipped) > 0 {
			fmt.Printf("    \033[33m⚠\033[0m  %d launch argument(s) not passed: an Android extra is written key=value or key (letters, digits, _ and .)\n", len(skipped))
		}
		_, err := dc.Manager.ADB().ShellQ(ctx, dc.Serial, append(cmd, extras...)...)
		return err
	case device.PlatformIOS:
		if dc.IsPhysical {
			return dc.Manager.DeviceCtl().LaunchWithArgs(ctx, dc.Serial, dc.AppID, args...)
		}
		return dc.Manager.SimCtl().LaunchWithArgs(ctx, dc.Serial, dc.AppID, args...)
	}
	return nil
}

// RestartAppWith force-stops the app and relaunches it with the launch arguments of probe.yaml and extra. Data is kept.
func (dc *DeviceContext) RestartAppWith(ctx context.Context, extra []string) error {
	fmt.Printf("    \033[33m↻\033[0m  Force-stopping %s on %s...\n", dc.appShown(), dc.serialShown())
	if err := dc.stopApp(ctx); err != nil {
		return fmt.Errorf("restart: force-stop: %w", err)
	}
	time.Sleep(dc.restartDelay())
	fmt.Printf("    \033[33m↻\033[0m  Relaunching %s...\n", dc.appShown())
	if err := dc.startApp(ctx, extra); err != nil {
		return fmt.Errorf("restart: launch: %w", err)
	}
	return nil
}

// stopApp force-stops the app, and says nothing of a simulator or physical device that was not running it.
func (dc *DeviceContext) stopApp(ctx context.Context) error {
	switch dc.Platform {
	case device.PlatformAndroid:
		_, err := dc.Manager.ADB().ShellQ(ctx, dc.Serial, "am", "force-stop", dc.AppID)
		return err
	case device.PlatformIOS:
		if dc.IsPhysical {
			_ = dc.Manager.DeviceCtl().Terminate(ctx, dc.Serial, dc.AppID)
		} else {
			_ = dc.Manager.SimCtl().Terminate(ctx, dc.Serial, dc.AppID)
		}
	}
	return nil
}

// LaunchAppWith launches the app without a force-stop, with the launch arguments of probe.yaml and extra.
func (dc *DeviceContext) LaunchAppWith(ctx context.Context, extra []string) error {
	fmt.Printf("    \033[32m▶\033[0m  Launching %s on %s\n", dc.appShown(), dc.serialShown())
	if err := dc.startApp(ctx, extra); err != nil {
		return fmt.Errorf("launch app: %w", err)
	}
	return nil
}

// ForApp is a context for another app on the same device: the same device, confirmation and delays, a different app id. The agent is not
// connected to that app, so only the launch, kill and clear steps work on it. The id is checked, as it ends up in device commands.
func (dc *DeviceContext) ForApp(ctx context.Context, appID string) (*DeviceContext, error) {
	if !ValidAppID(appID) {
		return nil, fmt.Errorf("app id %q is not a bundle id or package name (letters, digits, _ and . only)", device.CleanOneLine(appID, 80))
	}
	other := NewDeviceContext(ctx, dc.Manager, dc.Platform, dc.Serial)
	other.AppID = appID
	other.IsPhysical = dc.IsPhysical
	other.AllowClearData = dc.AllowClearData
	other.Confirm = dc.Confirm
	other.NoPrompt = dc.NoPrompt
	other.GrantPermissionsOnClear = dc.GrantPermissionsOnClear
	other.RestartDelay = dc.RestartDelay
	other.SettingsRun = dc.SettingsRun
	return other, nil
}

// iosKeychainOnlyReason says why the keychain reset is asked for: it takes the keychain items of every app on the simulator.
const iosKeychainOnlyReason = "resets the keychain of ALL apps on this simulator (passwords, tokens, certificates)"

// ClearKeychain resets the keychain of an iOS simulator and nothing else: the app's data stays. The reset takes the items of every app on the
// simulator, so it is asked like a clear. A physical device and Android have no keychain to reset: the step says so and does nothing.
func (dc *DeviceContext) ClearKeychain(ctx context.Context) error {
	if dc.Platform != device.PlatformIOS {
		fmt.Println("    \033[33m⚠\033[0m  clear keychain applies to an iOS simulator only — skipping")
		return nil
	}
	if dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  clear keychain is not supported on physical iOS devices — skipping")
		return nil
	}
	question := fmt.Sprintf("This will reset the keychain of ALL apps on %s (passwords, tokens, certificates). The data of the apps is kept. Continue?", dc.serialShown())
	if err := dc.askWipe("clear keychain", iosKeychainOnlyReason, question); err != nil {
		return err
	}
	fmt.Printf("    \033[31m⚠\033[0m  Resetting the keychain on %s\n", dc.serialShown())
	if err := dc.Manager.SimCtl().KeychainReset(ctx, dc.Serial); err != nil {
		return fmt.Errorf("clear keychain: %w", err)
	}
	return nil
}
