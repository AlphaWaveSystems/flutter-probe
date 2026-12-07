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
  it("a first body line that only looks like tags is not skipped: an @ inside a string", () => {
    assert.deepEqual(placeStep(['test "t"', '  tap "@smoke"', "  open the app"], 1), { after: 1, indent: "  " });
  });
  // The parser reads `  @smoke open the app` under a header as tags=[smoke] and the step `open the app`. A step in front of that line would turn
  // the whole line into a recipe call and drop the tag, so the new step goes after it: the second step of the test.
  it("tags and a step on one line: after that line, so the tag is kept", () => {
    assert.deepEqual(placeStep(['test "t"', "  @smoke open the app", '  tap "a"'], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke tap", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', '  @smoke "x"', "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "", "  @smoke open the app"], 2), { after: 3, indent: "  " });
  });
  // The lexer reads `#slow` (no space after the #) as an #id, not a comment: the line is tags and a step, like the one above.
  it("tags followed by an #id or by a comment: after that line either way", () => {
    assert.deepEqual(placeStep(['test "t"', "  @smoke #slow", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke # slow", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke #1", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t"', "  @smoke @ui #a @b", "  open the app"], 1), { after: 2, indent: "  " });
  });
  // With tags on the header line the parser reads no tags from the line under it (`  @ui` is a step there), so the step is the first of the body.
  it("a header with its own tags: the @ line under it is a step, the new step goes in front of it", () => {
    assert.deepEqual(placeStep(['test "t" @smoke', "  @ui", "  open the app"], 1), { after: 1, indent: "  " });
    assert.deepEqual(placeStep(['test "a \\" b"@smoke', "  @ui"], 1), { after: 1, indent: "  " });
  });
  it("an @ inside the name of a test is not a tag of the header", () => {
    assert.deepEqual(placeStep(['test "mail @home"', "  @smoke", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "a \\" @b"', "  @smoke", "  open the app"], 1), { after: 2, indent: "  " });
    assert.deepEqual(placeStep(['test "t" # @later', "  @smoke", "  open the app"], 1), { after: 2, indent: "  " });
  });
  // A CRLF file split at "\n" keeps a "\r" at the end of every line.
  describe("a file with CRLF line ends", () => {
    const crlf = (text: string) => text.replace(/\n/g, "\r\n").split("\n");
    it("tags with a comment", () => {
      assert.deepEqual(placeStep(crlf('test "t"\n  @smoke # slow\n  open the app\n'), 1), { after: 2, indent: "  " });
    });
    it("tags without a comment", () => {
      assert.deepEqual(placeStep(crlf('test "t"\n  @smoke @ui\n  open the app\n'), 1), { after: 2, indent: "  " });
    });
    it("tags and a step on one line", () => {
      assert.deepEqual(placeStep(crlf('test "t"\n  @smoke open the app\n'), 1), { after: 2, indent: "  " });
    });
    it("a header with a trailing comment", () => {
      assert.deepEqual(placeStep(crlf('test "t" # why\n    @smoke\n    open the app\n'), 1), { after: 2, indent: "    " });
    });
    it("blank and comment lines between the header and the tags", () => {
      const f = crlf('test "t"\n\n  # why\n# at column 0\n  @smoke\n  open the app\n');
      for (const line of [1, 2, 3, 4]) assert.deepEqual(placeStep(f, line), { after: 5, indent: "  " }, `line ${line}`);
    });
    it("an empty test, alone and in a file that indents with four spaces or a tab", () => {
      assert.deepEqual(placeStep(crlf('test "t"\n'), 1), { after: 1, indent: "  " });
      assert.deepEqual(placeStep(crlf('test "t"'), 1), { after: 1, indent: "  " });
      assert.deepEqual(placeStep(crlf('test "a"\n    open the app\n\ntest "b"\n'), 4), { after: 4, indent: "    " });
      assert.deepEqual(placeStep(crlf('test "a"\n\topen the app\ntest "b"\n'), 3), { after: 3, indent: "\t" });
      assert.deepEqual(placeStep(crlf('test "a"\n\ntest "b"\n  @smoke\n'), 1), { after: 1, indent: "  " });
    });
    it("a step, a blank line and a comment inside a test keep the indent without the line end", () => {
      const f = crlf('test "t"\n  if visible "a"\n    tap "a"\n\n  # note\n');
      assert.deepEqual(placeStep(f, 3), { after: 3, indent: "    " });
      assert.deepEqual(placeStep(f, 4), { after: 4, indent: "    " });
      assert.deepEqual(placeStep(f, 5), { after: 5, indent: "    " });
    });
    it("refuses a cursor before the first test and a file with no test", () => {
      assert.ok("reason" in placeStep(crlf('# c\nuse "h"\n\ntest "t"\n'), 3));
      assert.ok("reason" in placeStep(crlf("\n\n"), 2));
    });
  });
  it("the body indent of the header case follows the body (four spaces, a tab) and an empty test gets the indent of the file's first indented line", () => {
    assert.deepEqual(placeStep(['test "t"', "    open the app"], 1), { after: 1, indent: "    " });
    assert.deepEqual(placeStep(['test "a"', "\topen the app", 'test "b"'], 3), { after: 3, indent: "\t" });
    assert.deepEqual(placeStep(['test "a"', "\topen the app", "", 'test "b"'], 4), { after: 4, indent: "\t" });
    assert.deepEqual(placeStep(['test "t"'], 1), { after: 1, indent: "  " });
    // A file that indents with four spaces: the empty test gets four, not two.
    assert.deepEqual(placeStep(['test "a"', "    open the app", "", 'test "b"'], 4), { after: 4, indent: "    " });
    assert.deepEqual(placeStep(['test "b"', "", 'test "a"', "    open the app"], 1), { after: 1, indent: "    " });
    // A comment line is not what the file indents with.
    assert.deepEqual(placeStep(["      # deep comment", 'test "a"', "   open the app", 'test "b"'], 4), { after: 4, indent: "   " });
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
  it("accepts every hook header of the grammar, and a recipe with parameters", () => {
    for (const head of ["before all tests", "before all", "after all tests", "after all", "before each test", "after each test", "before each", "after each", "on failure", "On  Failure", "before", "after"]) {
      assert.deepEqual(placeStep([head, "  take a screenshot"], 2), { after: 2, indent: "  " }, head);
      assert.deepEqual(placeStep([head, "    take a screenshot"], 1), { after: 1, indent: "    " }, head);
    }
    assert.deepEqual(placeStep(['recipe "sign in" (user, password)', '  tap "<user>"'], 1), { after: 1, indent: "  " });
  });
  it("a line at column 0 that only starts like a header is not one", () => {
    assert.ok("reason" in placeStep(["online check", "  tap \"a\""], 2));
    assert.ok("reason" in placeStep(["on", "  tap \"a\""], 2));
  });
  it("clamps a cursor outside the file", () => {
    assert.deepEqual(placeStep(['test "x"', "  tap \"a\""], 99), { after: 2, indent: "  " });
  });
});
