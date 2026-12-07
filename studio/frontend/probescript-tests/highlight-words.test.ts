import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { KEYWORDS } from "../src/probescript/dictionary.generated.ts";
import { probeMonarch } from "../src/probescript/tokenizer.ts";
import { significant, tokenize } from "./monarch-lite.ts";

const toks = (line: string) => significant(tokenize(probeMonarch as never, line));

// FP-288: the highlighter's word list is the generated KEYWORDS (the reserved words of grammar.md, the same list the completions use), not a
// hand-written list that drifts from the grammar.
describe("the highlighter knows every generated keyword", () => {
  it("the generated list is not empty and holds plain lowercase words", () => {
    assert.ok(KEYWORDS.length > 50);
    for (const w of KEYWORDS) assert.match(w, /^[a-z]+$/, w);
  });

  for (const word of KEYWORDS) {
    it(`"${word}" is a keyword, in any case`, () => {
      for (const spelled of [word, word.toUpperCase(), word[0].toUpperCase() + word.slice(1)]) {
        // After a word that is not a keyword, so the rule for `test` and `recipe` at the start of a line does not apply.
        const t = toks(`  x ${spelled}`);
        assert.deepEqual(t[1], { text: spelled, token: "keyword" }, `${spelled} in ${JSON.stringify(t)}`);
      }
    });
  }

  it("a word that is not a keyword stays an identifier", () => {
    assert.deepEqual(toks("  loginbutton"), [{ text: "loginbutton", token: "identifier" }]);
    assert.deepEqual(toks("  taps"), [{ text: "taps", token: "identifier" }]);
  });

  it("an HTTP method is a keyword in capitals, as `call GET \"/x\"` is written", () => {
    assert.deepEqual(toks('  call GET "/x"').map((x) => x.token), ["keyword", "keyword", "string.quote", "string", "string.quote"]);
  });
});

// A ${NAME:-default} is one variable, the way the runner reads it (internal/runner/executor.go, envRef): a name, then `:-` and a default up to the
// closing brace.
describe("${NAME:-default} is one variable token", () => {
  const variables = (line: string) => toks(line).filter((x) => x.token === "variable").map((x) => x.text);

  it("with a default that holds : / and -", () => {
    assert.deepEqual(variables("  open link ${API:-http://x}"), ["${API:-http://x}"]);
  });
  it("without a default, and with an empty default", () => {
    assert.deepEqual(variables("  tap ${NAME}"), ["${NAME}"]);
    assert.deepEqual(variables("  tap ${NAME:-}"), ["${NAME:-}"]);
  });
  it("inside a string, between the pieces of the string", () => {
    const t = toks('  open link "${API:-http://x}/path"');
    assert.deepEqual(t.map((x) => x.token), ["keyword", "keyword", "string.quote", "variable", "string", "string.quote"]);
    assert.equal(t[3].text, "${API:-http://x}");
    assert.equal(t[4].text, "/path");
  });
  it("a default in a string may hold a space", () => {
    const t = toks('  type "hi ${USER:-the world}!" into "Name"').filter((x) => x.token === "variable");
    assert.deepEqual(t.map((x) => x.text), ["${USER:-the world}"]);
  });
  it("outside a string a default holds no space, so a spaced reference is not a variable", () => {
    assert.deepEqual(variables("  tap ${NAME:-a b}"), []);
    assert.deepEqual(variables("  open link ${API:-http://x y}"), []);
  });
  it("a $ that does not start a reference stays in the string", () => {
    const t = toks('  see "cost: $5 and ${bad name}"');
    assert.equal(t.some((x) => x.token === "variable"), false, JSON.stringify(t));
    assert.equal(t.filter((x) => x.token === "string").map((x) => x.text).join(""), "cost: $5 and ${bad name}");
  });
  it("an unclosed reference is not a variable", () => {
    assert.deepEqual(variables("  tap ${NAME:-x"), []);
  });
  it("a reference inside an #id stays part of the id", () => {
    const t = toks("  tap #card_${N:-1}");
    assert.deepEqual(t.map((x) => x.token), ["keyword", "selector"]);
  });
  it("a <placeholder> is still a variable", () => {
    assert.deepEqual(variables('  type "<random.email>" into "Email"'), []);
    assert.deepEqual(variables("  type <random.email>"), ["<random.email>"]);
  });
});
