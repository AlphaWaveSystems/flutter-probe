import { expect, test } from "@playwright/test";
import { openStudio, recordCalls, workspace } from "./helpers";

// Suggestions from the screen (FP-270) without a device: the editor offers its keywords and never asks the app for its screen.
test.describe("Suggestions from the screen, no device", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  test("ss-02 without a connection nothing from the screen is offered, and no screen is read", async ({ page }) => {
    const calls = recordCalls(page);
    await openStudio(page);
    await page.locator("#editor .view-lines").click();
    await page.keyboard.press("Meta+a");
    await page.keyboard.press("Backspace");
    await page.keyboard.type('see "');
    await page.keyboard.press("Control+Space"); // ask for a list by hand as well
    await page.waitForTimeout(800);
    await expect(page.locator("#editor .suggest-widget")).not.toContainText("on screen");
    expect(calls.GetScreenSelectors ?? 0).toBe(0);
    // keywords are still offered where no selector goes
    await page.keyboard.press("Escape");
    await page.keyboard.press("Meta+a");
    await page.keyboard.press("Backspace");
    await page.keyboard.type("ope");
    await expect(page.locator("#editor .suggest-widget")).toContainText("open", { timeout: 10_000 });
  });
});
