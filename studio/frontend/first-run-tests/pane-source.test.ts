import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { createPaneSync, latestAnswer, paneChanged, planPane, VIEW_UNAVAILABLE_NOTE, type MountedView, type PaneActions, type ViewAnswer } from "../src/pane-source.ts";
import { handleRecorderEnded, paneNote, RECORDER_ENDED_EVENT, recordingEndedNote, recordingNote, registerRecorderEnded, type PaneInput } from "../src/pane-note.ts";
import { nextStep, recordDisabled, recordReason, type FirstRunInput } from "../src/first-run.ts";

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

// What the line under the toolbar says while a recording is on, for every state the pane can be in. The pane has no signal for whether the app's
// connection is up (a view that is taken over or a screenshot pane hears nothing of an agent that went away), so it never says taps on the device
// are recorded: it says when they are, in every state but one that ends the recording.
describe("the line during a recording asserts nothing the pane cannot know", () => {
  const base: FirstRunInput = { loading: false, workspaceOpen: true, fileOpen: true, dirty: false, devicesLoaded: true, deviceCount: 1, bootedCount: 1, deviceSelected: true, deviceBooted: true, connected: true, running: false, listing: "files", adbNote: "", paneNote: "", recording: true, recordBlocked: "" };
  const CONDITIONAL = /Clicks in this pane are not recorded; taps made on the device itself are recorded while the app's connection is up\.$/;
  const view: PaneInput = { fallbackReason: "", viewMounted: true, status: "connected", input: true };
  // The line the window shows for a pane state while a recording is on (what main.ts builds from the pane and Studio's record block).
  const line = (p: PaneInput, recordBlock = "") => nextStep({ ...base, paneNote: paneNote(p), recordBlocked: recordBlock });
  const states: Array<[string, PaneInput]> = [
    ["another window took the view over", { ...view, status: "taken" }],
    ["an agent older than 0.26.0", { ...view, input: false }],
    ["the screenshot pane of a phone", { fallbackReason: PHYSICAL_REASON, viewMounted: false, status: "", input: null }],
    ["the view is connecting", { ...view, status: "connecting" }],
    ["the view is reconnecting", { ...view, status: "reconnecting" }],
    ["the view reports an error", { ...view, status: "error" }],
    ["the view is closed", { ...view, status: "closed" }],
  ];

  for (const [name, state] of states) {
    it(`${name}: the one conditional sentence, and no claim that taps are recorded`, () => {
      const text = line(state);
      assert.match(text, CONDITIONAL);
      assert.doesNotMatch(text, /still are/);
      assert.ok(text.startsWith("Recording: " + paneNote(state)), text);
    });
  }

  it("a connection that cannot be recorded says the recording ends, also during the switch to HTTP, and claims nothing", () => {
    for (const state of [{ fallbackReason: HTTP_REASON, viewMounted: false, status: "", input: null } as PaneInput, { ...view, status: "reconnecting" }]) {
      const text = line(state, HTTP_BLOCK);
      assert.match(text, /so the recording ends and what was recorded so far is kept/);
      assert.doesNotMatch(text, /still are|are recorded while/);
    }
  });

  it("keeps the plain note when nothing is recorded", () => {
    const note = paneNote({ ...view, status: "error" });
    assert.equal(nextStep({ ...base, recording: false, paneNote: note }), note);
  });

  it("recordingNote never says taps are still recorded", () => {
    assert.doesNotMatch(recordingNote("x."), /still are/);
    assert.doesNotMatch(recordingNote("x.", true), /still are/);
  });
});

describe("handleRecorderEnded: what the window does when Studio ends a recording", () => {
  const deps = () => {
    const calls: string[] = [];
    return { calls, deps: { finish: async () => { calls.push("finish"); }, say: (m: string) => calls.push("say:" + m) } };
  };

  it("takes the recorded steps first and then says why", async () => {
    const d = deps();
    await handleRecorderEnded(true, "http", d.deps);
    assert.deepEqual(d.calls, ["finish", "say:" + recordingEndedNote("http")]);
  });

  it("does nothing when no recording is on in this window", async () => {
    const d = deps();
    await handleRecorderEnded(false, "http", d.deps);
    assert.deepEqual(d.calls, []);
  });
});

