import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { searchHintText, WIFI_HINT_AFTER_MS } from "../src/wifi-search-hint.ts";

describe("WIFI_HINT_AFTER_MS", () => {
  it("is ten seconds: long enough for a first query to be answered, short enough that a silent wait is not mistaken for a hang", () => {
    assert.equal(WIFI_HINT_AFTER_MS, 10_000);
  });
});

describe("searchHintText", () => {
  it("names the foreground, the profile build with PROBE_WIFI and the same network, and points to manual connect", () => {
    const t = searchHintText(false);
    for (const part of ["foreground", "profile build", "PROBE_WIFI=true", "same network", "Connect manually"]) assert.ok(t.includes(part), `missing: ${part}`);
  });
  it("mentions the macOS Local Network setting only on macOS", () => {
    assert.ok(searchHintText(true).includes("Privacy & Security > Local Network"));
    assert.ok(!searchHintText(false).includes("macOS"));
    assert.ok(!searchHintText(false).includes("Local Network"));
  });
  it("is plain ASCII text with no opening angle bracket (it is set as text, and nothing in it is markup)", () => {
    for (const onMac of [true, false]) {
      const t = searchHintText(onMac);
      assert.ok(/^[\x20-\x7e]+$/.test(t), t);
      assert.ok(!t.includes("<"), t);
    }
  });
});
