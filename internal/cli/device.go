package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/spf13/cobra"
)

var deviceCmd = &cobra.Command{
	Use:   "device",
	Short: "Manage connected emulators and simulators",
}

var deviceListCmd = &cobra.Command{
	Use:   "list",
	Short: "List connected Android emulators and iOS simulators",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		dm := device.NewManager()
		devices, err := dm.List(ctx)
		if err != nil {
			return fmt.Errorf("listing devices: %w", err)
		}
		if len(devices) == 0 {
			fmt.Println("  No devices connected.")
			fmt.Println("  Run 'probe device start --platform android' to launch an emulator.")
			return nil
		}
		fmt.Printf("  %-22s %-12s %s\n", "SERIAL", "STATE", "NAME")
		fmt.Printf("  %-22s %-12s %s\n", "------", "-----", "----")
		for _, d := range devices {
			// Shown cleaned: the id, state and name come from adb or simctl output, and a name can hold anything.
			fmt.Printf("  %-22s %-12s %s\n", device.CleanOneLine(d.ID, 80), device.CleanOneLine(d.State, 80), device.CleanOneLine(d.Name, 80))
		}
		return nil
	},
}

var deviceStartCmd = &cobra.Command{
	Use:   "start",
	Short: "Start an Android emulator or iOS simulator, creating it on demand",
	Long: `Start an Android emulator or iOS simulator.

Without options the first AVD (or the simulator named by --udid / --name) is started.
--device-model, --device-os, --device-locale and --force-create choose or create the device, as
'maestro start-device' does: a missing AVD or simulator is created and named probe-<model>-<os> (or the
--avd / --name you give), an existing one of that name is started as it is, and --force-create replaces it.
A missing Android system image is never downloaded: the error names the sdkmanager command.`,
	Example: `  probe device start --platform android --device-model pixel_6 --device-os android-35 --device-locale de_DE
  probe device start --platform ios --device-model iPhone-17 --device-os iOS-26-5 --name my-sim`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		platform, _ := cmd.Flags().GetString("platform")
		avd, _ := cmd.Flags().GetString("avd")
		opts := startOptionsFromFlags(cmd)

		dm := device.NewManager()

		switch platform {
		case "android":
			if opts.Requested() {
				d, err := dm.StartAndroidWith(ctx, avd, opts, 0)
				if err != nil {
					return err
				}
				statusOK(os.Stdout, "Emulator %s (%s) is online", d.Name, d.ID)
				return nil
			}
			if avd == "" {
				// List available AVDs and pick first
				adb := device.NewADB()
				avds, err := adb.ListAVDs(ctx)
				if err != nil || len(avds) == 0 {
					return fmt.Errorf("no AVDs found — create one with Android Studio")
				}
				avd = avds[0]
			}
			fmt.Printf("  Starting emulator %q...\n", avd)
			d, err := dm.Start(ctx, avd, 0, 0)
			if err != nil {
				return err
			}
			statusOK(os.Stdout, "Emulator %s (%s) is online", d.Name, d.ID)
		case "ios":
			udid, _ := cmd.Flags().GetString("udid")
			name, _ := cmd.Flags().GetString("name")
			if opts.Requested() {
				opts.Name = name
				d, err := dm.StartIOSWith(ctx, udid, opts)
				if err != nil {
					return err
				}
				statusOK(os.Stdout, "Simulator %s (%s) is booted", d.Name, d.ID)
				return nil
			}
			fmt.Println("  Booting iOS simulator...")
			d, err := dm.StartIOSNamed(ctx, udid, name)
			if err != nil {
				return err
			}
			statusOK(os.Stdout, "Simulator %s (%s) is booted", d.Name, d.ID)
		default:
			return fmt.Errorf("unknown platform %q — use android or ios", platform)
		}
		return nil
	},
}

// startOptionsFromFlags reads --device-model, --device-os, --device-locale and --force-create.
func startOptionsFromFlags(cmd *cobra.Command) device.StartOptions {
	f := cmd.Flags()
	var o device.StartOptions
	o.Model, _ = f.GetString("device-model")
	o.OS, _ = f.GetString("device-os")
	o.Locale, _ = f.GetString("device-locale")
	o.ForceCreate, _ = f.GetBool("force-create")
	return o
}

func init() {
	deviceStartCmd.Flags().String("device-model", "", "create the device when missing with this model: iOS iPhone-11, Android pixel_6 (the name defaults to probe-<model>-<os>)")
	deviceStartCmd.Flags().String("device-os", "", "OS version of the device to create: iOS iOS-18-2, Android android-35 (default: the newest installed)")
	deviceStartCmd.Flags().String("device-locale", "", "language and region of the device, such as de_DE (applied as it boots; a running simulator is not restarted)")
	deviceStartCmd.Flags().Bool("force-create", false, "delete and recreate the AVD or simulator of that name instead of starting it")
	deviceStartCmd.Flags().StringP("platform", "p", "android", "platform: android | ios")
	deviceStartCmd.Flags().String("avd", "", "AVD name to start (default: first available)")
	deviceStartCmd.Flags().String("udid", "", "iOS simulator UDID to boot (default: auto-select)")
	deviceStartCmd.Flags().String("name", "", "iOS: boot the simulator with this name, creating it (same type/runtime as the default) when it does not exist")
	deviceCmd.AddCommand(deviceListCmd)
	deviceCmd.AddCommand(deviceStartCmd)
}
