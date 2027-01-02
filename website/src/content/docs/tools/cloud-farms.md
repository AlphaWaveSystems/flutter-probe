---
title: Cloud device farms
description: What FlutterProbe's cloud device farm providers do today, what was checked against each vendor's documentation, what is not verified, and what the relay requirement means.
---

FlutterProbe has code for five cloud device farms. This page says what that code does, what was checked against each vendor's own documentation on 2026-10-14, and what has **not** been shown to work. Everything here is "implemented, not verified on a live account": no farm run has been recorded for this project, so no provider is described as supported beyond that.

The farms are optional. Local emulators, simulators and physical devices are the tested path.

## Support level

| Provider | `--cloud-provider` | Platforms in the code | Support level |
|---|---|---|---|
| BrowserStack App Automate | `browserstack` | Android, iOS | Implemented, not verified on a live account |
| AWS Device Farm | `aws` | Android, iOS | Implemented, not verified on a live account |
| Sauce Labs Real Device Cloud | `saucelabs` | Android, iOS | Implemented, not verified on a live account |
| LambdaTest (now TestMu AI) real devices | `lambdatest` | Android, iOS | Implemented, not verified on a live account |
| Firebase Test Lab | `firebase` | Android only (Robo test) | Implemented, not verified, **deprecated by Google** |

## What a cloud run needs: a relay

No farm lets your computer connect to a port inside the app on a rented device. FlutterProbe's cloud mode therefore works the other way round: the agent in the app connects **out** to a relay, and the CLI connects to the same relay.

- The relay is a service that implements `POST /api/v1/relay/sessions` at `cloud.url` (see `internal/cloud/relay.go`). **The relay server is not part of this repository, and the hosted Probe Cloud service is not live.** Until you operate a compatible relay, an end-to-end farm run is not possible. Without a relay the providers' direct port forwarding returns an error that says so.
- The agent must be built with `PROBE_RELAY_URL` and `PROBE_RELAY_TOKEN`, so the relay session is created before the build (`--relay-url`, `--relay-token`). `PROBE_RELAY_TOKEN` is the session's agent token; `--relay-token` is its CLI token, a different value.
- **Keep secrets off the command line.** A command line is visible to other users in the process list and stays in shell history. `probe test` reads `--cloud-key`, `--cloud-secret` and `--relay-token` from `PROBE_CLOUD_KEY`, `PROBE_CLOUD_SECRET` and `PROBE_RELAY_CLI_TOKEN` when the flag is not given (a flag that is given wins). The CLI token's variable is not `PROBE_RELAY_TOKEN`, so a job that exports the agent token for the build does not hand it to the CLI.
- Whether each farm allows the device to make that outbound connection, and how real iOS devices re-sign the app, was not tested. Check your plan with the vendor.

## What was checked against the vendors' documentation

Read 2026-10-14; BrowserStack's stop call, Sauce Labs' upload and the LambdaTest section again on 2027-01-01. "Matches" means the request our code sends is the one the page describes; it is not a test against a live account.

