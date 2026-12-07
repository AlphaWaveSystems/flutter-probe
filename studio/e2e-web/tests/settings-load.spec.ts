import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as path from "node:path";
import { app, openStudio, settingsReady, workspace } from "./helpers";

// Settings is switched off until probe.yaml has been read (FP-320). Before this, the fields were open at once and the load wrote into them when it
// answered, so what a person typed in between was lost, and a load that failed left an empty form that Save wrote over the file. The loads are held
// back or refused here with a route on the bridge, so the window the person had is long enough to test.

const yamlPath = path.join(workspace, "probe.yaml");
let original = "";

type Plan = { workspace?: "slow" | "fail"; ai?: "fail"; slowMs?: number };

/** Answers the two loads of the form as the plan says; the first LoadWorkspaceSettings can be held back and later ones are not. */
async function plan(page: Page, p: Plan) {
  let calls = 0;
  await page.route("**/__headless/call", async (route) => {
    const body = route.request().postData() ?? "";
    if (body.includes('"method":"LoadWorkspaceSettings"')) {
      calls++;
      if (p.workspace === "fail") return route.fulfill({ json: { error: "permission denied while reading probe.yaml" } });
      if (p.workspace === "slow" && calls === 1) await new Promise((r) => setTimeout(r, p.slowMs ?? 1500));
    }
    if (body.includes('"method":"LoadAISettings"') && p.ai === "fail") return route.fulfill({ json: { error: "ai settings are not readable" } });
    await route.continue();
  });
}

/** True when the bridge request calls the named Go method. */
const calls = (body: string | null, method: string) => (body ?? "").includes(`"method":"${method}"`);
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

const guard = (page: Page) => page.locator("#settings-guard");
const prefsBox = (page: Page) => page.locator("#settings-clear-data-sim");
const note = (page: Page) => page.locator("#settings-load-note");

