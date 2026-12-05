package device

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/ios"
)

// StartAndroidWith starts the AVD the options describe, creating it first when it does not exist (or when
// ForceCreate asks for a new one). avd, when set, is the AVD name; otherwise one is derived from the model and OS
// (probe-pixel_6-android-35) and printed. It never installs a system image: a missing one is an error that names the
// sdkmanager command.
func (m *Manager) StartAndroidWith(ctx context.Context, avd string, o StartOptions, bootTimeout time.Duration) (*Device, error) {
	if avd == "" {
		avd = o.Name
	}
	if avd != "" {
		if err := ValidateName(avd); err != nil {
			return nil, err
		}
	}
	model := o.Model
	if model != "" {
		if err := ValidateAndroidModel(model); err != nil {
			return nil, err
		}
	}
	api := ""
	if o.OS != "" {
		var err error
		if api, err = AndroidAPI(o.OS); err != nil {
			return nil, err
		}
	}
	var tag string
	if o.Locale != "" {
		t, err := ParseDeviceLocale(o.Locale)
		if err != nil {
			return nil, err
		}
		tag = t.BCP47
	}

	existing, err := m.adb.ListAVDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing AVDs (is the Android emulator on PATH?): %w", err)
	}
	has := func(n string) bool {
		for _, e := range existing {
			if e == n {
				return true
			}
		}
		return false
	}

	// An AVD named by the caller that exists is started as it is, unless a model or OS was asked for and it differs.
	// A new device needs a system image, so resolve it before anything is created.
	create := avd == "" || !has(avd) || o.ForceCreate
	if create {
		sdk := AndroidSDKRoot()
		if sdk == "" {
			return nil, fmt.Errorf("no Android SDK found: set ANDROID_HOME")
		}
		if model == "" {
			model = DefaultAndroidModel
		}
		img, err := PickSystemImage(InstalledSystemImages(sdk), api, HostABI())
		if err != nil {
			return nil, err
		}
		if avd == "" {
			avd = DefaultAVDName(model, img.API)
		}
		if has(avd) && !o.ForceCreate {
			create = false // the derived name exists already: it is that device
		} else {
			if err := avdManagerCreate(ctx, sdk, avd, img, model, has(avd)); err != nil {
				return nil, err
			}
			fmt.Printf("  Created AVD %q (%s, %s)\n", avd, model, img.Package())
		}
	}
	if !create {
		// The config is read for a name that the emulator itself listed, never for the raw flag value.
		known := ""
		for _, e := range existing {
			if e == avd {
				known = e
			}
		}
		if cfg, err := os.ReadFile(avdConfigPath(known)); known != "" && err == nil {
			if why := ExistingAVDMismatch(string(cfg), o.Model, api); why != "" {
				return nil, fmt.Errorf("AVD %q exists but %s; use --force-create to replace it", avd, why)
			}
		}
	}
	fmt.Printf("  Starting emulator %q...\n", avd)
	d, err := m.adb.StartEmulatorArgs(ctx, avd, bootTimeout, 0)
	if err != nil {
		return nil, err
	}
	if tag != "" {
		fmt.Printf("  Setting the device language to %s...\n", tag)
		if err := m.adb.SetDeviceLocale(ctx, d.ID, tag, bootTimeout); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func avdConfigPath(avd string) string {
	home := os.Getenv("ANDROID_AVD_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".android", "avd")
		}
	}
	// Only the final element of the name is used, so a name with a separator or ".." cannot leave the AVD folder.
	return filepath.Join(home, filepath.Base(avd)+".avd", "config.ini")
}

// avdManagerCreate runs `avdmanager create avd` for a phone image. avdmanager asks whether to make a custom
// hardware profile; the answer "no" is given on stdin so it never waits.
func avdManagerCreate(ctx context.Context, sdk, name string, img SystemImage, model string, force bool) error {
	bin := filepath.Join(sdk, "cmdline-tools", "latest", "bin", "avdmanager")
	if _, err := os.Stat(bin); err != nil {
		p, lerr := exec.LookPath("avdmanager")
		if lerr != nil {
			return fmt.Errorf("avdmanager not found (install the Android SDK command-line tools): %w", lerr)
		}
		bin = p
	}
	args := []string{"create", "avd", "-n", name, "-k", img.Package(), "-d", model}
	if force {
		args = append(args, "--force")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader("no\n")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("avdmanager create avd %s: %s: %w", name, strings.TrimSpace(out.String()), err)
	}
	return nil
}

