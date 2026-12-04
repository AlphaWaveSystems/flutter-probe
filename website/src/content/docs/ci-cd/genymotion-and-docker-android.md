---
title: "Genymotion SaaS and Docker-Android"
description: "Two recipes for running FlutterProbe on an Android device that adb reaches over the network: a Genymotion SaaS virtual device through gmsaas, and the Docker-Android emulator image on a Linux host with KVM. Each step says whether it was checked against the vendor's documentation and whether this project has run it."
---

Both recipes give `probe` an Android device that is not plugged in or started by the Android SDK. adb reaches it over the network, and `probe test --device <serial>` runs on it like on any other device. The page puts the vendor's commands in the order a CI job needs them, and says for each step what was checked and what was not. For the other ways to get devices see the [Self-Hosted Device Lab Runbook](/ci-cd/self-hosted-device-lab/), [GitHub Actions](/ci-cd/github-actions/) and [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/).

:::caution
**Status of this page, 2026-12-04.** **Neither recipe has been run end to end by this project.** What was done:

- **gmsaas:** the vendor's CLI (version 1.16.1) was installed on a macOS machine, and the command names and options used below were read from its own `--help`, and from the vendor's documentation. No instance was started: that needs a Genymotion account and an API token, and this project did not use one.
- **Docker-Android:** the image tag `budtmo/docker-android:emulator_14.0` was checked to exist, and it is published for `linux/amd64` only. No container was started: the machine used has no `/dev/kvm` (macOS), and the image's README says it runs on Ubuntu only.
- **FlutterProbe on a `host:port` adb serial** (what both recipes produce) was not run. The same adb calls work on any serial, but this project has not tried this one.

Each step is marked **Verified against the vendor's docs** (read in the vendor's documentation or CLI help on the date above, not run) or **Untested** (general practice, or something nobody has checked). Nothing on this page is marked as run, because nothing was. Run one device through the whole path before you rely on it, then [open an issue](https://github.com/AlphaWaveSystems/flutter-probe/issues) that says which step differs.
:::

## What both recipes have in common

- The device appears in `adb devices` as `localhost:<port>` (Genymotion) or `localhost:5555` (Docker-Android), not as `emulator-NNNN`. **Verified against the vendor's docs** for both.
- Pass that serial to `--device`. **Untested** with `probe`. `probe device list` reads `adb devices -l` and keeps every serial it prints, so it lists this one (**Verified in the repository**, by reading the code, not by a run).
- Install your debug build with `adb -s <serial> install -r <apk>`, built with `--dart-define=PROBE_AGENT=true`, as on the [Android page](/platform/android/). `probe` then forwards the agent port with `adb forward` over the same adb connection and reads the token the same way. **Untested** on a network serial.
- Steps the [Android page](/platform/android/) documents as emulator-only (`set airplane mode`, `set location`, and the other steps that use `adb emu`) do not apply to a `host:port` serial: `set airplane mode` refuses such an address on purpose, because it would cut the connection adb uses. Write tests for these devices without those steps. **Verified in the repository** for the refusal.
- Use the CPU architecture your app is built for. Genymotion SaaS and the Docker-Android image are x86-based (check the architecture of the recipe you pick). Check with `adb -s <serial> shell getprop ro.product.cpu.abi` and build an APK that contains that ABI. **Untested.**
- Always stop the device in a step that runs after a failure (`if: always()`), so a failed test cannot leave a device running.

## Recipe 1: Genymotion SaaS with gmsaas

Genymotion SaaS runs Android virtual devices in the vendor's cloud and is driven by `gmsaas`. You need a Genymotion account, an API token from it, and a recipe (the vendor's name for a device definition). Plans, limits and billing are the vendor's; read them at [genymotion.com](https://www.genymotion.com/) before you automate anything that starts devices.

| Step | Command | Status |
|---|---|---|
| Install | `pip3 install gmsaas` (Python 3.10 or newer) | Verified against the vendor's docs; installed gmsaas 1.16.1 in a virtual environment on macOS |
| Authenticate | `gmsaas auth token <token>`, or set `GENYMOTION_API_TOKEN` in the environment (then no login step is needed) | Verified against the vendor's docs and `gmsaas auth token --help`; not run with a real token |
| Tell it where adb is | `gmsaas config set android-sdk-path <absolute path to an Android SDK with platform-tools>` (a relative path is not supported) | Verified against the vendor's docs; not run |
| Find a recipe UUID | `gmsaas recipes list` (optional `--name <text>` and `--source all\|official\|custom`) | Verified against the vendor's docs and `--help`; not run |
| Start a device | `gmsaas instances start <recipe_uuid> <name> --max-run-duration <minutes>`; prints the instance UUID | Verified against the vendor's docs and `--help`; not run |
| Connect adb | `gmsaas instances adbconnect --adb-serial-port <port> <instance_uuid>`; prints the adb serial, `localhost:<port>` | Verified against the vendor's docs and `--help`; not run |
| Run the tests | `probe test tests/ --device localhost:<port> -y` | Untested |
| Disconnect and stop | `gmsaas instances adbdisconnect <instance_uuid>`, then `gmsaas instances stop <instance_uuid>` (the UUID, not the name) | Verified against the vendor's docs and `--help`; not run |

