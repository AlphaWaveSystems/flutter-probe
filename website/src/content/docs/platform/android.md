---
title: Android
description: Android emulator setup, ADB integration, and platform-specific configuration.
---

## Home, background and rotate

`press home` sends `input keyevent KEYCODE_HOME`, `background the app for 3 seconds` does that, waits, and starts the app's launcher activity again so it returns to the front, and `rotate landscape` sets `accelerometer_rotation 0` and `user_rotation` (portrait, landscape, reverse-portrait, reverse-landscape). Emulators and physical devices take all three. `shake` works on an emulator only: it sets the accelerometer through the emulator console (`adb -s emulator-NNNN emu sensor set acceleration x:y:z`), ten swings of 30 m/s² that alternate sides, then the resting value; a physical Android device has no such command, so the step fails and says so. Not yet checked on a physical device.

## Hardware keys

`press lock`, `press power`, `press volume up` and `press volume down` send `input keyevent` to the one device named by its serial: `KEYCODE_SLEEP` (the screen goes off and the device locks), `KEYCODE_POWER` (the power key itself, so a second press wakes the screen), `KEYCODE_VOLUME_UP` and `KEYCODE_VOLUME_DOWN`. Emulators and physical devices take all four. After `press home`, the next `open the app` launches the app's launcher activity again, so the app comes back to the front without a restart. Checked on an Android 15 emulator; not yet on a physical device. The volume key moves the stream Android picks for the moment (media, ringer), and the first press after a pause may only show the volume panel.

## Requirements

- Android SDK with platform tools (ADB)
- An Android emulator or connected device
- Flutter app built with `--dart-define=PROBE_AGENT=true`

## Emulator Setup

### List available devices

```bash
probe device list
```

### Start an emulator

```bash
probe device start --platform android --avd my-avd   # emulators are identified by AVD name in results
probe device start --platform android --device-model pixel_6 --device-os android-35 --device-locale de_DE   # creates probe-pixel_6-android-35 when missing
```

Or start manually:

```bash
emulator -avd Pixel_7_API_34 -no-snapshot-load
```

### Build and install your app

```bash
flutter build apk --debug --dart-define=PROBE_AGENT=true
adb install -r build/app/outputs/flutter-apk/app-debug.apk
adb shell am start -n com.example.myapp/.MainActivity
```

## Connection Flow

1. The CLI runs `adb forward tcp:<host-port> tcp:<device-port>` to bridge the emulator network
2. The CLI connects via WebSocket to `ws://127.0.0.1:<host-port>/probe?token=...`
3. The auth token is extracted from `adb logcat` output matching `PROBE_TOKEN=`
4. Once authenticated, the CLI dispatches JSON-RPC commands to the Dart agent

By default, both host and device ports are `48686`. The host port is shared with every iOS simulator and every other device on the Mac, so while `agent.port` is left at 48686 `probe test` forwards on the first free host port from 48686 upwards (it says `host port 48686 is taken ... forwarding <serial> on port 48688 instead`) and the app on the device keeps listening on 48686; a parallel run (`--parallel`, `--devices`) gives each device its own. It claims the port with `adb forward --no-rebind`, so a forward of another session is never taken over, and it removes only this device's own stale forwards. A port you set (`agent.port` other than 48686, `--agent-port`) is never moved: when it is busy, the error names the holder.

## Port Forwarding

```yaml
# probe.yaml
agent:
  port: 48686         # host-side port
  device_port: 48686  # on-device port (what ProbeAgent listens on)
```

To pin a host port per device (not needed unless you want fixed numbers):

```yaml
# probe.android-1.yaml
agent:
  port: 48687
  device_port: 48686
```

This maps `adb forward tcp:48687 tcp:48686`, keeping the device port the same while using a unique host port.

## Custom ADB Path

If ADB is not on your PATH:

```bash
probe test tests/ --adb /path/to/platform-tools/adb
```

Or in `probe.yaml`:

```yaml
tools:
  adb: /path/to/platform-tools/adb
```

