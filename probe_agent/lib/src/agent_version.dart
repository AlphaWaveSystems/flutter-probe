/// Agent version reported in mDNS TXT records, `GET /probe/status`, and the
/// `probe.ping` handshake result (`agent_version`) so the CLI can detect a
/// version mismatch on connect. Dart cannot read its own pubspec.yaml at
/// runtime, so this constant must be bumped by hand in the same commit that
/// bumps the `version:` field in pubspec.yaml — it had drifted to 0.7.0 while
/// pubspec.yaml moved on to 0.9.9 before this file was split out; keep them
/// in sync going forward.
///
/// Lives in its own file (rather than server.dart, where it previously
/// lived) so executor.dart can read it too without an executor.dart <->
/// server.dart import cycle.
const String probeAgentVersion = '0.35.0';

/// Optional features this agent supports, reported in the `probe.ping` handshake as `capabilities`. The CLI refuses a
/// step that needs one the agent does not report, before it sends the step, so an agent without it cannot pass that
/// step by answering ok without doing anything.
const List<String> probeAgentCapabilities = [
  'field_checks',
  'launch_arguments',
  'point_input',
  'press_key',
  'read_text',
  'scoped_selectors',
  'see_filled',
  'see_selected',
  'selector_chains',
  'selector_state',
  // Reads the `smooth` flag of a tap, type or scroll request: a visible press, per-character typing, an animated scroll.
  'smooth',
  'swipe_from',
  'text_match',
  'type_at_caret',
  'waits_for_view_size',
  'webview_js',
];
