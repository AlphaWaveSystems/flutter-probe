import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { buildStep, inBody, nameFor, NOT_IN_BODY, offersFor, placeInsert, planInsert, planStepInsert, planTapInsert, STATES, validName } from "../src/device-view/insertStep.ts";
import type { InsertPlan, StepRequest } from "../src/device-view/insertStep.ts";
import { scopeFor, selectorFor } from "../src/device-view/selector.ts";

const node = (o: object) => ({ key: null, text: null, label: null, type: "Text", ...o });

describe("planTapInsert", () => {
  it("puts the step on a new line below a statement, with its indentation", () => {
    assert.deepEqual(planTapInsert("  open the app", '"Login"'), { column: 14, text: '\n  tap "Login"' });
  });
  it("fills a blank line in place and keeps its indentation", () => {
    assert.deepEqual(planTapInsert("    ", "#save"), { column: 4, text: "tap #save" });
    assert.deepEqual(planTapInsert("", "#save"), { column: 0, text: "tap #save" });
  });
  it("refuses an empty selector or one with a line break", () => {
    assert.equal(planTapInsert("  open the app", ""), undefined);
    assert.equal(planTapInsert("  open the app", '"a"\n  tap "b"'), undefined);
  });
  it("a device text with a quote, backslash and newline stays one tap statement", () => {
    const sel = selectorFor(node({ text: 'Say "hi"\\\n  run bad' }));
    const plan = planTapInsert("  open the app", sel)!;
    assert.equal(plan.text.split("\n").length, 2); // the leading newline plus one line
    assert.ok(plan.text.endsWith(sel));
  });
});

describe("planStepInsert", () => {
  it("writes a see step the same way as a tap step", () => {
    assert.deepEqual(planStepInsert("see", "  open the app", '"Welcome"'), { column: 14, text: '\n  see "Welcome"' });
    assert.deepEqual(planStepInsert("see", "", "#title"), { column: 0, text: "see #title" });
  });
  it("planTapInsert is the tap case", () => {
    assert.deepEqual(planTapInsert("  open the app", "#a"), planStepInsert("tap", "  open the app", "#a"));
  });
  it("refuses a selector with a line break for see too", () => {
    assert.equal(planStepInsert("see", "", '"a"\nrun x'), undefined);
  });
});

// ---- FP-293: the newer step forms ----

interface FormCase {
  name: string;
  request: Record<string, unknown>;
  line: string | null;
}
const FORMS: FormCase[] = JSON.parse(readFileSync(new URL("../../../testdata/step-forms.json", import.meta.url), "utf8"));

describe("buildStep: the table shared with the Go parse test (testdata/step-forms.json)", () => {
  for (const c of FORMS) {
    it(c.name, () => {
      const r = { ...c.request } as Record<string, unknown>;
      if (r.form === "tap-at") {
        r.xPct = r.xPct ?? Number.NaN;
        r.yPct = r.yPct ?? Number.NaN;
      }
      const got = buildStep(r as unknown as StepRequest);
      assert.equal(got ?? null, c.line);
    });
  }
  it("the table has a refused and a written case for every form", () => {
    for (const form of ["tap", "see", "wait", "see-state", "tap-in", "store", "tap-at"]) {
      assert.ok(FORMS.some((c) => c.request.form === form && c.line !== null), `${form} written`);
    }
    for (const form of ["tap", "see-state", "tap-in", "store", "tap-at", "wait"]) {
      assert.ok(FORMS.some((c) => c.request.form === form && c.line === null), `${form} refused`);
    }
  });
});

describe("state checks", () => {
  it("offers the seven states of the grammar and no other", () => {
    assert.deepEqual([...STATES], ["enabled", "disabled", "checked", "focused", "selected", "filled", "empty"]);
  });
});

describe("store names", () => {
  it("nameFor turns an id or a text into a word the parser accepts", () => {
    assert.equal(nameFor("#total-price"), "total_price");
    assert.equal(nameFor('"Total price"'), "total_price");
    assert.equal(nameFor("#row:3"), "row_3");
  });
  it("nameFor falls back to value when nothing usable is left or the name is one the parser manages", () => {
    assert.equal(nameFor('"123"'), "value");
    assert.equal(nameFor('"!!!"'), "value");
    assert.equal(nameFor("#clipboard"), "value");
    assert.equal(nameFor("#response_code"), "value");
    assert.equal(nameFor('"Ünïcode"'), "n_code");
  });
  it("nameFor is at most 24 characters and never ends with an underscore", () => {
    const n = nameFor('"a very long label that goes on and on and on"');
    assert.ok(n.length <= 24 && !n.endsWith("_") && validName(n), n);
  });
  it("validName refuses what the parser refuses", () => {
    for (const bad of ["", "A", "1a", "a b", "clipboard", "response", "response_x"]) assert.equal(validName(bad), false, bad);
    assert.equal(validName("total_2"), true);
  });
});