The path must be absolute, to a file called `adb` outside every repository the `probe.yaml` sits in (with no `.git`, outside its own folder); otherwise `probe test` stops and says why (see [Configuration](/advanced/configuration/#tools)). `--adb` is used as given.

## Launch arguments

`project.launch_arguments` and `open the app with "key=value" "flag"` become intent extras of `am start`: `key=value` is a string extra (`--es`), a bare `flag` a true boolean extra (`--ez`). An argument that is not a valid extra key (such as an iOS-style `-flag`) is skipped with a warning. `kill the app "id"`, `clear app data "id"` and `open the app "id"` act on another package; `clear keychain` is skipped on Android. The app reads the extras through `ProbeLaunchArguments` (the agent reports what the CLI passed; see [App lifecycle](/platform/app-lifecycle/#reading-the-launch-arguments-in-the-app)); `bring the app to the foreground` starts the launcher activity with no extras and keeps the process.

## Permissions

Android runtime permissions are granted via `adb shell pm grant`:

```
allow permission "camera"          # adb shell pm grant <pkg> android.permission.CAMERA
deny permission "location"         # adb shell pm revoke <pkg> android.permission.ACCESS_FINE_LOCATION
grant all permissions              # grants all known runtime permissions
unset permission "camera"          # pm revoke + clear the user-set/user-fixed flags: the OS asks again
allow permission "android.permission.READ_CONTACTS"   # a full id passes through
```

Available permissions: `notifications`, `camera`, `location`, `microphone`, `storage`, `contacts`, `phone`, `calendar`, `sms`, `bluetooth`.

## WebView content

`tap`, `type`, `see`, `don't see` and `wait until ... appears` with `in webview` reach the page inside an app's WebView
over the WebView's own debugging socket (Chrome DevTools Protocol), through `adb forward` to a loopback port that probe
removes after every step. The app must have `WebView.setWebContentsDebuggingEnabled(true)`, and it must host the probe agent: the steps run through
the agent connection like every other step, so a plain native app (no `probe_agent`) cannot be driven by `probe test`. Only the app under test's own
socket is used. A password field's value is never read (a `store text` of it stores nothing). See [WebView content](/probescript/syntax/#webview-content-android-and-ios) for the syntax, the limits (top document
only, no shadow DOM or iframes, an element that cannot take typed text, such as a read-only or disabled field or a checkbox, is refused) and an example.

```
tap "Contact support" in webview
type "hello" into css:"#message" in webview
wait until "Message sent" appears in webview
store text of css:"#total" in webview as total
```

`store text of css:"..." in webview as name` reads an element's visible text into a variable (at most 1000 characters, hidden characters dropped). The text is
tainted: it can be typed, looked for and used in selectors, but steps that send a string out of the UI (`open link`, `add media`, `set language`, `type native`,
screenshot names, `call`, `mock`, `start measuring`, system dialogs) refuse it. See [Reading text from a WebView](/probescript/syntax/#reading-text-from-a-webview).

## Native UI Automation

Android is currently the only platform where probe can reach **outside the Flutter widget tree**
into native, OS-owned UI — pickers, share sheets, and any other surface the Dart agent can never
see. Elements are matched against uiautomator's text or resource-id and driven via
`uiautomator dump` + `input tap`/`input text` — no new dependencies, `adb` already ships both:

```
tap native "Choose from Gallery"
see native "IMG_0001.jpg"
don't see native "Error"
type native "wifi" into "Search settings"
```

Notes from real-device verification:

- Matching is a case-insensitive substring against both `text` and `resource-id`.
- If the native element is reached via a screen transition, add a `wait` step first — the same
  idiom used after Flutter navigation.
- `take a screenshot` (the Dart-agent verb) cannot capture native UI — it renders only Flutter's
  own tree. Use `adb exec-out screencap` externally to visually verify native state.
- API 35 pitfall for your own native screens: forced edge-to-edge can place a top-of-screen
  element's reported bounds center underneath the app bar, which silently eats the tap — handle
  window insets (`fitsSystemWindows` or equivalent).

A purpose-built native fixture app with stable ids lives in the repo under `native-test-apps/`.

## Device Media

```
add media "fixtures/photo.jpg"     # adb push + MEDIA_SCANNER_SCAN_FILE broadcast
```

The file lands in `/sdcard/Pictures/` and is MediaStore-indexed, so it is genuinely visible to
image pickers — combine with the native UI verbs above to actually select it.

## Deep Links

```
open link "myapp://profile/42" in the app
```

Dispatches `am start -a android.intent.action.VIEW`, so a custom scheme or App Links URL
registered by your app is delivered to the app itself — including cold-launching it from fully
terminated (unlike iOS Simulator; see the iOS page). Plain `open link "https://..."` (no suffix)
still opens the external browser via `url_launcher`.

## App language

```
set language "de"        # cmd locale set-app-locales (Android 13+ / API 33)
```

Per-app language, then a relaunch. Older images fail with a clear error. `probe test --locale de` or `--locales de,ja,ar` do the
same for a whole run. The emulator's own language and its permission dialogs are unchanged.

## Appearance

```
set appearance dark      # cmd uimode night yes (also light, and auto, which Android decides itself)
```

Changes the device's light or dark mode for the device, not one app. The app is not relaunched; an app whose theme follows the system setting (`ThemeMode.system` in Flutter) changes with it.
The change stays until a later step sets it back, so end a test that changes it with `set appearance light` (or `auto`).
`see appearance dark` (or `light`) asserts the mode the device is in. `set dark mode on` / `off`, `see dark mode` and `see light mode` are the Maestro spellings of the same steps.

```
set font scale 1.3       # settings put system font_scale 1.3 (a factor from 0.5 to 3.0)
```

`set font scale` changes the text size of the device, not one app; a running Flutter app picks it up through `MediaQuery` without a restart. It stays until a later step sets it back (`set font scale 1.0`). An iOS content size name is refused on Android with a message.

## Airplane mode

```
set airplane mode on     # cmd connectivity airplane-mode enable
set airplane mode off    # cmd connectivity airplane-mode disable
```

The emulator's airplane mode, through `adb shell cmd connectivity airplane-mode`. The state stays until a later step changes it, so
end a test that turns it on with `set airplane mode off`. Only a serial of the form `emulator-NNNN` takes the step. A physical device
(USB or wireless debugging) is refused, and so is a network adb address (`host:port`), which covers Genymotion, other network emulators
and cloud farm devices. Airplane mode would cut the connection adb uses to them. Checked on an Android 15 emulator (API 35). An image whose `cmd connectivity`
does not take `airplane-mode` prints an error, and the step fails with that error.

### Toggle and screen recording

`toggle appearance` reads `cmd uimode night` and sets the other mode; a device on `auto` is refused with a message that names `set appearance`.
`toggle airplane mode` reads `settings get global airplane_mode_on` and sets the other state, on an emulator only, as `set airplane mode`.
`start recording` / `stop recording` record the screen with `scrcpy` when it is installed, otherwise with `adb shell screenrecord` (restarted every few minutes to get past the
three-minute limit of `screenrecord`), and keep `<name>.mp4`. Checked on an Android 15 emulator (API 35, `Compat-Pixel-API35`).

## Location

```
set location 48.1351, 11.5820      # adb emu geo fix (emulators only)
```

Simulate movement through an ordered route with `travel to` — interpolates between waypoints and
calls the same `adb emu geo fix` primitive repeatedly at ~1-second intervals, rather than jumping
instantly:

```
travel to
  48.1351, 11.5820
  48.1451, 11.5920
over 10 seconds
```

## Screenshots

On an emulator `take screenshot` and the failure frame are the device's whole screen (`adb exec-out screencap`): the on-screen keyboard, the status bar and navigation bar, the notification shade and system dialogs are in the picture. On a physical phone the default stays the Flutter surface only (a keyboard that is up is not in it, and the output says so); `--screenshot-source device` takes the whole screen there too. A screen that is off, or an app that marks its window secure, gives Android a black picture; Probe falls back to the Flutter surface and says why. See [Visual regression](/advanced/visual-regression/#what-a-screenshot-shows).

## Video Recording

Android uses the built-in `screenrecord` command. Videos are recorded as MP4 (H.264). The CLI auto-chains recordings to work around the 180-second limit.

```bash
probe test tests/ --video --video-resolution 720x1280 --video-framerate 2
```

If `scrcpy` is installed, it is used as the preferred backend for higher quality recordings.

If `ffmpeg` is installed, multi-segment recordings are stitched into a single file. Without it, segments are kept as separate files.

## Configuration

```yaml
# probe.yaml
device:
  emulator_boot_timeout: 120s
  boot_poll_interval: 2s
  token_file_retries: 5
  restart_delay: 500ms

agent:
  port: 48686
  dial_timeout: 30s
  ping_interval: 5s
  token_read_timeout: 30s
  reconnect_delay: 2s
```
