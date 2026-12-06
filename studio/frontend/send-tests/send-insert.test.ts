import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { placeStep } from "../src/send-insert.ts";

const file = ['# a comment', 'use "helpers"', "", 'test "one"', "  @smoke", '  open the app', '  tap "A"', "", "# between", 'test "two"', "  see \"B\""];

describe("placeStep", () => {
  it("goes under a step, at its indent", () => {
    assert.deepEqual(placeStep(file, 7), { after: 7, indent: "  " });
  });
  it("goes under a test header, at two spaces", () => {
    assert.deepEqual(placeStep(['test "one"', '  open the app', '  tap "A"'], 1), { after: 1, indent: "  " });
  });
  // FP-319: the tags of a test are the first indented line under the header; a step between the header and them turns them into a step.
  it("on a test header whose tags are on the next line: after the tags, not between", () => {
    assert.deepEqual(placeStep(file, 4), { after: 5, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke @ui", "  open the app"], 1), { after: 2, indent: "  " });
  });
  it("on a blank or comment line between the header and the tags: after the tags", () => {
    assert.deepEqual(placeStep(['test "t"', "", "  # why", "  @smoke", "  open the app"], 2), { after: 4, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "", "  # why", "  @smoke", "  open the app"], 3), { after: 4, indent: "  " });
  });
  it("on the tag line itself and below it: unchanged", () => {
    assert.deepEqual(placeStep(file, 5), { after: 5, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke", "", "  open the app"], 3), { after: 3, indent: "  " });
  });
  it("tags with a comment, a deeper indent, or on the header's own line", () => {
    assert.deepEqual(placeStep(['test "t"', "    @smoke  # slow", "    open the app"], 1), { after: 2, indent: "    " });
    assert.deepEqual(placeStep(['test "t" @smoke', "  open the app"], 1), { after: 1, indent: "  " });
  });
  it("a first body line that only looks like tags is not skipped: a step, or an @ in a string", () => {
    assert.deepEqual(placeStep(['test "t"', '  tap "@smoke"', "  open the app"], 1), { after: 1, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke tap", "  open the app"], 1), { after: 1, indent: "  " });
  });
  it("the body indent of the header case follows the body (four spaces, a tab) and an empty test gets the file's indent", () => {
    assert.deepEqual(placeStep(['test "t"', "    open the app"], 1), { after: 1, indent: "    " });
    assert.deepEqual(placeStep(['test "a"', "\topen the app", 'test "b"'], 3), { after: 3, indent: "\t" });
    assert.deepEqual(placeStep(['test "a"', "\topen the app", "", 'test "b"'], 4), { after: 4, indent: "\t" });
    assert.deepEqual(placeStep(['test "t"'], 1), { after: 1, indent: "  " });
  });
  it("tags apply to a test only: a recipe or a hook header is not skipped over a line that looks like tags", () => {
    assert.deepEqual(placeStep(['recipe "r"', "  @smoke", "  tap \"a\""], 1), { after: 1, indent: "  " });
  });
  it("the tags of the next test are not taken for the tags of an empty one", () => {
    assert.deepEqual(placeStep(['test "a"', "", 'test "b"', "  @smoke", "  tap \"x\""], 1), { after: 1, indent: "  " });
  });
  it("keeps a deeper indent", () => {
    const f = ['test "x"', "  if visible \"a\"", "    tap \"a\""];
    assert.deepEqual(placeStep(f, 3), { after: 3, indent: "    " });
  });
  it("on a blank line or a comment line inside a test uses the step above", () => {
    assert.deepEqual(placeStep(file, 8), { after: 8, indent: "  " });
    assert.deepEqual(placeStep(['test "x"', "  tap \"a\"", "  # note"], 3), { after: 3, indent: "  " });
  });
  it("a comment at column 0 inside a test does not end it", () => {
    assert.deepEqual(placeStep(['test "x"', '  tap "a"', "# a comment at column 0", "  tap \"b\""], 3), { after: 3, indent: "  " });
    assert.deepEqual(placeStep(['test "x"', '    tap "deep"', "# column zero"], 3), { after: 3, indent: "    " });
  });
  it("refuses a cursor before the first test", () => {
    for (const line of [1, 2, 3]) {
      const r = placeStep(file, line);
      assert.ok("reason" in r, `line ${line}`);
      assert.match((r as { reason: string }).reason, /inside a test/);
    }
  });
  it("refuses an empty file and a file with no test", () => {
    assert.ok("reason" in placeStep([""], 1));
    assert.ok("reason" in placeStep(['use "x"', "# only"], 2));
  });
  it("accepts a recipe and a hook", () => {
    assert.ok("after" in placeStep(['recipe "r" (a)', "  tap \"<a>\""], 2));
    assert.ok("after" in placeStep(["before each", "  open the app"], 2));
  });
  it("clamps a cursor outside the file", () => {
    assert.deepEqual(placeStep(['test "x"', "  tap \"a\""], 99), { after: 2, indent: "  " });
  });
});
