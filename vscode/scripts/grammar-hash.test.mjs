// What a # means in the TextMate grammar (syntaxes/probe.tmGrammar.json), checked against testdata/probescript-hash.json, the table the Go test
// TestLexerReadsHashTheWayTheHighlighterDoes feeds to the real lexer and the Studio highlighter test reads too. Before FP-288 the comment rule
// was `#.*$`, which comes first in the grammar and so turned `tap #login-btn` into a comment.
//
// TextMate takes, at each position, the match that starts earliest, and the earlier rule of the list on a tie. This test does the same for the
// three rules that decide what a # is (comment, string, selector-id), with JavaScript regular expressions: the grammar uses a subset that
// both engines read the same way. It is not vscode-textmate and it does not run the other rules.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const grammar = JSON.parse(readFileSync(resolve(here, "../syntaxes/probe.tmGrammar.json"), "utf8"));
const table = JSON.parse(readFileSync(resolve(here, "../../testdata/probescript-hash.json"), "utf8"));

const order = grammar.patterns.map((p) => p.include.replace(/^#/, ""));
const rules = ["comment", "string", "selector-id"].map((name) => ({ name, index: order.indexOf(name), re: new RegExp(grammar.repository[name].match, "g") }));
assert.ok(rules.every((r) => r.index >= 0), "the grammar includes comment, string and selector-id");

/** The tokens of the three rules on one line: [{rule, text}]. */
function tokenize(line) {
  const out = [];
  let pos = 0;
  while (pos < line.length) {
    let best = null;
    for (const r of [...rules].sort((a, b) => a.index - b.index)) {
      r.re.lastIndex = pos;
      const m = r.re.exec(line);
      if (m && m[0].length > 0 && (best === null || m.index < best.start)) best = { rule: r.name, start: m.index, text: m[0] };
    }
    if (!best) break;
    out.push({ rule: best.rule, text: best.text });
    pos = best.start + best.text.length;
  }
  return out;
}

// Ids with a character outside ASCII: the grammar's id rule is ASCII only, as the device view chip is after FP-292. The lexer reads them as ids.
const knownGap = (c) => /[^\x00-\x7f]/.test(c.line);

for (const c of table) {
  test(c.name, { skip: knownGap(c) ? "the grammar's id rule is ASCII only" : false }, () => {
    const t = tokenize(c.line);
    assert.deepEqual(
      t.filter((x) => x.rule === "selector-id").map((x) => x.text),
      c.ids,
      `ids of ${JSON.stringify(c.line)}`,
    );
    const comments = t.filter((x) => x.rule === "comment");
    if (c.comment === null) assert.equal(comments.length, 0, `no comment in ${JSON.stringify(c.line)}`);
    else {
      assert.equal(comments.length, 1);
      assert.equal(comments[0].text.trim(), c.comment);
      assert.equal(t[t.length - 1], comments[0], "nothing follows the comment");
    }
  });
}

test("the table has the forms of the lexer", () => {
  assert.ok(table.length >= 30);
});
