# Switching from Maestro Cloud

The full guide is on the documentation site: [Switching from Maestro Cloud](https://flutterprobe.dev/comparisons/switching-from-maestro-cloud/). It maps what a Maestro Cloud setup does to the FlutterProbe paths that exist today and marks each one as tested, documented but not re-run, implemented but not verified, or a gap.

In short:

- FlutterProbe has no hosted run service. Run `probe test` in your own CI (GitHub Actions, Codemagic) on devices the job provides.
- A pull request check is the CI job itself: `probe test` exits non-zero on a failed test. `--format junit -o reports/results.xml` feeds a JUnit reporter; `--format json` (with a per-step list), `--format html` / `html-detailed` (one self-contained page), `--video` and `probe report` give an HTML report to upload as an artifact.
- Parallel runs: `--shard 2/4` over CI jobs, `--devices a,b` over devices of one machine, `--shard-split N` (each file on one of N running devices) and `--shard-all N` (the whole suite on each) as in Maestro.
- Your own devices: Android over adb (`adb forward`), a physical iPhone over WiFi (`PROBE_WIFI=true`, `--host`). A self-hosted runner holding them is not a tested setup; see the [Self-Hosted Device Lab](Self-Hosted-Device-Lab) runbook.
- A network Android device (Genymotion SaaS through `gmsaas`, or the Docker-Android image on a Linux host with KVM): see [Genymotion SaaS and Docker-Android](Genymotion-And-Docker-Android); commands checked against the vendors' documentation, not run.
- Rented devices: five farm providers are implemented but none is verified, and they need a relay service that is not in this repository. Firebase Test Lab is being shut down by Google.
- Pull request check, a scheduled long run and Slack, email or issue notifications on failure are recipes in your own workflow: [Pull request check, long runs and notifications](https://flutterprobe.dev/ci-cd/pr-gate-and-notifications/) (written, not run on a hosted runner).
- Gaps: no run-history dashboard, no built-in notifications (only the recipes above), no hosted runs.

Related: [Switching from Maestro](Switching-From-Maestro), [Troubleshooting](Troubleshooting).