test.describe("Settings while probe.yaml is being read", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(() => {
    original = fs.readFileSync(yamlPath, "utf8");
  });
  test.afterEach(async ({ page }) => {
    fs.writeFileSync(yamlPath, original);
    await app(page, "SetClearDataWithoutAsking", false).catch(() => undefined); // leave the run's preferences as they were found
  });

  test("sl-01 until the load returns the form and Save are off and say why; nothing typed is lost after it", async ({ page }) => {
    await plan(page, { workspace: "slow" });
    await openStudio(page);
    await page.click("#btn-settings");
    await expect(page.locator("#settings-overlay")).toBeVisible();
    await expect(note(page)).toBeVisible();
    await expect(note(page)).toHaveText("Loading probe.yaml…");
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(page.locator("#settings-environment")).toBeDisabled();
    await expect(page.locator("#settings-port")).toBeDisabled();
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
    // Typing is impossible, not just overwritten later.
    await expect(page.locator("#settings-environment").fill("TYPED=early", { timeout: 500 })).rejects.toThrow();
    await settingsReady(page);
    await expect(note(page)).toBeHidden();
    await expect(page.locator("#settings-port")).toHaveValue(/^\d+$/);
    await expect(page.locator("#settings-environment")).toHaveValue(""); // what probe.yaml holds, not what was tried
    await expect(page.locator("#btn-settings-save")).toBeEnabled();
    // What is typed after the load stays: nothing answers later and overwrites it.
    await page.fill("#settings-environment", "TYPED=late");
    await page.waitForTimeout(2000);
    await expect(page.locator("#settings-environment")).toHaveValue("TYPED=late");
  });

  test("sl-02 a load that fails leaves a plain message and a form that cannot be saved over the file", async ({ page }) => {
    await plan(page, { workspace: "fail" });
    await openStudio(page);
    await page.click("#btn-settings");
    await expect(note(page)).toContainText("probe.yaml could not be read, so nothing in this form can be saved");
    await expect(note(page)).toContainText("permission denied while reading probe.yaml");
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
    // Everything in the card is off, also what is not kept in probe.yaml: the Studio preference box and the AI buttons.
    await expect(prefsBox(page)).toBeDisabled();
    for (const id of ["#btn-ai-find-models", "#btn-ai-list-models", "#btn-ai-test"]) await expect(page.locator(id)).toBeDisabled();
    // Even with the switch forced off (a script, an extension), the Save handler itself refuses: loadedSettings is unset.
    await page.evaluate(() => {
      (document.getElementById("settings-guard") as HTMLFieldSetElement).disabled = false;
      (document.getElementById("btn-settings-save") as HTMLButtonElement).click();
    });
    await page.waitForTimeout(500);
    await expect(page.locator("#settings-overlay")).toBeVisible();
    expect(fs.readFileSync(yamlPath, "utf8")).toBe(original);
  });

  test("sl-03 a form whose AI settings cannot be read is not saved either", async ({ page }) => {
    await plan(page, { ai: "fail" });
    await openStudio(page);
    await page.click("#btn-settings");
    await expect(note(page)).toContainText("ai settings are not readable");
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
    expect(fs.readFileSync(yamlPath, "utf8")).toBe(original);
  });

  test("sl-04 after a failed load the next open reads again and the form works", async ({ page }) => {
    let fail = true;
    await page.route("**/__headless/call", async (route) => {
      const body = route.request().postData() ?? "";
      if (fail && body.includes('"method":"LoadWorkspaceSettings"')) return route.fulfill({ json: { error: "boom" } });
      await route.continue();
    });
    await openStudio(page);
    await page.click("#btn-settings");
    await expect(note(page)).toContainText("boom");
    await page.click("#btn-settings-close");
    fail = false;
    await page.click("#btn-settings");
    await settingsReady(page);
    await expect(note(page)).toBeHidden();
    await expect(page.locator("#settings-port")).toHaveValue(/^\d+$/);
    await expect(page.locator("#btn-settings-save")).toBeEnabled();
  });

  test("sl-05 a slow load of an earlier open does not answer over a later one", async ({ page }) => {
    await plan(page, { workspace: "slow", slowMs: 2500 });
    await openStudio(page);
    await page.click("#btn-settings"); // the first load is held back
    await expect(note(page)).toHaveText("Loading probe.yaml…");
    await page.click("#btn-settings-close");
    await page.click("#btn-settings"); // the second load answers at once
    await settingsReady(page);
    await page.fill("#settings-environment", "SECOND=open");
    await page.waitForTimeout(3500); // the first load answers in the meantime
    await expect(page.locator("#settings-environment")).toHaveValue("SECOND=open");
    await expect(guard(page)).toHaveJSProperty("disabled", false);
  });

  test("sl-06 an earlier open that finishes late does not switch the form on while a later open is still loading", async ({ page }) => {
    let ws = 0;
    let prefs = 0;
    await page.route("**/__headless/call", async (route) => {
      const body = route.request().postData() ?? "";
      if (body.includes('"method":"LoadWorkspaceSettings"') && ++ws === 2) await new Promise((r) => setTimeout(r, 2500)); // the second open reads slowly
      if (body.includes('"method":"GetStudioPrefs"') && ++prefs === 1) await new Promise((r) => setTimeout(r, 1200)); // the first open ends late
      await route.continue();
    });
    await openStudio(page);
    await page.click("#btn-settings");
    await page.click("#btn-settings-close");
    await page.click("#btn-settings"); // the second open: its workspace load is held back for 2.5 s
    await page.waitForTimeout(1800); // the first open has finished by now (1.2 s)
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(note(page)).toBeVisible();
    await settingsReady(page);
  });

  test("sl-07 the preferences of an earlier open, answered late, do not put the box back after it was pressed in a later open", async ({ page }) => {
    let prefs = 0;
    let lateAnswered = false;
    await page.route("**/__headless/call", async (route) => {
      if (calls(route.request().postData(), "GetStudioPrefs") && ++prefs === 1) {
        const response = await route.fetch(); // read now (the box is off), handed to the page late
        await sleep(2500);
        lateAnswered = true;
        return route.fulfill({ response });
      }
      await route.continue();
    });
    await openStudio(page);
    await page.click("#btn-settings"); // the first open: its preferences are held back
    await expect(note(page)).toHaveText("Loading probe.yaml…");
    await page.click("#btn-settings-close");
    await page.click("#btn-settings"); // the second open answers at once
    await settingsReady(page);
    await expect(prefsBox(page)).not.toBeChecked();
    await prefsBox(page).check();
    await expect(page.locator("#toast-container .toast", { hasText: "runs without asking on simulators and emulators" })).toBeVisible();
    await expect.poll(() => lateAnswered, { timeout: 10_000 }).toBe(true);
    await page.waitForTimeout(500);
    await expect(prefsBox(page)).toBeChecked(); // what the person pressed, not the answer of the first open
    expect(await app<{ clearDataWithoutAsking: boolean }>(page, "GetStudioPrefs")).toEqual({ clearDataWithoutAsking: true });
    await expect(guard(page)).toHaveJSProperty("disabled", false);
  });

  test("sl-08 the form stays off until the Studio preferences have answered too", async ({ page }) => {
    let prefsAnswered = false;
    await page.route("**/__headless/call", async (route) => {
      if (calls(route.request().postData(), "GetStudioPrefs")) {
        await sleep(2500);
        prefsAnswered = true;
      }
      await route.continue();
    });
    await openStudio(page);
    const aiRead = page.waitForResponse((r) => calls(r.request().postData(), "LoadAISettings"));
    await page.click("#btn-settings");
    await aiRead; // probe.yaml and the AI settings are in: only the preferences are missing
    await expect(page.locator("#settings-port")).toHaveValue(/^\d+$/);
    await page.waitForTimeout(500);
    expect(prefsAnswered).toBe(false);
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(note(page)).toBeVisible();
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
    await expect(prefsBox(page)).toBeDisabled();
    await settingsReady(page);
    expect(prefsAnswered).toBe(true);
    await expect(note(page)).toBeHidden();
  });

  test("sl-09 the box shows the stored preference on the first open", async ({ page }) => {
    await openStudio(page);
    await app(page, "SetClearDataWithoutAsking", true); // stored, and never shown in this page yet
    await page.click("#btn-settings");
    await settingsReady(page);
    await expect(prefsBox(page)).toBeChecked();
  });

  test("sl-10 a load that fails after the workspace was closed says nothing on the view that asks for a workspace", async ({ page }) => {
    let ws = 0;
    let lateAnswered = false;
    await page.route("**/__headless/call", async (route) => {
      if (calls(route.request().postData(), "LoadWorkspaceSettings") && ++ws === 1) {
        await sleep(2500);
        lateAnswered = true;
        return route.fulfill({ json: { error: "late failure of the first open" } });
      }
      await route.continue();
    });
    await openStudio(page);
    await page.click("#btn-settings"); // the load is held back, and will fail
    await expect(note(page)).toHaveText("Loading probe.yaml…");
    await page.click("#btn-settings-close");
    await page.click("#btn-close-workspace");
    await expect(page.locator("#toast-container .toast", { hasText: "Workspace closed" })).toBeVisible();
    await page.click("#btn-settings");
    await expect(page.locator("#settings-no-workspace")).toBeVisible();
    await expect(note(page)).toBeHidden();
    await expect.poll(() => lateAnswered, { timeout: 10_000 }).toBe(true);
    await page.waitForTimeout(500);
    await expect(page.locator("#toast-container .toast", { hasText: "Cannot load settings" })).toHaveCount(0);
    await expect(note(page)).toBeHidden();
    await expect(note(page)).not.toContainText("could not be read");
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
  });

  test("sl-11 without a workspace the first open shows no loading note, and nothing can be saved", async ({ page }) => {
    await openStudio(page);
    await page.click("#btn-close-workspace");
    await expect(page.locator("#toast-container .toast", { hasText: "Workspace closed" })).toBeVisible();
    await page.click("#btn-settings"); // the first open of Settings in this page
    await expect(page.locator("#settings-no-workspace")).toBeVisible();
    await expect(note(page)).toBeHidden();
    await expect(note(page)).toHaveText("");
    await expect(guard(page)).toHaveJSProperty("disabled", true);
    await expect(page.locator("#btn-settings-save")).toBeDisabled();
    await page.waitForTimeout(1000);
    await expect(note(page)).toBeHidden(); // and it stays that way
  });

  test("sl-12 the AI settings of an earlier open, answered late, do not answer over a later one", async ({ page }) => {
    let ai = 0;
    let lateAnswered = false;
    await page.route("**/__headless/call", async (route) => {
      if (calls(route.request().postData(), "LoadAISettings") && ++ai === 1) {
        const response = await route.fetch();
        await sleep(2500);
        lateAnswered = true;
        return route.fulfill({ response });
      }
      await route.continue();
    });
    await openStudio(page);
    const firstAsked = page.waitForRequest((r) => calls(r.postData(), "LoadAISettings"));
    await page.click("#btn-settings");
    await firstAsked; // the first open has read probe.yaml and waits for its AI settings
    await page.click("#btn-settings-close");
    await page.click("#btn-settings"); // the second open answers at once
    await settingsReady(page);
    await page.fill("#settings-ai-model", "typed-in-the-second-open");
    await expect.poll(() => lateAnswered, { timeout: 10_000 }).toBe(true);
    await page.waitForTimeout(500);
    await expect(page.locator("#settings-ai-model")).toHaveValue("typed-in-the-second-open");
    await expect(guard(page)).toHaveJSProperty("disabled", false);
  });
});