Notes from the vendor's documentation:

- `--max-run-duration` is in minutes and stops the instance on its own when it is reached. It replaces the deprecated `--stop-when-inactive`. Set it in CI so a job that dies before its stop step does not leave a device running.
- A virtual device cannot be attached to adb by its IP address; `gmsaas instances adbconnect` is the way. Set `--adb-serial-port` so the job knows the serial in advance; otherwise read it from the output of `adbconnect`.
- `gmsaas instances adbconnect` can fail now and then (the vendor's command reference lists `gmsaas adb start` and `gmsaas adb stop` as separate commands, and a copy of the reference suggests them if `adbconnect` fails often). If it is flaky in your job, read the vendor's reference for those two commands. **Untested** here.
- The vendor also publishes a GitHub Action, `genymobile/genymotion-saas-github-action@v1`, which takes an `api_token`, a `recipe_uuid` and an optional `adb_serial_port`, and needs `actions/setup-python`, `actions/setup-java` and `android-actions/setup-android` before it. The workflow below uses `gmsaas` directly so every command is visible; either works. Read the action's own README before you use it.
- Store the API token as a repository secret. Never write it into the workflow file. A pull request from a fork does not receive secrets, so the example skips forks.

The workflow is `docs/ci-examples/genymotion-saas.yml` in the repository. It is kept outside `.github/workflows` so it does not run there.

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in your own app repository and replace the placeholders marked CHANGE ME.
#
# What it does: starts one Android virtual device in Genymotion SaaS with the vendor's gmsaas CLI, connects adb to it,
# installs your debug build, runs the FlutterProbe tests on it and always stops the device at the end.
#
# What it never does: commit, push, approve or merge. The token can only read the repository contents. The Genymotion
# API token is read from a repository secret and is never written into the file.
#
# Status: not yet run. The gmsaas commands and options were checked against the vendor's documentation and the CLI's
# own --help on 2026-12-04; no instance was started, because that needs a Genymotion account. Run it once on a
# throwaway pull request before relying on it.
name: Probe tests (Genymotion SaaS device)

on:
  pull_request:

permissions:
  contents: read

jobs:
  probe:
    # Secrets are not passed to pull requests from forks; this also keeps a fork from starting a paid device.
    if: github.event.pull_request.head.repo.full_name == github.repository
    runs-on: ubuntu-latest
    timeout-minutes: 45
    env:
      # CHANGE ME: the name of your repository secret. gmsaas reads this variable itself, so no login step is needed.
      GENYMOTION_API_TOKEN: ${{ secrets.GENYMOTION_API_TOKEN_SECRET_NAME }}
      # CHANGE ME: the UUID of a recipe, from `gmsaas recipes list` run on your own machine.
      RECIPE_UUID: 00000000-0000-0000-0000-000000000000
      ADB_PORT: "40000"
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      - uses: actions/setup-python@v5
        with:
          python-version: "3.12"

      # The vendor's own GitHub Action lists these as the dependencies of gmsaas: Python, Java and the Android SDK.
      - uses: actions/setup-java@v4
        with:
          distribution: temurin
          java-version: "17"
      - uses: android-actions/setup-android@v3

      - name: Install and configure gmsaas
        run: |
          pip3 install gmsaas
          # gmsaas needs an absolute path to an Android SDK that holds platform-tools (adb).
          # CHANGE ME if your runner sets neither variable: check which one the setup action exports.
          SDK="${ANDROID_HOME:-$ANDROID_SDK_ROOT}"
          test -n "$SDK" || { echo "No Android SDK path found."; exit 1; }
          gmsaas config set android-sdk-path "$SDK"
          command -v adb

      # CHANGE ME: pin the version you tested with and add the checksum check the docs describe.
      - name: Install the probe CLI
        run: |
          sudo curl --fail --silent --show-error --location -o /usr/local/bin/probe \
            https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.32.0/probe-linux-amd64
          sudo chmod +x /usr/local/bin/probe

      # CHANGE ME: the Flutter version and the app folder; the APK path below must match.
      - uses: subosito/flutter-action@v2
        with:
          flutter-version: "3.41.4"
      - name: Build the app with the agent
        run: flutter build apk --debug --dart-define=PROBE_AGENT=true

      # The start command prints the instance UUID. --max-run-duration (minutes) stops the device by itself if a later
      # step never runs, so a crashed job cannot leave it running.
      - name: Start the device
        run: |
          UUID=$(gmsaas instances start "$RECIPE_UUID" "probe-$GITHUB_RUN_ID" --max-run-duration 60)
          echo "INSTANCE_UUID=$UUID" >> "$GITHUB_ENV"

      - name: Connect adb
        run: |
          gmsaas instances adbconnect --adb-serial-port "$ADB_PORT" "$INSTANCE_UUID"
          adb devices

      - name: Install the app
        run: adb -s "localhost:$ADB_PORT" install -r build/app/outputs/flutter-apk/app-debug.apk

      - name: Run the tests
        run: |
          mkdir -p reports
          probe test tests/ --device "localhost:$ADB_PORT" -y --format junit -o reports/results.xml

      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: genymotion-reports
          path: reports/

      # Always runs, also after a failed test, so the device does not keep running.
      - name: Stop the device
        if: always() && env.INSTANCE_UUID != ''
        run: |
          gmsaas instances adbdisconnect "$INSTANCE_UUID" || true
          gmsaas instances stop "$INSTANCE_UUID"
```

## Recipe 2: Docker-Android on a Linux host

[Docker-Android](https://github.com/budtmo/docker-android) (by its maintainer, not by this project) packages an Android emulator, with an optional noVNC view, in a container, ready-made, from another maintainer. The emulator needs hardware virtualization.

| Step | Command | Status |
|---|---|---|
| Host | A Linux machine with KVM (`kvm-ok`, from the `cpu-checker` package, tells you). The README says the image runs on Ubuntu only; on macOS or Windows it needs an Ubuntu virtual machine that supports virtualization. | Verified against the vendor's docs; this project's macOS machine has no `/dev/kvm`, so it cannot run it |
| Image | `budtmo/docker-android:emulator_14.0`; other tags are `emulator_11.0`, `emulator_12.0`, `emulator_13.0` and `emulator_playstore_<version>` | Verified: the `emulator_14.0` tag exists and has a `linux/amd64` image only (checked 2026-12-04 with `docker manifest inspect`); no ARM image, so an ARM host cannot run it |
| Start | `docker run -d --name android-emulator -p 5554:5554 -p 5555:5555 -e EMULATOR_DEVICE="Samsung Galaxy S10" --device /dev/kvm budtmo/docker-android:emulator_14.0` | Verified against the vendor's README (`--device /dev/kvm`, `EMULATOR_DEVICE`) and its control-the-emulator page (publishing 5554 and 5555); not run |
| View the screen (optional) | add `-p 6080:6080 -e WEB_VNC=true`, then open `http://localhost:6080` | Verified against the vendor's README; not run |
| Connect adb | `adb connect <docker-host-address>:5555` (`localhost:5555` on the same machine) | Verified against the vendor's docs; not run |
| Wait for the boot | poll `adb -s <serial> shell getprop sys.boot_completed` until it prints `1` | Untested (general Android practice) |
| Run the tests | `probe test tests/ --device localhost:5555 -y` | Untested |
| Remove | `docker rm -f android-emulator` | Verified (a standard Docker command); not run with this image |

Notes:

- The container is a Linux x86-64 emulator image: on a GitHub-hosted `ubuntu-latest` runner it needs the KVM step that the [Android emulator workflow](/ci-cd/github-actions/#android-emulator-workflow) already uses. Whether that runner exposes `/dev/kvm` to a container this way is **untested** here.
- **Telemetry.** The image's licence is a custom Apache 2.0 licence (copyright 2023, budi utomo). Using the software means accepting that the maintainers collect non-personal usage data (start time, machine details and a location lookup), and they receive a perpetual, royalty-free right to use and publish that data. Read the [licence](https://github.com/budtmo/docker-android/blob/master/LICENSE.md) and decide for your company before you run it in CI. This was read on 2026-12-04; the licence can change.
- The vendor's README has no CI section of its own; it links a Jenkins page that only names a plug-in. The workflow below is built from the README's commands and from the project's own Android emulator workflow.
- The tag is pinned in the example so a new image cannot change a green job. Pin a version tag with its release number (the form `emulator_14.0_<release>`) if you want an exact image.
- The image's registry page shows no overview or port text; the README on GitHub is the source used here.

The workflow is `docs/ci-examples/docker-android.yml` in the repository.

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in your own app repository and replace the placeholders marked CHANGE ME.
#
# What it does: starts the Docker-Android emulator image on a Linux runner with KVM, connects adb to it from the runner,
# installs your debug build, runs the FlutterProbe tests on it and always removes the container at the end.
#
# What it never does: commit, push, approve or merge. The token can only read the repository contents. No secret is used.
#
# Status: not yet run. The image tag was checked to exist (linux/amd64 only) and the docker and adb commands were
# checked against the image's README on 2026-12-04; no container was started, because the machine that wrote this has
# no /dev/kvm. Run it once on a throwaway pull request before relying on it.
name: Probe tests (Docker-Android emulator)

on:
  pull_request:

permissions:
  contents: read

jobs:
  probe:
    runs-on: ubuntu-latest
    timeout-minutes: 45
    env:
      ADB_ADDRESS: localhost:5555
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      - uses: android-actions/setup-android@v3

      # CHANGE ME: pin the version you tested with and add the checksum check the docs describe.
      - name: Install the probe CLI
        run: |
          sudo curl --fail --silent --show-error --location -o /usr/local/bin/probe \
            https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.32.0/probe-linux-amd64
          sudo chmod +x /usr/local/bin/probe

      # The same KVM step as the Android emulator workflow on the GitHub Actions page.
      - name: Enable KVM
        run: |
          echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules
          sudo udevadm control --reload-rules
          sudo udevadm trigger --name-match=kvm

      # CHANGE ME: the Flutter version and the app folder; the APK path below must match.
      - uses: subosito/flutter-action@v2
        with:
          flutter-version: "3.41.4"
      - name: Build the app with the agent
        run: flutter build apk --debug --dart-define=PROBE_AGENT=true

      # 5554 is the emulator console port and 5555 the adb port. The tag is pinned; a new Android version is a new tag.
      - name: Start the emulator container
        run: |
          docker run -d --name android-emulator \
            -p 5554:5554 -p 5555:5555 \
            -e EMULATOR_DEVICE="Samsung Galaxy S10" \
            --device /dev/kvm \
            budtmo/docker-android:emulator_14.0

      # The first boot takes minutes. Wait until Android says it finished booting, then continue.
      - name: Connect adb and wait for the boot
        run: |
          for _ in $(seq 1 60); do
            adb connect "$ADB_ADDRESS" >/dev/null 2>&1 || true
            if [ "$(adb -s "$ADB_ADDRESS" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = "1" ]; then
              echo "booted"; exit 0
            fi
            sleep 10
          done
          docker logs android-emulator | tail -50
          echo "The emulator did not finish booting."; exit 1

      - name: Install the app
        run: adb -s "$ADB_ADDRESS" install -r build/app/outputs/flutter-apk/app-debug.apk

      - name: Run the tests
        run: |
          mkdir -p reports
          probe test tests/ --device "$ADB_ADDRESS" -y --format junit -o reports/results.xml

      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: docker-android-reports
          path: reports/

      - name: Remove the container
        if: always()
        run: docker rm -f android-emulator
```

## Which one to use

| | Genymotion SaaS | Docker-Android |
|---|---|---|
| Where the device runs | In the vendor's cloud | On your own Linux machine or runner |
| What you need | An account, an API token and a recipe | A Linux host with KVM and Docker |
| Works from macOS-only CI | Yes (it is a network device; `gmsaas` installed on macOS here) | No (the image needs Linux and KVM) |
| Cost | Set by the vendor's plan; see the vendor | Your machine; no vendor fee |
| Data leaves your network | Yes, to the vendor | Usage data goes to the image maintainers under the licence above |
| Emulator-only steps | Not available (network serial) | Not available (network serial) |
| Status here | Commands checked, not run | Commands checked, not run |

If you only need an Android emulator in CI, the [Android emulator workflow](/ci-cd/github-actions/#android-emulator-workflow) (`reactivecircus/android-emulator-runner`) is the path the project documents first; use these recipes when you need a device that adb reaches over the network.

## What to confirm before you rely on it

1. `adb devices` lists the device after the connect step, and `probe device list` shows the same serial.
2. A short suite passes on it, and the agent connects (the token is read, no timeout).
3. A failed test still runs the stop or remove step, and nothing is left running afterwards (`gmsaas instances list`, `docker ps`).
4. The first boot fits inside the job's time limit.
