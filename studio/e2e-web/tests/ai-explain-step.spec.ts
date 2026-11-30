import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as http from "node:http";
import * as net from "node:net";
import * as path from "node:path";
import { expectNoCall, openStudio, recordCalls, workspace } from "./helpers";
import { seedEmail, seedLoginFile, seedToken } from "./explain-seed";

// Explain this step, against fake providers on 127.0.0.1 and the failed run Studio starts with (PROBE_STUDIO_SEED_RUN, one failed step).
// No hosted provider is called and no key is used. The page is shown the same failed step by firing the run events, as the results
// pane would get them, so the button is under a real row. The seeded error text is hostile on purpose.

interface Fake {
  url: string;
  chats: () => number;
  bodies: () => string[];
  close: () => Promise<void>;
}

/** A fake OpenAI-compatible server: it records every chat request body and answers each with status and reply. */
async function fakeProvider(reply: string, status = 200, delayMs = 0): Promise<Fake> {
  const bodies: string[] = [];
  const server = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      res.setHeader("Content-Type", "application/json");
      if (req.method === "POST" && (req.url ?? "").endsWith("/chat/completions")) {
        bodies.push(Buffer.concat(chunks).toString("utf8"));
        res.statusCode = status;
        setTimeout(() => res.end(JSON.stringify({ choices: [{ message: { content: reply } }] })), delayMs);
        return;
      }
      res.end(JSON.stringify({ data: [{ id: "fake-model" }] }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const port = (server.address() as net.AddressInfo).port;
  return { url: `http://127.0.0.1:${port}`, chats: () => bodies.length, bodies: () => bodies, close: () => new Promise((resolve) => server.close(() => resolve())) };
}

const yamlPath = path.join(workspace, "probe.yaml");
let original = "";

function useProvider(f: Fake, model = "fake-model") {
  fs.writeFileSync(yamlPath, `${original}ai:\n  provider: local\n  endpoint: ${f.url}/v1\n  model: ${model}\n`);
}

/** Rewrites the destination in the answers of Explain this step, so the page believes it is a hosted one (which Studio shows on every press) while the request still goes to the fake. */
async function pretendHosted(page: Page) {
  await page.route("**/__headless/call", async (route) => {
    const body = JSON.parse(route.request().postData() || "{}");
    if (body.method !== "PreviewExplainStep" && body.method !== "ExplainStepPreviewed") return route.continue();
    const resp = await route.fetch();
    const json = await resp.json();
    if (json.result) {
      json.result.hosted = true;
      if (body.method === "PreviewExplainStep") json.result.needsConfirm = true;
    }
    await route.fulfill({ response: resp, contentType: "application/json", body: JSON.stringify(json) });
  });
}

/** The callbacks the page registers for an event are kept, so a test can call them as the bridge would. */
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

/** Fires the events of a run whose step (the one the seed holds) failed, and finished: the same rows a real run draws. */
async function fireFailedRun(page: Page) {
  await page.evaluate((file) => {
    const fire = (name: string, ...args: unknown[]) => (((window as any).__handlers[name]) || []).forEach((cb: (...a: unknown[]) => void) => cb(...args));
    const base = { file, test: "sign in", line: 4, description: 'tap "Sign in"', durationMs: 12, attempt: 0, depth: 0 };
    fire("run:started", file);
    fire("run:step", { ...base, status: "started" });
    fire("run:step", { ...base, status: "failed", error: 'no widget with text "Sign in"' });
    fire("run:result", { name: "sign in", file, passed: false, skipped: false, durationMs: 12, error: 'no widget with text "Sign in"' });
    fire("run:finished", []);
  }, seedLoginFile);
}

/** Opens Studio with the failed step on screen. */
async function openWithStep(page: Page) {
  await openStudio(page);
  await fireFailedRun(page);
}

const button = (page: Page) => page.locator("#btn-explain-step");
const overlay = (page: Page) => page.locator("#explain-step-preview-overlay");
const card = (page: Page) => page.locator("#explain-step-card");
const status = (page: Page) => page.locator("#explain-step-status");

/** Counts the arguments each call of a method carried, so a test can say what the window sent. */
function recordArgs(page: Page, method: string): unknown[][] {
  const seen: unknown[][] = [];
  page.on("request", (r) => {
    const d = r.postData() ?? "";
    if (!d.includes(`"method":"${method}"`)) return;
    try {
      seen.push(JSON.parse(d).args ?? []);
    } catch {
      /* not a call */
    }
  });
  return seen;
}

test.describe("Explain this step (fake providers on 127.0.0.1, a seeded failed run)", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  test.beforeEach(() => {
    original = fs.readFileSync(yamlPath, "utf8"); // the fixture has no ai: block
    if (!original.endsWith("\n")) original += "\n";
  });
  test.afterEach(() => fs.writeFileSync(yamlPath, original));

  test("es-01 with AI off or a refused configuration there is no button, and nothing is asked of Studio or the provider", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      await captureEvents(page);
      const calls = recordCalls(page);
      for (const ai of ["provider: none\n", "provider: openai\n  model: some-model\n"]) {
        fs.writeFileSync(yamlPath, `${original}ai:\n  ${ai}`);
        const asked = calls.ExplainAvailability ?? 0;
        await openWithStep(page);
        await expect.poll(() => calls.ExplainAvailability ?? 0, { message: `the offer was asked for (${ai.trim()})` }).toBeGreaterThan(asked);
        await expect(page.locator("#explain-bar")).toBeHidden();
        await expect(button(page), ai).toHaveCount(0);
        await expect(page.locator("#results-list li.step.fail")).toHaveCount(1); // the failed step is there, with no button under it
        await expectNoCall(page, calls, "PreviewExplainStep", "ExplainStepPreviewed");
        expect(f.chats()).toBe(0);
      }
    } finally {
      await f.close();
    }
  });

  test("es-02 the preview comes first, nothing is sent until Send, and the answer is an advisory card under the step with no action", async ({ page }) => {
    const f = await fakeProvider("Probably the label changed.");
    try {
      useProvider(f);
      await captureEvents(page);
      const sendArgs = recordArgs(page, "ExplainStepPreviewed");
      const previewArgs = recordArgs(page, "PreviewExplainStep");
      await openWithStep(page);
      await expect(button(page)).toBeVisible();
      // the button is the row right under the failed step's error, in the results list
      expect(await button(page).evaluate((el) => el.closest("li")?.previousElementSibling?.classList.contains("step-err") ?? false)).toBe(true);

      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      await expect(page.locator("#btn-explain-step-preview-cancel")).toBeFocused(); // Cancel has the focus, so Enter sends nothing
      const text = await page.locator("#explain-step-preview-text").innerText();
      expect(text.split("\n")[0]).toBe("Sent to: fake-model, on this machine"); // the provider and model, never an endpoint
      expect(text).not.toContain("127.0.0.1");
      expect(text).toContain('tap "Sign in"');
      await expect(page.locator("#explain-step-preview-note")).toContainText("fake-model, on this machine");
      expect(f.chats()).toBe(0);
      expect(sendArgs.length).toBe(0);

      await page.click("#btn-explain-step-preview-cancel");
      await expect(overlay(page)).toBeHidden();
      await expect(card(page)).toHaveCount(0);
      expect(f.chats()).toBe(0);
      expect(sendArgs.length).toBe(0);
      await expect(button(page)).toBeFocused(); // the focus went back to the button

      const listBefore = await page.locator("#results-list").evaluate((el) => Array.from(el.children).filter((li) => !li.classList.contains("step-explain")).map((li) => li.outerHTML).join(""));
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      await page.click("#btn-explain-step-preview-send");
      await expect(card(page)).toBeVisible();
      await expect(card(page).locator(".explain-card-title")).toHaveText("Advisory");
      await expect(card(page).locator(".explain-card-dest")).toHaveText("fake-model, on this machine");
      await expect(card(page).locator(".explain-place")).toHaveText("local");
      await expect(card(page)).toContainText("Probably the label changed.");
      await expect(card(page)).toContainText("changes nothing");
      await expect(card(page)).toContainText('tap "Sign in"'); // the step the answer is for
      expect(f.chats()).toBe(1); // one request, for the one step

      // The send carried the id of the preview and nothing else: no text, no destination from the window.
      expect(previewArgs.every((a) => a.length === 0)).toBe(true);
      expect(sendArgs.length).toBe(1);
      expect(sendArgs[0].length).toBe(1);
      expect(typeof sendArgs[0][0]).toBe("string");
      expect(JSON.stringify(sendArgs)).not.toContain("fake-model");

      // The card sits right under the button's row, in the list, and nothing else in the list changed.
      expect(await card(page).evaluate((el) => el.closest("li")?.previousElementSibling?.classList.contains("step-explain") ?? false)).toBe(true);
      expect(
        await page.locator("#results-list").evaluate((el) => Array.from(el.children).filter((li) => !li.classList.contains("step-explain") && !li.classList.contains("step-explain-card-row")).map((li) => li.outerHTML).join("")),
      ).toBe(listBefore);

      // No action comes out of the answer: the card has Close and the jump to the line, nothing else.
      const labels = await card(page).locator("button").allInnerTexts();
      expect(labels.length).toBe(2);
      expect(labels.join(" ")).not.toMatch(/copy|replace|insert|apply|run|clear|wipe|save/i);
      await expect(card(page).locator(".goto-place")).toContainText("L4");
      await card(page).locator(".goto-place").click();
      await expect(page.locator("#editor-filename")).toContainText("login.probe");
    } finally {
      await f.close();
    }
  });

  test("es-03 a destination on this machine is shown once in the session, and again after a settings change", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      useProvider(f);
      await captureEvents(page);
      const calls = recordCalls(page);
      await openWithStep(page);
      await button(page).click();
      await expect(overlay(page)).toBeVisible(); // nothing was confirmed yet
      await page.click("#btn-explain-step-preview-send");
      await expect(card(page)).toBeVisible();
      expect(f.chats()).toBe(1);

      await button(page).click(); // the same destination: Studio says no second preview is needed
      await expect(overlay(page)).toBeHidden();
      await expect.poll(() => f.chats()).toBe(2);
      await expect.poll(() => calls.PreviewExplainStep ?? 0).toBe(2);

      useProvider(f, "other-model"); // the file changes under the open window: another model is another destination
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      expect((await page.locator("#explain-step-preview-text").innerText()).split("\n")[0]).toBe("Sent to: other-model, on this machine");
      await page.click("#btn-explain-step-preview-cancel");
      expect(f.chats()).toBe(2);

      // Back to the destination that was confirmed: it goes without a second preview, because the cancelled one never counted.
      useProvider(f);
      await button(page).click();
      await expect(overlay(page)).toBeHidden();
      await expect.poll(() => f.chats()).toBe(3);
    } finally {
      await f.close();
    }
  });

  test("es-04 a hosted destination shows the preview on every press, and the card says hosted", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      useProvider(f);
      await captureEvents(page);
      await pretendHosted(page);
      await openWithStep(page);
      for (let i = 1; i <= 3; i++) {
        await button(page).click();
        await expect(overlay(page), `press ${i}`).toBeVisible();
        await expect(page.locator("#explain-step-preview-note")).toContainText("before every Explain this step");
        await expect(page.locator("#explain-step-preview-note")).toContainText("hosted");
        expect(f.chats()).toBe(i - 1);
        await page.click("#btn-explain-step-preview-send");
        await expect.poll(() => f.chats(), { message: `chats after press ${i}` }).toBe(i);
        await expect(overlay(page)).toBeHidden();
        await expect(card(page).locator(".explain-place")).toHaveText("hosted");
      }
    } finally {
      await f.close();
    }
  });

  test("es-05 the seeded text is hostile and stays data: markup in the card is text, credentials and personal text never leave", async ({ page }) => {
    const zwsp = String.fromCodePoint(0x200b);
    const rlo = String.fromCodePoint(0x202e);
    const f = await fakeProvider(`Try <img src=x onerror="window.__stepXss=2"> and <script>window.__stepXss=3</script>${zwsp}${rlo} done`);
    try {
      useProvider(f);
      await captureEvents(page);
      await openWithStep(page);
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      await expect(page.locator("#explain-step-preview-text")).toContainText("<img src=x"); // the seeded error holds markup: it is shown as the text it is
      await expect(page.locator("#explain-step-preview-text img, #explain-step-preview-text script")).toHaveCount(0);
      const previewText = await page.locator("#explain-step-preview-text").innerText();
      await page.click("#btn-explain-step-preview-send");
      await expect(card(page)).toContainText("Try <img src=x");
      await expect(card(page).locator("img, script, b")).toHaveCount(0); // text, not elements
      expect(await page.evaluate(() => (window as any).__stepXss)).toBeUndefined();
      const shown = await card(page).innerText();
      expect(shown).not.toContain(zwsp);
      expect(shown).not.toContain(rlo);

      const sent = f.bodies().join("\n") + "\n" + previewText;
      for (const bad of ["ghp_", seedToken.slice(0, 12), "jane", "example.com", "alice", "\\u001b", seedEmail]) {
        expect(sent, bad).not.toContain(bad);
      }
      expect(sent).toContain("[redacted]");
      expect(f.chats()).toBe(1);
    } finally {
      await f.close();
    }
  });

  test("es-06 a setting that changes between the preview and Send sends nothing", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      useProvider(f);
      await captureEvents(page);
      await openWithStep(page);
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      useProvider(f, "switched-model"); // the destination changes while the preview is open
      await page.click("#btn-explain-step-preview-send");
      await expect(status(page)).toContainText("changed since the preview");
      await expect(card(page)).toHaveCount(0);
      expect(f.chats()).toBe(0);
      await expect(button(page)).toBeEnabled(); // and the person can press it again
    } finally {
      await f.close();
    }
  });

  test("es-07 a provider that fails gives a fixed sentence, never its own message", async ({ page }) => {
    const f = await fakeProvider("secret detail http://127.0.0.1:1/internal", 500);
    try {
      useProvider(f);
      await captureEvents(page);
      await openWithStep(page);
      await button(page).click();
      await page.click("#btn-explain-step-preview-send");
      await expect(card(page)).toContainText("The AI provider could not answer. Check Settings, then Test connection.");
      expect(await card(page).innerText()).not.toContain("secret detail");
      expect(await card(page).innerText()).not.toContain("127.0.0.1");
      await expect(card(page).locator(".explain-row-advice")).toHaveCount(0); // no advice beside the sentence
      expect(f.chats()).toBe(1);
    } finally {
      await f.close();
    }
  });

  test("es-08 Escape on the preview is Cancel and sends nothing, and the focus goes back to the button", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      useProvider(f);
      await captureEvents(page);
      const calls = recordCalls(page);
      await openWithStep(page);
      for (let i = 0; i < 2; i++) {
        await button(page).click();
        await expect(overlay(page)).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(overlay(page)).toBeHidden();
        await expect(card(page)).toHaveCount(0);
        await expect(button(page)).toBeEnabled();
        await expect(button(page)).toBeFocused();
        expect(f.chats()).toBe(0);
      }
      await expectNoCall(page, calls, "ExplainStepPreviewed");
    } finally {
      await f.close();
    }
  });

  test("es-09 a double press makes one preview", async ({ page }) => {
    const f = await fakeProvider("advice");
    try {
      useProvider(f);
      await captureEvents(page);
      const calls = recordCalls(page);
      await openWithStep(page);
      await button(page).dblclick();
      await expect(overlay(page)).toBeVisible();
      await page.waitForTimeout(500); // a second preview, if there were one, has been asked for by now
      expect(calls.PreviewExplainStep).toBe(1);
      await page.click("#btn-explain-step-preview-cancel");

      // Two presses in the same moment that skip the button's own disabling (the event the button raises): the session still makes one.
      await page.evaluate(() => {
        document.dispatchEvent(new CustomEvent("studio:explain-step"));
        document.dispatchEvent(new CustomEvent("studio:explain-step"));
      });
      await expect(overlay(page)).toBeVisible();
      await page.waitForTimeout(500);
      expect(calls.PreviewExplainStep).toBe(2);
      await page.click("#btn-explain-step-preview-cancel");
      expect(f.chats()).toBe(0);
    } finally {
      await f.close();
    }
  });

  test("es-10 a new run closes an open preview and drops an answer in flight: neither shows, and the new step's button works", async ({ page }) => {
    const f = await fakeProvider("advice for the old run", 200, 1500);
    try {
      useProvider(f);
      await captureEvents(page);
      await openWithStep(page);

      // an open preview is closed as if cancelled, and nothing is sent
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      await fireFailedRun(page);
      await expect(overlay(page)).toBeHidden();
      expect(f.chats()).toBe(0);

      // an answer in flight is dropped: the new run draws a new row and a new button, and the old answer must not appear under them
      await expect(button(page)).toBeVisible();
      await button(page).click();
      await page.click("#btn-explain-step-preview-send");
      await expect.poll(() => f.chats()).toBe(1); // the request is out and the provider is slow
      await fireFailedRun(page); // a new run begins and ends
      await expect(button(page)).toBeVisible();
      await expect(button(page)).toBeEnabled(); // usable at once, not after the old answer
      await page.waitForTimeout(2500); // the old answer has come back by now
      await expect(card(page)).toHaveCount(0);
      await expect(status(page)).toHaveText("");

      // and a new explanation works: this destination was confirmed by the answer that was sent, so it goes straight out
      await button(page).click();
      await expect.poll(() => f.chats()).toBe(2);
      await expect(card(page)).toBeVisible({ timeout: 15_000 });
      await expect(card(page)).toContainText("advice for the old run"); // the fake gives this to every request: it is the second one's answer
    } finally {
      await f.close();
    }
  });

  test("es-11 saving the provider settings closes an open preview and drops an answer in flight", async ({ page }) => {
    const f = await fakeProvider("late advice", 200, 1500);
    try {
      useProvider(f);
      await captureEvents(page);
      await openWithStep(page);
      await button(page).click();
      await expect(overlay(page)).toBeVisible();
      await page.keyboard.press("Escape");
      await button(page).click();
      await page.click("#btn-explain-step-preview-send");
      await expect.poll(() => f.chats()).toBe(1);

      await page.click("#btn-settings");
      await expect(page.locator("#settings-port")).toHaveValue(/^\d+$/);
      await page.fill("#settings-ai-timeout", "90s"); // any change to the provider settings
      await page.click("#btn-settings-save");
      await expect(page.locator("#toast-container")).toContainText("Saved probe.yaml");
      await expect(button(page)).toBeEnabled();
      await page.waitForTimeout(2500); // the old answer has come back by now
      await expect(card(page)).toHaveCount(0);
      await expect(status(page)).toHaveText("");
    } finally {
      await f.close();
    }
  });

  test("es-12 at a narrow window the preview and the card stay inside it, with a long model name and an unbroken word", async ({ page }) => {
    const longName = "a-very-long-model-name-for-narrow-windows:30b-instruct-q4_K_M";
    const f = await fakeProvider("Try the other label. " + "word ".repeat(60) + "x".repeat(200));
    try {
      await captureEvents(page);
      for (const width of [400, 800, 1100]) {
        useProvider(f, `${longName}-${width}`); // a destination on this machine is asked once per session: each width is a new destination, so each shows the preview
        await page.setViewportSize({ width, height: 800 });
        await openWithStep(page);
        await button(page).click();
        await expect(overlay(page)).toBeVisible();
        const dialog = await page.locator("#explain-step-preview-overlay .overlay-card").boundingBox();
        expect(dialog!.x, `preview at ${width}`).toBeGreaterThanOrEqual(0);
        expect(dialog!.x + dialog!.width, `preview at ${width}`).toBeLessThanOrEqual(width);
        await expect(page.locator("#btn-explain-step-preview-send")).toBeInViewport();
        await page.click("#btn-explain-step-preview-send");
        await expect(card(page)).toBeVisible();
        const box = await card(page).boundingBox();
        expect(box!.x, `card at ${width}`).toBeGreaterThanOrEqual(0);
        expect(box!.x + box!.width, `card at ${width}`).toBeLessThanOrEqual(width);
        expect(box!.y + box!.height, `card at ${width}`).toBeLessThanOrEqual(800);
        // Nothing in the card runs sideways: the long word wraps and the model name wraps instead of widening it.
        expect(await card(page).evaluate((el) => el.scrollWidth <= el.clientWidth), `card scroll at ${width}`).toBe(true);
        await expect(card(page).locator(".explain-card-close")).toBeInViewport();
        await card(page).locator(".explain-card-close").click();
        await expect(card(page)).toHaveCount(0);
      }
      // At a wide window the card stays in the Results pane, under its row.
      useProvider(f, `${longName}-wide`);
      await page.setViewportSize({ width: 1480, height: 920 });
      await openWithStep(page);
      await button(page).click();
      await page.click("#btn-explain-step-preview-send");
      await expect(card(page)).toBeVisible();
      expect(await card(page).evaluate((el) => getComputedStyle(el).position)).not.toBe("fixed");
      expect(await card(page).evaluate((el) => !!el.closest("#results-list"))).toBe(true);
    } finally {
      await f.close();
    }
  });
});
