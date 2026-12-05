---
title: "Switching from Maestro Cloud: What to Use Instead"
description: "FlutterProbe has no hosted run service. This page maps what a Maestro Cloud setup does (hosted runs, pull request checks, reports, notifications, parallel runs, devices) to the FlutterProbe paths that exist today, and says which are tested, which are not verified and which are gaps."
---

This page is for a team that runs its Maestro flows on Maestro Cloud and wants to run them as ProbeScript with FlutterProbe. It is blunt about one thing first: **FlutterProbe has no hosted run service today.** You cannot upload a build and a test folder and get a hosted run back. What you can do is run `probe test` in your own CI, on devices your CI owns, and read the result in the CI. This page lists each need, the path that covers it, and how far that path has been checked.

For the flows themselves (command map, ids, agent setup) see [Switching from Maestro](/comparisons/switching-from-maestro/). For the broader comparison see [Why FlutterProbe](/comparisons/why-flutterprobe/).

## How to read the status column

| Status | Meaning |
|---|---|
| **Tested path** | Used by the project itself, or covered by the project's own tests. |
| **Documented, not re-run** | Written from the vendor's or the tool's documentation; it has not been run as written on the infrastructure named. Run it once before relying on it. |
| **Implemented, not verified** | Code exists in the repository; no run on a live account is recorded. |
| **Gap** | Nothing in the repository does this. |

