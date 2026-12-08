import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as path from "node:path";
import { app, openStudio, workspace } from "./helpers";

// The device pane checks an insert with the parser before the editor changes (FP-312 review): the text with the step must be the text before plus
// exactly that one step, every other step still in the body it was in. The answer comes from the Go parser through the bound method CheckStepInsert.
// No device is needed: si-01 asks the method itself, and si-02 to si-04 give the pane's own "+ more" list one line (the list is filled from a device
// otherwise) and choose it, which is the same path a choice of a real offer takes.

type Verdict = { ok: boolean; why: string };

/** The lines the editor shows, top to bottom (a file that ends with a line end shows an empty last line). */
const editorLines = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>("#editor .view-lines .view-line")]
      .sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)
      .map((l) => (l.textContent ?? "").replace(/ /g, " ").trimEnd()),
  );

/** Puts the cursor on a line of the open file (one-based) and chooses `step` in the pane's "+ more" list. */
async function insertAt(page: Page, line: number, step: string) {
  await page.locator("#editor .view-line").first().click();
  await page.keyboard.press("ControlOrMeta+Home");
  for (let i = 1; i < line; i++) await page.keyboard.press("ArrowDown");
  await expect(page.locator("#editor .active-line-number")).toHaveText(String(line));
  await page.evaluate((s) => {
    const more = document.getElementById("insert-more") as HTMLSelectElement;
    const o = document.createElement("option");
    o.value = s;
    o.textContent = s;
    more.append(o);
    more.value = s;
    more.dispatchEvent(new Event("change"));
  }, step);
}

test.describe("CheckStepInsert, the parser's check behind the device pane's insert", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  const tests = path.join(workspace, "probe-tests");
  const files: Record<string, string> = {
    "si-block.probe": 'test "t"\n  if "A" appears\n    tap "B"\n  tap "C"\n',
    "si-dart.probe": 'test "t"\n  run dart:\n    print(1);\n  tap "C"\n',
    "si-broken.probe": 'test "t"\n  tap "unterminated\n  tap "C"\n',
  };

  test.beforeEach(async ({ page }) => {
    for (const [name, text] of Object.entries(files)) fs.writeFileSync(path.join(tests, name), text);
    await openStudio(page);
    await page.locator("#file-list li", { hasText: "probe-tests" }).first().click();
  });
  test.afterAll(() => {
    for (const name of Object.keys(files)) fs.rmSync(path.join(tests, name), { force: true });
  });

  async function open(page: Page, name: string) {
    await page.locator("#file-list li", { hasText: name }).first().click();
    await expect(page.locator("#editor-filename")).toContainText(name);
  }

  test("si-01 the method accepts the text plus the one step, and refuses a step that takes a block's body or is dropped", async ({ page }) => {
    await openStudio(page);
    const check = (before: string, after: string, step: string) => app<Verdict>(page, "CheckStepInsert", before, after, step);
    const before = 'test "t"\n  if "A" appears\n    tap "B"\n';
    expect(await check(before, 'test "t"\n  if "A" appears\n    see #x\n    tap "B"\n', "see #x")).toEqual({ ok: true, why: "" });
    // The step at the indentation of the `if` line: one step more by count, but the block has lost its body.
    expect(await check(before, 'test "t"\n  if "A" appears\n  see #x\n    tap "B"\n', "see #x")).toEqual({ ok: false, why: "not-one-new-step" });
    // A step outside every body is dropped by the parser without an error.
    expect(await check(before, before + "see #x\n", "see #x")).toEqual({ ok: false, why: "not-one-new-step" });
    expect(await check(before, before + '    tap "unterminated\n', "see #x")).toEqual({ ok: false, why: "breaks-parse" });
    expect(await check('test "t"\n  tap "unterminated\n', 'test "t"\n  tap "unterminated\n  see #x\n', "see #x")).toEqual({ ok: false, why: "file-unparsed" });
    // A step with a time limit holds a step: the pane writes none, and the check takes only a step that holds nothing.
    expect(await check(before, before + '  tap "F" within 5 seconds\n', 'tap "F" within 5 seconds')).toEqual({ ok: false, why: "not-a-step" });
  });

  test("si-02 with the cursor on the line that opens a block, the step becomes the first step of the block", async ({ page }) => {
    await open(page, "si-block.probe");
    await insertAt(page, 2, "see #x");
    await expect.poll(() => editorLines(page)).toEqual(['test "t"', '  if "A" appears', "    see #x", '    tap "B"', '  tap "C"', ""]);
  });

  test("si-03 a step that would not be one more step is refused with a sentence, and the editor is as it was", async ({ page }) => {
    await open(page, "si-dart.probe");
    await insertAt(page, 2, "see #x"); // below `run dart:` the line would become Dart code, not a step
    await expect(page.locator("#toast-container")).toContainText("Nothing was inserted: the step would not become one more step of a test there.");
    expect(await editorLines(page)).toEqual(['test "t"', "  run dart:", "    print(1);", '  tap "C"', ""]);
    await expect(page.locator("#editor-dirty")).not.toContainText("unsaved");
  });

  test("si-04 in a file that does not parse the refusal says so, and the editor is as it was", async ({ page }) => {
    await open(page, "si-broken.probe");
    await insertAt(page, 3, "see #x");
    await expect(page.locator("#toast-container")).toContainText("Nothing was inserted: the file does not parse");
    expect(await editorLines(page)).toEqual(['test "t"', '  tap "unterminated', '  tap "C"', ""]);
    await expect(page.locator("#editor-dirty")).not.toContainText("unsaved");
  });
});
