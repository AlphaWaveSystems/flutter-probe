import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { enrichError } from "../src/error-hint.ts";

// What Studio's own sentence says when the agent answered and refused the token (studio/wifi_target.go), with the dial error in front of it.
const REFUSED_TOKEN =
  "Error: dial: probelink: dial ws://192.168.100.43:48692/probe?token=***: agent rejected token (HTTP 401): websocket: bad handshake. " +
  "The agent answered but refused the token. Use the latest PROBE_TOKEN= line from the app's console: it changes whenever the app restarts.";

describe("enrichError", () => {
  it("does not say the agent is not running when the agent answered and refused the token", () => {
    const out = enrichError(REFUSED_TOKEN);
    assert.equal(out, REFUSED_TOKEN);
    assert.ok(!out.includes("isn't running"));
    assert.ok(!out.includes("Fix:"));
  });

  it("the guard holds for Studio's sentence alone, and for the dial error alone", () => {
    const alone = "The agent answered but refused the token. Use the latest PROBE_TOKEN= line from the app's console: it changes whenever the app restarts.";
    assert.equal(enrichError(alone), alone);
  });

  it("the guard also holds for the shorter wording the agent's dial error uses", () => {
    const out = enrichError("probelink: dial ws://10.0.0.2:48686/probe?token=***: agent rejected token (HTTP 401): the request was refused");
    assert.ok(!out.includes("isn't running"));
  });

  it("still says the agent is not running when nothing is listening", () => {
    const out = enrichError("dial tcp 10.0.0.2:48686: connect: connection refused");
    assert.ok(out.includes("Fix: the agent process likely isn't running. Start your Flutter app and try again."));
    assert.ok(out.startsWith("dial tcp 10.0.0.2:48686: connect: connection refused"));
  });

  it("keeps the hint for a reset connection and an end of file", () => {
    assert.ok(enrichError("read: connection reset by peer").includes("isn't running"));
    assert.ok(enrichError("unexpected EOF").includes("isn't running"));
  });

  it("keeps the other hints", () => {
    assert.ok(enrichError("iproxy exited").includes("brew install libimobiledevice"));
    assert.ok(enrichError("idevicesyslog failed").includes("idevicesyslog ships with it"));
    assert.ok(enrichError("adb: not found").includes("platform-tools"));
    assert.ok(enrichError("token timeout").includes("--dart-define=PROBE_AGENT=true"));
    assert.ok(enrichError("agent not built with PROBE_AGENT").includes("rebuild your Flutter app"));
  });

  it("leaves any other message as it is, and takes anything that is not a string", () => {
    assert.equal(enrichError("something else went wrong"), "something else went wrong");
    assert.equal(enrichError(new Error("boom")), "Error: boom");
  });
});
