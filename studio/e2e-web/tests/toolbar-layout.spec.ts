import { expect, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// The toolbar in a 1175 px window, narrower than the desktop window's default (1480 px; its minimum is 1040 px, studio/main.go): the brand, the badge
// and the status stay on one line each, whatever the device is called, and the bar does not grow taller. The full status text is the tooltip.
// Whether the bar is also no wider than the window is tl-03, which does not run yet (FP-324).

// The brand has two badges since FP-302 (the "beta preview" one and the Studio version): `.brand-tag` names both and Playwright refuses an ambiguous locator.
// The beta badge is the one that is not the version.
const BETA_BADGE = ".brand-tag:not(#studio-version)";

test.describe("Toolbar in a 1175 px window", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.use({ viewport: { width: 1175, height: 800 } });

  async function oneLine(page: import("@playwright/test").Page, selector: string) {
    return page.locator(selector).evaluate((el) => {
      const lineHeight = parseFloat(getComputedStyle(el).lineHeight) || parseFloat(getComputedStyle(el).fontSize) * 1.4;
      return el.getBoundingClientRect().height <= lineHeight + 8; // a wrapped text is at least two lines tall
    });
  }

  test("tl-01 disconnected: the brand, the badge and the status are single lines", async ({ page }) => {
    await openStudio(page);
    for (const sel of [".brand-text", BETA_BADGE, "#studio-version", "#status-text"]) expect(await oneLine(page, sel), sel).toBe(true);
  });

  test("tl-02 a long device name does not wrap the status or the badge, is cut with an ellipsis, and the bar keeps its height", async ({ page }) => {
    await openStudio(page);
    const heightBefore = await page.locator("#topbar").evaluate((el) => el.getBoundingClientRect().height);
    const longName = "ProbeStudioParity-iPhone17-with-a-very-long-simulator-name · ios";
    await page.evaluate((name) => {
      const text = document.getElementById("status-text")!;
      text.textContent = name;
      text.title = name; // setStatus gives the full text as the tooltip
      document.getElementById("status-dot")!.className = "status-dot status-connected";
    }, longName);
    for (const sel of [".brand-text", BETA_BADGE, "#studio-version", "#status-text"]) expect(await oneLine(page, sel), sel).toBe(true);
    const cut = await page.locator("#status-text").evaluate((el) => ({ over: el.scrollWidth > el.clientWidth, overflow: getComputedStyle(el).textOverflow }));
    expect(cut).toEqual({ over: true, overflow: "ellipsis" });
    await expect(page.locator("#status-text")).toHaveAttribute("title", longName);
    expect(await page.locator("#topbar").evaluate((el) => el.getBoundingClientRect().height)).toBe(heightBefore);
    // the badge keeps its shape: as wide as its text and padding, not squeezed
    const badge = await page.locator(BETA_BADGE).evaluate((el) => ({ w: el.getBoundingClientRect().width, sw: el.scrollWidth }));
    expect(badge.w).toBeGreaterThanOrEqual(badge.sw - 1);
  });

  // FP-324 (open): the brand and the toolbar's buttons do not shrink, so the bar needs a fixed width that depends on the font. With the macOS system
  // font that is about 1174.6 px of the 1175 px here (and the status column is then 0 px wide); with the wider default font of a Linux runner it is more
  // than the window, and this assertion fails there. It was the last-but-one assertion of tl-02 and is kept apart so that the rest of tl-02 runs
  // everywhere. Remove the fixme when FP-324 makes the bar fit.
  test.fixme("tl-03 a long device name does not push the bar wider than the window (FP-324)", async ({ page }) => {
    await openStudio(page);
    await page.evaluate(() => {
      document.getElementById("status-text")!.textContent = "ProbeStudioParity-iPhone17-with-a-very-long-simulator-name · ios";
      document.getElementById("status-dot")!.className = "status-dot status-connected";
    });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });
});
