import { expect, test } from "@playwright/test";
import { execFileSync } from "node:child_process";
import * as path from "node:path";
import { app, connect, disconnect, openPath, openStudio, simName, udid, workspace } from "./helpers";

// These need a booted simulator running the fixture app; scripts/studio-e2e-web.sh prepares one on macOS.
test.describe("Studio with a device", () => {
  test.skip(!udid || !workspace, "no device prepared (STUDIO_E2E_UDID unset)");

  test.afterEach(async ({ page }) => {
    await disconnect(page);
  });

  test("37 the settings panel changes the simulator's appearance and font size", async ({ page }) => {
    const sim = (what: string) => execFileSync("xcrun", ["simctl", "ui", udid, what], { encoding: "utf8" }).trim();
    try {
      await openStudio(page);
      await connect(page);
      await page.click("#btn-device-settings");
      await expect(page.locator("#device-settings")).toContainText(simName);
      // iOS has no orientation control; appearance, font size, language and link are offered.
      await expect(page.locator("#ds-apply-orientation")).toHaveCount(0);
      await page.selectOption("#ds-appearance", "dark");
      await page.click("#ds-apply-appearance");
      await expect.poll(() => sim("appearance"), { timeout: 15_000 }).toBe("dark");
      await page.selectOption("#ds-font_scale", "accessibility-large");
      await page.click("#ds-apply-font_scale");
      await expect.poll(() => sim("content_size"), { timeout: 15_000 }).toBe("accessibility-large");
    } finally {
      // Put the simulator back whatever happened.
      execFileSync("xcrun", ["simctl", "ui", udid, "appearance", "light"]);
      execFileSync("xcrun", ["simctl", "ui", udid, "content_size", "medium"]);
    }
  });

  test("ss-01 after tap and see the editor suggests the texts and keys on the screen", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    const widget = page.locator("#editor .suggest-widget");
    await page.locator("#editor .view-lines").click();
    await page.keyboard.press("Meta+a");
    await page.keyboard.press("Backspace");
    // after `tap ` and a `#`: the keys of the fixture's screen
    await page.keyboard.type("tap #counter");
    await expect(widget).toContainText("#counter_button", { timeout: 15_000 });
    await expect(widget).toContainText("on screen · key");
    await page.screenshot({ path: path.join(path.dirname(workspace), "ss-01-keys.png") });
    await page.keyboard.press("Escape");
    // after `see "`: the texts, quoted by the lexer's rules; accepting one writes a complete step
    await page.keyboard.press("Meta+a");
    await page.keyboard.press("Backspace");
    await page.keyboard.type('see "Tap M');
    await expect(widget).toContainText('"Tap Me"', { timeout: 15_000 });
    await page.screenshot({ path: path.join(path.dirname(workspace), "ss-01-texts.png") });
    await page.keyboard.press("Enter");
    await expect(page.locator("#editor .view-lines")).toContainText('see "Tap Me"');
    await expect(page.locator("#editor .view-lines")).not.toContainText('see "Tap Me""'); // the editor's closing quote was replaced, not doubled
    // anywhere else the screen is not offered
    await page.keyboard.press("Meta+a");
    await page.keyboard.press("Backspace");
    await page.keyboard.type("open the app ");
    await expect(widget).not.toContainText("on screen");
  });

  test("10 the device picker lists the named simulator", async ({ page }) => {
    await openStudio(page);
    await page.click("#btn-refresh");
    await expect(page.locator("#device-picker option", { hasText: simName })).toHaveCount(1, { timeout: 30_000 });
  });

  test("11 connect shows the live screen and the widget tree, disconnect clears it", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await expect(page.locator("#device-view img, #device-view canvas").first()).toBeVisible({ timeout: 30_000 });
    await expect(page.locator("#inspector-content")).not.toContainText("Connect to load the widget tree", { timeout: 30_000 });
    await page.click("#btn-connect");
    await expect(page.locator("#status-text")).toHaveText("disconnected");
  });

  test("12 running a passing file lists pass rows and the summary", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/counter.probe");
    await expect(page.locator("#btn-run")).toBeEnabled();
    await page.click("#btn-run");
    await expect(page.locator("#results-list li.pass", { hasText: "counter increments and resets" })).toBeVisible({ timeout: 120_000 });
    await expect(page.locator("#results-summary")).toContainText("1 passed");
  });

  test("13 a failing file shows a fail row with the error and a failed summary", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/failing.probe");
    await page.click("#btn-run");
    await expect(page.locator("#results-list li.fail:not(.step)")).toBeVisible({ timeout: 120_000 });
    await expect(page.locator("#results-list li.err")).toContainText("This text does not exist");
    await expect(page.locator("#results-summary")).toContainText("failed");
  });

  test("14 performance lines appear under a result that measures", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/list.probe");
    await page.click("#btn-run");
    await expect(page.locator("#results-list li.perf").first()).toBeVisible({ timeout: 180_000 });
  });

  test("15 live steps: every step row ends passed and the progress shows step N of M", async ({ page }) => {
    console.log(`device: ${simName}`);
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/counter.probe");
    await page.click("#btn-run");
    await expect(page.locator("#results-list li.pass", { hasText: "counter increments and resets" })).toBeVisible({ timeout: 120_000 });
    const steps = page.locator("#results-list li.step");
    await expect(steps.first()).toBeVisible();
    expect(await page.locator("#results-list li.step.fail").count()).toBe(0);
    expect(await steps.count()).toBeGreaterThanOrEqual(7);
    // End of the run (native Test12): the verdict row heads its steps, the last step is the passing
    // `see "Taps: 0"`, no step is left running, and Cancel is hidden again.
    await expect(page.locator("#results-list > li").first()).toHaveAttribute("aria-label", /^pass: counter increments and resets/);
    await expect(steps.last()).toHaveClass(/\bpass\b/);
    await expect(steps.last()).toContainText("Taps: 0");
    await expect(page.locator("#results-list li.step.running")).toHaveCount(0);
    await expect(page.locator("#btn-cancel")).toBeHidden({ timeout: 30_000 });
  });

  test("16 a failing step keeps a fail row naming its line", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/failing.probe");
    await page.click("#btn-run");
    await expect(page.locator("#results-list li.step.fail")).toBeVisible({ timeout: 120_000 });
    await expect(page.locator("#results-list li.step.fail .line")).toHaveText(/^L\d+$/);
  });

  test("17 Cancel stops a run", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await openPath(page, "probe-tests/list.probe");
    await page.click("#btn-run");
    await expect(page.locator("#btn-cancel")).toBeVisible({ timeout: 30_000 });
    await page.click("#btn-cancel");
    await expect(page.locator("#btn-cancel")).toBeHidden({ timeout: 60_000 });
    const state = await app<{ running: boolean }>(page, "RunState");
    expect(state.running).toBe(false);
  });

  test("18 connecting while the app is not running reports an error", async ({ page }) => {
    await openStudio(page);
    // The suite script relaunches the fixture app; stopping it makes the connect fail.
    const { execFileSync } = await import("node:child_process");
    const bundle = process.env.STUDIO_E2E_BUNDLE_ID ?? "com.alphawavesystems.studioFixture";
    try {
      execFileSync("xcrun", ["simctl", "terminate", udid, bundle]);
    } catch {}
    await page.click("#btn-refresh");
    const picker = page.locator("#device-picker");
    await expect(picker.locator("option", { hasText: simName })).toHaveCount(1, { timeout: 30_000 });
    await picker.selectOption({ label: (await picker.locator("option", { hasText: simName }).first().textContent())! });
    await page.click("#btn-connect");
    await expect(page.locator("#toast-container")).toContainText(/Connect failed/, { timeout: 90_000 });
    execFileSync("xcrun", ["simctl", "launch", udid, bundle]);
    expect(path.basename(workspace).length).toBeGreaterThan(0);
  });
});

