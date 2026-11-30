// The phone that Studio is connected to over WiFi is not one of the devices Studio lists itself (simulators, emulators, USB phones), so the
// toolbar's device picker would still say "select device" while the window shows it connected. This is what the picker shows instead. Pure: no
// DOM, so the node tests run it directly.

/** What the picker's first entry says when no phone is connected over WiFi. */
export const PICKER_PLACEHOLDER = "— select device —";

/**
 * The label for a connection whose device id is `host:port` (what a WiFi connection is named), or null when the id is not of that shape (a
 * simulator, an emulator or a USB phone: those are in the list). `name` is the name the phone announced, when it was found by discovery; a
 * connection typed in by hand has none, and the address is shown.
 */
export function wifiPickerLabel(deviceId: string, name?: string): string | null {
  const m = /^(.+):([0-9]{1,5})$/.exec(deviceId);
  if (!m) return null;
  const port = Number(m[2]);
  if (port < 1 || port > 65535) return null;
  const shown = name && name.trim() !== "" ? name.trim() : deviceId;
  return `${shown} · WiFi`;
}