describe("the recording that ends with the app's connection", () => {
  it("says, in words, that the connection was lost and that what was recorded is kept", () => {
    const text = recordingEndedNote("connection");
    assert.match(text, /^Recording stopped: the app's connection was lost\. What was recorded so far is kept in the editor\./);
    assert.match(text, /Connect again and press Record to start a new recording\.$/);
    assert.notEqual(text, recordingEndedNote("http"));
    assert.notEqual(text, recordingEndedNote("something else"));
    assert.doesNotMatch(text, /HTTP/);
  });

  it("says that it was the person's own Disconnect, and not that the app lost its connection", () => {
    const text = recordingEndedNote("disconnected");
    assert.match(text, /^Recording stopped: you disconnected the device\. What was recorded so far is kept in the editor\.$/);
    assert.doesNotMatch(text, /connection was lost/);
    assert.notEqual(text, recordingEndedNote("connection"));
  });

  it("takes the recorded steps first and then says why", async () => {
    const calls: string[] = [];
    await handleRecorderEnded(true, "connection", { finish: async () => { calls.push("finish"); }, say: (m) => calls.push("say:" + m) });
    assert.deepEqual(calls, ["finish", "say:" + recordingEndedNote("connection")]);
  });
});

// main.ts calls registerRecorderEnded(EventsOn, () => recording, ...): the name of the event, that the window's own recording flag is read when the event comes,
// and what the callback does with the reason. The Go constant is recorderEnded in studio/app.go (a Go test pins the same string).
describe("registerRecorderEnded: the window's registration for a recording Studio ended", () => {
  const setup = (recording: { on: boolean }) => {
    const registered: Array<{ event: string; cb: (reason: string) => void }> = [];
    const calls: string[] = [];
    registerRecorderEnded(
      (event, cb) => registered.push({ event, cb }),
      () => recording.on,
      { finish: async () => { calls.push("finish"); }, say: (m) => calls.push("say:" + m) },
    );
    return { registered, calls };
  };
  const settle = () => new Promise<void>((resolve) => setImmediate(resolve));

  it("registers exactly one handler, for the event Studio sends", () => {
    const { registered } = setup({ on: true });
    assert.equal(registered.length, 1);
    assert.equal(registered[0].event, "recorder:ended");
    assert.equal(RECORDER_ENDED_EVENT, "recorder:ended");
  });

  it("takes the steps and says why when a recording is on in this window", async () => {
    const { registered, calls } = setup({ on: true });
    registered[0].cb("connection");
    await settle();
    assert.deepEqual(calls, ["finish", "say:" + recordingEndedNote("connection")]);
  });

  it("reads the recording flag when the event comes, not when it registered", async () => {
    const recording = { on: false };
    const { registered, calls } = setup(recording);
    registered[0].cb("connection");
    await settle();
    assert.deepEqual(calls, [], "no recording yet: nothing happens");
    recording.on = true;
    registered[0].cb("connection");
    await settle();
    assert.deepEqual(calls, ["finish", "say:" + recordingEndedNote("connection")], "a recording started after the registration is ended");
    recording.on = false;
    calls.length = 0;
    registered[0].cb("connection");
    await settle();
    assert.deepEqual(calls, [], "and once it is over, a second event does nothing: a second Stop is harmless");
  });

  it("passes the reason Studio gave on to the sentence", async () => {
    const { registered, calls } = setup({ on: true });
    registered[0].cb("http");
    await settle();
    assert.deepEqual(calls, ["finish", "say:" + recordingEndedNote("http")]);
  });
});

// The pane's call site (device-stream.ts): what it does with Studio's answer, in which order, and what it never does after the connection ended.
describe("createPaneSync: the pane's use of Studio's answer", () => {
  const A: ViewAnswer = { enabled: true, url: view.url, token: view.token };
  const B: ViewAnswer = { enabled: true, url: "ws://127.0.0.1:50002/device/v1", token: "t2" };
  const SCREENSHOTS: ViewAnswer = { enabled: false, reason: HTTP_REASON, recordBlock: HTTP_BLOCK };

  const setup = (answers: Array<Promise<ViewAnswer> | ViewAnswer | Error>) => {
    const log: string[] = [];
    const state = { ready: true, mounted: null as MountedView | null };
    const pending = [...answers];
    const actions: PaneActions = {
      ready: () => state.ready,
      mounted: () => state.mounted,
      keep: (plan, answer) => log.push(`keep(${plan.recordBlock},${answer ? "answer" : "none"})`),
      drop: () => { log.push("drop"); state.mounted = null; },
      showScreenshots: (plan) => log.push(`screenshots(${plan.fallbackReason})`),
      mount: (_plan, v) => { log.push(`mount(${v.token})`); state.mounted = v; },
      cleared: () => log.push("cleared"),
    };
    const sync = createPaneSync(async () => {
      const next = pending.shift()!;
      if (next instanceof Error) throw next;
      return next;
    }, actions);
    return { log, state, ...sync };
  };

  it("mounts the view, keeps it for the same answer, and drops it before it mounts another", async () => {
    const p = setup([A, A, B]);
    await p.sync();
    await p.sync();
    await p.sync();
    assert.deepEqual(p.log, ["drop", "mount(t1)", "keep(,answer)", "drop", "mount(t2)"]);
  });

  it("drops the view before it shows the screenshots", async () => {
    const p = setup([A, SCREENSHOTS]);
    await p.sync();
    await p.sync();
    assert.deepEqual(p.log, ["drop", "mount(t1)", "drop", `screenshots(${HTTP_REASON})`]);
  });

  it("applies nothing once the window is not connected any more", async () => {
    const p = setup([A]);
    p.state.ready = false;
    await p.sync();
    assert.deepEqual(p.log, []);
  });

  it("a question that failed keeps a mounted view, and shows the notice when there is none", async () => {
    const quiet = console.warn;
    console.warn = () => {};
    try {
      const mounted = setup([A, new Error("down")]);
      await mounted.sync();
      await mounted.sync();
      assert.deepEqual(mounted.log, ["drop", "mount(t1)", "keep(,none)"]);
      const none = setup([new Error("down")]);
      await none.sync();
      assert.deepEqual(none.log, ["drop", `screenshots(${VIEW_UNAVAILABLE_NOTE})`]);
    } finally {
      console.warn = quiet;
    }
  });

  it("only the answer to the newest question is applied", async () => {
    let first!: (a: ViewAnswer) => void;
    const slow = new Promise<ViewAnswer>((resolve) => { first = resolve; });
    const p = setup([slow, B]);
    const one = p.sync();
    await p.sync(); // the newer question: answered at once
    first(A); // the older one answers late
    await one;
    assert.deepEqual(p.log, ["drop", "mount(t2)"]);
  });

  it("unmount drops the view, clears the pane, and an answer still on its way is not applied to the next connection", async () => {
    let late!: (a: ViewAnswer) => void;
    const slow = new Promise<ViewAnswer>((resolve) => { late = resolve; });
    const p = setup([slow]);
    const asked = p.sync();
    p.unmount();
    late(A);
    await asked;
    assert.deepEqual(p.log, ["drop", "cleared"]);
  });
});
