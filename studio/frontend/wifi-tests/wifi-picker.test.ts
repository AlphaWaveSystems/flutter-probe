import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { PICKER_PLACEHOLDER, wifiPickerLabel } from "../src/wifi-picker.ts";

describe("wifiPickerLabel", () => {
  it("uses the announced name when there is one", () => {
    assert.equal(wifiPickerLabel("192.168.100.43:48692", "Samsung SM-G991U1 (Android 15)"), "Samsung SM-G991U1 (Android 15) · WiFi");
  });
  it("shows the address for a connection typed in by hand", () => {
    assert.equal(wifiPickerLabel("192.168.100.43:48692"), "192.168.100.43:48692 · WiFi");
    assert.equal(wifiPickerLabel("192.168.100.43:48692", ""), "192.168.100.43:48692 · WiFi");
    assert.equal(wifiPickerLabel("192.168.100.43:48692", "   "), "192.168.100.43:48692 · WiFi");
  });
  it("is null for a device that is in the list: a serial, a simulator id, anything that is not host:port", () => {
    for (const id of ["RFCT317R1WH", "85C53FA0-F70A-4D6A-B6CD-12642A366C77", "emulator-5554", "", "host:", ":48686", "host:abc", "host:48686x"]) {
      assert.equal(wifiPickerLabel(id, "x"), null, id);
    }
  });
  it("is null when the port is not a port", () => {
    assert.equal(wifiPickerLabel("10.0.0.2:0"), null);
    assert.equal(wifiPickerLabel("10.0.0.2:65536"), null);
    assert.equal(wifiPickerLabel("10.0.0.2:123456"), null);
    assert.ok(wifiPickerLabel("10.0.0.2:65535"));
    assert.ok(wifiPickerLabel("10.0.0.2:1"));
  });
  it("handles an IPv6 address by its last colon", () => {
    assert.equal(wifiPickerLabel("fe80::1:48686"), "fe80::1:48686 · WiFi");
  });
  it("keeps the placeholder the picker has always had", () => {
    assert.equal(PICKER_PLACEHOLDER, "— select device —");
  });
});
