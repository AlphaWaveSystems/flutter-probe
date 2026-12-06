import { expect, Page, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// The header row of every pane at the smallest, the default and a wide window: nothing in a header runs past the pane's right edge, no two items of a header
// overlap, and the Inspector's LIVE badge keeps its text (it was cut to "LIV" because the search field would not shrink). The search field is what gives
// way, and it stays usable. The badge is set the way setStatus sets it, so no device is needed. The top toolbar is not a pane header: it has its own spec.

const widths = [1040, 1480, 1920]; // the window's minimum width (studio/main.go), its default, and a wide one

async function headerRows(page: Page) {
  return page.evaluate(() =>
    [...document.querySelectorAll(".pane-title")].map((title) => {
      const t = title.getBoundingClientRect();
      const items = [...title.children]
        .filter((c) => getComputedStyle(c).display !== "none" && (c as HTMLElement).getBoundingClientRect().width > 0)
        .map((c) => {
          const r = (c as HTMLElement).getBoundingClientRect();
          return { id: c.id || (c as HTMLElement).className || c.tagName, left: r.left, right: r.right };
        });
      return { id: title.parentElement?.id || "?", left: t.left, right: t.right, items };
    }),
  );
}

function expectInside(rows: Awaited<ReturnType<typeof headerRows>>) {
  expect(rows.length).toBeGreaterThan(2);
  for (const row of rows) {
    for (const [i, c] of row.items.entries()) {
      expect(c.right, `${row.id}: ${c.id} runs past the pane's edge (${c.right} > ${row.right})`).toBeLessThanOrEqual(row.right + 0.5);
      expect(c.left, `${row.id}: ${c.id} starts left of its pane`).toBeGreaterThanOrEqual(row.left - 0.5);
      const next = row.items[i + 1];
      if (next) expect(next.left, `${row.id}: ${c.id} overlaps ${next.id}`).toBeGreaterThanOrEqual(c.right - 0.5);
    }
  }
}

const badge = (page: Page) => page.locator("#inspector-status").evaluate((el) => ({ text: el.textContent, scroll: el.scrollWidth, client: el.clientWidth }));

test.describe("Pane headers at three window widths", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  for (const width of widths) {
    test(`ph-${width} no header item runs past its pane or overlaps another, and the LIVE badge keeps its text`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await openStudio(page);
      await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live")); // what setStatus does for a connected device
      expectInside(await headerRows(page));
      const b = await badge(page);
      expect(b.text).toBe("live");
      expect(b.scroll, "the badge text is cut").toBeLessThanOrEqual(b.client + 1);
      expect(await page.locator("#inspector-search").evaluate((el) => el.getBoundingClientRect().width), "the search field has a usable width").toBeGreaterThanOrEqual(60);
    });
  }

  test("ph-long a long search text does not push the badge out, and the field does not grow past 200 px", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live"));
    await page.fill("#inspector-search", "ElevatedButton(key=[<'a_very_long_key_that_keeps_going_and_going'>]) and more text to search for".repeat(3));
    expectInside(await headerRows(page));
    expect((await badge(page)).scroll).toBeLessThanOrEqual((await badge(page)).client + 1);
    expect(await page.locator("#inspector-search").evaluate((el) => el.getBoundingClientRect().width)).toBeLessThanOrEqual(200.5);
  });

  test("ph-narrow the Inspector pane at 180 px (the column has no drag handle today): the badge is whole, the search field shrinks first", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    await page.evaluate(() => {
      document.getElementById("inspector-status")!.textContent = "live";
      document.getElementById("layout")!.style.gridTemplateColumns = "220px minmax(0, 1fr) 360px 180px";
    });
    expectInside(await headerRows(page));
    const b = await badge(page);
    expect(b.scroll).toBeLessThanOrEqual(b.client + 1);
    expect(await page.locator("#inspector-search").evaluate((el) => el.getBoundingClientRect().width)).toBeLessThan(200);
  });

  test("ph-states the badge is empty (hidden) when disconnected and LIVE when connected, and neither state overlaps the search field", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    expect(await page.locator("#inspector-status").evaluate((el) => el.textContent)).toBe("");
    expectInside(await headerRows(page));
    await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live"));
    expectInside(await headerRows(page));
  });
});
