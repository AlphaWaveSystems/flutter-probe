import { expect, Page, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// The header row of every pane at the smallest, the default and a wide window: nothing in a header runs past the pane's right edge, no two items of a header
// overlap, and the Inspector's LIVE badge keeps its text (it was cut to "LIV" because the search field would not shrink). The search field is what gives
// way, and it stays usable. The badge is set the way setStatus sets it, so no device is needed. The top toolbar is not a pane header: it has its own spec.

const widths = [1040, 1480, 1920]; // the window's minimum width (studio/main.go), its default, and a wide one

// The Inspector column of the layout grid is 280 px at every window width and has no drag handle, so a test that needs another width sets the grid itself.
const inspectorColumn = (page: Page, px: number) =>
  page.evaluate((px) => (document.getElementById("layout")!.style.gridTemplateColumns = `220px minmax(0, 1fr) 360px ${px}px`), px);

async function headerRows(page: Page) {
  return page.evaluate(() =>
    [...document.querySelectorAll(".pane-title")]
      .filter((title) => title.getBoundingClientRect().width > 0) // a hidden pane (the AI chat) has no row to measure
      .map((title) => {
        const t = title.getBoundingClientRect();
        const style = getComputedStyle(title);
        const pane = title.parentElement!.getBoundingClientRect();
        const items = [...title.children]
          .filter((c) => getComputedStyle(c).display !== "none" && (c as HTMLElement).getBoundingClientRect().width > 0)
          .map((c) => {
            const r = (c as HTMLElement).getBoundingClientRect();
            return { id: c.id || (c as HTMLElement).className || c.tagName, left: r.left, right: r.right };
          });
        return {
          id: title.parentElement?.id || "?",
          // the content box of the row: inside its padding, where the items are laid out
          left: t.left + parseFloat(style.paddingLeft),
          right: t.right - parseFloat(style.paddingRight),
          pane: { left: pane.left, right: pane.right },
          window: window.innerWidth,
          items,
        };
      }),
  );
}

function expectInside(rows: Awaited<ReturnType<typeof headerRows>>) {
  expect(rows.length).toBeGreaterThan(2);
  for (const row of rows) {
    expect(row.pane.left, `${row.id}: the pane starts left of the window`).toBeGreaterThanOrEqual(-0.5);
    expect(row.pane.right, `${row.id}: the pane runs past the window's edge (${row.pane.right} > ${row.window})`).toBeLessThanOrEqual(row.window + 0.5);
    for (const [i, c] of row.items.entries()) {
      expect(c.right, `${row.id}: ${c.id} runs into the row's padding or past the pane (${c.right} > ${row.right})`).toBeLessThanOrEqual(row.right + 0.5);
      expect(c.left, `${row.id}: ${c.id} starts in the row's padding or left of its pane`).toBeGreaterThanOrEqual(row.left - 0.5);
      const next = row.items[i + 1];
      if (next) expect(next.left, `${row.id}: ${c.id} overlaps ${next.id}`).toBeGreaterThanOrEqual(c.right - 0.5);
    }
  }
}

// The Inspector's title, search field and badge do not touch: 8 px between neighbours (the row's gap).
function expectInspectorGaps(rows: Awaited<ReturnType<typeof headerRows>>, items: number) {
  const row = rows.find((r) => r.id === "inspector-pane")!;
  expect(row.items.length).toBe(items);
  for (const [i, c] of row.items.entries()) {
    const next = row.items[i + 1];
    if (next) expect(next.left - c.right, `${c.id} and ${next.id} are closer than 8 px`).toBeGreaterThanOrEqual(7.5);
  }
}

const searchWidth = (page: Page) => page.locator("#inspector-search").evaluate((el) => el.getBoundingClientRect().width);
const badge = (page: Page) => page.locator("#inspector-status").evaluate((el) => ({ text: el.textContent, scroll: el.scrollWidth, client: el.clientWidth }));

test.describe("Pane headers at three window widths", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  for (const width of widths) {
    test(`ph-${width} no header item runs past its pane or overlaps another, and the LIVE badge keeps its text`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await openStudio(page);
      await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live")); // what setStatus does for a connected device
      const rows = await headerRows(page);
      expectInside(rows);
      expectInspectorGaps(rows, 3);
      const b = await badge(page);
      expect(b.text).toBe("live");
      expect(b.scroll, "the badge text is cut").toBeLessThanOrEqual(b.client + 1);
      expect(await searchWidth(page), "the search field has a usable width").toBeGreaterThanOrEqual(60);
    });
  }

  test("ph-long a long search text does not push the badge out or change the field's width", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live"));
    const before = await searchWidth(page);
    await page.fill("#inspector-search", "ElevatedButton(key=[<'a_very_long_key_that_keeps_going_and_going'>]) and more text to search for".repeat(3));
    expectInside(await headerRows(page));
    expect((await badge(page)).scroll).toBeLessThanOrEqual((await badge(page)).client + 1);
    expect(await searchWidth(page)).toBe(before);
  });

  // In the 280 px column the field never reaches 200 px (it is at most about 170 px, with the badge empty), so the cap shows only in a wider pane.
  for (const state of ["live", ""]) {
    test(`ph-wide the Inspector pane at 420 px, badge ${state || "empty"}: the search field stops at 200 px and stays at the right, next to the badge`, async ({ page }) => {
      await page.setViewportSize({ width: 1480, height: 800 });
      await openStudio(page);
      await page.evaluate((text) => (document.getElementById("inspector-status")!.textContent = text), state);
      await inspectorColumn(page, 420);
      const rows = await headerRows(page);
      expectInside(rows);
      expectInspectorGaps(rows, state ? 3 : 2);
      const width = await searchWidth(page);
      expect(width, "the field grew past 200 px").toBeLessThanOrEqual(200.5);
      expect(width, "the field is not as wide as the cap, so the cap is not what this case measures").toBeGreaterThanOrEqual(199.5);
      const row = rows.find((r) => r.id === "inspector-pane")!;
      const [title, field] = row.items;
      expect(field.left - title.right, "the spare room is between the title and the field").toBeGreaterThan(40);
      // the badge is the row's last item, 8 px after the field; empty, it has no width and ends the row
      expect((row.items[2]?.left ?? row.right) - field.right, "the field is not next to the badge").toBeLessThanOrEqual(8.5);
    });
  }

  // 200 px, not less: the title, the badge, the field's own padding and the two gaps need about 149 px with the macOS system font and about 160 px with
  // a wider one, and the row's content box is the pane less 24 px of padding.
  test("ph-narrow the Inspector pane at 200 px (the column has no drag handle today): the badge is whole, the search field shrinks first", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live"));
    const before = await searchWidth(page);
    await inspectorColumn(page, 200);
    const rows = await headerRows(page);
    expectInside(rows);
    expectInspectorGaps(rows, 3);
    const b = await badge(page);
    expect(b.scroll).toBeLessThanOrEqual(b.client + 1);
    expect(await searchWidth(page), "the field did not give way").toBeLessThan(before - 40);
  });

  test("ph-states the badge is empty (hidden) when disconnected and LIVE when connected, and neither state overlaps the search field", async ({ page }) => {
    await page.setViewportSize({ width: 1480, height: 800 });
    await openStudio(page);
    expect(await page.locator("#inspector-status").evaluate((el) => el.textContent)).toBe("");
    const disconnected = await headerRows(page);
    expectInside(disconnected);
    expectInspectorGaps(disconnected, 2); // the empty badge takes no room
    await page.evaluate(() => (document.getElementById("inspector-status")!.textContent = "live"));
    const connected = await headerRows(page);
    expectInside(connected);
    expectInspectorGaps(connected, 3);
  });
});
