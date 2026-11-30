import { expect, Page, test } from "@playwright/test";
import { openStudio, workspace } from "./helpers";

// Pairing in the WiFi overlay: a phone found on the network is selected, the person types the code the phone shows and presses Pair. The
// `wifi:device-found` event is fired by hand and every Go call the overlay makes is answered here (discovery, the pairing flag, PairWiFi,
// the saved-token check), so no device, no discovery and no keychain are involved.

const REFUSED = "The phone did not accept the code. Open the pairing screen again on the phone.";
const CLOSED_NOTE = "Open Pair with Studio on the phone to get a code.";

type Call = { method: string; args: unknown[] };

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

type Answers = { pairing?: boolean; pair?: { result?: unknown; error?: string }; saved?: boolean };

/** Answers the Go calls of the overlay by hand and records what the page asked. */
async function stubGo(page: Page, answers: Answers = {}): Promise<Call[]> {
  const calls: Call[] = [];
  await page.route("**/__headless/call", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}");
    const method = body.method as string;
    const watched = ["StartWiFiDiscovery", "StopWiFiDiscovery", "WiFiPairingOpen", "PairWiFi", "WiFiTokenSaved", "ConnectWiFi", "SaveWiFiToken"];
    if (!watched.includes(method)) return route.continue();
    calls.push({ method, args: body.args ?? [] });
    switch (method) {
      case "WiFiPairingOpen":
        return route.fulfill({ json: { result: answers.pairing ?? false } });
      case "PairWiFi":
        return route.fulfill({ json: answers.pair?.error ? { error: answers.pair.error } : { result: answers.pair?.result ?? { connected: true } } });
      case "WiFiTokenSaved":
        return route.fulfill({ json: { result: answers.saved ?? false } });
      case "ConnectWiFi":
        return route.fulfill({ json: { result: { connected: true } } });
      default:
        return route.fulfill({ json: { result: null } });
    }
  });
  return calls;
}

async function selectPhone(page: Page, name = "Desk phone") {
  await page.click("#btn-wifi");
  await fire(page, "wifi:device-found", { name, host: "192.168.1.20", port: 48686, version: "0.29.0" });
  await page.locator("#wifi-devices li", { hasText: name }).click();
  await expect(page.locator("#wifi-token-row")).toBeVisible();
}

