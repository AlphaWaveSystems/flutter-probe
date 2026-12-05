import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { screenSuggestions, selectorSlot } from "../src/probescript/screen-completions.ts";

const items = {
  keys: ["login_button", "email_field", "9bad", "has space"],
  texts: ["Login", "Create account", "  Padded  ", "", "line\nbreak", 'Say "hi"', "Login"],
};

describe("selectorSlot", () => {
  const cases: Array<{ name: string; line: string; col: number; want: ReturnType<typeof selectorSlot> }> = [
    { name: "right after tap", line: "  tap ", col: 7, want: { startColumn: 7, endColumn: 7, prefix: "", typed: "" } },
    { name: "after tap on", line: "tap on ", col: 8, want: { startColumn: 8, endColumn: 8, prefix: "", typed: "" } },
    { name: "an open text", line: 'tap "Lo', col: 8, want: { startColumn: 5, endColumn: 8, prefix: '"', typed: "Lo" } },
    { name: "an open text with the editor's closing quote", line: 'see "Lo"', col: 8, want: { startColumn: 5, endColumn: 9, prefix: '"', typed: "Lo" } },
    { name: "a key", line: "long press #log", col: 16, want: { startColumn: 12, endColumn: 16, prefix: "#", typed: "log" } },
    { name: "after don't see", line: "don't see ", col: 11, want: { startColumn: 11, endColumn: 11, prefix: "", typed: "" } },
    { name: "after wait until", line: "wait until #", col: 13, want: { startColumn: 12, endColumn: 13, prefix: "#", typed: "" } },
    { name: "a text with an escaped quote is still open", line: 'tap "Say \\"hi', col: 14, want: { startColumn: 5, endColumn: 14, prefix: '"', typed: 'Say \\"hi' } },
    { name: "a complete text is not a slot", line: 'tap "Login" ', col: 13, want: undefined },
    { name: "a complete text with a modifier word", line: 'tap "Login" if', col: 15, want: undefined },
    { name: "a line that is not such a step", line: "open the app ", col: 14, want: undefined },
    { name: "a bare word after tap is not a selector", line: "tap lo", col: 7, want: undefined },
    { name: "a comment", line: "# tap ", col: 7, want: undefined },
    { name: "a key with a bad character", line: "tap #a-b", col: 9, want: undefined },
    { name: "the verb itself is not finished", line: "tap", col: 4, want: undefined },
    { name: "an open quote right after the step word", line: 'tap "', col: 6, want: { startColumn: 5, endColumn: 6, prefix: '"', typed: "" } },
    { name: "a tab between the step word and the selector", line: "tap\t", col: 5, want: { startColumn: 5, endColumn: 5, prefix: "", typed: "" } },
    { name: "the cursor in the middle of the line: the closing quote goes, the rest of the line stays", line: 'see "Lo" if visible', col: 8, want: { startColumn: 5, endColumn: 9, prefix: '"', typed: "Lo" } },
    { name: "a selector after a filler word the grammar allows", line: "long press on the ", col: 19, want: { startColumn: 19, endColumn: 19, prefix: "", typed: "" } },
    { name: "a step word that only starts like one", line: "tapped ", col: 8, want: undefined },
    { name: "a type step has its own text, not a selector slot", line: 'type "a" ', col: 10, want: undefined },
    { name: "a column past the line", line: "tap ", col: 99, want: undefined },
  ];
  for (const c of cases) {
    it(c.name, () => assert.deepEqual(selectorSlot(c.line, c.col), c.want));
  }
});

describe("screenSuggestions", () => {
  const none = { startColumn: 1, endColumn: 1, prefix: "" as const, typed: "" };
  it("offers keys first, then texts, each once, with the lexer's escaping", () => {
    const got = screenSuggestions(items, none).map((s) => s.insertText);
    assert.deepEqual(got, ["#login_button", "#email_field", '"Login"', '"Create account"', '"Padded"', '"Say \\"hi\\""']);
  });
  it("leaves out keys the lexer would not read, empty texts and texts with a control character", () => {
    const all = screenSuggestions(items, none).map((s) => s.insertText);
    for (const bad of ["#9bad", "#has space", '""', '"line\nbreak"']) assert.ok(!all.includes(bad), bad);
  });
  it("a typed quote means a text, a typed # means a key", () => {
    const quoted = screenSuggestions(items, { ...none, prefix: '"' });
    assert.ok(quoted.length > 0 && quoted.every((s) => s.kind === "text"));
    const hashed = screenSuggestions(items, { ...none, prefix: "#" });
    assert.ok(hashed.length > 0 && hashed.every((s) => s.kind === "key"));
  });
  it("matches what is typed anywhere in the item, ignoring case", () => {
    const got = screenSuggestions(items, { ...none, prefix: '"', typed: "ACC" }).map((s) => s.insertText);
    assert.deepEqual(got, ['"Create account"']);
  });
  it("a text from the screen can never end the string or start a statement", () => {
    const hostile = { keys: [], texts: ['x"\n  run bad', 'x" then tap "y', "a\\"] };
    for (const s of screenSuggestions(hostile, none)) {
      assert.ok(!s.insertText.includes("\n"));
      // the only unescaped quotes are the two that wrap the text
      const inner = s.insertText.slice(1, -1);
      assert.ok(!/(^|[^\\])(\\\\)*"/.test(inner), s.insertText);
    }
  });
  it("is capped", () => {
    const many = { keys: [], texts: Array.from({ length: 500 }, (_, i) => `Item ${i}`) };
    assert.equal(screenSuggestions(many, none, 100).length, 100);
  });
});
