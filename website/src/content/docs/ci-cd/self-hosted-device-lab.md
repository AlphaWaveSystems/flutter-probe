---
title: "Self-Hosted Device Lab Runbook"
description: "A runbook for a team lab of real devices behind a CI runner: the Mac host, USB hub power, physical iPhones over WiFi, Android over adb, device naming, token handling, restarts, cleanup and a self-hosted GitHub Actions runner. Each step says whether this project has verified it."
---

This is a runbook for a small lab of real phones that your CI uses, without a hosted device service (FlutterProbe has none; see [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/)). The pieces are documented one by one elsewhere: [iOS](/platform/ios/#physical-iphone-over-wifi-cli-and-studio-what-must-be-true), [Android](/platform/android/), [GitHub Actions](/ci-cd/github-actions/) and the [CLI reference](/tools/cli-reference/). This page puts them in the order you would set a lab up, and is honest about what is checked.

:::caution
**Status of this page.** The individual pieces (WiFi agent, `adb forward`, `probe test` flags) are used and tested by the project on single machines. **A lab as a whole, with a self-hosted runner holding real devices, has not been run by this project, and this runbook has not been reviewed against a real lab run.** Every step is marked **Verified in the repository** (documented and covered by the project's own docs or tests) or **Untested** (general practice, or an operating-system or vendor feature this project has not run in this setup; check the vendor's documentation and try it once). Run one device through the whole path before you add the rest.
:::

## What the lab is

| Part | Role | Status |
|---|---|---|
| A Mac (a Mac mini is the usual small choice) | Builds the app with Xcode, runs `probe`, holds the iPhones and the Android devices. iOS builds and physical iPhones need macOS. | Verified in the repository (iOS needs macOS and Xcode; the Mac mini model is a suggestion, not a tested requirement) |
| A powered USB hub | Keeps several phones charged and attached to the Mac. | Untested (no hub model has been checked) |
| The same network for Mac and phones | Lets the Mac reach each iPhone's IP for WiFi mode. | Verified in the repository |
| A runner service | Starts your CI's runner at boot so jobs reach the Mac. | Untested |

Keep a one-page inventory of the lab: for each device, its name, platform, OS version, UDID or serial, and, for an iPhone, its WiFi address. Reports already record the device name and id of every result, so a failure points at one device.

## 1. Prepare the Mac host

Verified in the repository:

1. Install Xcode and the command line tools, and the Flutter SDK your app needs. Run `probe doctor`: it checks `probe.yaml`, the `tests/` folder, the Flutter SDK, `adb`, `xcrun` and the visible devices, and says how to fix what is missing.
2. Install the CLI from a release and pin it: set `probe_version` in `probe.yaml`, so a lab machine on another release fails at `probe validate` before it touches a device. Run `probe validate` first in every job.
3. For physical iPhones over USB (only needed as a fallback, see below), `brew install libimobiledevice` provides `iproxy` and `idevicesyslog`.
4. For Android devices, install `adb` (Android platform tools). `--adb <path>` overrides the binary the CLI uses.

Untested:

- A dedicated macOS user for the runner, kept signed in with the Apple developer certificates and provisioning profiles your app needs. Code signing on a headless Mac is the step teams most often get stuck on; check Apple's documentation for keychain access from a background service.
- Automatic macOS and Xcode updates off, so an update does not break a lab overnight. Update on purpose, then build and run one device before the lab goes back into use.

## 2. Power and the USB hub

Untested (no hub, cable or charger has been qualified by this project):

- Use a **powered** hub rated for the number of phones on it. An unpowered hub can drop devices when they draw charge current while a test runs.
- Use short, good cables. The project's [iOS Integration Guide](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/wiki/iOS-Integration-Guide.md) records intermittent connection drops over USB-C during physical iPhone runs, and WiFi as the stable mode; that is the reason the lab prefers WiFi for iPhones (next section), and USB is kept for installing and for charging.
- Put the Mac and the hub on a power strip you can switch remotely, so a hung hub can be power-cycled without a visit. Name each outlet after the device it feeds in your inventory.
- Do not leave phones on charge at 100% for months without a plan: battery wear is yours to manage (swap devices on a schedule).

## 3. Physical iPhones: use WiFi mode

WiFi avoids the USB tunnel and its cable mode-flipping, and the project's notes record it as the stable mode where USB-C shows intermittent drops. The full conditions are on the [iOS page](/platform/ios/#physical-iphone-over-wifi-cli-and-studio-what-must-be-true); in short, all of these must hold and each is **verified in the repository**:

1. The phone runs a **profile** build of your app made with `--dart-define=PROBE_AGENT=true --dart-define=PROBE_WIFI=true` (and your flavor, if you have one). A debug build cannot be launched from the home screen of a physical iPhone, and an App Store build has no agent.
2. The app is **in the foreground with the screen unlocked**. iOS suspends background apps and the listener stops with them.
3. The Mac can reach the phone's IP directly: same network segment, no client isolation, no separate guest network. Give each lab phone a fixed address (a DHCP reservation in your router) so the inventory stays true. A reservation is router-specific and **untested** here.
4. You have the session token: the agent prints `PROBE_TOKEN=<token>` to the app's console every 3 seconds and never advertises it on the network.

Check each phone from the Mac before a job relies on it:

```bash
xcrun devicectl list devices                    # paired, developer mode on, state "connected"
curl -s http://<phone-ip>:48686/probe/status    # the agent answers; this endpoint needs no token
```

Then run:

```bash
probe test tests/ --host <phone-ip> --token <token> --device <UDID> -y
```

`--host` is the agent host (the phone's address), `--token` skips auto-detection, `--device` is the UDID as `probe device list` shows it, and `--agent-port <n>` is needed only if you moved the port with `PROBE_PORT`. The repository's script `scripts/physical-ios-fixture.sh --ip <phone-ip>` prints the exact commands for a connected iPhone; add `scripts/physical-ios-fixture.sh --ip <phone-ip> --check` once the app runs to verify the path.

### Where the token comes from

The token is per session and is not a secret you can store once. In a lab job, read it from the app's console (`xcrun devicectl device process launch --console --device <UDID> <bundle-id>` prints the `PROBE_TOKEN=` line) in a step before `probe test`, and pass it with `--token`. Do not write a token into a workflow file or a log you publish; treat it like a password for the length of the run. How to automate that read unattended on a lab Mac is **untested**; try it on one phone first.

### Keeping the phone awake

The agent stops answering when the phone locks or the app goes to the background. In **Settings, Display & Brightness, Auto-Lock**, set **Never** for the lab phones, and keep them unlocked on the home screen between runs. This is the setting the iOS page's "foreground with the screen unlocked" condition needs; the exact menu names change between iOS versions, so check the phone. Guided Access or a managed profile that holds the screen on is **untested**.

## 4. Android devices

Verified in the repository: the CLI bridges a USB-connected device with `adb forward tcp:<host-port> tcp:<device-port>` and reads the token from `adb logcat` (`PROBE_TOKEN=`). Any device `adb devices` lists works this way. `--device <serial>` picks one; `--devices a,b` runs several in parallel (one platform per run). Give each device its own forwarded port when you run several at once, as the [Android page](/platform/android/#port-forwarding) shows.

Untested:

- **Android over adb on the network** (`adb tcpip` and `adb connect <ip>:<port>`, so the phone needs no cable to the hub): it is standard `adb`, and the CLI should treat the `<ip>:<port>` serial like any other, but this project has not run a lab that way. Android 11 and later also have wireless debugging pairing; check the Android documentation.
- Keeping an Android phone awake: the developer option **Stay awake** (screen stays on while charging) is a setting of the phone; check the menu names on your devices.
- Emulators in the lab: they run under their AVD name and appear by that name in reports. The repository's `docker/` setup for Android emulators has **not been verified**, and containers cannot run the iOS simulator.

## 5. Device naming

Verified in the repository: every simulator or emulator probe opens has a name, and every test result records the device it ran on (name and id, or serial). Physical devices appear by model or serial. `probe device list` shows what the Mac sees. Use the inventory to map those to labels such as the shelf position, and quote the label next to the id in your job log.

For a simulator you boot yourself, `probe device start --platform ios --name <name>` boots or creates a simulator with that name. A physical iPhone cannot be renamed by `probe`; name it in iOS **Settings, General, About** instead, which is untested here as a lab practice.

Pin a job to one device with `--device`, or set `device.ios_device_id` in `probe.yaml` (a UDID; the `--device` flag overrides it). Name the device in every job (`--device`) rather than relying on whichever one is found first: a result must be tied to a named device.

## 6. A self-hosted GitHub Actions runner on the lab

**Untested** as a whole. The workflows on the [GitHub Actions](/ci-cd/github-actions/) page were adapted from the project's own and have not been re-run as written even on hosted runners; the composite action in `actions/probe-test` has been tested locally (asset mapping and arguments) but not on a runner. Treat the sketch below as a starting point.

1. In your repository or organization settings, add a **self-hosted macOS runner** and give it a label for the lab, for example `device-lab`. Follow GitHub's own instructions for the download and registration token; they are not repeated here.
2. Install the runner as a **service** so it starts at boot: GitHub's runner ships a service installer for macOS that registers a launchd job. A launchd job started at boot runs without a logged-in session unless it is a per-user agent, and a physical-device job needs the user session (keychain, signing) available: choose the per-user variant and keep the lab user signed in. How this behaves on your macOS version is untested.
3. Select the runner in the job with `runs-on: [self-hosted, macOS, device-lab]`.
4. Keep the job short: `probe validate`, build the app with the agent, install on the named device, read the token, `probe test`, upload the reports.

```yaml
jobs:
  device-lab:
    runs-on: [self-hosted, macOS, device-lab]
    steps:
      - uses: actions/checkout@v4
      - run: probe validate
      - run: probe test tests/ --host $PHONE_IP --token $TOKEN --device $PHONE_UDID --format junit -o reports/results.xml -y
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: lab-reports
          path: reports/
```

The environment variables are yours to define; `$TOKEN` must come from the read step above. Pin action versions to current releases before using it.

Two cautions that follow from how GitHub runners work in general and are **untested** here: a self-hosted runner executes whatever a workflow sends it, so never run workflows from forks or unreviewed branches on a runner that holds your signing identity and devices, and run one job at a time per device (use a `concurrency` group named after the device) so two jobs never fight over one phone.

## 7. Restarts and recovery

- After a Mac reboot: the runner service should come back by itself (untested), the phones keep their addresses (a reservation), and the **app must be launched again** on each iPhone, since the agent only listens while the app is running in the foreground. Add a step that launches the app with `xcrun devicectl device process launch` before `probe test` (verified command, see the iOS page).
- `probe test --retry-failed 2` re-runs a failing test and reports a pass on a retry with its attempt count, so one dropped connection does not fail the pull request; a test that needs the retry is still visible. Use it as a safety net, not a substitute for fixing a flaky device.
- When a phone stops answering the status check, take it out of the rotation, power-cycle its outlet or reboot the phone, then run the checks in section 3 before returning it.

## 8. Cleanup

Verified in the repository:

- `--clear-data-before-each-test` wipes the app's data and relaunches before every test; `-y` is the consent for `clear app data` in a parallel run. Tests that must be self-contained should clean up after themselves rather than rely on a clean device.
- `probe device set` changes the OS settings of **emulators and simulators only** (it refuses physical iOS devices), and the changes persist on the device, so set them back when you are done.
- Reports, videos and screenshots accumulate in `reports/` of the job's workspace: upload what you need as artifacts and delete the rest.

Untested lab habits: uninstall old builds from each phone on a schedule, keep free storage on each phone and on the Mac (profile builds are large), and remove stale simulators with the tools Xcode provides.

## What to confirm before you rely on it

1. One iPhone and one Android device each run a short suite through the runner end to end.
2. A reboot of the Mac brings the runner back, and your launch step brings the app back.
3. Two jobs queued for one device run one after the other.
4. A failed job leaves the phone usable for the next job.

For an Android device that adb reaches over the network instead of by USB (a Genymotion SaaS device, a Docker-Android emulator), see [Genymotion SaaS and Docker-Android](/ci-cd/genymotion-and-docker-android/).

If your lab needs something this page marks untested and you get it working, or it does not work, [open an issue](https://github.com/AlphaWaveSystems/flutter-probe/issues) that says which step, so the page can be corrected.
