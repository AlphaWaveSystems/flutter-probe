// What the WiFi overlay says when it has searched for a while and found nothing. Pure: no DOM and no clock of its own (the caller passes the
// platform and owns the timer), so the node tests run it directly. The text is fixed; nothing the network announces is part of it.

/** The search is "slow" after this long without a device: the hint appears. A device found before then means it never does. */
export const WIFI_HINT_AFTER_MS = 10_000;

/** The hint. The macOS sentence is only there on macOS, where the system asks before an app may look at the local network. */
export function searchHintText(onMac: boolean): string {
  const base = "Still searching. Check that the app runs in the foreground, on a profile build started with PROBE_WIFI=true, on the same network as this computer.";
  const mac = " On macOS, also check that Studio is allowed under System Settings > Privacy & Security > Local Network.";
  const manual = " Connect manually below works without discovery.";
  return base + (onMac ? mac : "") + manual;
}
