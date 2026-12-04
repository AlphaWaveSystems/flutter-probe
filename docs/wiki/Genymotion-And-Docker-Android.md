# Genymotion SaaS and Docker-Android

The full recipes are on the documentation site: [Genymotion SaaS and Docker-Android](https://flutterprobe.dev/ci-cd/genymotion-and-docker-android/). Two ways to give `probe` an Android device that adb reaches over the network, with example workflows in `docs/ci-examples/genymotion-saas.yml` and `docs/ci-examples/docker-android.yml`.

Status (2026-12-04): neither recipe has been run end to end by this project.

- Genymotion SaaS: `pip3 install gmsaas`, `GENYMOTION_API_TOKEN` (or `gmsaas auth token`), `gmsaas config set android-sdk-path <absolute path>`, `gmsaas instances start <recipe_uuid> <name> --max-run-duration <minutes>`, `gmsaas instances adbconnect --adb-serial-port <port> <instance_uuid>`, then `probe test --device localhost:<port>`, and always `gmsaas instances stop <instance_uuid>`. The options were read from gmsaas 1.16.1's own `--help` and the vendor's documentation; no instance was started (no account used).
- Docker-Android: `budtmo/docker-android:emulator_14.0` (linux/amd64 only, needs `/dev/kvm`, the vendor says Ubuntu only), `docker run ... -p 5554:5554 -p 5555:5555 --device /dev/kvm`, `adb connect <host>:5555`, then `probe test --device localhost:5555`. Not started: the machine used has no KVM. The image's licence collects usage data; read it first.
- Both give a `host:port` serial, so steps that need an `emulator-NNNN` serial (`set airplane mode`, `set location`) do not apply.

Related: [Self-Hosted Device Lab](Self-Hosted-Device-Lab), [Switching from Maestro Cloud](Switching-From-Maestro-Cloud).
