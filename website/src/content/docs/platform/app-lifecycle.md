---
title: App Lifecycle
description: Control app state with kill, open, restart, clear data, and permission management commands.
---

FlutterProbe provides commands to manage the app's lifecycle during tests.

## Kill the App

```
kill the app
```

Force-stops the app **without relaunching**:
- Android: `adb shell am force-stop <package>`
- iOS: `xcrun simctl terminate <udid> <bundle-id>`

The WebSocket connection is closed. Use `open the app` to relaunch and reconnect.

## Open the App

```
open the app
```

If the app is already running and connected, this is a no-op (nothing to do). If the connection is down — most commonly right after `kill the app` — it launches the app and reconnects:
- Android: `adb shell am start -n <package>/<launcher-activity>`
- iOS: `xcrun simctl launch <udid> <bundle-id>`

Use this after `kill the app` to restart from a cold state, or at the beginning of a test to ensure the app is running.

## Restart the App

```
restart the app
```

Combines kill + open in one step:
1. Force-stops the app
2. Relaunches the app
3. Reconnects the WebSocket connection automatically

App data is **preserved** — SharedPreferences, databases, and files remain intact.

## Clear App Data

```
clear app data
```

This command:
1. Wipes all app data (SharedPreferences, databases, files)
   - Android: `adb shell pm clear <package>`
   - iOS: Deletes container subdirectories (Documents, Library, tmp)
2. Relaunches the app
3. Reconnects the WebSocket connection

This is a **destructive operation** and requires either:
- The `-y` CLI flag: `probe test tests/ -y`
- Interactive confirmation at runtime
- `grant_permissions_on_clear: true` in `probe.yaml`

When `-y` is used, all permissions are automatically re-granted after clearing to prevent permission dialogs from blocking tests.

## Launch arguments, another app and the keychain

```
open the app with "-ui_test" "mode=fast"   # force-stop and relaunch with these launch arguments
kill the app "com.example.other"           # another app on the same device
clear app data "com.example.other"
open the app "com.example.other"
clear keychain                             # iOS simulator: keychain only, app data stays
```

`project.launch_arguments` in `probe.yaml` lists arguments for every launch of the app. On iOS they are process arguments (simulator and physical device); on Android each is an intent extra of `am start`: `key=value` a string extra, a bare `key` a true boolean one. The agent stays connected to the app under test, so the steps naming another app are limited to launch, kill and clear data. `clear keychain` only works on an iOS simulator and resets the keychain of all apps there; Android and physical iOS devices skip it with a warning.

### Reading the launch arguments in the app

The Dart side of an app cannot read them: `main(args)`, `Platform.executableArguments` and `Platform.environment` are empty for the process arguments of an iOS app (checked on an iOS simulator) and for the intent extras of an Android activity, and the agent is pure Dart with no native code. So after a launch that passed arguments, the CLI tells the agent what it passed as soon as it connects, and the app reads them from `ProbeLaunchArguments` in `flutter_probe_agent` (the agent release after 0.33.0; an older agent ignores the report and the app sees none):

```dart
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

ProbeLaunchArguments.current;            // ['mode=fast', 'debug'] (empty until reported, and for an app started by hand)
ProbeLaunchArguments.has('debug');       // true: the whole argument, or the key of a key=value one
ProbeLaunchArguments.value('mode');      // 'fast'; '' for a bare key; null when not passed
ProbeLaunchArguments.listenable;         // a ValueListenable: rebuild a widget when they arrive
await ProbeLaunchArguments.waitFor();    // the arguments, or [] after 10 seconds
```

The arguments arrive a moment after `main` ran (the CLI reports them on its connection), so do not read them once at the top of `main`: listen, or wait. They are what the CLI gave the OS, on Android only those that are valid extra keys. A launch from the CLI with no arguments, or by hand, reports none.

## Bring the app to the foreground

```
press home
bring the app to the foreground   # also: bring the app to the front
```

Brings the app under test to the front without stopping it: the process, the agent connection and the app's state stay (`open the app` does not do this: it asks the agent to open a screen, and after `kill the app` it relaunches). The launcher is started again with no launch arguments, so the arguments of the last launch are kept. Run on an Android emulator and an iOS simulator; a physical iOS device uses `devicectl device process launch` and has not been run. Skipped with a warning in cloud mode.