// The screenshot pane: Studio started with PROBE_STUDIO_DEVICE_VIEW=0 (the config passes STUDIO_E2E_DEVICE_VIEW through). It is what a physical
// phone or a WiFi connection gets by default; on the suite's simulator it is only reached with =0, so this spec runs in that mode only.
test.describe("Studio with the screenshot pane", () => {
  test.skip(!udid || !workspace || process.env.STUDIO_E2E_DEVICE_VIEW !== "0", "needs a device and STUDIO_E2E_DEVICE_VIEW=0");

  test.afterEach(async ({ page }) => {
    await disconnect(page);
  });

  test("36b the pane shows the screenshot loop's image and no device view", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    await expect(page.locator("#device-view img")).toBeVisible({ timeout: 30_000 });
    await expect(page.locator("#device-view canvas")).toHaveCount(0);
  });
});

// The shared device view, the default for a simulator or an emulator: it runs with STUDIO_E2E_DEVICE_VIEW not set (Studio's default) or =1
// (forced), and not with =0. The pane then draws frames from the loopback hub and relays pointer input to the app.
test.describe("Studio with the shared device view", () => {
  test.skip(!udid || !workspace || process.env.STUDIO_E2E_DEVICE_VIEW === "0", "needs a device, and STUDIO_E2E_DEVICE_VIEW must not be 0");

  test.afterEach(async ({ page }) => {
    await disconnect(page);
  });

  test("36 the pane shows the hub's frames, a click taps the app, Alt+click selects an element", async ({ page }) => {
    await openStudio(page);
    await connect(page);
    const canvas = page.locator("#device-view canvas");
    await expect(canvas).toBeVisible({ timeout: 30_000 });
    // The old frame loop is not running: its image element never appears.
    await expect(page.locator("#device-view img")).toHaveCount(0);
    // Painted, not blank: some pixel is not fully transparent.
    await expect
      .poll(async () => canvas.evaluate((c: HTMLCanvasElement) => {
        const d = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data;
        for (let i = 3; i < d.length; i += 4 * 97) if (d[i] !== 0) return true;
        return false;
      }), { timeout: 30_000 })
      .toBe(true);
    // The inspector text keeps updating while the hub draws (it lists widget types, not their text).
    await expect(page.locator("#inspector-content")).toContainText("Scaffold", { timeout: 30_000 });

    const box = (await canvas.boundingBox())!;
    // The screen is letterboxed in the canvas: map a point in the phone's logical pixels (402x874 on this simulator)
    // to page coordinates.
    const [sw, sh] = [402, 874];
    const scale = Math.min(box.width / sw, box.height / sh);
    const offX = (box.width - sw * scale) / 2;
    const offY = (box.height - sh * scale) / 2;
    const at = (lx: number, ly: number) => [box.x + offX + lx * scale, box.y + offY + ly * scale] as const;

    // "+ tap" needs a selection first.
    await expect(page.locator("#btn-insert-tap")).toBeDisabled();
    // Alt+click selects the element under the pointer: the selector is shown and the inspector is searched for it.
    await canvas.click({ modifiers: ["Alt"], position: { x: offX + sw * scale * 0.5, y: offY + sh * scale * 0.5 } });
    await expect(page.locator("#toast-container")).toContainText("Selected #counter_button", { timeout: 15_000 });
    await expect(page.locator("#inspector-search")).toHaveValue("counter_button");
    // "+ tap" writes a tap step for the selection at the editor cursor.
    await expect(page.locator("#btn-insert-tap")).toBeEnabled();
    await page.locator("#btn-insert-tap").click();
    await expect(page.locator("#editor .view-lines")).toContainText("tap #counter_button");
    // "+ see" writes a see step for the same selection, on a new line below
    await expect(page.locator("#btn-insert-see")).toBeEnabled();
    await page.locator("#btn-insert-see").click();
    await expect(page.locator("#editor .view-lines")).toContainText("see #counter_button");
    // "+ more" (FP-293): the other step forms for the same selection, each listed as the exact line it inserts. A state check is offered whatever
    // the widget's state is now, and a point tap is offered for the click's place on the screen.
    const more = page.locator("#insert-more");
    await expect(more).toBeEnabled();
    const offered = await more.locator("option").allTextContents();
    expect(offered).toContain("see #counter_button is disabled");
    expect(offered).toContain("see #counter_button is enabled");
    expect(offered).toContain("wait until #counter_button appears");
    expect(offered).toContain("store text of #counter_button as counter_button");
    expect(offered.some((l) => /^tap at (\d|[1-9]\d|100)%,(\d|[1-9]\d|100)%$/.test(l))).toBe(true);
    await more.selectOption({ label: "see #counter_button is disabled" });
    await expect(page.locator("#editor .view-lines")).toContainText("see #counter_button is disabled");
    await expect(more).toHaveValue(""); // the menu is back on its title, ready for the next step
    await more.selectOption({ label: "store text of #counter_button as counter_button" });
    await expect(page.locator("#editor .view-lines")).toContainText("store text of #counter_button as counter_button");
    await page.screenshot({ path: path.join(path.dirname(workspace), "ss-36-insert.png") });
    // The selector chip covers the bottom of the screen: dismiss it before using the navigation bar.
    await page.locator("#device-view button", { hasText: "Clear" }).click();

    // A plain click is a tap in the app: the "List" tab of the fixture's navigation bar opens the list screen.
    await expect(page.locator("#inspector-content")).not.toContainText("ListView");
    await page.mouse.click(...at(335, 835));
    await expect(page.locator("#inspector-content")).toContainText("ListView", { timeout: 15_000 });

    await page.click("#btn-connect");
    await expect(page.locator("#status-text")).toHaveText("disconnected");
    await expect(canvas).toHaveCount(0);
  });
});
