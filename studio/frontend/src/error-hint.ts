// enrichError maps known error fragments to a one-line actionable hint. Pure: no DOM, so the node tests run it directly.

export function enrichError(raw: unknown): string {
  const msg = String(raw);
  // The agent answered and said no (a stale or wrong token): it is running, so "the agent process likely isn't running" would send the person the wrong way.
  // Studio's own sentence for it already says what to do.
  if (/agent answered but refused the token|agent rejected token/i.test(msg)) {
    return msg;
  }
  if (/iproxy/i.test(msg)) {
    return `${msg}\n\nFix: brew install libimobiledevice`;
  }
  if (/idevicesyslog/i.test(msg)) {
    return `${msg}\n\nFix: brew install libimobiledevice (idevicesyslog ships with it)`;
  }
  if (/adb/i.test(msg) && /not found|not in PATH/i.test(msg)) {
    return `${msg}\n\nFix: install Android SDK platform-tools and ensure adb is on your PATH`;
  }
  if (/token/i.test(msg) && /(not found|timeout)/i.test(msg)) {
    return `${msg}\n\nFix: confirm your Flutter app is running with --dart-define=PROBE_AGENT=true`;
  }
  if (/PROBE_AGENT/.test(msg)) {
    return `${msg}\n\nFix: rebuild your Flutter app with --dart-define=PROBE_AGENT=true`;
  }
  if (/refused|reset by peer|EOF/i.test(msg)) {
    return `${msg}\n\nFix: the agent process likely isn't running. Start your Flutter app and try again.`;
  }
  return msg;
}
