import { expect, Page, test } from "@playwright/test";
import * as fs from "node:fs";
import * as http from "node:http";
import * as net from "node:net";
import * as path from "node:path";
import { app, openPath, openStudio, workspace } from "./helpers";
import { netEmail, netHome, netSecret, netToken } from "./explain-seed";

const split = (s: string, ch: string) => [...s].join(ch);

// The Send request panel, against fake backends on 127.0.0.1 (the headless build refuses local addresses except for the host named in
// PROBE_STUDIO_TEST_ALLOW_LOCAL). No real service is called.

interface Backend {
  url: string;
  host: string;
  port: number;
  hits: () => number;
  seen: () => { method: string; url: string; auth: string; body: string }[];
  close: () => Promise<void>;
}

async function backend(other?: Backend): Promise<Backend> {
  let hits = 0;
  const seen: { method: string; url: string; auth: string; body: string }[] = [];
  const server = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      hits++;
      seen.push({ method: req.method ?? "", url: req.url ?? "", auth: String(req.headers["authorization"] ?? ""), body: Buffer.concat(chunks).toString("utf8") });
      const path = (req.url ?? "").split("?")[0];
      if (path === "/ok") {
        res.setHeader("Content-Type", "application/json");
        res.setHeader("Set-Cookie", `sid=${netSecret}; HttpOnly`);
        res.setHeader("X-Request-Id", "req-9");
        res.setHeader("X-Split", split(netToken, "\u00AD")); // a header can only carry Latin-1
        res.end(JSON.stringify({ ok: true, password: netSecret, note: '<img src=x onerror="window.__sendXss=1"><script>window.__sendXss=2</script>', email: netEmail, token: netToken, soft: split(netToken, "\u00AD"), glyph: split(netEmail, "\uE000"), home: split(netHome, "\u2065") }));
      } else if (path === "/away" && other) {
        res.statusCode = 302;
        res.setHeader("Location", `${other.url}/steal?token=${netSecret}`);
        res.end();
      } else if (path === "/echo") {
        res.setHeader("X-Seen", String(req.headers["x-api-key"] ?? ""));
        res.setHeader("Content-Type", "text/plain");
        res.end(`key=${req.headers["x-api-key"]} auth=${req.headers["authorization"]} body=${Buffer.concat(chunks).toString("utf8")} soft=${split(String(req.headers["x-api-key"]), "\u2065")} kept=hello`);
      } else if (path === "/slow") {
        setTimeout(() => res.end("slow"), 900);
      } else if (path === "/hop") {
        res.statusCode = 302;
        res.setHeader("Location", "/ok");
        res.end();
      } else if (path === "/big") {
        res.setHeader("Content-Type", "text/plain");
        res.end("x ".repeat(3 * 1024 * 1024));
      } else if (path === "/bin") {
        res.setHeader("Content-Type", "image/png");
        res.end(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0, 0]));
      } else {
        res.statusCode = 404;
        res.end("not found");
      }
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const port = (server.address() as net.AddressInfo).port;
  return { url: `http://127.0.0.1:${port}`, host: "127.0.0.1", port, hits: () => hits, seen: () => seen, close: () => new Promise((resolve) => server.close(() => resolve())) };
}

async function openSend(page: Page) {
  await openStudio(page);
  await page.click("#tab-network");
  await page.click("#btn-net-send");
  await expect(page.locator("#send-panel")).toBeVisible();
  await expect(page.locator("#net-body")).toBeHidden();
}

async function fill(page: Page, url: string, opts: { method?: string; headers?: string; body?: string } = {}) {
  await page.selectOption("#send-method", opts.method ?? "GET");
  await page.fill("#send-url", url);
  await page.fill("#send-headers", opts.headers ?? "");
  await page.fill("#send-body", opts.body ?? "");
}

const overlay = (page: Page) => page.locator("#send-allow-overlay");

/** The editor's lines in the order they are drawn (Monaco reuses its line elements, so their order in the page is not the file's). */
async function editorLines(page: Page): Promise<string[]> {
  return page.evaluate(() =>
    [...document.querySelectorAll("#editor .view-lines .view-line")]
      .map((el) => ({ top: parseFloat((el as HTMLElement).style.top || "0"), text: (el.textContent ?? "").replace(/\u00a0/g, " ") }))
      .sort((a, b) => a.top - b.top)
      .map((l) => l.text),
  );
}

