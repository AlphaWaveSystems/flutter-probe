// The Send request panel of the Network tab: one request typed by a person, sent by Studio's SendRequest, shown redacted. Before a host is
// called for the first time in a session the person is shown where it leads and has to allow it. Everything is set with textContent,
// nothing is stored in the browser, and the only calls are Studio's own CheckTarget, AllowHost and SendRequest.

import { AllowHost, BuildCallStep, CheckTarget, SendRequest } from "../wailsjs/go/main/App";
import { main } from "../wailsjs/go/models";
import { allowText, errorText, parseHeaders, savedSummary, summarize, type SendResultLike, type TargetInfo } from "./send";
import { bodyView, type NetBody, type NetHeader } from "./network";
import { trapFocus } from "./modal-focus";

const $ = <T extends HTMLElement = HTMLElement>(id: string): T => document.getElementById(id) as T;

interface SendResult extends SendResultLike {
  sent: string;
  requestHeaders: NetHeader[];
  url: string;
  responseHeaders: NetHeader[];
  moreHeaders?: number;
  responseBody: NetBody;
}

let sending = false;

function text(tag: string, className: string, value: string): HTMLElement {
  const el = document.createElement(tag);
  if (className) el.className = className;
  el.textContent = value;
  return el;
}

function headerGrid(hs: NetHeader[]): HTMLElement {
  const grid = document.createElement("div");
  grid.className = "net-headers";
  for (const h of hs ?? []) grid.append(text("span", "net-hname", h.name), text("span", "net-hvalue", h.value));
  return grid;
}

function renderResult(r: SendResult): void {
  const out = $("send-result");
  out.replaceChildren();
  const s = summarize(r);
  out.append(text("div", "send-line", r.sent), text("div", "send-line", s.line));
  if (s.hops.length) out.append(text("h4", "", "Redirects followed"), ...s.hops.map((h) => text("div", "send-line", h)));
  if (s.stopped) out.append(text("div", "send-notice", s.stopped));
  out.append(text("h4", "", "Request headers"), headerGrid(r.requestHeaders));
  out.append(text("h4", "", "Response headers"), headerGrid(r.responseHeaders));
  if (r.moreHeaders) out.append(text("div", "dim", `${r.moreHeaders} more not shown`));
  const b = bodyView(r.responseBody);
  out.append(text("h4", "", `Response body: ${b.note}`));
  if (b.text !== "") out.append(text("pre", "", b.text));
}

function status(message: string): void {
  $("send-status").textContent = message;
}

// confirmAllow shows where a host leads and waits for Allow or Cancel (or Escape, which is Cancel). Nothing is sent before Allow.
function confirmAllow(t: TargetInfo): Promise<boolean> {
  const view = allowText(t);
  $("send-allow-title").textContent = view.title;
  $("send-allow-lines").textContent = view.lines.join(" ");
  const warning = $("send-allow-warning");
  warning.textContent = view.warning;
  warning.hidden = view.warning === "";
  const overlay = $("send-allow-overlay");
  const ok = $("btn-send-allow-ok");
  const cancel = $("btn-send-allow-cancel");
  overlay.hidden = false;
  return new Promise((resolve) => {
    // Cancel has the focus (the safe choice: Enter does not allow), Tab goes round the dialog, Escape is Cancel, and the focus goes back to Send
    const release = trapFocus(overlay, { initial: cancel, onEscape: () => finish(false), returnTo: $("btn-send") });
    const finish = (yes: boolean) => {
      overlay.hidden = true;
      release();
      ok.removeEventListener("click", onOk);
      cancel.removeEventListener("click", onCancel);
      resolve(yes);
    };
    const onOk = () => finish(true);
    const onCancel = () => finish(false);
    ok.addEventListener("click", onOk);
    cancel.addEventListener("click", onCancel);
  });
}

async function send(): Promise<void> {
  if (sending) return;
  const url = $<HTMLInputElement>("send-url").value.trim();
  const parsed = parseHeaders($<HTMLTextAreaElement>("send-headers").value);
  if (parsed.error) {
    status(parsed.error);
    return;
  }
  sending = true;
  ($("btn-send") as HTMLButtonElement).disabled = true;
  $("send-result").replaceChildren();
  status("");
  try {
    const info = (await CheckTarget(url)) as TargetInfo;
    if (info.refused && !info.allowed) {
      status(`This address cannot be called from here: ${info.refused}.`);
      return;
    }
    if (!info.allowed) {
      if (!(await confirmAllow(info))) {
        status("Cancelled. Nothing was sent.");
        return;
      }
      await AllowHost(info.key);
    }
    status("Sending…");
    const result = (await SendRequest(main.SendInput.createFrom({ method: $<HTMLSelectElement>("send-method").value, url, headers: parsed.headers, body: $<HTMLTextAreaElement>("send-body").value }))) as SendResult;
    status("");
    renderResult(result);
  } catch (err) {
    status(errorText(err));
  } finally {
    sending = false;
    ($("btn-send") as HTMLButtonElement).disabled = false;
  }
}

/** Saves the typed request as a call step in the open file. Go builds the lines from the method, address, headers and body: a credential header's value never leaves the panel as text of the step. */
let saving = false;

async function saveStep(insertLines: (lines: string[]) => Promise<{ ok: boolean; message?: string }>): Promise<void> {
  if (saving) return; // a second click or key press while the first is being checked inserts nothing
  saving = true;
  ($("btn-send-save") as HTMLButtonElement).disabled = true;
  try {
    const parsed = parseHeaders($<HTMLTextAreaElement>("send-headers").value);
    if (parsed.error) {
      status(parsed.error);
      return;
    }
    const step = await BuildCallStep(main.SaveStepInput.createFrom({ method: $<HTMLSelectElement>("send-method").value, url: $<HTMLInputElement>("send-url").value.trim(), headers: parsed.headers, body: $<HTMLTextAreaElement>("send-body").value }));
    const done = await insertLines(step.lines);
    if (!done.ok) {
      status(done.message || "Nothing was inserted.");
      return;
    }
    status(savedSummary(step.fill, step.typed ?? []));
  } catch (err) {
    status(errorText(err));
  } finally {
    saving = false;
    ($("btn-send-save") as HTMLButtonElement).disabled = false;
  }
}

export function initSendPanel(editor: { insertLines: (lines: string[]) => Promise<{ ok: boolean; message?: string }> }): void {
  const showSend = (on: boolean) => {
    $("send-panel").hidden = !on;
    $("net-body").hidden = on;
  };
  $("btn-net-send").addEventListener("click", () => showSend(true));
  $("btn-send-back").addEventListener("click", () => showSend(false));
  $("btn-send").addEventListener("click", () => void send());
  $("btn-send-save").addEventListener("click", () => void saveStep(editor.insertLines));
  $("send-url").addEventListener("keydown", (e) => {
    if ((e as KeyboardEvent).key === "Enter") void send();
  });
}