describe("offersFor", () => {
  const at = { xPct: 40, yPct: 60 };
  it("a widget with a keyed parent offers the scoped tap, wait, store, the seven state checks and the point", () => {
    assert.deepEqual(offersFor({ selector: '"Buy"', scope: "#card_a", ...at }), [
      'tap "Buy" in #card_a',
      'wait until "Buy" appears',
      'store text of "Buy" as buy',
      ...STATES.map((s) => `see "Buy" is ${s}`),
      "tap at 40%,60%",
    ]);
  });
  it("without a keyed parent there is no scoped tap", () => {
    const o = offersFor({ selector: "#save", ...at });
    assert.ok(!o.some((l) => l.includes(" in #")));
    assert.ok(o.includes("see #save is disabled"));
  });
  it("a disabled button gets `see ... is disabled` offered, whatever its state is now", () => {
    assert.ok(offersFor({ selector: '"Submit"', ...at }).includes('see "Submit" is disabled'));
  });
  it("an empty canvas (no selector) offers the point tap only", () => {
    assert.deepEqual(offersFor({ selector: null, xPct: 12.4, yPct: 99.6 }), ["tap at 12%,100%"]);
  });
  it("every offered line is one line", () => {
    const hostile = selectorFor(node({ text: 'a "b"\n  run x\r\nc' }));
    for (const l of offersFor({ selector: hostile, scope: "#card", ...at })) assert.ok(!/[\r\n]/.test(l), l);
  });
});

describe("scopeFor", () => {
  const tree = [
    { i: 0, p: -1, key: "root", type: "Scaffold", x: 0, y: 0, w: 100, h: 100 },
    { i: 1, p: 0, key: "card_a", type: "Card", x: 0, y: 0, w: 100, h: 50 },
    { i: 2, p: 1, key: null, type: "Row", x: 0, y: 0, w: 100, h: 20 },
    { i: 3, p: 2, key: null, type: "ElevatedButton", x: 5, y: 5, w: 40, h: 10 },
    { i: 4, p: 0, key: "bad key", type: "Card", x: 0, y: 50, w: 100, h: 50 },
    { i: 5, p: 4, key: null, type: "ElevatedButton", x: 5, y: 55, w: 40, h: 10 },
  ];
  it("is the nearest keyed widget above", () => {
    assert.equal(scopeFor(tree, tree[3]), "#card_a");
  });
  it("skips an ancestor whose key the chip cannot write as an id", () => {
    assert.equal(scopeFor(tree, tree[5]), "#root");
  });
  it("finds the node by what it is, not by its index (a hit-test reply numbers its own list)", () => {
    const fromHit = { type: "ElevatedButton", key: null, x: 5, y: 5, w: 40, h: 10 };
    assert.equal(scopeFor(tree, fromHit), "#card_a");
  });
  it("a node that is not in the tree has no scope", () => {
    assert.equal(scopeFor(tree, { type: "ElevatedButton", key: null, x: 1, y: 1, w: 1, h: 1 }), undefined);
  });
  it("a keyed widget more than 200 levels up is not looked for (the tree comes from a device)", () => {
    const chain = Array.from({ length: 300 }, (_, k) => ({ i: k, p: k - 1, key: k === 0 ? "far" : null, type: `W${k}`, x: 0, y: 0, w: 1, h: 1 }));
    assert.equal(scopeFor(chain, chain[299]), undefined);
    assert.equal(scopeFor(chain, chain[150]), "#far");
  });
  it("a tree that loops is not walked for ever", () => {
    const loop = [
      { i: 0, p: 1, key: null, type: "A", x: 0, y: 0, w: 1, h: 1 },
      { i: 1, p: 0, key: null, type: "B", x: 0, y: 0, w: 1, h: 1 },
    ];
    assert.equal(scopeFor(loop, loop[0]), undefined);
  });
});

