import { expect, Page, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// What the WiFi overlay says when it has searched for ten seconds and listed nothing: what to check, and that Connect manually works without
// discovery. The page's clock is faked and the discovery calls are answered by the test and never reach Studio, so no device is needed and a
// phone that happens to be on this network cannot change the result. A device found is fired by hand, as the Go side fires it.

async function captureEvents(page: Page) {
  await page.addInitScript(() => {
    const handlers: Record<string, Array<(...a: unknown[]) => void>> = {};
    (window as any).__handlers = handlers;
    let rt: any;
    Object.defineProperty(window, "runtime", {
      configurable: true,
      get: () => rt,
      set: (v) => {
        rt = v;
        const orig = v.EventsOnMultiple.bind(v);
        v.EventsOnMultiple = (name: string, cb: (...a: unknown[]) => void, max: number) => {
          (handlers[name] = handlers[name] || []).push(cb);
          return orig(name, cb, max);
        };
      },
    });
  });
}

const fire = (page: Page, name: string, ...args: unknown[]) =>
  page.evaluate(([n, a]) => (((window as any).__handlers[n as string]) || []).forEach((cb: (...x: unknown[]) => void) => cb(...(a as unknown[]))), [name, args] as const);

const phone = { name: "iOS device", host: "192.168.100.210", port: 48686, version: "0.29.0" };

test.describe("The WiFi overlay after a long search", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(async ({ page }) => {
    await captureEvents(page);
    // The browse is never started (the call is answered here, not by Studio), so a device on this network is not listed and cannot reach the page.
    await page.route("**/__headless/call", async (route) => {
      const method = route.request().postDataJSON()?.method;
      if (method === "StartWiFiDiscovery" || method === "StopWiFiDiscovery") return route.fulfill({ json: { result: null } });
      return route.continue();
    });
    await page.clock.install({ time: new Date("2026-01-01T00:00:00Z") });
    await openStudio(page);
    await page.clock.pauseAt(new Date("2026-01-01T00:00:10Z")); // from here only runFor moves the page's time
  });
  const hint = (page: Page) => page.locator("#wifi-search-hint");
  const open = (page: Page) => page.click("#btn-wifi");

  test("wh-01 nothing is said before ten seconds; after, the hint names what to check and says Connect manually works", async ({ page }) => {
    await open(page);
    await page.clock.runFor(9000);
    await expect(hint(page)).toBeHidden();
    await page.clock.runFor(2000);
    await expect(hint(page)).toBeVisible();
    const text = (await hint(page).textContent()) ?? "";
    for (const part of ["foreground", "PROBE_WIFI=true", "same network", "Connect manually"]) expect(text).toContain(part);
    const onMac = await page.evaluate(() => navigator.userAgent.includes("Mac"));
    expect(text.includes("Local Network")).toBe(onMac); // the macOS setting is named on macOS only
    await page.clock.runFor(60_000);
    await expect(hint(page)).toHaveText(text); // it does not change as the seconds pass
  });

  test("wh-02 a device found before ten seconds means the hint never shows", async ({ page }) => {
    await open(page);
    await page.clock.runFor(5000);
    await fire(page, "wifi:device-found", phone);
    await page.clock.runFor(30_000);
    await expect(hint(page)).toBeHidden();
    await expect(page.locator("#wifi-devices li")).toHaveCount(1);
  });

  test("wh-03 a device found after the hint is up takes it away", async ({ page }) => {
    await open(page);
    await page.clock.runFor(11_000);
    await expect(hint(page)).toBeVisible();
    await fire(page, "wifi:device-found", phone);
    await expect(hint(page)).toBeHidden();
    await expect(hint(page)).toHaveText("");
  });

  test("wh-04 closing the overlay takes the hint away, and opening it again starts the count from zero", async ({ page }) => {
    await open(page);
    await page.clock.runFor(11_000);
    await expect(hint(page)).toBeVisible();
    await page.click("#btn-wifi-close");
    await expect(hint(page)).toBeHidden();
    await open(page);
    await expect(hint(page)).toBeHidden();
    await page.clock.runFor(9000);
    await expect(hint(page)).toBeHidden(); // nine seconds since it was opened again, not twenty
    await page.clock.runFor(2000);
    await expect(hint(page)).toBeVisible();
  });
});
