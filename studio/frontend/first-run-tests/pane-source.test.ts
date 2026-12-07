import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { latestAnswer, paneChanged, planPane, VIEW_UNAVAILABLE_NOTE, type ViewAnswer } from "../src/pane-source.ts";
import { paneNote, recordingEndedNote } from "../src/pane-note.ts";
import { recordDisabled, recordReason, type FirstRunInput } from "../src/first-run.ts";

const view = { url: "ws://127.0.0.1:50001/device/v1", token: "t1" };
const HTTP_REASON = "This pane only shows the device: the connection is over HTTP.";
const HTTP_BLOCK = "This connection cannot be recorded from Studio: it is over HTTP.";
const PHYSICAL_REASON = "This pane only shows the device: the device view is the default for a simulator or an emulator only.";

describe("planPane: what the pane does with Studio's answer", () => {
  it("mounts the view Studio names", () => {
    assert.deepEqual(planPane({ enabled: true, ...view }, null), { action: "mount", view, fallbackReason: "", recordBlock: "" });
  });

  it("keeps a view that is already mounted at the same address", () => {
    assert.equal(planPane({ enabled: true, ...view }, view).action, "keep");
  });

  it("mounts again when the address or the token changed", () => {
    assert.equal(planPane({ enabled: true, url: "ws://127.0.0.1:50002/device/v1", token: "t1" }, view).action, "mount");
    assert.equal(planPane({ enabled: true, url: view.url, token: "t2" }, view).action, "mount");
  });

  it("a physical phone or a WiFi connection: the old pane, with the reason, and Record stays on", () => {
    const plan = planPane({ enabled: false, reason: PHYSICAL_REASON }, null);
    assert.deepEqual(plan, { action: "screenshots", view: null, fallbackReason: PHYSICAL_REASON, recordBlock: "" });
    assert.equal(paneNote({ fallbackReason: plan.fallbackReason, viewMounted: false, status: "", input: null }), PHYSICAL_REASON);
  });

  it("turned off (PROBE_STUDIO_DEVICE_VIEW=0): the old pane and no line", () => {
    assert.deepEqual(planPane({ enabled: false }, null), { action: "screenshots", view: null, fallbackReason: "", recordBlock: "" });
  });

  it("a run's reconnect that lost the view: the mounted view goes, the reason shows and Record is off", () => {
    const plan = planPane({ enabled: false, reason: HTTP_REASON, recordBlock: HTTP_BLOCK }, view);
    assert.deepEqual(plan, { action: "screenshots", view: null, fallbackReason: HTTP_REASON, recordBlock: HTTP_BLOCK });
  });

  it("a forced view whose connection can no longer be recorded: the view stays and Record goes off", () => {
    const plan = planPane({ enabled: true, ...view, recordBlock: HTTP_BLOCK }, view);
    assert.equal(plan.action, "keep");
    assert.equal(plan.recordBlock, HTTP_BLOCK);
  });

  it("Studio could not be asked: the pane says so and is not left empty and silent", () => {
    const plan = planPane(null, null);
    assert.deepEqual(plan, { action: "screenshots", view: null, fallbackReason: VIEW_UNAVAILABLE_NOTE, recordBlock: "" });
    assert.match(plan.fallbackReason, /could not start the device view/);
    assert.match(plan.fallbackReason, /clicks here are not sent to the app/);
  });

  it("Studio could not be asked while a view is mounted: the view is left alone", () => {
    assert.equal(planPane(null, view).action, "keep");
  });

  it("the view is on but Studio gave no address or no token: the same line, no mount", () => {
    for (const a of [{ enabled: true }, { enabled: true, url: view.url }, { enabled: true, token: "t1" }, { enabled: true, url: "", token: "" }]) {
      const plan = planPane(a, null);
      assert.equal(plan.action, "screenshots");
      assert.equal(plan.fallbackReason, VIEW_UNAVAILABLE_NOTE);
    }
  });

  it("the view could not start in Studio: Studio's reason is the line", () => {
    const reason = "The device view could not start (no free port): this pane only shows the device, and clicks here are not sent to the app.";
    assert.equal(planPane({ enabled: false, reason }, null).fallbackReason, reason);
  });
});

describe("paneChanged: the window is told when Record's reason changes, not only the line", () => {
  it("is true for a new line or a new record block, false for neither", () => {
    assert.equal(paneChanged({ note: "", recordBlock: "" }, { note: "", recordBlock: "" }), false);
    assert.equal(paneChanged({ note: "", recordBlock: "" }, { note: "x", recordBlock: "" }), true);
    assert.equal(paneChanged({ note: "", recordBlock: "" }, { note: "", recordBlock: HTTP_BLOCK }), true);
    assert.equal(paneChanged({ note: "x", recordBlock: HTTP_BLOCK }, { note: "x", recordBlock: "" }), true);
  });
});

