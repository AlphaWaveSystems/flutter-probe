package runner

import (
	"context"
	"fmt"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/devsettings"
)

// PressHome presses the Home button of the device: the app goes to the background and the home screen shows. Android and an
// iOS simulator are supported; a physical iOS device has no command for it, so the step says so and does nothing (FP-179).
func (dc *DeviceContext) PressHome(ctx context.Context) error {
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  press home is not supported on physical iOS devices — skipping")
		return nil
	}
	p, err := settingsPlatform(dc.Platform)
	if err != nil {
		return fmt.Errorf("press home: %w", err)
	}
	cmds, err := devsettings.PlanHome(p, dc.Serial)
	if err != nil {
		return fmt.Errorf("press home: %w", err)
	}
	fmt.Printf("    \033[36m⌂\033[0m  Pressing Home on %s\n", dc.serialShown())
	if err := devsettings.ApplyCommands(ctx, dc.SettingsRun, p, cmds); err != nil {
		return fmt.Errorf("press home: %w", err)
	}
	return nil
}

// BackgroundApp sends the app to the background (Home), waits for the given time, then brings it back to the front without a
// restart: the app keeps its state, so a test can check that it survives a stay in the background (FP-179).
func (dc *DeviceContext) BackgroundApp(ctx context.Context, wait time.Duration) error {
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  background the app is not supported on physical iOS devices — skipping")
		return nil
	}
	if err := dc.PressHome(ctx); err != nil {
		return err
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return ctx.Err()
	}
	return dc.LaunchApp(ctx)
}

// Rotate turns the screen to the orientation: portrait, landscape, reverse-portrait, reverse-landscape (left and right name the
// landscape sides). Android turns auto-rotate off and sets the rotation through adb. An iOS simulator is turned through the
// Simulator app's Rotate shortcuts and the result is read back (FP-238); simctl has no rotate command. A physical iOS device
// cannot be turned from the host, so the step says so and does nothing, never a silent pass (FP-179).
func (dc *DeviceContext) Rotate(ctx context.Context, orientation string) error {
	if dc.Platform == device.PlatformIOS {
		if _, err := devsettings.ResolveIOSOrientation(orientation); err != nil {
			return fmt.Errorf("rotate: %w", err) // a bad orientation fails on both platforms
		}
		if dc.IsPhysical {
			fmt.Println("    \033[33m⚠\033[0m  rotate is not supported on physical iOS devices — skipping")
			return nil
		}
		fmt.Printf("    \033[36m⟳\033[0m  Rotating %s to %s\n", dc.serialShown(), orientation)
		if err := devsettings.RotateIOS(ctx, dc.SettingsRun, dc.Serial, orientation); err != nil {
			return fmt.Errorf("rotate: %w", err)
		}
		return nil
	}
	p, err := settingsPlatform(dc.Platform)
	if err != nil {
		return fmt.Errorf("rotate: %w", err)
	}
	cmds, err := devsettings.PlanRotate(p, dc.Serial, orientation)
	if err != nil {
		return fmt.Errorf("rotate: %w", err)
	}
	fmt.Printf("    \033[36m⟳\033[0m  Rotating %s to %s\n", dc.serialShown(), orientation)
	if err := devsettings.ApplyCommands(ctx, dc.SettingsRun, p, cmds); err != nil {
		return fmt.Errorf("rotate: %w", err)
	}
	return nil
}

// Shake shakes the device (FP-248). An Android emulator gets a run of accelerometer swings through the emulator console and an
// iOS simulator gets the Simulator app's Device > Shake shortcut. A physical device, Android or iOS, cannot be shaken from the
// host, and the Dart agent cannot shake it from inside the app, so the step fails and says so: it never passes without a shake.
func (dc *DeviceContext) Shake(ctx context.Context) error {
	if dc.Platform == device.PlatformIOS {
		if dc.IsPhysical {
			return fmt.Errorf("shake: not supported on a physical iOS device (%s): only a simulator can be shaken from the host", dc.serialShown())
		}
		fmt.Printf("    \033[36m≈\033[0m  Shaking %s\n", dc.serialShown())
		if err := devsettings.ShakeIOS(ctx, dc.SettingsRun, dc.Serial); err != nil {
			return fmt.Errorf("shake: %w", err)
		}
		return nil
	}
	if _, err := settingsPlatform(dc.Platform); err != nil {
		return fmt.Errorf("shake: %w", err)
	}
	fmt.Printf("    \033[36m≈\033[0m  Shaking %s\n", dc.serialShown())
	if err := devsettings.ShakeAndroid(ctx, dc.SettingsRun, dc.Serial); err != nil {
		return fmt.Errorf("shake: %w", err)
	}
	return nil
}