test.describe("Pairing with the code on the phone", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");
  test.beforeEach(async ({ page }) => {
    await captureEvents(page);
    await openStudio(page);
  });

  test("wp-01 a selected phone offers the code field above the token field, with their labels", async ({ page }) => {
    await stubGo(page, { pairing: true });
    await selectPhone(page);
    const code = page.locator("#wifi-pair-input");
    await expect(page.locator("label[for=wifi-pair-input]")).toHaveText("Pairing code shown on the phone");
    await expect(code).toHaveAttribute("inputmode", "numeric");
    await expect(code).toHaveAttribute("maxlength", "9");
    await expect(code).toHaveAttribute("autocomplete", "off");
    await expect(page.locator("#btn-wifi-pair")).toHaveText("Pair");
    await expect(page.locator("label[for=wifi-token-input]")).toHaveText("or paste the agent token");
    const above = await page.evaluate(() => {
      const a = document.getElementById("wifi-pair-input")!.getBoundingClientRect();
      const b = document.getElementById("wifi-token-input")!.getBoundingClientRect();
      return a.bottom <= b.top;
    });
    expect(above).toBe(true);
  });

  test("wp-02 the dim line shows when the phone is not showing a code, and not when it is", async ({ page }) => {
    await stubGo(page, { pairing: false });
    await selectPhone(page);
    await expect(page.locator("#wifi-pair-note")).toHaveText(CLOSED_NOTE);
    await expect(page.locator("#wifi-pair-note")).toBeVisible();
    await expect(page.locator("#btn-wifi-pair")).toBeEnabled(); // trying is still allowed
    await page.unroute("**/__headless/call");
    await stubGo(page, { pairing: true });
    await page.locator("#wifi-devices li").first().click();
    await expect(page.locator("#wifi-pair-note")).toBeHidden();
  });

  test("wp-03 Pair sends the digits, the address and the device name; success closes the overlay and shows the connection", async ({ page }) => {
    const calls = await stubGo(page, { pairing: true });
    await selectPhone(page);
    await page.locator("#wifi-pair-input").fill("1234 5678");
    await page.click("#btn-wifi-pair");
    await expect(page.locator("#wifi-overlay")).toBeHidden();
    await expect(page.locator("#status-text")).toContainText("Connected \u00b7 Desk phone");
    const pair = calls.find((c) => c.method === "PairWiFi");
    expect(pair?.args).toEqual(["192.168.1.20", 48686, "12345678", "Desk phone"]);
    expect(calls.some((c) => c.method === "ConnectWiFi")).toBe(false); // the token never passes through the page
    expect(calls.some((c) => c.method === "SaveWiFiToken")).toBe(false);
  });

  test("wp-04 a refused code shows the sentence in the overlay, keeps the code and the overlay open", async ({ page }) => {
    await stubGo(page, { pairing: true, pair: { error: REFUSED } });
    await selectPhone(page);
    await page.locator("#wifi-pair-input").fill("87654321");
    await page.click("#btn-wifi-pair");
    const msg = page.locator("#wifi-pair-msg");
    await expect(msg).toHaveText(REFUSED);
    await expect(msg).toHaveClass(/err/);
    await expect(page.locator("#wifi-pair-input")).toHaveValue("8765 4321");
    await expect(page.locator("#wifi-overlay")).toBeVisible();
    await expect(page.locator("#btn-wifi-pair")).toBeEnabled();
  });

  test("wp-05 a code that is not 8 digits is not sent; the field says what a code is", async ({ page }) => {
    const calls = await stubGo(page, { pairing: true });
    await selectPhone(page);
    await page.locator("#wifi-pair-input").fill("1234567");
    await page.click("#btn-wifi-pair");
    await expect(page.locator("#wifi-pair-msg")).toHaveText("The pairing code is 8 digits, as shown on the phone.");
    await page.waitForTimeout(400); // a call that was sent anyway would have been recorded by now, and its "Pairing..." would have replaced the sentence
    await expect(page.locator("#wifi-pair-msg")).toHaveText("The pairing code is 8 digits, as shown on the phone.");
    expect(calls.some((c) => c.method === "PairWiFi")).toBe(false);
  });

  test("wp-06 the field takes digits only and groups them in fours", async ({ page }) => {
    await stubGo(page, { pairing: true });
    await selectPhone(page);
    const code = page.locator("#wifi-pair-input");
    await code.pressSequentially("12ab34-5678");
    await expect(code).toHaveValue("1234 5678");
  });

  test("wp-07 the token path below still connects and saves a pasted token", async ({ page }) => {
    const calls = await stubGo(page, { pairing: false });
    await selectPhone(page);
    await page.locator("#wifi-token-input").fill("pastedTokenValue1");
    await page.click("#btn-wifi-connect");
    await expect(page.locator("#wifi-overlay")).toBeHidden();
    expect(calls.find((c) => c.method === "ConnectWiFi")?.args).toEqual(["192.168.1.20", 48686, "pastedTokenValue1"]);
    expect(calls.find((c) => c.method === "SaveWiFiToken")?.args).toEqual(["Desk phone", "pastedTokenValue1"]);
    expect(calls.some((c) => c.method === "PairWiFi")).toBe(false);
  });

  test("wp-08 the refusal text and a device name with markup are shown as text, and a reopened overlay has no old code or message", async ({ page }) => {
    await stubGo(page, { pairing: true, pair: { error: "<img src=x onerror=alert(1)>" } });
    await selectPhone(page, "<b>Desk</b>");
    await page.locator("#wifi-pair-input").fill("12345678");
    await page.click("#btn-wifi-pair");
    const msg = page.locator("#wifi-pair-msg");
    await expect(msg).toContainText("<img src=x onerror=alert(1)>");
    expect(await msg.evaluate((el) => el.children.length)).toBe(0);
    await page.click("#btn-wifi-close");
    await page.click("#btn-wifi");
    await expect(page.locator("#wifi-pair-input")).toHaveValue("");
    await expect(page.locator("#wifi-pair-msg")).toBeHidden();
  });
});
