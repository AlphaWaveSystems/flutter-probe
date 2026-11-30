import { expect, Page, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// The phone connected over WiFi in the toolbar's device picker. A WiFi connection is not one of the devices Studio lists, so the picker used to say
// "select device" while the window showed it connected. The `connection:changed` and `wifi:device-found` events the Go side fires are fired by hand,
// and the discovery calls are answered by the test and never reach Studio, so a phone on this network cannot change the result.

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

const phone = { name: "Samsung SM-G991U1 (Android 15)", host: "192.168.100.43", port: 48692, version: "0.29.0" };
const connected = (deviceId: string, deviceName = deviceId) => ({ connected: true, deviceId, deviceName, platform: "android" });
const disconnected = { connected: false, deviceId: "", deviceName: "", platform: "" };

test.describe("A WiFi connection in the device picker", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(async ({ page }) => {
    await captureEvents(page);
    await page.route("**/__headless/call", async (route) => {
      const method = route.request().postDataJSON()?.method;
      if (method === "StartWiFiDiscovery" || method === "StopWiFiDiscovery") return route.fulfill({ json: { result: null } });
      return route.continue();
    });
    await openStudio(page);
    await expect(page.locator("#device-picker option").first()).toBeAttached(); // the list is filled by the first device listing, after start-up
  });
  const picker = (page: Page) => page.locator("#device-picker");
  const shown = (page: Page) => picker(page).evaluate((el) => (el as HTMLSelectElement).selectedOptions[0]?.textContent ?? "");

  test("wp2-01 without a connection the picker says select device", async ({ page }) => {
    await expect.poll(() => shown(page)).toBe("— select device —");
  });

  test("wp2-02 a phone found by discovery and connected shows by the name it announced", async ({ page }) => {
    await page.click("#btn-wifi");
    await fire(page, "wifi:device-found", phone);
    await page.click("#btn-wifi-close");
    await fire(page, "connection:changed", connected("192.168.100.43:48692"));
    await expect.poll(() => shown(page)).toBe("Samsung SM-G991U1 (Android 15) · WiFi");
  });

  test("wp2-03 a connection typed in by hand shows by its address", async ({ page }) => {
    await fire(page, "connection:changed", connected("10.0.0.7:48686"));
    await expect.poll(() => shown(page)).toBe("10.0.0.7:48686 · WiFi");
  });

  test("wp2-04 disconnecting puts the placeholder back", async ({ page }) => {
    await fire(page, "connection:changed", connected("10.0.0.7:48686"));
    await expect.poll(() => shown(page)).toBe("10.0.0.7:48686 · WiFi");
    await fire(page, "connection:changed", disconnected);
    await expect.poll(() => shown(page)).toBe("— select device —");
  });

  test("wp2-05 a connection that is not host:port (a simulator, a USB phone) is not shown as WiFi", async ({ page }) => {
    for (const id of ["RFCT317R1WH", "85C53FA0-F70A-4D6A-B6CD-12642A366C77"]) {
      await fire(page, "connection:changed", connected(id, "Some device"));
      await expect.poll(() => shown(page)).toBe("— select device —");
    }
  });

  test("wp2-06 a refresh that changes the list keeps the WiFi entry while connected", async ({ page }) => {
    // The second listing is answered here with a list that differs from the first, so the picker is rebuilt (an unchanged list is left alone).
    const fake = { id: "fake-1", name: "Fake emulator", platform: "android", kind: "emulator", booted: true, model: "", transport: "", hint: "" };
    await page.route("**/__headless/call", async (route) => {
      if (route.request().postDataJSON()?.method === "ListDevices") return route.fulfill({ json: { result: [fake] } });
      return route.fallback();
    });
    await fire(page, "connection:changed", connected("10.0.0.7:48686"));
    await page.click("#btn-refresh");
    await expect(page.locator("#device-picker option")).toHaveCount(2); // the placeholder and the fake emulator: the list was rebuilt
    await expect.poll(() => shown(page)).toBe("10.0.0.7:48686 \u00b7 WiFi");
  });

  test("wp2-07 a device picked from the list is shown as itself, and the placeholder text is not left on it", async ({ page }) => {
    const options = await picker(page).locator("option").evaluateAll((els) => els.map((e) => ({ value: (e as HTMLOptionElement).value, text: e.textContent })));
    test.skip(options.length < 2, "no device is listed on this machine");
    await fire(page, "connection:changed", connected("10.0.0.7:48686"));
    await picker(page).selectOption(options[1].value);
    await expect.poll(() => shown(page)).toBe(options[1].text);
    expect(await picker(page).locator("option").first().textContent()).toBe("— select device —");
  });
});