test.describe("Send request (fake backends on 127.0.0.1)", () => {
  test.skip(!workspace, "STUDIO_WORKSPACE is not set (run scripts/studio-e2e-web.sh)");

  test("sr-01 the first request to a host asks, shows where it leads, and sends nothing until Allow", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      await fill(page, `${b.url}/ok?token=${netSecret}&id=7`, { headers: `Authorization: Bearer ${netSecret}\nX-Note: hello` });
      await page.click("#btn-send");
      await expect(overlay(page)).toBeVisible();
      await expect(page.locator("#send-allow-title")).toHaveText(`Send requests to 127.0.0.1:${b.port}?`);
      await expect(page.locator("#send-allow-lines")).toContainText("this machine");
      await expect(page.locator("#send-allow-warning")).toBeVisible(); // the stronger warning for an address on this machine
      expect(b.hits()).toBe(0);
      await page.click("#btn-send-allow-cancel");
      await expect(overlay(page)).toBeHidden();
      await expect(page.locator("#send-status")).toContainText("Nothing was sent");
      expect(b.hits()).toBe(0);

      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("200");
      expect(b.hits()).toBe(1);
      expect(b.seen()[0].auth).toBe(`Bearer ${netSecret}`); // the server got what was typed

      // The second request to the same host and port goes without a dialog.
      await page.click("#btn-send");
      await expect(overlay(page)).toBeHidden();
      await expect.poll(() => b.hits()).toBe(2);
    } finally {
      await b.close();
    }
  });

  test("sr-02 the answer is redacted, the typed secrets are not echoed, and markup stays text", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      await fill(page, `${b.url}/ok?token=${netSecret}&id=7`, { headers: `Authorization: Bearer ${netSecret}\nX-Note: hello` });
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      const result = page.locator("#send-result");
      await expect(result).toContainText("200");
      await expect(result).toContainText("from this machine");
      await expect(result).toContainText(`GET ${b.url}/ok?token=[redacted]&id=[redacted]`);
      await expect(result.locator(".net-hname", { hasText: /^Authorization$/ }).locator("xpath=following-sibling::span[1]")).toHaveText("[redacted]");
      await expect(result.locator(".net-hname", { hasText: /^X-Note$/ }).locator("xpath=following-sibling::span[1]")).toHaveText("hello");
      await expect(result.locator(".net-hname", { hasText: /^Set-Cookie$/ }).locator("xpath=following-sibling::span[1]")).toHaveText("[redacted]");
      await expect(result).toContainText('"password": "[redacted]"');
      await expect(result).toContainText("<img src=x"); // markup is text
      await expect(result.locator("img, script")).toHaveCount(0);
      expect(await page.evaluate(() => (window as any).__sendXss)).toBeUndefined();
      const all = await page.locator("body").innerText();
      for (const bad of [netSecret, netEmail, "jane.doe", netToken.slice(4, 20), "alice"]) expect(all, bad).not.toContain(bad); // also when split by hidden or glyphless characters
    } finally {
      await b.close();
    }
  });

  test("sr-03 a redirect to another host is shown and not followed", async ({ page }) => {
    const other = await backend();
    const b = await backend(other);
    try {
      await openSend(page);
      await fill(page, `${b.url}/away`);
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("was not followed");
      await expect(page.locator("#send-result")).toContainText(`127.0.0.1:${other.port}`);
      await expect(page.locator("#send-result")).toContainText("302");
      expect(other.hits()).toBe(0);
      expect(await page.locator("body").innerText()).not.toContain(netSecret);

      // Following it is a new request, and the new host is asked about.
      await fill(page, `${other.url}/ok`);
      await page.click("#btn-send");
      await expect(overlay(page)).toBeVisible();
      await expect(page.locator("#send-allow-title")).toContainText(`127.0.0.1:${other.port}`);
      await page.click("#btn-send-allow-cancel");
      expect(other.hits()).toBe(0);

      // A redirect on the same origin is followed and listed.
      await fill(page, `${b.url}/hop`);
      await page.click("#btn-send");
      await expect(page.locator("#send-result")).toContainText("Redirects followed");
      await expect(page.locator("#send-result")).toContainText("302 →");
    } finally {
      await b.close();
      await other.close();
    }
  });

  test("sr-04 a request Studio will not make says why, and sends nothing", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      for (const [url, headers, want] of [
        ["file:///etc/passwd", "", /valid http or https address/],
        [`http://user:${netSecret}@127.0.0.1:${b.port}/ok`, "", /user name or password/],
        [`ftp://127.0.0.1:${b.port}/`, "", /only http and https/],
        ["not a url", "", /valid http or https address/],
      ] as const) {
        await fill(page, url, { headers });
        await page.click("#btn-send");
        await expect(page.locator("#send-status")).toContainText(want);
        await expect(overlay(page)).toBeHidden();
        expect(await page.locator("#send-status").innerText()).not.toContain(netSecret);
      }
      // A header Studio sets itself, once the host is allowed.
      await fill(page, `${b.url}/ok`, { headers: "Host: evil.example" });
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-status")).toContainText("header is not allowed");
      await fill(page, `${b.url}/ok`, { headers: "this is not a header" });
      await page.click("#btn-send");
      await expect(page.locator("#send-status")).toContainText('Line 1 is not "Name: value"');
      await fill(page, `${b.url}/ok`, { method: "GET", body: "x" });
      await page.click("#btn-send");
      await expect(page.locator("#send-status")).toContainText("sends no body");
      expect(b.hits()).toBe(0);
    } finally {
      await b.close();
    }
  });

  test("sr-05 a large answer is cut and a binary one is summarised", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      await fill(page, `${b.url}/big`);
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("longer than 1 MB");
      expect((await page.locator("#send-result pre").innerText()).length).toBeLessThanOrEqual(4200);
      await fill(page, `${b.url}/bin`);
      await page.click("#btn-send");
      await expect(page.locator("#send-result")).toContainText("binary");
      await expect(page.locator("#send-result pre")).toHaveCount(0);
    } finally {
      await b.close();
    }
  });

  test("sr-06 Escape is Cancel, nothing is stored in the browser, and only Studio is asked", async ({ page }) => {
    const b = await backend();
    const hosts = new Set<string>();
    page.on("request", (r) => {
      if (/^https?:/.test(r.url())) hosts.add(new URL(r.url()).host);
    });
    try {
      await openSend(page);
      await fill(page, `${b.url}/ok?token=${netSecret}`, { method: "POST", headers: `Authorization: Bearer ${netSecret}`, body: netSecret });
      await page.click("#btn-send");
      await expect(overlay(page)).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(overlay(page)).toBeHidden();
      expect(b.hits()).toBe(0);
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("200");
      const base = new URL(page.url()).host;
      expect([...hosts].filter((h) => h !== base)).toEqual([]); // the page itself never calls the backend
      const stored = await page.evaluate(() => JSON.stringify({ l: { ...localStorage }, s: { ...sessionStorage } }));
      for (const bad of [netSecret, "127.0.0.1", "Authorization"]) expect(stored, bad).not.toContain(bad);
      await page.click("#btn-send-back");
      await expect(page.locator("#net-body")).toBeVisible();
    } finally {
      await b.close();
    }
  });

  test("sr-07 the guards are in Studio, not only in the window: an unchecked or unallowed host is refused through the bridge", async ({ page }) => {
    const b = await backend();
    try {
      await openStudio(page);
      await expect(app(page, "SendRequest", { method: "GET", url: `${b.url}/ok`, headers: [], body: "" })).rejects.toThrow(/not been allowed/);
      expect(b.hits()).toBe(0);
      // An allow needs a check first: what is allowed is what was shown.
      await expect(app(page, "AllowHost", `127.0.0.1:${b.port}`)).rejects.toThrow(/not checked/);
      const info: any = await app(page, "CheckTarget", `${b.url}/ok`);
      expect(info.local).toBe(true);
      expect(info.allowed).toBe(false);
      expect(info.key).toBe(`127.0.0.1:${b.port}`);
      expect(b.hits()).toBe(0);
      await expect(app(page, "AllowHost", "no-port")).rejects.toThrow();
      await expect(app(page, "AllowHost", "127.0.0.1:0")).rejects.toThrow();
      // A name that is not on the test list is refused outright in this build: it cannot even be allowed, and a request to it is refused.
      const other: any = await app(page, "CheckTarget", `http://localhost:${b.port}/ok`);
      expect(other.refused).toBeTruthy();
      await expect(app(page, "AllowHost", other.key)).rejects.toThrow();
      await expect(app(page, "SendRequest", { method: "GET", url: `http://localhost:${b.port}/ok`, headers: [], body: "" })).rejects.toThrow(/not been allowed/);
      expect(b.hits()).toBe(0);
    } finally {
      await b.close();
    }
  });

  test("sr-08 pressing Enter twice sends once: the window does not start a second request", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      await fill(page, `${b.url}/ok`);
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("200");
      await fill(page, `${b.url}/slow`);
      let calls = 0;
      page.on("request", (r) => {
        if ((r.postData() ?? "").includes("SendRequest")) calls++; // what the window asks Studio to do, not what Studio then refuses
      });
      // The button is disabled while a request runs, so the keyboard is the way in: Enter in the address field, twice.
      await page.locator("#send-url").press("Enter");
      await page.locator("#send-url").press("Enter");
      await expect(page.locator("#send-result")).toContainText("200", { timeout: 10000 });
      expect(calls).toBe(1);
      expect(b.seen().filter((r) => r.url === "/slow")).toHaveLength(1);
    } finally {
      await b.close();
    }
  });

  test("sr-09 what was typed is hidden wherever the answer echoes it, under a name the redactor does not know", async ({ page }) => {
    const b = await backend();
    try {
      await openSend(page);
      await fill(page, `${b.url}/echo?q=urlquery4321abcd`, { method: "POST", headers: "X-Api-Key: plainvalueqq1234\nAuthorization: Token plainauthvalue5678\nX-Note: hello", body: '{"note":"bodysecret9z8y7x6w"}' });
      await page.click("#btn-send");
      await page.click("#btn-send-allow-ok");
      await expect(page.locator("#send-result")).toContainText("200");
      const result = page.locator("#send-result");
      await expect(result).toContainText("kept=hello"); // a value that was not a credential is still readable
      const all = await page.locator("body").innerText();
      for (const bad of ["plainvalueqq1234", "plainauthvalue5678", "bodysecret9z8y7x6w", "urlquery4321abcd", "plainvalue", "plainauth", "bodysecret"]) expect(all, bad).not.toContain(bad);
      await expect(result.locator(".net-hname", { hasText: /^X-Seen$/ }).locator("xpath=following-sibling::span[1]")).toHaveText("[redacted]");
      expect(b.seen().filter((r) => r.url.startsWith("/echo"))[0].auth).toBe("Token plainauthvalue5678"); // the server got what was typed
    } finally {
      await b.close();
    }
  });

  // Save as step is checked with a file open (counter.probe) and without one.
  async function openSendWithFile(page: Page) {
    await openStudio(page);
    await openPath(page, "probe-tests/counter.probe");
    await expect(page.locator("#editor-filename")).toContainText("counter.probe");
    await page.click("#tab-network");
    await page.click("#btn-net-send");
    await expect(page.locator("#send-panel")).toBeVisible();
  }

  test("sr-10 Save as step inserts a call line into the open test: placeholders for what must not be written, headers as typed except credentials, no request", async ({ page }) => {
    const b = await backend();
    try {
      await openSendWithFile(page);
      await expect(page.locator("#send-save-note")).toContainText("never written");
      await expect(page.locator("#send-save-note")).toContainText("read the step before you save the file");
      await fill(page, `${b.url}/v1/reset/${netSecret}?token=${netSecret}&id=7`, { method: "POST", headers: `Authorization: Bearer ${netSecret}\nX-Note: hello`, body: JSON.stringify({ name: "Jane", password: netSecret, email: netEmail }) });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("Inserted into the open file");
      await expect(page.locator("#send-status")).toContainText("PROBE_SAVED_AUTHORIZATION");
      await expect(page.locator("#send-status")).toContainText("PROBE_SAVED_TOKEN");
      const editor = page.locator("#editor .view-lines");
      await expect(editor).toContainText("call POST");
      await expect(editor).toContainText("${PROBE_SAVED_TOKEN}");
      await expect(editor).toContainText("${PROBE_SAVED_PASSWORD}");
      await expect(editor).toContainText("counter increments and resets"); // the test it went into is still there
      const text = (await editor.innerText()).replace(/\u00a0/g, " "); // the editor draws a space as a no-break space
      for (const bad of [netSecret, netEmail, "jane.doe", "Bearer", "hunter2"]) expect(text, bad).not.toContain(bad);
      expect(text).toContain("${PROBE_SAVED_AUTHORIZATION}"); // the credential header is a variable, never its value
      expect(text).toContain("X-Note: hello"); // a header that is not a credential is written as typed, and the file and the status say so
      expect(text).toContain("written as typed, because the save cannot tell a secret from an ordinary value there: X-Note");
      await expect(page.locator("#send-status")).toContainText("X-Note");
      expect(b.hits()).toBe(0); // saving asks nobody: no request, and no dialog
      await expect(overlay(page)).toBeHidden();
      // What the call step cannot say is not saved, and the editor does not change.
      const before = await editorLines(page);
      await fill(page, `${b.url}/ok`, { method: "HEAD", body: "{}" });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("a HEAD request has no body to save");
      // A request the runner would fill in is not saved either, and the sentence repeats nothing typed.
      await fill(page, `${b.url}/ok`, { method: "POST", body: '{"note":"${REV_DEPLOY_TOKEN}"}' });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("fills in");
      expect(await page.locator("#send-status").innerText()).not.toContain("REV_DEPLOY");
      expect(await editorLines(page)).toEqual(before);
      const stored = await page.evaluate(() => JSON.stringify({ l: { ...localStorage }, s: { ...sessionStorage } }));
      expect(stored).not.toContain("call POST");
    } finally {
      await b.close();
    }
  });

  test("sr-12 Save as step writes an address in a header by the rule of the address box, and names the headers it wrote as typed", async ({ page }) => {
    const b = await backend();
    try {
      await openSendWithFile(page);
      await fill(page, `${b.url}/ok`, { method: "GET", headers: "Referer: https://a.example/reset?code=OnlyLettersSecret\nX-Trace: OnlyLettersTrace\nAccept: application/json" });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("Inserted into the open file");
      const text = (await page.locator("#editor .view-lines").innerText()).replace(/\u00a0/g, " ");
      expect(text).toContain("Referer: https://a.example/reset?code=${PROBE_SAVED_CODE}"); // the rule of the address box
      expect(text).not.toContain("OnlyLettersSecret");
      expect(text).toContain("# check before you save the file: the values of these headers are written as typed"); // the note in the file
      expect(text).toMatch(/there: X-Trace\b/);
      const status = await page.locator("#send-status").innerText();
      expect(status).toContain("X-Trace"); // the status names the header
      expect(status).toContain("PROBE_SAVED_CODE");
      expect(status).not.toContain("OnlyLettersTrace"); // and never the value
      expect(status).not.toContain("Accept"); // a structural header says nothing
      if (process.env.SHOTS_DIR) { // a picture of the editor and of the panel with its status, for a person to look at
        await page.setViewportSize({ width: 1480, height: 1180 });
        await page.screenshot({ path: process.env.SHOTS_DIR + "/sr12-referer-saved.png" });
        await page.locator("#send-status").scrollIntoViewIfNeeded();
        await page.locator("#send-status").screenshot({ path: process.env.SHOTS_DIR + "/sr12-status-line.png" });
        console.log("STATUS: " + status);
        console.log("EDITOR: " + text.split("\n").slice(0, 6).join(" // "));
      }
    } finally {
      await b.close();
    }
  });

  test("sr-13 Save as step with the cursor on a test header goes after the test's tags, never between the header and them (FP-319)", async ({ page }) => {
    const b = await backend();
    try {
      await openSendWithFile(page); // counter.probe: `test "counter increments and resets"` with `@smoke` on the next line; the cursor is on line 1
      await fill(page, `${b.url}/ok`, { method: "GET" });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("Inserted into the open file");
      const lines = (await editorLines(page)).map((l) => l.replace(/\u00a0/g, " "));
      expect(lines[0]).toContain('test "counter increments and resets"');
      expect(lines[1].trim(), "the tags stay the first line under the header").toBe("@smoke");
      expect(lines[2]).toContain("call GET");
      const diagnostics = (await app<{ severity: number; message: string }[] | null>(page, "Lint", lines.join("\n"))) ?? [];
      expect(diagnostics.filter((d) => d.severity === 1)).toEqual([]);
      if (process.env.SHOTS_DIR) await page.screenshot({ path: process.env.SHOTS_DIR + "/fp319-after-tags.png" });
    } finally {
      await b.close();
    }
  });

  test("sr-14 Save as step in a CRLF file: after the tags, the file stays CRLF, and the tag is kept when a step shares its line (FP-319)", async ({ page }) => {
    const b = await backend();
    const files = { "crlf-tags.probe": 'test "crlf tags"\r\n  @smoke # slow\r\n  open the app\r\n', "crlf-tag-step.probe": 'test "crlf tag and step"\r\n  @smoke open the app\r\n  go back\r\n' };
    const at = (name: string) => path.join(workspace, "probe-tests", name);
    try {
      for (const [name, text] of Object.entries(files)) fs.writeFileSync(at(name), text);
      for (const name of Object.keys(files)) {
        await openStudio(page);
        await openPath(page, `probe-tests/${name}`);
        await expect(page.locator("#editor-filename")).toContainText(name); // the cursor is on line 1, the header
        await page.click("#tab-network");
        await page.click("#btn-net-send");
        await fill(page, `${b.url}/ok`, { method: "GET" });
        await page.click("#btn-send-save");
        await expect(page.locator("#send-status")).toContainText("Inserted into the open file");
        await page.click("#btn-save");
        await expect(page.locator("#toast-container")).toContainText("Saved");
      }
      const call = `  call GET "${b.url}/ok"`;
      // The tags (and their comment) stay the first line under the header, and every line of the file still ends in CRLF.
      expect(fs.readFileSync(at("crlf-tags.probe"), "utf8")).toBe(`test "crlf tags"\r\n  @smoke # slow\r\n${call}\r\n  open the app\r\n`);
      // A line with tags and a step: the new step goes after it (the second step), so the parser still reads the tag.
      expect(fs.readFileSync(at("crlf-tag-step.probe"), "utf8")).toBe(`test "crlf tag and step"\r\n  @smoke open the app\r\n${call}\r\n  go back\r\n`);
      expect(b.hits()).toBe(0);
    } finally {
      for (const name of Object.keys(files)) fs.rmSync(at(name), { force: true });
      await b.close();
    }
  });

  test("sr-11 Save as step inserts once for a double click, and nothing without a file or outside a test", async ({ page }) => {
    const b = await backend();
    try {
      // No file open: the editor holds the preview buffer, and nothing goes into it.
      await openStudio(page);
      await page.click("#tab-network");
      await page.click("#btn-net-send");
      const editor = page.locator("#editor .view-lines");
      const preview = await editorLines(page);
      await fill(page, `${b.url}/ok`, { method: "POST", body: '{"a":1}' });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("no file is open");
      expect(await editorLines(page)).toEqual(preview);

      // A file, and a double click: one insertion, inside the test, under the cursor's line.
      await openPath(page, "probe-tests/counter.probe");
      await expect(page.locator("#editor-filename")).toContainText("counter.probe");
      await page.click("#tab-network");
      await page.click("#btn-net-send");
      await fill(page, `${b.url}/ok`, { method: "POST", body: '{"a":1}' });
      await page.dblclick("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("Inserted into the open file");
      await page.waitForTimeout(500); // a second insertion, if there were one, would be in by now
      let lines = await editorLines(page);
      expect(lines.filter((l) => l.includes("call POST"))).toHaveLength(1);
      const at = lines.findIndex((l) => l.includes("call POST"));
      expect(lines[at].startsWith("  ")).toBe(true); // at the indent of the steps
      expect(lines.slice(0, at).some((l) => l.startsWith('test "counter increments and resets"'))).toBe(true); // after the header, inside the test

      // A cursor above the first test: a comment typed on a line of its own at the top. Nothing is inserted there.
      await editor.locator(".view-line").first().click();
      await page.keyboard.press("Home");
      await page.keyboard.type("# top comment");
      await page.keyboard.press("Escape"); // close any suggestion, so Enter is a line break
      await page.keyboard.press("Enter");
      await page.keyboard.press("ArrowUp");
      await page.waitForTimeout(500);
      const withComment = await editorLines(page);
      expect(withComment[0]).toBe("# top comment");
      await fill(page, `${b.url}/ok`, { method: "POST", body: '{"b":2}' });
      await page.click("#btn-send-save");
      await expect(page.locator("#send-status")).toContainText("inside a test");
      expect(await editorLines(page)).toEqual(withComment);
      expect(b.hits()).toBe(0);
    } finally {
      await b.close();
    }
  });
});