Maestro Cloud's own feature list and limits are Maestro's to state: check [its documentation](https://docs.maestro.dev/maestro-cloud/run-tests-on-maestro-cloud.md) for what your plan includes. This page does not restate them and gives no prices; a price would have to come from a vendor page read on a stated date, and none is quoted here.

## What replaces what

| What you used on Maestro Cloud | FlutterProbe path | Status |
|---|---|---|
| Run the suite on every pull request, without a machine of your own | A CI workflow that builds the app with the agent and runs `probe test`. Complete iOS and Android workflows are on the [GitHub Actions](/ci-cd/github-actions/) page, and [Codemagic](/ci-cd/codemagic/) is covered too. | Documented, not re-run as written on hosted runners |
| One step that installs the tool and runs the tests | The composite action in `actions/probe-test` of the repository: installs the CLI from a release, checks its digest, runs `probe test`, attaches the JUnit report, and fails the job when the tests fail. | Tested locally (asset mapping, arguments); not run on a hosted runner |
| A pass or fail check on the pull request | The workflow job is the check: `probe test` exits non-zero when a test fails, so the job fails and the pull request shows it. Make the job a required check in your repository settings. A full workflow with failure annotations and a summary comment is on [Pull request check, long runs and notifications](/ci-cd/pr-gate-and-notifications/). | Documented, not re-run |
| A test summary on the pull request | `--format junit -o reports/results.xml`, shown by a JUnit reporter action such as `dorny/test-reporter` ([example](/ci-cd/github-actions/#junit-integration)). That action is third-party and not checked by this project. | Documented, not re-run |
| Recordings, screenshots and reports to look at later | `--format json`, `--video`, then `probe report` writes a self-contained HTML folder; upload the folder as a CI artifact. See [Reports](/ci-cd/reports/). | Tested path (report generation); artifact upload documented, not re-run |
| Notifications (chat, email) when a run fails | FlutterProbe sends none itself. Steps in your workflow do it when the job fails: a Slack incoming webhook, an email over your own SMTP server, or a GitHub issue. See [Pull request check, long runs and notifications](/ci-cd/pr-gate-and-notifications/). | Documented, not re-run |
| Parallel runs to shorten the suite | `--shard 2/4` in a CI matrix splits files over jobs; `--parallel` or `--devices <serials>` runs on several devices of one machine (one platform per run); `--shard-split N` and `--shard-all N` are Maestro's flags of the same names (a split by file, or the whole suite on each of N running devices). See [GitHub Actions](/ci-cd/github-actions/#test-sharding) and the [CLI reference](/tools/cli-reference/). | Tested path |
| Run by tag or label | `--include-tags smoke` (or `--tag smoke`), `--exclude-tags slow`. | Tested path |
| Retry a flaky run | `--retry-failed 2`; the pass is reported with its attempt count. | Tested path |
| A fleet of Android and iOS devices you do not own | See "Rented devices" below. | Implemented, not verified, needs a relay that is not in the repository |
| Devices you own | See "Your own devices" below. | Tested path for local devices; a CI runner holding them is untested |
| A dashboard of past runs | **Gap** today. The optional [Probe Cloud preview](/tools/probe-cloud-preview/) can upload a scrubbed report, but the hosted service is not live. JSON reports and [Results in other tools](/ci-cd/analytics-tools/) are the way to keep history now. | Gap |

## Pull request checks on GitHub Actions

This is the closest replacement for the "run on every pull request" part, and it needs no hosted service:

1. A `macos` runner for iOS (an iOS simulator needs macOS) or an `ubuntu` runner with an Android emulator for Android.
2. Build the app with `--dart-define=PROBE_AGENT=true` so the agent is in the build.
3. `probe test tests/ --format junit -o reports/results.xml -y`, or the composite action in `actions/probe-test`.
4. Upload `reports/` as an artifact; publish the JUnit file with a reporter action if you want a summary.

Pin the CLI (`probe_version` in `probe.yaml`, or the action's `version` input) so a runner on another release fails before it touches a device. The workflows and their caveats are on [GitHub Actions](/ci-cd/github-actions/): they were adapted from the project's own and have **not been re-run on hosted runners as written**, so run one once and check the action versions.

## Your own devices

Without a hosted fleet, a lab you run yourself is the way to get real devices in CI:

- **Android over adb.** The CLI bridges the device with `adb forward` and talks to the agent through it; any device `adb devices` lists works the same way on a USB-connected lab machine. See [Android](/platform/android/). `--device <serial>` picks the device, `--devices a,b` runs several in parallel.
- **iPhone over WiFi.** A physical iPhone needs a profile build with `PROBE_WIFI=true` and the device address passed with `--host`. See [iOS](/platform/ios/#physical-iphone-over-wifi-cli-and-studio-what-must-be-true).
- **A runner that holds them.** Register the lab machine as a self-hosted runner of your CI and run the same `probe test` command there. This combination has not been run by this project: the pieces (adb, WiFi agent, the CLI) are each tested locally, the self-hosted runner setup is yours to check. The [Self-Hosted Device Lab Runbook](/ci-cd/self-hosted-device-lab/) walks through the lab step by step and marks each step as verified or untested.
- **A network Android device.** A Genymotion SaaS virtual device through `gmsaas`, or the Docker-Android emulator image on a Linux host with KVM, appears in adb as `localhost:<port>`. Both recipes, with example workflows, are on [Genymotion SaaS and Docker-Android](/ci-cd/genymotion-and-docker-android/); the commands are checked against the vendors' documentation and neither has been run end to end.
- **Docker for Android emulators.** `docker/` in the repository has a Dockerfile for Ubuntu with the Flutter and Android SDKs. Nothing built from it is published, it has **not been verified** (its own README says so), and containers cannot run the iOS simulator.

Keep a short list of what the lab is: name every device a result ran on. Reports already record the device name and id, so a failure points at one device.

## Rented devices (cloud device farms)

The repository has providers for BrowserStack App Automate, AWS Device Farm, Sauce Labs Real Device Cloud, LambdaTest (TestMu AI) and Firebase Test Lab. Read the caveats before planning around them:

- **None is verified on a live account.** Each is "implemented, not verified"; the [cloud device farms](/tools/cloud-farms/) page records what was compared with each vendor's documentation and where it did not match.
- **A relay is required, and it is not in the repository.** No farm lets the CLI connect into a rented device, so the agent connects out to a relay service and the CLI connects to the same one. The hosted Probe Cloud service that would provide it is not live. Until you operate a compatible relay, an end-to-end farm run is not possible.
- **Firebase Test Lab is being shut down by Google** (announced for 2027-09-30, per Google's page read on 2026-10-14). The provider here is Android only and uses Robo tests; a replacement is not built.
- **Maestro Cloud itself is not a FlutterProbe provider.** It runs Maestro flows only. Keep it for your Maestro flows while you migrate, then switch the job over.

If you need rented devices today and cannot run a relay, this is a real gap: the supported choice is local devices, your own lab or CI-hosted emulators and simulators.

## Gaps, stated plainly

- No hosted run service and no run history dashboard.
- No built-in notifications: they are steps in your own workflow (recipes are written, not run on a hosted runner).
- No farm provider is verified, and the relay they need is not shipped.
- The GitHub Actions workflows and the composite action have not run on a hosted runner as written.
- A self-hosted runner with real devices is not a tested configuration (the [runbook](/ci-cd/self-hosted-device-lab/) says which steps are untested).

If one of these blocks your move, [open an issue](https://github.com/AlphaWaveSystems/flutter-probe/issues) that says which, so it is counted.

## A move that keeps both running

1. Convert the flows with `probe migrate maestro` ([guide](/comparisons/switching-from-maestro/)) and get one flow green locally.
2. Add the pull request workflow above on one platform and keep Maestro Cloud running for the Maestro flows.
3. Add sharding and JUnit reporting; make the job a required check.
4. When the converted suite has been green in CI for as long as you need to trust it, stop the Maestro Cloud runs.
