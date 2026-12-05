# Switching from Maestro

The full guide, with the command map, the id rules, the agent setup, what the converter cannot do and the CI equivalents, is on the documentation site: [Switching from Maestro](https://flutterprobe.dev/comparisons/switching-from-maestro/).

In short:

- `probe migrate maestro .maestro/ --output tests/` converts the flows, lints each output file and prints a verdict per file. It exits non-zero when a file fails. Every option key ProbeScript has no form for (`longPress`, `repeat`, `waitToSettleTimeoutMs`, ...) and every unconverted flow header key (`jsEngine`, `properties`) is named in a warning, the summary counts TODO steps and warning steps, and `--strict` exits non-zero when any step was lost or approximated. The `migrate_maestro` MCP tool does the same for an AI agent. With `--format annotations` (experimental) the flows are written as annotated Dart for `flutter_probe_annotation` instead (see the Annotations page); steps with no annotation form stay as `// TODO(migrate)` comments.
- A Maestro `id:` becomes `#id` and matches a string `ValueKey` or a `Semantics(identifier:)` of the app exactly. An id with `-`, `.` or `:` is valid in ProbeScript, but the converter leaves it as a TODO for you to write.
- The agent (`flutter_probe_agent`) is built into the app and switched on with `--dart-define=PROBE_AGENT=true`; Maestro tests the unmodified app.
- Maestro waits for elements implicitly. Run `probe test tests/ --implicit-wait 7s` (or set `defaults.implicit_wait` in `probe.yaml`).
- A plain `launchApp` becomes `restart the app` (Maestro stops a running app first); `stopApp: false` is `open the app`. `retry: {maxRetries: N}` becomes `retry N+1 times` because Maestro counts the repeats after the first run. `openLink` is `open link`, `stopApp` and `killApp` are `kill the app`, `clearState` is `clear app data`, and `repeat` with a script `while`, a `swipe` with a `start` but no `end`, and a `setPermissions` for another app are `# TODO` lines.
- `launchApp` options convert (`clearState`, `clearKeychain`, `stopApp`, `permissions`, `arguments`, `appId`); `arguments` become `open the app with ...`, written once per platform inside `if platform is ios` / `otherwise` because iOS and Android read launch arguments in different forms, and anything that cannot convert is a `# TODO` line with a warning. The full mapping is on the Switching from Maestro page of the website.
- JavaScript (`evalScript`, `runScript`, a JavaScript `assertTrue`), `copyTextFrom`, a `launchApp` permission set to `unset` and a few selector keys (`index`, `traits`, sizes) become `# TODO` lines.

Related: [Troubleshooting](Troubleshooting), [Development Setup](Development-Setup).