// FP-312: the step goes into the body it belongs to, whatever line the cursor is on.
describe("planInsert", () => {
  const doc = ['test "login"', "  open the app", "  tap #a", "", 'test "other"'];
  const apply = (lines: string[], index: number, step = "see #x") => {
    const plan = planInsert(step, lines, index)!;
    const at = index + (plan.lineOffset ?? 0);
    const out = [...lines];
    out[at] = out[at].slice(0, plan.column) + plan.text + out[at].slice(plan.column);
    return out.join("\n").split("\n");
  };
  it("on a step: a new line below, with the step's indentation", () => {
    assert.deepEqual(apply(doc, 2).slice(0, 5), ['test "login"', "  open the app", "  tap #a", "  see #x", ""]);
  });
  it("on the test header: the first line of the body, with the indent of the body", () => {
    assert.deepEqual(apply(doc, 0).slice(0, 3), ['test "login"', "  see #x", "  open the app"]);
  });
  it("on the header, a body indented by four takes four", () => {
    assert.deepEqual(apply(['test "t"', "    open the app"], 0), ['test "t"', "    see #x", "    open the app"]);
  });
  it("on the header of an empty test: one level below the header", () => {
    assert.deepEqual(apply(['test "t"'], 0), ['test "t"', "  see #x"]);
    assert.deepEqual(apply(['test "t"', "", 'test "u"', "  open the app"], 0).slice(0, 2), ['test "t"', "  see #x"]);
  });
  it("on the header of a test whose body starts with its tags: after the tags", () => {
    assert.deepEqual(apply(['test "t"', "  @smoke @ui", "  open the app"], 0), ['test "t"', "  @smoke @ui", "  see #x", "  open the app"]);
  });
  it("on an empty line inside the body: the line takes the indentation of the line above", () => {
    assert.deepEqual(apply(["test \"t\"", "  open the app", "", "  tap #a"], 2), ['test "t"', "  open the app", "  see #x", "  tap #a"]);
  });
  it("on an empty line right below the header: the indent of the body", () => {
    assert.deepEqual(apply(['test "t"', "", "  tap #a"], 1), ['test "t"', "  see #x", "  tap #a"]);
  });
  it("on a line of spaces: it keeps the spaces", () => {
    assert.deepEqual(apply(['test "t"', "  open the app", "      "], 2), ['test "t"', "  open the app", "      see #x"]);
  });
  it("on the last line of the file, with or without a final newline", () => {
    assert.deepEqual(apply(['test "t"', "  tap #a"], 1), ['test "t"', "  tap #a", "  see #x"]);
    assert.deepEqual(apply(['test "t"', "  tap #a", ""], 2), ['test "t"', "  tap #a", "  see #x"]);
  });
  it("in a file that indents with tabs: a tab for an empty test, the tab of the body otherwise", () => {
    assert.deepEqual(apply(['test "a"', "\topen the app", 'test "b"'], 2), ['test "a"', "\topen the app", 'test "b"', "\tsee #x"]);
    assert.deepEqual(apply(['test "a"', "\topen the app", "", 'test "b"'], 0).slice(0, 2), ['test "a"', "\tsee #x"]);
  });
  it("on an empty line at the top of the file: no indentation", () => {
    assert.deepEqual(apply(["", 'test "t"'], 0), ["see #x", 'test "t"']);
  });
  it("a recipe header takes the step into its body too", () => {
    assert.deepEqual(apply(["recipe \"r\"", "  tap #a"], 0), ["recipe \"r\"", "  see #x", "  tap #a"]);
  });
  it("refuses a step with a line break, an empty step and a cursor line that is not in the file", () => {
    assert.equal(planInsert("see #x\nrun y", doc, 0), undefined);
    assert.equal(planInsert("", doc, 0), undefined);
    assert.equal(planInsert("see #x", doc, 99), undefined);
    assert.equal(planInsert("see #x", doc, -1), undefined);
  });
});

// FP-312 review: the shared table testdata/insert-places.json says, for a document and a cursor line, the text after the insert or that nothing is inserted.
// The Go test (internal/parser/insert_places_test.go) runs the same table through the real parser and counts the steps.
type PlaceCase = { name: string; lines: string[]; cursor: number; step: string; after?: string[]; refused?: boolean; naive?: string[] };
const PLACES: PlaceCase[] = JSON.parse(readFileSync(new URL("../../../testdata/insert-places.json", import.meta.url), "utf8"));

describe("placeInsert: the table shared with the Go parser test (testdata/insert-places.json)", () => {
  for (const c of PLACES) {
    it(c.name, () => {
      const placed = placeInsert(c.step, c.lines, c.cursor);
      if (c.refused) {
        assert.ok("reason" in placed, "the insert must be refused");
        assert.equal((placed as { reason: string }).reason, NOT_IN_BODY);
        return;
      }
      assert.ok(!("reason" in placed), "the insert must be placed");
      const plan = placed as InsertPlan;
      const at = c.cursor + (plan.lineOffset ?? 0);
      const out = [...c.lines];
      out[at] = out[at].slice(0, plan.column) + plan.text + out[at].slice(plan.column);
      assert.deepEqual(out.join("\n").split("\n"), c.after);
    });
  }
  it("the header words are read in any case, as the lexer reads them", () => {
    for (const h of ['TEST "t"', 'Test "t"', 'RECIPE "r"', "BEFORE ALL", "After Each Test"]) {
      assert.equal(inBody([h], 0), true, h);
    }
    for (const h of ['use "x"', 'composite test "c"', "tap #a", "# test", "testing"]) {
      assert.equal(inBody([h], 0), false, h);
    }
  });
  it("a cursor outside the document is not in a body", () => {
    assert.equal(inBody(['test "t"'], -1), false);
    assert.equal(inBody(['test "t"'], 5), false);
  });
});
