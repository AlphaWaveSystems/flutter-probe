import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { versionWarningToast } from "../src/version-warning.ts";

describe("versionWarningToast", () => {
  it("shows the warning of a connected status, and nothing else", () => {
    const w = "Studio v0.34.0 and the app's agent v0.26.1 are different versions.";
    assert.deepEqual(versionWarningToast({ connected: true, versionWarning: w }), { message: w, durationMs: 15000 });
    assert.equal(versionWarningToast({ connected: false, versionWarning: w }), null); // a disconnect never shows one
    assert.equal(versionWarningToast({ connected: true }), null);
    assert.equal(versionWarningToast({ connected: true, versionWarning: "" }), null);
    assert.equal(versionWarningToast(undefined), null);
    assert.equal(versionWarningToast(null), null);
  });
});

// Every way of connecting ends in the connection:changed event, and that handler is the only place the warning is shown. A connect path that showed it
// itself would show it twice; a path that did not go through the event would show nothing. So main.ts holds the warning in the type and in the handler only.
describe("the version warning has one place in the window", () => {
  const src = readFileSync(new URL("../src/main.ts", import.meta.url), "utf8");
  it("is read from a status in the type and in the connection:changed handler, and nowhere else", () => {
    const uses = src.split("\n").filter((l) => /\bversionWarning\b/.test(l) && !l.trim().startsWith("//"));
    assert.equal(uses.length, 1, `versionWarning is used outside the type: ${uses.join(" | ")}`); // only the field of ConnectionStatus
    const calls = src.split("\n").filter((l) => /versionWarningToast\(/.test(l));
    assert.equal(calls.length, 1, "versionWarningToast is called in exactly one place");
    const at = src.indexOf('EventsOn("connection:changed"');
    assert.ok(at > 0 && src.indexOf("versionWarningToast(status)") > at && src.indexOf("versionWarningToast(status)") < at + 700, "the one call is in the connection:changed handler");
  });
});