### BrowserStack App Automate
- **Upload.** Matches: `POST https://api-cloud.browserstack.com/app-automate/upload`, basic auth, multipart `file`, response `app_url` (`bs://...`). [Apps API](https://www.browserstack.com/docs/app-automate/api-reference/appium/apps)
- **Devices.** Matches: `GET /app-automate/devices.json`, fields `device`, `os`, `os_version`. [Devices API](https://www.browserstack.com/docs/app-automate/api-reference/appium/devices)
- **Session details.** Matches: `GET /app-automate/sessions/{id}.json` with `video_url`. [Sessions API](https://www.browserstack.com/docs/app-automate/api-reference/appium/sessions)
- **Stop (fixed).** We end a session with the WebDriver `DELETE`, as `driver.quit` does. An earlier version also sent status `completed` to `PUT .../sessions/{id}.json`, which takes only `passed` or `failed` and does not stop anything; that call is gone ([#435](https://github.com/AlphaWaveSystems/flutter-probe/issues/435)). A stop that the farm refuses is printed as a warning.
- **Hub.** Matches: `https://hub-cloud.browserstack.com/wd/hub` ([Java guide](https://browserstack.com/docs/app-automate/appium/getting-started/java/integrate-your-tests-legacy)). `platformName`, `appium:deviceName`, `appium:platformVersion` and `bstack:options` are in the vendor's W3C sample ([Appium 2 guide](https://www.browserstack.com/docs/app-automate/appium/references/appium-2-migration-doc)).
- **Not confirmed.** The W3C name of the app capability (we send `appium:app`).

### AWS Device Farm
- **Mismatch (fixed).** `CreateRemoteAccessSession` was sent without `appArn`, so the uploaded app was never installed; and `remoteDebugEnabled` is not in the documented request. The call now sends `appArn` when the upload returned an ARN. [CreateRemoteAccessSession](https://docs.aws.amazon.com/devicefarm/latest/APIReference/API_CreateRemoteAccessSession.html)
- **Note.** The API documents a managed Appium endpoint (`endpoints.remoteDriverEndpoint`); FlutterProbe does not use it. Device Farm is available in `us-west-2` only. [What is AWS Device Farm](https://docs.aws.amazon.com/devicefarm/latest/developerguide/welcome.html)
- **Not confirmed.** Upload, device listing and artifact calls were not compared line by line.

### Sauce Labs Real Device Cloud
- **Upload (fixed).** `POST /v1/storage/upload`, form fields `payload` and `name`. The page lists both as required; an earlier version sent `payload` only ([#436](https://github.com/AlphaWaveSystems/flutter-probe/issues/436)). Data centers `api.us-west-1.saucelabs.com` and `api.eu-central-1.saucelabs.com`. [Storage API](https://docs.saucelabs.com/dev/api/storage/)
- **App reference.** Matches: `storage:<file id>`. [App storage](https://docs.saucelabs.com/mobile-apps/app-storage/)
- **Devices and jobs.** Matches: `GET /v1/rdc/devices`, `/v1/rdc/jobs`, `/v1/rdc/jobs/{id}`. The page also lists `PUT /v1/rdc/jobs/{id}/stop`, which we do not use (we end the Appium session instead). [RDC API](https://docs.saucelabs.com/dev/api/rdc/)
- **Not confirmed.** The Appium endpoint and capability names.

### LambdaTest (TestMu AI)
The vendor has renamed itself TestMu AI. Its real-device reference differed from our requests in four places, which are fixed ([#437](https://github.com/AlphaWaveSystems/flutter-probe/issues/437)):

- **Upload.** `POST https://manual-api.lambdatest.com/app/upload/realDevice`, form fields `appFile` and `name`, response `app_url` (`lt://...`). [Upload](https://www.testmuai.com/support/api-doc/app-automation-api-real-devices/application-appium/upload-application-to-a-real-device-server-1/)
- **Devices.** `GET https://mobile-api.lambdatest.com/mobile-automation/api/v1/list?region=us`, with the region `us`, `eu` or `ap` (`region` under `cloud.credentials`, default `us`). No `probe` command calls this list today, so `region` changes nothing in a run. **Not confirmed:** the shape of the answer; we read `deviceName`, `platformName` and `platformVersion`. [Device list](https://www.testmuai.com/support/docs/app-testing-apis/)
- **Session.** Hub `https://mobile-hub.lambdatest.com/wd/hub`, with the app and the device in `lt:options`. [Appium sample](https://www.testmuai.com/support/docs/appium-python/)
- **Video.** `GET .../mobile-automation/api/v1/sessions/{id}/video`, field `url`. The page's own example names another host than its server list; we use the one in the list. [Session video](https://www.testmuai.com/support/api-doc/app-automation-api-real-devices/session/fetch-recorded-video-of-a-test-session-id-server-2/)
- **Stop.** We end the Appium session, as the samples' `driver.quit()` does. The reference also lists a call that stops a running session, which we do not use.

### Firebase Test Lab (deprecated)
Google's page says: "Firebase Test Lab is deprecated and will be fully shut down on September 30, 2027." It points to the Developer Device Platform on Google Cloud. [Test Lab](https://firebase.google.com/docs/test-lab); [migration guide](https://docs.cloud.google.com/developer-device-platform/device-run/migrate)

`probe test --cloud-provider firebase` now prints this notice. What to know before migrating:

- The Developer Device Platform is driven by `gcloud beta device-run`. Its migration guide lists Android instrumentation tests and iOS XCTest, and does not mention Robo tests, Appium, real iOS devices or a REST API.
- FlutterProbe's provider starts a **Robo** test on Android devices and keeps the app alive while the agent talks to the relay. A replacement therefore needs a design of its own; it is not a drop-in change. A replacement provider is tracked in [#434](https://github.com/AlphaWaveSystems/flutter-probe/issues/434) and is not built.
- Until you migrate, keep local devices or another farm in your plan.

## Maestro Cloud

Maestro Cloud runs **Maestro flows**: its documentation describes uploading "your Maestro tests" with an app build (an Android APK, or an iOS simulator `.app`) and the flow files. [Maestro Cloud](https://docs.maestro.dev/maestro-cloud/run-tests-on-maestro-cloud.md) ProbeScript tests cannot run there, and FlutterProbe has no Maestro Cloud provider. If you use Maestro Cloud, keep your Maestro flows for it. If you want your suite in ProbeScript, `probe-convert` translates Maestro tests (see [probe-convert](/tools/probe-convert/)) so you can run them with FlutterProbe on your own devices and CI. What replaces each Maestro Cloud feature, and which parts are gaps, is on [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/).

## Where this goes next

Verifying a provider needs a live account on that farm. Until a run is recorded, the support level stays "implemented, not verified". See [#438](https://github.com/AlphaWaveSystems/flutter-probe/issues/438) and the open issues labelled `area/cloud`.
