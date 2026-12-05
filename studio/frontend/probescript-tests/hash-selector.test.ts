import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { probeMonarch } from "../src/probescript/tokenizer.ts";
import { significant, tokenize } from "./monarch-lite.ts";

const toks = (line: string) => significant(tokenize(probeMonarch as never, line));
const find = (line: string, text: string) => toks(line).find((t) => t.text === text);

// A # starts a comment only before a space, a tab or the end of the line; the runner reads it the same way (studio/replace_line.go hasComment).
describe("# is a comment or the start of an #id selector", () => {
  it("`tap #login-btn` has a selector token and no comment", () => {
    const t = toks("tap #login-btn");
    assert.deepEqual(t.map((x) => x.token), ["keyword", "selector"]);
    assert.equal(t[1].text, "#login-btn");
  });

  it("a comment after a step is a comment", () => {
    const t = toks('tap "x"  # note');
    assert.equal(find('tap "x"  # note', "# note")?.token, "comment");
    assert.equal(t.filter((x) => x.token === "comment").length, 1);
  });

  it("a # at the end of a line, and one before a tab, are comments", () => {
    assert.equal(find("tap #", "#")?.token, "comment");
    assert.equal(find("see \"x\" #\tnote", "#\tnote")?.token, "comment");
  });

  it("a whole-line comment is one comment", () => {
    assert.deepEqual(toks("# FlutterProbe Studio"), [{ text: "# FlutterProbe Studio", token: "comment" }]);
  });

  it("a # inside a string stays in the string", () => {
    const t = toks('tap "#login-btn"');
    assert.ok(t.every((x) => x.token !== "comment" && x.token !== "selector"), JSON.stringify(t));
    assert.equal(tokenize(probeMonarch as never, 'see "a # b"').filter((x) => x.token === "comment").length, 0);
  });

  it("a selector is followed by the rest of the step", () => {
    const t = toks("type \"hi\" into #name-field  # why");
    assert.deepEqual(t.map((x) => x.token), ["keyword", "string.quote", "string", "string.quote", "identifier", "selector", "comment"]);
  });

  it("an id with a dot or a colon is one selector", () => {
    assert.deepEqual(toks("tap #a.b"), [{ text: "tap", token: "keyword" }, { text: "#a.b", token: "selector" }]);
    assert.equal(find("tap #row:3", "#row:3")?.token, "selector");
  });
});
