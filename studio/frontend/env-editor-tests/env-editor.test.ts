import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { envToText, parseEnvText } from "../src/env-editor.ts";

describe("parseEnvText", () => {
  it("reads one NAME=VALUE per line, keeping = and spaces inside the value", () => {
    assert.deepEqual(parseEnvText("A=1\nB = x=y z\n\n  C=\n"), { ok: true, env: { A: "1", B: " x=y z", C: "" } });
  });
  it("accepts CRLF and an empty text", () => {
    assert.deepEqual(parseEnvText("A=1\r\nB=2"), { ok: true, env: { A: "1", B: "2" } });
    assert.deepEqual(parseEnvText(""), { ok: true, env: {} });
  });
  const bad: Array<[string, string, RegExp]> = [
    ["a line with no =", "A=1\nB", /line 2 is not NAME=VALUE/],
    ["a name with a dash", "MY-VAR=1", /line 1: the name/],
    ["a name that starts with a digit", "1A=x", /line 1: the name/],
    ["an empty name", "=x", /line 1: the name/],
    ["a name twice", "A=1\nA=2", /line 2: A is already set/],
  ];
  for (const [name, text, re] of bad) {
    it(`refuses ${name}, and never repeats a value`, () => {
      const r = parseEnvText(text.replace("x", "s3cret"));
      assert.equal(r.ok, false);
      if (!r.ok) {
        assert.match(r.error, re);
        assert.ok(!r.error.includes("s3cret"));
      }
    });
  }
  it("a name like __proto__ is a plain entry, not the prototype", () => {
    const r = parseEnvText("__proto__=1");
    assert.ok(r.ok);
    if (r.ok) {
      assert.equal(Object.getPrototypeOf(r.env), Object.prototype);
      assert.deepEqual(Object.keys(r.env), ["__proto__"]);
    }
  });
});

describe("envToText", () => {
  it("round-trips", () => {
    const env = { A: "1", B: "x=y" };
    assert.deepEqual(parseEnvText(envToText(env)), { ok: true, env });
  });
  it("is empty for no block", () => {
    assert.equal(envToText(undefined), "");
    assert.equal(envToText(null), "");
  });
});
