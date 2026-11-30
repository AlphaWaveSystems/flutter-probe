import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { formatPairCode, normalizePairCode, pairFailureText, PAIR_REFUSED } from "../src/wifi-pair.ts";

describe("normalizePairCode", () => {
  it("accepts eight digits, with or without spaces and hyphens", () => {
    for (const typed of ["12345678", "1234 5678", "1234-5678", " 12 34 56 78 ", "1234 - 5678"]) {
      assert.equal(normalizePairCode(typed), "12345678", typed);
    }
  });
  it("refuses anything else", () => {
    for (const typed of ["", "1234567", "123456789", "1234567a", "abcdefgh", "1234.5678", "1234\t5678", "\u0661\u0662\u0663\u0664\u0665\u0666\u0667\u0668", "12345678\n"]) {
      assert.equal(normalizePairCode(typed), null, JSON.stringify(typed));
    }
  });
});

describe("formatPairCode", () => {
  it("keeps digits only, groups them by four and stops at eight", () => {
    assert.equal(formatPairCode("1"), "1");
    assert.equal(formatPairCode("1234"), "1234");
    assert.equal(formatPairCode("12345"), "1234 5");
    assert.equal(formatPairCode("12a34-56 7890"), "1234 5678");
    assert.equal(formatPairCode("abc"), "");
  });
  it("gives a code that normalizePairCode accepts once it has eight digits", () => {
    assert.equal(normalizePairCode(formatPairCode("12345678")), "12345678");
  });
});

describe("pairFailureText", () => {
  it("shows the sentence Go gave, without an Error prefix", () => {
    assert.equal(pairFailureText(new Error(PAIR_REFUSED)), PAIR_REFUSED);
    assert.equal(pairFailureText(PAIR_REFUSED), PAIR_REFUSED);
  });
  it("falls back to the refusal sentence when there is no text", () => {
    assert.equal(pairFailureText(""), PAIR_REFUSED);
    assert.equal(pairFailureText(undefined), PAIR_REFUSED);
    assert.equal(pairFailureText(null), PAIR_REFUSED);
  });
});
