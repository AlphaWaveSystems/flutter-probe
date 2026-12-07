import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as path from "node:path";
import { openStudio, settingsReady, workspace } from "./helpers";

// The environment editor of Settings (FP-270): one NAME=VALUE per line, saved under `environment:` in probe.yaml, shown again when Settings is
// reopened, and refused with the reason (probe.yaml untouched) when a name is not a name. The workspace's probe.yaml is put back after each test.

const yamlPath = path.join(workspace, "probe.yaml");
let original = "";

async function openSettings(page: Page) {
  await openStudio(page);
  await page.click("#btn-settings");
  await expect(page.locator("#settings-overlay")).toBeVisible();
  await expect(page.locator("#settings-port")).toHaveValue(/^\d+$/); // the load has filled the form
}

test.describe("Settings environment editor", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(() => {
    original = fs.readFileSync(yamlPath, "utf8");
  });
  test.afterEach(() => fs.writeFileSync(yamlPath, original));

  test("ee-01 names and values are saved under environment: and shown again", async ({ page }) => {
    expect(original).not.toContain("environment:");
    await openSettings(page);
    await expect(page.locator("#settings-environment")).toHaveValue("");
    await page.fill("#settings-environment", "USER_NAME=alice\nAPI_URL=https://staging.example.test/v1?a=b");
    await page.screenshot({ path: path.join(path.dirname(yamlPath), "..", "ee-01-form.png") });
    await page.click("#btn-settings-save");
    await expect(page.locator("#settings-overlay")).toBeHidden();
    const yaml = fs.readFileSync(yamlPath, "utf8");
    expect(yaml).toMatch(/environment:\n {2}API_URL: https:\/\/staging\.example\.test\/v1\?a=b\n {2}USER_NAME: alice/);
    // the rest of the file is as it was
    expect(yaml.startsWith(original.trimEnd())).toBe(true);
    await page.click("#btn-settings");
    await expect(page.locator("#settings-environment")).toHaveValue("API_URL=https://staging.example.test/v1?a=b\nUSER_NAME=alice");
  });

  test("ee-02 a wrong name is refused with the reason, and probe.yaml is not changed", async ({ page }) => {
    await openSettings(page);
    await page.fill("#settings-environment", "GOOD=1\nMY-VAR=s3cret");
    await page.click("#btn-settings-save");
    const toast = page.locator("#toast-container .toast", { hasText: "line 2" });
    await expect(toast).toBeVisible();
    await expect(toast).not.toContainText("s3cret"); // a value is never repeated
    await expect(page.locator("#settings-overlay")).toBeVisible(); // the form stays open
    expect(fs.readFileSync(yamlPath, "utf8")).toBe(original);
  });

  test("ee-03 taking a line out removes its key, and the last one takes the block with it", async ({ page }) => {
    fs.writeFileSync(yamlPath, original.trimEnd() + "\nenvironment:\n  KEEP: one\n  DROP: two\n");
    await openSettings(page);
    await expect(page.locator("#settings-environment")).toHaveValue("DROP=two\nKEEP=one");
    await page.fill("#settings-environment", "KEEP=one");
    await page.click("#btn-settings-save");
    await expect(page.locator("#settings-overlay")).toBeHidden();
    expect(fs.readFileSync(yamlPath, "utf8")).not.toContain("DROP");
    await page.click("#btn-settings");
    await settingsReady(page); // the form is off until the load has filled it, so the next fill cannot be overwritten by it
    await expect(page.locator("#settings-environment")).toHaveValue("KEEP=one");
    await page.fill("#settings-environment", "");
    await page.click("#btn-settings-save");
    await expect(page.locator("#settings-overlay")).toBeHidden();
    expect(fs.readFileSync(yamlPath, "utf8")).not.toContain("environment");
  });
});