## Home, background and rotate

```
press home                       # the Home button: the app goes to the background; the next `open the app` brings it back
press lock                       # lock the device (also press power, press volume up, press volume down; see below)
background the app for 3 seconds # Home, wait, then the app returns to the front (no restart, state is kept)
rotate landscape                 # portrait | landscape | reverse-portrait | reverse-landscape | left | right
shake                            # Android emulator or iOS simulator; fails on a physical device
```

`press lock`, `press power`, `press volume up` and `press volume down` press a hardware button from the host (Maestro `pressKey: Lock`, `Power`, `Volume Up`, `Volume Down`). Android takes all four through `adb shell input keyevent`; an iOS simulator takes `press lock` through the Simulator app and fails the other three, a physical iPhone fails all four, and a run without a local device fails the step: it never passes without pressing. After `press home`, `open the app` launches the app again and brings it to the front without a restart; after `press lock` or `press power` the screen stays as it is until you press power again. These steps have been run on an Android 15 emulator only.

`background the app` waits 1 second when no time is given (at most 600). Android uses `input keyevent KEYCODE_HOME` and `rotate` sets the screen rotation through adb (auto-rotate off). An iOS simulator takes `press home` and `background the app` through its home screen; `rotate` turns it through the Simulator app's Rotate Left and Rotate Right shortcuts (simctl has no rotate command; see the iOS page for what it needs). A physical iOS device skips all three with a warning. Rotate has been run on an iOS simulator; the others have not been run on a device yet.

`shake` is sent from the host, because the Dart agent runs inside the app and cannot shake the device (it used to answer ok and do nothing, FP-248). An Android emulator gets ten accelerometer swings of 30 m/s² along the x axis, alternating sides, through the emulator console (`adb emu sensor set acceleration`), then the resting value `0:9.81:0`. An iOS simulator gets Device > Shake (Control+Command+Z) through System Events, with the same Simulator window and Accessibility permission as `rotate`. A physical device of either platform, and a run without a local device (cloud mode), fail the step with the reason instead of passing. The app reacts only if it listens for a shake (the accelerometer on Android, the shake motion event on iOS); `rotate` without a local device now fails too. Run on an Android emulator and an iOS simulator, see the compatibility matrix.

## Permission Management

OS-level permission dialogs (notifications, camera, location) are outside the Flutter widget tree, so the Dart agent cannot interact with them. FlutterProbe handles these at the platform level.

### Granting permissions

```
allow permission "notifications"
allow permission "camera"
grant all permissions
```

To grant once for the whole run instead of per test, use `probe test --grant notifications,camera`.

### Revoking permissions

```
deny permission "camera"
revoke all permissions
```

### Unsetting permissions (the OS asks again)