describe("Record follows the record block, not the reason for the old pane", () => {
  const base: FirstRunInput = { loading: false, workspaceOpen: true, fileOpen: true, dirty: false, devicesLoaded: true, deviceCount: 1, bootedCount: 1, deviceSelected: true, deviceBooted: true, connected: true, running: false, listing: "files", adbNote: "", paneNote: "", recording: false, recordBlocked: "" };
  it("a physical phone over a WebSocket has the reason line and can still be recorded", () => {
    const plan = planPane({ enabled: false, reason: PHYSICAL_REASON }, null);
    assert.equal(recordReason({ ...base, paneNote: plan.fallbackReason, recordBlocked: plan.recordBlock }), "");
  });
  it("a connection over HTTP cannot", () => {
    const plan = planPane({ enabled: false, reason: HTTP_REASON, recordBlock: HTTP_BLOCK }, null);
    assert.equal(recordReason({ ...base, paneNote: plan.fallbackReason, recordBlocked: plan.recordBlock }), HTTP_BLOCK);
  });
});

describe("the event that makes the pane ask again", () => {
  // The name is written twice, once in Go and once in the pane: a difference would leave the pane on its old answer after a run's reconnect.
  it("is the one Studio sends, and the pane listens for it and asks again", async () => {
    const { readFileSync } = await import("node:fs");
    const go = readFileSync(new URL("../../deviceview.go", import.meta.url), "utf8");
    const pane = readFileSync(new URL("../src/device-stream.ts", import.meta.url), "utf8");
    const name = /const deviceViewChanged = "([^"]+)"/.exec(go)?.[1];
    assert.equal(name, "deviceview:changed");
    const handler = new RegExp(`EventsOn\\("${name}", \\(\\) => \\{\\s*if \\(connected\\) void syncPane\\(\\);`).test(pane);
    assert.equal(handler, true, "device-stream.ts does not ask again on " + name);
  });
});

describe("the Record button follows the reason Studio gives", () => {
  it("is off with no connection and on for a connection that can be recorded", () => {
    assert.equal(recordDisabled(false, false, ""), true);
    assert.equal(recordDisabled(true, false, ""), false);
  });

  it("is off for a connection that cannot be recorded, until a recording that is going is stopped", () => {
    assert.equal(recordDisabled(true, false, HTTP_BLOCK), true);
    assert.equal(recordDisabled(true, true, HTTP_BLOCK), false); // a recording that is on can always be stopped
  });
});

describe("recordingEndedNote: a recording that ended without a Stop says so, and says what was kept", () => {
  it("names the restart over HTTP and keeps what was recorded", () => {
    const note = recordingEndedNote("http");
    assert.match(note, /^Recording stopped: the app was restarted and the connection is now over HTTP/);
    assert.match(note, /What was recorded so far is kept in the editor\.$/);
  });

  it("never claims that recording goes on, whatever the reason", () => {
    for (const reason of ["http", "", "something else"]) assert.doesNotMatch(recordingEndedNote(reason), /still (are|is) recorded|taps made on the device itself/);
  });
});

describe("latestAnswer: only the answer to the newest question is used", () => {
  const deferred = () => {
    let resolve!: (a: ViewAnswer) => void;
    const promise = new Promise<ViewAnswer>((r) => (resolve = r));
    return { promise, resolve };
  };

  it("drops the answer of an older question that arrives after a newer one", async () => {
    const asks = [deferred(), deferred()];
    let n = 0;
    const seen: ViewAnswer[] = [];
    const asker = latestAnswer(() => asks[n++].promise, (a) => seen.push(a as ViewAnswer));
    const first = asker.sync();
    const second = asker.sync();
    asks[1].resolve({ enabled: false, reason: "second" });
    await second;
    asks[0].resolve({ enabled: true, url: "ws://old", token: "old" });
    await first;
    assert.deepEqual(seen, [{ enabled: false, reason: "second" }]);
  });

  it("drops an answer that is on its way when the connection ends", async () => {
    const ask = deferred();
    const seen: unknown[] = [];
    const asker = latestAnswer(() => ask.promise, (a) => seen.push(a));
    const pending = asker.sync();
    asker.cancel();
    ask.resolve({ enabled: true, url: "ws://gone", token: "t" });
    await pending;
    assert.deepEqual(seen, []);
  });

  it("hands over null when the call fails", async () => {
    const seen: unknown[] = [];
    const warn = console.warn;
    console.warn = () => {};
    try {
      await latestAnswer(() => Promise.reject(new Error("no")), (a) => seen.push(a)).sync();
    } finally {
      console.warn = warn;
    }
    assert.deepEqual(seen, [null]);
  });
});
