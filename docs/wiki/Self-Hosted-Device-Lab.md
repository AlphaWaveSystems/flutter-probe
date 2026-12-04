# Self-Hosted Device Lab Runbook

The full runbook is on the documentation site: [Self-Hosted Device Lab Runbook](https://flutterprobe.dev/ci-cd/self-hosted-device-lab/). It puts the pieces of a team lab of real devices in the order you would set them up, and marks each step as verified in the repository or untested.

In short:

- The lab as a whole (a self-hosted runner holding real devices) has not been run by this project. The pieces are each used on single machines: the WiFi agent, `adb forward` and the `probe test` flags.
- Mac host: Xcode, the Flutter SDK, `probe doctor`, and `probe_version` pinned in `probe.yaml` with `probe validate` as the first step of a job.
- USB hub: a powered hub, short cables, remotely switchable power. No hub model is qualified. USB-C shows intermittent drops during physical iPhone runs (see [iOS Integration Guide](iOS-Integration-Guide)).
- Physical iPhones: use WiFi mode (profile build with `PROBE_AGENT=true` and `PROBE_WIFI=true`, app in the foreground, screen unlocked, Auto-Lock off), then `probe test --host <phone-ip> --token <token> --device <UDID>`. The token is per session: read it from the app console, never store it in a workflow file.
- Android: `adb forward` over USB is verified; `adb tcpip` and wireless debugging are untested.
- Naming: every result records the device name and id; keep an inventory that maps them to labels.
- Runner: a self-hosted GitHub Actions runner on the lab Mac, installed as a service, with a label such as `device-lab`, one job at a time per device. Untested.
- Cleanup: `--clear-data-before-each-test`, `probe device set` values put back (emulators and simulators only), reports uploaded and deleted.

Related: [iOS Integration Guide](iOS-Integration-Guide), [Switching from Maestro Cloud](Switching-From-Maestro-Cloud), [Troubleshooting](Troubleshooting).
