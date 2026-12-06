import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as path from "node:path";
import { openStudio, settingsReady, workspace } from "./helpers";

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

const guard = (page: Page) => page.locator("#settings-guard");
const note = (page: Page) => page.locator("#settings-load-note");

test.describe("Settings while probe.yaml is being read", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(() => {
    original = fs.readFileSync(yamlPath, "utf8");
  });
  test.afterEach(() => fs.writeFileSync(yamlPath, original));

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
});
