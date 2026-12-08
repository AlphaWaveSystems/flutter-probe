import { expect, Page, test } from "@playwright/test";
import { openStudio, recordCalls, workspace } from "./helpers";

// A recording that Studio ends (the app's connection was lost, or a restart moved it to HTTP) is taken over by the window: the steps recorded so far go into the
// editor, the person is told why in words, the Record button is back, and a second event, or a Stop after it, changes nothing. No device is needed: the Go calls
// that would reach one are answered by hand (a device, Connect, StartRecording, StopRecording), and the event Studio sends is delivered to the page the way the
// bridge delivers it, so the page's own handler (main.ts, through registerRecorderEnded) runs. What Go does at the moment the connection drops is the Go tests'
// (studio/recording_connection_loss_test.go: a fake agent that drops mid-recording).

const device = { id: "emu-1", name: "Pixel Test", platform: "android", kind: "emulator", state: "device", booted: true };
const recorded = `  tap "Login"\n  tap "Save"\n`;

async function answerCalls(page: Page) {
  await page.route("**/__headless/call", async (route) => {
    const body = route.request().postData() ?? "";
    if (body.includes('"method":"ListDevices"')) return route.fulfill({ json: { result: [device] } });
    if (body.includes('"method":"DeviceListNote"')) return route.fulfill({ json: { result: "" } });
    if (body.includes('"method":"Connect"')) return route.fulfill({ json: { result: { connected: true, deviceId: "emu-1", deviceName: "Pixel Test", platform: "android" } } });
    if (body.includes('"method":"StartRecording"')) return route.fulfill({ json: { result: null } });
    if (body.includes('"method":"StopRecording"')) return route.fulfill({ json: { result: recorded } });
    await route.continue();
  });
}

/** Delivers an event to the page through the bridge's own EventSource handler, as if Go had sent it. */
async function sendEvent(page: Page, name: string, ...data: unknown[]) {
  await page.evaluate(([n, d]) => {
    const source = (window as any).__studioEventSource as EventSource;
    (source.onmessage as (e: { data: string }) => void)({ data: JSON.stringify({ name: n, data: d }) });
  }, [name, data] as [string, unknown[]]);
}

test.describe("A recording that Studio ends", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  test.beforeEach(async ({ page }) => {
    // keep the bridge's EventSource, so a test can hand the page an event
    await page.addInitScript(() => {
      const Original = window.EventSource;
      (window as any).EventSource = class extends Original {
        constructor(url: string | URL, init?: EventSourceInit) {
          super(url, init);
          (window as any).__studioEventSource = this;
        }
      };
    });
  });

  async function recording(page: Page) {
    await answerCalls(page);
    await openStudio(page);
    await page.click("#btn-refresh");
    await page.locator("#device-picker").selectOption({ label: "Pixel Test · android" });
    await page.click("#btn-connect");
    await expect(page.locator("#status-text")).toContainText("Pixel Test");
    await expect(page.locator("#btn-record")).toBeEnabled();
    await page.click("#btn-record");
    await expect(page.locator("#btn-record .btn-label")).toHaveText("Stop");
  }

  test("re-01 the connection was lost: the steps are kept in the editor, the person is told why, Record is back, and a second event or a Stop changes nothing", async ({ page }) => {
    const calls = recordCalls(page);
    await recording(page);
    await sendEvent(page, "recorder:ended", "connection");

    const toast = page.locator("#toast-container .toast", { hasText: "the app's connection was lost" });
    await expect(toast).toBeVisible();
    await expect(toast).toContainText("What was recorded so far is kept in the editor");
    await expect(page.locator("#btn-record .btn-label")).toHaveText("Record");
    await expect(page.locator("#btn-record")).not.toHaveClass(/btn-recording/);
    const editor = page.locator("#editor .view-lines");
    await expect(editor).toContainText('tap "Login"');
    await expect(editor).toContainText('tap "Save"');
    expect(calls.StopRecording).toBe(1);

    // a second event: no recording is on here, so nothing is taken and nothing is said again
    await sendEvent(page, "recorder:ended", "connection");
    await page.waitForTimeout(500);
    expect(calls.StopRecording).toBe(1);
    await expect(page.locator("#toast-container .toast", { hasText: "the app's connection was lost" })).toHaveCount(1);
  });

  test("re-02 the same event with the reason of a restart over HTTP says that, and not that the connection was lost", async ({ page }) => {
    await recording(page);
    await sendEvent(page, "recorder:ended", "http");
    await expect(page.locator("#toast-container .toast", { hasText: "the connection is now over HTTP" })).toBeVisible();
    await expect(page.locator("#toast-container .toast", { hasText: "the app's connection was lost" })).toHaveCount(0);
    await expect(page.locator("#btn-record .btn-label")).toHaveText("Record");
  });

  test("re-04 the person's own Disconnect says that, and not that the app lost its connection", async ({ page }) => {
    await recording(page);
    await sendEvent(page, "recorder:ended", "disconnected");
    await expect(page.locator("#toast-container .toast", { hasText: "you disconnected the device" })).toBeVisible();
    await expect(page.locator("#toast-container .toast", { hasText: "connection was lost" })).toHaveCount(0);
    await expect(page.locator("#btn-record .btn-label")).toHaveText("Record");
    await expect(page.locator("#editor .view-lines")).toContainText('tap "Login"');
  });

  test("re-05 the connection lost: the status follows the loss, so the toast's \"Connect again\" is true", async ({ page }) => {
    await recording(page);
    await sendEvent(page, "recorder:ended", "connection");
    // Go sends this right after recorder:ended, with the status it computes from the lost client
    await sendEvent(page, "connection:changed", { connected: false });
    await expect(page.locator("#status-text")).toContainText("disconnected");
    await expect(page.locator("#toast-container .toast", { hasText: "Connect again and press Record" })).toBeVisible();
    await expect(page.locator("#btn-connect")).toBeEnabled();
  });

  test("re-03 an event when no recording is on in this window does nothing", async ({ page }) => {
    const calls = recordCalls(page);
    await answerCalls(page);
    await openStudio(page);
    await sendEvent(page, "recorder:ended", "connection");
    await page.waitForTimeout(500);
    expect(calls.StopRecording ?? 0).toBe(0);
    await expect(page.locator("#toast-container .toast", { hasText: "connection was lost" })).toHaveCount(0);
  });
});