`unset permission` puts a permission back to "not asked yet", so the system prompt appears the next time the app asks (Maestro's `unset`). `unset all permissions` does it for every permission.

```
unset permission "camera"
unset all permissions
```

On Android `unset` runs `pm revoke` and clears the user-set and user-fixed flags a denial in the system dialog leaves behind (`pm clear-permission-flags`), so `dumpsys package` shows the permission as not granted with no flags. On an iOS simulator it runs `simctl privacy reset`. iOS keeps a notification decision for good: `unset permission "notifications"` reinstalls the app, like `deny permission "notifications"` does when the app is not running. Physical iOS devices cannot change permissions from the host: the steps skip with a warning.

### Names, Android ids and levels

The name is a quoted string. Besides the short names in the table below it can be:

- a full Android permission id, `allow permission "android.permission.READ_CONTACTS"` (or a custom id): it passes through to `pm grant` as it is, and a typo or an id the app never declared fails the step. It is an error on iOS.
- a name with a level: `"location always"` (iOS: Always Allow, Android: fine, coarse and background location), `"location inuse"` (While Using the App), `"location never"` (a deny), `"photos limited"`. A level only goes with `allow`. `"photos limited"` is refused on a simulator, because `simctl privacy` can only grant full photo access; limited access is chosen in the system picker.
- a name the platform lacks is refused with the reason instead of being skipped: `photos`, `motion`, `reminders`, `siri`, `homekit`, `speech` and `usertracking` are iOS permissions; `bluetooth`, `phone`, `sms` and `storage` are Android ones; `health` cannot be set from outside the app on either platform. For the App Tracking Transparency alert and other alerts without a simctl service use the system dialog steps ([System dialogs](/tools/system-dialogs/)).

### Available permissions

The names are the ones on the Maestro permissions page (a test checks the table against that list).

| Permission | Android | iOS simulator (`simctl privacy` service) |
|------------|---------|-----|
| `notifications` | `POST_NOTIFICATIONS` | — (answered via the system alert, see [System dialogs](/tools/system-dialogs/)) |
| `camera` | `CAMERA` | `camera` |
| `location` | `ACCESS_FINE_LOCATION`, `ACCESS_COARSE_LOCATION` | `location` (`location always` adds `location-always`) |
| `microphone` | `RECORD_AUDIO` | `microphone` |
| `storage` | `READ_EXTERNAL_STORAGE`, `WRITE_EXTERNAL_STORAGE`, `READ_MEDIA_IMAGES`, `READ_MEDIA_VIDEO` | — |
| `medialibrary` | `READ_MEDIA_AUDIO`, `READ_MEDIA_IMAGES`, `READ_MEDIA_VIDEO` | `media-library` |
| `photos` | — | `photos` |
| `contacts` | `READ_CONTACTS`, `WRITE_CONTACTS` | `contacts-limited` |
| `phone` | `READ_PHONE_STATE`, `CALL_PHONE` | — |
| `calendar` | `READ_CALENDAR`, `WRITE_CALENDAR` | `calendar` |
| `sms` | `READ_SMS`, `SEND_SMS` | — |
| `bluetooth` | `BLUETOOTH_CONNECT`, `BLUETOOTH_SCAN` | — |
| `motion` | — | `motion` |
| `reminders` | — | `reminders` |
| `siri` | — | `siri` |
| `homekit`, `speech`, `usertracking`, `health` | — | — (no tool can set them; refused with the reason) |

### Auto-grant on clear

When `grant_permissions_on_clear: true` is set in `probe.yaml` (or `-y` is used), all known permissions are automatically granted after `clear app data`. A parallel or composite run follows the same rule; `--no-grant-on-clear` turns it off. This prevents permission dialogs from appearing and blocking tests.

## Native UI Boundary

FlutterProbe's `tap`, `type`, `see`, and every other selector-based verb operate on the **Flutter widget tree**, driven by an in-process Dart agent. Anything that isn't a Flutter widget — because it's rendered by the OS itself — is invisible to those verbs, by design, not as a bug to be worked around per-test:

- **Image/file/media pickers** (`PHPickerViewController` on iOS, the Android photo/document picker)
- **Share sheets** (`UIActivityViewController`, Android's share intent chooser)
- **System dialogs that can't be bypassed by an OS-level grant** — most permission prompts *are* handled without ever appearing (see above), but a few (e.g. iOS's notification permission prompt) require the native `UNUserNotificationCenter` dialog to actually be tapped, with no `simctl privacy`-style bypass available

`take screenshot` and video recording **do** capture this content (they record the full physical screen, not just the Flutter view) — so you can still visually confirm a picker or share sheet appeared and looks correct. There is currently no selector or verb that can tap a specific element inside one.

**If your test flow needs to cross into native UI** (uploading a photo, sharing via the system sheet), the current options are:
- Design the test to stop just short of the native surface (e.g. assert the picker/share sheet opened via a screenshot, without completing the flow through it)
- Have the app under test support a test-only bypass for that specific flow (e.g. a debug-mode "skip picker, use a fixture image" path), the same pattern already used for the iOS notification permission prompt

A design proposal for closing part of this gap (an Android-first `tap native`/`see native` verb pair via `uiautomator`, with iOS deferred to its own future proposal) is written up in [`docs/proposals/pt13-native-ui-bridging.md`](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/proposals/pt13-native-ui-bridging.md) — not yet implemented.

## Configuration

```yaml
# probe.yaml
device:
  restart_delay: 500ms       # delay after force-stop before relaunch

agent:
  reconnect_delay: 2s        # delay before reconnecting WebSocket after restart

defaults:
  grant_permissions_on_clear: true
```

## Typical Usage Pattern

```
test "fresh install experience"
  clear app data
  open the app
  see "Welcome"
  see "Create Account"

test "returning user"
  restart the app
  see "Welcome Back"
  see "Sign In"
```
