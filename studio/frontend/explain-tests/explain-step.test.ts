import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { ExplainStepSession, explainStepCardModel, explainStepPreviewNote, type ExplainStepDeps, type ExplainStepPreview, type ExplainStepResult } from "../src/explain-step.ts";

const preview = (over: Partial<ExplainStepPreview> = {}): ExplainStepPreview => ({ id: "p1", destination: "m, on this machine", hosted: false, needsConfirm: true, step: "line 4", text: "Sent to: m", ...over });
const result = (over: Partial<ExplainStepResult> = {}): ExplainStepResult => ({ destination: "m, on this machine", hosted: false, step: "line 4", advice: "a", ...over });

function deps(p: ExplainStepPreview, answer: boolean, log: string[]): ExplainStepDeps {
  return {
    preview: async () => (log.push("preview"), p),
    confirm: async () => (log.push("confirm"), answer),
    send: async (id) => (log.push("send:" + id), result()),
  };
}

describe("ExplainStepSession", () => {
  it("shows the preview when Studio says so, and sends only the id of that preview after Send", async () => {
    const log: string[] = [];
    const out = await new ExplainStepSession().run(deps(preview(), true, log));
    assert.deepEqual(log, ["preview", "confirm", "send:p1"]);
    assert.equal(out?.kind, "result");
  });
  it("sends nothing after Cancel", async () => {
    const log: string[] = [];
    const out = await new ExplainStepSession().run(deps(preview(), false, log));
    assert.deepEqual(log, ["preview", "confirm"]);
    assert.equal(out?.kind, "cancelled");
  });
  it("skips the confirmation only when Studio says it is not needed, and keeps no memory of its own", async () => {
    const s = new ExplainStepSession();
    const log: string[] = [];
    await s.run(deps(preview({ needsConfirm: false }), false, log));
    await s.run(deps(preview({ needsConfirm: true }), true, log)); // the same destination: Studio decides, not this side
    assert.deepEqual(log, ["preview", "send:p1", "preview", "confirm", "send:p1"]);
  });
  it("does nothing for a second call while one is running", async () => {
    const s = new ExplainStepSession();
    const log: string[] = [];
    const first = s.run(deps(preview(), true, log));
    assert.equal(await s.run(deps(preview(), true, log)), null);
    await first;
    assert.deepEqual(log, ["preview", "confirm", "send:p1"]);
  });
  it("drops an explanation that was invalidated while it waited: nothing is sent and nothing shows", async () => {
    const s = new ExplainStepSession();
    const log: string[] = [];
    const out = s.run({ ...deps(preview(), true, log), confirm: async () => (s.invalidate(), true) });
    assert.equal((await out)?.kind, "stale");
    assert.deepEqual(log, ["preview"]);
    assert.equal(s.running, false);
  });
  it("shows nothing for an answer that arrives after an invalidation", async () => {
    const s = new ExplainStepSession();
    const out = await s.run({ preview: async () => preview({ needsConfirm: false }), confirm: async () => true, send: async () => (s.invalidate(), result()) });
    assert.equal(out?.kind, "stale");
  });
});

describe("explainStepCardModel", () => {
  it("is advisory, says where it went, and carries the advice as text", () => {
    const m = explainStepCardModel(result({ advice: "<b>x</b>", file: "t.probe", line: 4 }));
    assert.equal(m.title, "Advisory");
    assert.equal(m.place, "local");
    assert.match(m.disclaimer, /changes nothing/);
    assert.deepEqual(m.rows.map((r) => r.kind), ["step", "advice"]);
    assert.equal(m.rows[1].text, "<b>x</b>");
    assert.deepEqual([m.file, m.line], ["t.probe", 4]);
  });
  it("shows the fixed sentence of a stopped answer and no advice", () => {
    const m = explainStepCardModel(result({ advice: undefined, stopped: "The AI provider did not answer in time.", hosted: true }));
    assert.equal(m.place, "hosted");
    assert.deepEqual(m.rows.map((r) => r.kind), ["step", "stopped"]);
  });
  it("says so when there is neither", () => {
    assert.equal(explainStepCardModel(result({ advice: undefined })).rows[1].kind, "empty");
  });
});

describe("explainStepPreviewNote", () => {
  it("names the destination and says a hosted one is shown every time", () => {
    assert.match(explainStepPreviewNote({ destination: "X", hosted: true }), /X \(hosted, not this machine\).*before every Explain this step/);
    assert.match(explainStepPreviewNote({ destination: "X", hosted: false }), /X \(on this machine\).*again when the destination changes/);
  });
});
