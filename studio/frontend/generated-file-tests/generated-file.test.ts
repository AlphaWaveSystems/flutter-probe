import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { bannerFor, blockAtLine, jumpTarget, openLabel, regenerateToast, sourceFiles, type GeneratedBlock } from "../src/generated-file.ts";

const blocks: GeneratedBlock[] = [
  { line: 5, source: "lib/screens/login.dart:12", file: "lib/screens/login.dart", dartLine: 12 },
  { line: 10, source: "lib/screens/login.dart:30", file: "lib/screens/login.dart", dartLine: 30 },
  { line: 20, source: "lib/screens/home.dart:8", file: "lib/screens/home.dart", dartLine: 8 },
];

describe("blockAtLine", () => {
  it("finds the block that holds the line", () => {
    assert.equal(blockAtLine(blocks, 5)?.dartLine, 12);
    assert.equal(blockAtLine(blocks, 9)?.dartLine, 12);
    assert.equal(blockAtLine(blocks, 10)?.dartLine, 30);
    assert.equal(blockAtLine(blocks, 500)?.source, "lib/screens/home.dart:8");
  });
  it("has none above the first block or with no blocks", () => {
    assert.equal(blockAtLine(blocks, 4), undefined);
    assert.equal(blockAtLine([], 3), undefined);
  });
  it("does not depend on the order of the list", () => {
    assert.equal(blockAtLine([...blocks].reverse(), 11)?.dartLine, 30);
  });
});

describe("jumpTarget", () => {
  it("falls back to the first block when the cursor is above all of them", () => {
    assert.equal(jumpTarget(blocks, 1)?.dartLine, 12);
    assert.equal(jumpTarget([...blocks].reverse(), 1)?.dartLine, 12);
    assert.equal(jumpTarget([], 1), undefined);
  });
  it("uses the block under the cursor otherwise", () => {
    assert.equal(jumpTarget(blocks, 12)?.dartLine, 30);
  });
});

describe("bannerFor", () => {
  it("shows nothing for a hand-written file", () => {
    assert.deepEqual(bannerFor({ generated: false, blocks: [] }), { show: false, text: "", canOpen: false });
    assert.equal(bannerFor(undefined).show, false);
  });
  it("says a generated file is read-only and names its source", () => {
    const b = bannerFor({ generated: true, blocks: blocks.slice(0, 2) });
    assert.equal(b.show, true);
    assert.equal(b.canOpen, true);
    assert.match(b.text, /^Generated from lib\/screens\/login\.dart\. Read-only/);
    assert.match(b.text, /Regenerate/);
  });
  it("counts the other Dart files", () => {
    assert.match(bannerFor({ generated: true, blocks }).text, /^Generated from lib\/screens\/login\.dart and 1 more\./);
  });
  it("a generated file with no map is still read-only, with nothing to open", () => {
    const b = bannerFor({ generated: true, blocks: [] });
    assert.equal(b.show, true);
    assert.equal(b.canOpen, false);
    assert.match(b.text, /^Generated from the Dart annotations\./);
  });
  it("a mapped file outside tests/generated is not read-only", () => {
    const b = bannerFor({ generated: false, blocks });
    assert.equal(b.show, true);
    assert.doesNotMatch(b.text, /Read-only/);
  });
});

describe("sourceFiles and openLabel", () => {
  it("lists each file once, in order", () => {
    assert.deepEqual(sourceFiles(blocks), ["lib/screens/login.dart", "lib/screens/home.dart"]);
  });
  it("names the place the button jumps to", () => {
    assert.equal(openLabel(blocks[1]), "Open source (lib/screens/login.dart:30)");
    assert.equal(openLabel(undefined), "Open source");
  });
});

describe("regenerateToast", () => {
  it("is a success with the message", () => {
    assert.deepEqual(regenerateToast({ ok: true, output: "x", message: "Regenerated the tests." }), { kind: "success", text: "Regenerated the tests." });
  });
  it("is an error with the last lines of the output", () => {
    const out = Array.from({ length: 20 }, (_, i) => `line ${i + 1}`).join("\n") + "\n\n";
    const t = regenerateToast({ ok: false, output: out, message: "The build failed." }, 3);
    assert.equal(t.kind, "error");
    assert.equal(t.text, "The build failed.\nline 18\nline 19\nline 20");
  });
  it("is the message alone when the build printed nothing", () => {
    assert.equal(regenerateToast({ ok: false, output: "  \n", message: "The build failed." }).text, "The build failed.");
  });
});