// StartIOSWith boots the simulator the options describe, creating it when it does not exist and replacing it when
// ForceCreate is set. The simulator is always named: o.Name, or probe-<model>-<os>. A model or OS left out is taken
// from the simulator probe would pick without options. A device language is written before the boot, and only into a
// simulator that is shut down: a running simulator is never restarted for it.
func (m *Manager) StartIOSWith(ctx context.Context, udid string, o StartOptions) (*Device, error) {
	if udid != "" {
		return nil, fmt.Errorf("--udid names an existing simulator; it cannot be combined with --device-model, --device-os, --device-locale or --force-create (use --name)")
	}
	if o.Name != "" {
		if err := ValidateName(o.Name); err != nil {
			return nil, err
		}
	}
	var tag struct{ bcp47, posix string }
	if o.Locale != "" {
		t, err := ParseDeviceLocale(o.Locale)
		if err != nil {
			return nil, err
		}
		tag.bcp47, tag.posix = t.BCP47, t.POSIX
	}
	sims, err := m.simctl.List(ctx)
	if err != nil {
		return nil, err
	}
	var tmpl *ios.Simulator
	if o.Model == "" || o.OS == "" {
		if tmpl, err = m.simctl.AutoSelect(ctx); err != nil {
			return nil, err
		}
	}
	typeID, runtimeID := "", ""
	if o.Model != "" {
		typeID, err = IOSDeviceTypeID(o.Model)
	} else {
		typeID = tmpl.DeviceTypeID
	}
	if err != nil {
		return nil, err
	}
	if o.OS != "" {
		runtimeID, err = IOSRuntimeID(o.OS)
	} else {
		runtimeID = tmpl.Runtime
	}
	if err != nil {
		return nil, err
	}
	name := o.Name
	if name == "" {
		name = DefaultSimName(typeID, runtimeID)
	}

	found := ios.FindByName(sims, name)
	if found != nil && o.ForceCreate {
		if found.State == "Booted" {
			if err := m.simctl.Shutdown(ctx, found.UDID); err != nil {
				return nil, err
			}
		}
		if err := m.simctl.Delete(ctx, found.UDID); err != nil {
			return nil, err
		}
		fmt.Printf("  Deleted simulator %q (%s) to recreate it\n", name, CleanOneLine(found.UDID, 80))
		found = nil
	}
	if found != nil {
		if (o.Model != "" && found.DeviceTypeID != typeID) || (o.OS != "" && found.Runtime != runtimeID) {
			return nil, fmt.Errorf("simulator %q exists but is %s on %s, not %s on %s; use --force-create to replace it",
				name, CleanOneLine(strings.TrimPrefix(found.DeviceTypeID, simTypePrefix), 80), CleanOneLine(strings.TrimPrefix(found.Runtime, simRuntimePrefix), 80),
				strings.TrimPrefix(typeID, simTypePrefix), strings.TrimPrefix(runtimeID, simRuntimePrefix))
		}
		if tag.bcp47 != "" && found.State == "Booted" {
			return nil, fmt.Errorf("simulator %q is already running; a device language is applied while it boots. Shut it down first, or use --force-create", name)
		}
	} else {
		types, err := m.simctl.DeviceTypeIDs(ctx)
		if err != nil {
			return nil, err
		}
		if !contains(types, typeID) {
			return nil, fmt.Errorf("device model %q is not available in this Xcode (see `xcrun simctl list devicetypes`)", strings.TrimPrefix(typeID, simTypePrefix))
		}
		runtimes, err := m.simctl.RuntimeIDs(ctx)
		if err != nil {
			return nil, err
		}
		if !contains(runtimes, runtimeID) {
			return nil, fmt.Errorf("iOS runtime %q is not installed (see `xcrun simctl list runtimes`)", strings.TrimPrefix(runtimeID, simRuntimePrefix))
		}
		newUDID, err := m.simctl.Create(ctx, name, typeID, runtimeID)
		if err != nil {
			return nil, err
		}
		fmt.Printf("  Created simulator %q (%s)\n", name, CleanOneLine(newUDID, 80))
		found = &ios.Simulator{UDID: newUDID, Name: name, State: "Shutdown"}
	}
	if tag.bcp47 != "" {
		if err := m.simctl.SetLanguageShutdown(ctx, found.UDID, tag.bcp47, tag.posix); err != nil {
			return nil, err
		}
	}
	if err := m.simctl.Boot(ctx, found.UDID); err != nil {
		return nil, err
	}
	if err := m.simctl.WaitForBoot(ctx, found.UDID, 90*time.Second, 0); err != nil {
		return nil, err
	}
	return &Device{ID: found.UDID, Name: name, Platform: PlatformIOS, State: "booted"}, nil
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}
