import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { probeMonarch } from "../src/probescript/tokenizer.ts";
import { significant, tokenize } from "./monarch-lite.ts";

const toks = (line: string) => significant(tokenize(probeMonarch as never, line));

// What a # means on a line follows the lexer (internal/parser/lexer.go), which is the truth for what runs: a first non-blank # is a whole-line
// comment; in the middle of a line a # starts an #id only before a letter, an underscore or ${NAME}, and anything else from the # to the end of the line
// is a comment. The Go test TestLexerReadsHashTheWayTheHighlighterDoes feeds the same table to the real lexer, so the two cannot drift.
interface HashCase {
  name: string;
  line: string;
  ids: string[];
  comment: string | null;
}

const table: HashCase[] = JSON.parse(readFileSync(new URL("../../../testdata/probescript-hash.json", import.meta.url), "utf8"));

describe("# is a comment or the start of an #id, as the lexer reads it", () => {
  it("the table has the forms of the lexer", () => {
    assert.ok(table.length >= 30);
    assert.ok(table.some((c) => c.comment !== null) && table.some((c) => c.ids.length > 1));
  });

  for (const c of table) {
    it(c.name, () => {
      const t = toks(c.line);
      assert.deepEqual(
        t.filter((x) => x.token === "selector").map((x) => x.text),
        c.ids,
        `selectors of ${JSON.stringify(c.line)}`,
      );
      const comments = t.filter((x) => x.token === "comment");
      if (c.comment === null) {
        assert.equal(comments.length, 0, `no comment in ${JSON.stringify(c.line)}`);
      } else {
        assert.equal(comments.length, 1, `one comment in ${JSON.stringify(c.line)}`);
        assert.equal(comments[0].text.trim(), c.comment);
        // The comment runs to the end of the line.
        assert.equal(c.line.trimEnd().endsWith(c.comment), true);
        assert.equal(t[t.length - 1], comments[0], "nothing follows the comment");
      }
    });
  }

  it("a # inside a string is never a comment or a selector, and a string after an id is a string", () => {
    const t = toks('  type "a#b" into #field');
    assert.equal(t.filter((x) => x.token === "comment").length, 0);
    assert.deepEqual(t.filter((x) => x.token === "selector").map((x) => x.text), ["#field"]);
    assert.equal(toks('  tap "#save"').some((x) => x.token === "selector"), false);
  });

  it("an id is followed by the rest of the step", () => {
    const t = toks('  type "hi" into #name-field  # why');
    assert.deepEqual(t.map((x) => x.token), ["keyword", "string.quote", "string", "string.quote", "identifier", "selector", "comment"]);
  });
});
