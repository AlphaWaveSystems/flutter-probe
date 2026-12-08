// Results pane: subscribes to backend run events (run:started, run:plan,
// run:step, run:result, run:finished) and renders a live-updating timeline.
// Step rows appear under their test as the runner reaches them; the test's
// verdict row is inserted above its steps when the test completes; a summary
// line at the top of the pane updates pass/fail/skip counts.
//
// Clicking a step row dispatches `studio:goto-line` with the 1-based line so
// the editor can reveal it (main.ts listens).

import { EventsOn } from "../wailsjs/runtime/runtime";
import { groupByOutcome, type Outcome } from "./run-scope";
import { triageRows, type StepTriage } from "./triage";
import { resultNotes } from "./result-notes";
import { toast } from "./toast";
import { OpenDartSource } from "../wailsjs/go/main/App";

type RunResult = {
  name: string;
  file: string;
  passed: boolean;
  skipped: boolean;
  durationMs: number;
  error?: string;
  perf?: PerfMetrics[];
  crash?: string; // why the app died (crash evidence), one cleaned line
  timedOut?: boolean;
  timeLimitSeconds?: number;
  crashHint?: boolean; // a lost connection on Android or an iOS simulator with crash evidence off
  source?: string; // the Dart file:line a generated test comes from
  attempts?: number; // how many times a retry ran the test, when more than once
  earlierFailures?: { attempt: number; error: string }[];
};

export type RunStep = {
  file: string;
  test: string;
  line: number;
  description: string;
  status: "started" | "passed" | "failed" | "skipped";
  durationMs: number;
  error?: string;
  attempt: number;
  depth: number;
  // The rule-based suggestion for a failed selector step; absent otherwise (see triage.ts).
  triage?: StepTriage;
};

export type RunPlan = { tests: { name: string; line: number; steps: number }[] | null };

// One `start measuring ... stop measuring` window (field names follow internal/perf.Metrics).
type PerfMetrics = {
  name: string;
  duration_ms: number;
  cpu_available: boolean;
  cpu_avg_pct: number;
  cpu_peak_pct: number;
  mem_peak_mb: number;
  mem_growth_mb: number;
  frames: number;
  slow_frame_pct: number;
  frame_p95_ms: number;
  requests: number;
  data_kb: number;
};

function describePerf(m: PerfMetrics): string {
  const parts = [`memory ${m.mem_peak_mb.toFixed(0)} MB (${m.mem_growth_mb >= 0 ? "+" : ""}${m.mem_growth_mb.toFixed(1)})`];
  if (m.cpu_available) parts.push(`cpu ${m.cpu_avg_pct.toFixed(0)}% avg / ${m.cpu_peak_pct.toFixed(0)}% peak`);
  if (m.frames > 0) parts.push(`${m.frames} frames, ${m.slow_frame_pct.toFixed(1)}% slow, p95 ${m.frame_p95_ms.toFixed(1)} ms`);
  if (m.requests > 0) parts.push(`${m.requests} requests, ${m.data_kb.toFixed(1)} KB`);
  return `${m.name || "measurement"}: ${parts.join("; ")}`;
}

let listEl: HTMLElement | null = null;
let summaryEl: HTMLElement | null = null;
let totals = { passed: 0, failed: 0, skipped: 0 };

// Step rows of the test currently executing, keyed by "attempt:depth:line" so
// the `passed`/`failed` event updates the row its `started` event created.
let openSteps = new Map<string, HTMLLIElement>();
let currentTest = "";
let currentAttempt = 0;
// Where the verdict row of the running test is inserted: before its first step.
let firstStepOfTest: HTMLLIElement | null = null;

// Rows of each finished test, so finishRun can regroup them by outcome. A block is the verdict, then the test's step
// rows, perf lines and error. pendingRows holds the step rows of the test that is still running.
type TestBlock = { outcome: Outcome; rows: HTMLElement[] };
let blocks: TestBlock[] = [];
let pendingRows: HTMLElement[] = [];
// A run is going between run:started and run:finished. The Insert button of a rule row is off meanwhile: an insertion moves every line below it, and the
// steps still to come would be drawn at the old line numbers on the changed text.
let runGoing = false;

/** Whether a run is going, as the run events say (run:started until run:finished): the window's own flag is set only by its own Run buttons, so a run started elsewhere (an automation client) is seen here only. */
export function runIsGoing(): boolean {
  return runGoing;
}

function setInsertButtons(): void {
  document.querySelectorAll<HTMLButtonElement>("#results-list .triage-insert").forEach((b) => {
    b.disabled = runGoing;
    b.title = runGoing ? "Wait until the run has finished: an insertion moves the lines the run is still reporting." : INSERT_TITLE;
  });
  document.querySelectorAll<HTMLButtonElement>("#results-list .triage-replace").forEach((b) => {
    b.disabled = runGoing;
    b.title = runGoing ? "Wait until the run has finished." : REPLACE_TITLE;
  });
}

const REPLACE_TITLE = "Put the text the screen showed in this step, in the editor. It is not saved and not run; Undo restores the line.";

const INSERT_TITLE = "Add this line above the failed step in the editor. It is not saved and not run; Undo removes it.";

export function initResults(): void {
  listEl = document.getElementById("results-list");
  summaryEl = document.getElementById("results-summary");

  EventsOn("run:started", (path: string) => {
    runGoing = true;
    resetForRun(path);
  });

  EventsOn("run:step", (step: RunStep) => {
    onStep(step);
  });

  EventsOn("run:result", (res: RunResult) => {
    appendResult(res);
  });

  EventsOn("run:finished", (results: RunResult[]) => {
    runGoing = false;
    finishRun(results);
    setInsertButtons();
  });
}

function resetForRun(path: string): void {
  totals = { passed: 0, failed: 0, skipped: 0 };
  openSteps = new Map();
  currentTest = "";
  currentAttempt = 0;
  firstStepOfTest = null;
  blocks = [];
  pendingRows = [];
  lastFailed = null;
  stepExplainRow = stepExplainCardRow = null; // their rows go with the list
  if (!listEl) return;
  while (listEl.firstChild) listEl.removeChild(listEl.firstChild);
  const li = document.createElement("li");
  li.classList.add("running");
  const dot = document.createElement("span");
  dot.classList.add("dot");
  const name = document.createElement("span");
  name.classList.add("name");
  name.textContent = `Running ${path}…`;
  li.appendChild(dot);
  li.appendChild(name);
  listEl.appendChild(li);
  if (summaryEl) summaryEl.textContent = "running…";
}

function stepKey(s: RunStep): string {
  return `${s.attempt}:${s.depth}:${s.line}:${s.description}`;
}

function onStep(s: RunStep): void {
  if (!listEl) return;
  if (s.test !== currentTest || s.attempt !== currentAttempt) {
    // A new test (or a retry of the same test) starts a fresh group.
    currentTest = s.test;
    currentAttempt = s.attempt;
    openSteps = new Map();
    firstStepOfTest = null;
    if (s.attempt > 1) {
      const retry = document.createElement("li");
      retry.classList.add("step", "skip");
      retry.setAttribute("aria-label", `retry: ${s.test} attempt ${s.attempt}`);
      retry.textContent = `↻ attempt ${s.attempt}`;
      listEl.appendChild(retry);
      pendingRows.push(retry);
    }
  }

  const key = stepKey(s);
  let li = openSteps.get(key);
  if (s.status === "started") {
    li = document.createElement("li");
    li.classList.add("step", "running");
    li.style.paddingLeft = `${28 + s.depth * 14}px`;
    li.dataset.line = String(s.line);
    li.dataset.file = s.file;
    const dot = document.createElement("span");
    dot.classList.add("dot");
    const line = document.createElement("span");
    line.classList.add("line");
    line.textContent = s.line > 0 ? `L${s.line}` : "";
    const name = document.createElement("span");
    name.classList.add("name");
    name.textContent = s.description || "(step)";
    const duration = document.createElement("span");
    duration.classList.add("duration");
    li.appendChild(dot);
    li.appendChild(line);
    li.appendChild(name);
    li.appendChild(duration);
    li.setAttribute("aria-label", `step running: ${s.description}`);
    li.addEventListener("click", () => jumpToStep(s));
    listEl.appendChild(li);
    pendingRows.push(li);
    openSteps.set(key, li);
    if (!firstStepOfTest) firstStepOfTest = li;
    listEl.scrollTop = listEl.scrollHeight;
    return;
  }

  if (!li) return; // a verdict without a started row (should not happen)
  const status = s.status === "passed" ? "pass" : s.status === "failed" ? "fail" : "skip";
  li.classList.remove("running");
  li.classList.add(status);
  li.setAttribute("aria-label", `step ${status}: ${s.description}${s.line > 0 ? ` (line ${s.line})` : ""}`);
  const duration = li.querySelector(".duration");
  if (duration) duration.textContent = `${Math.round(s.durationMs)}ms`;
  let anchor: HTMLElement = li;
  if (s.error && (status === "fail" || status === "skip")) {
    li.title = s.error;
    if (status === "fail") {
      const errLi = document.createElement("li");
      errLi.classList.add("step-err");
      errLi.textContent = s.error;
      errLi.addEventListener("click", () => jumpToStep(s, true)); // the error text is part of the row's click target
      li.insertAdjacentElement("afterend", errLi);
      pendingRows.push(errLi);
      anchor = errLi;
    }
  }
  if (status === "fail" && s.triage) {
    // The suggested fix and the reason for a failed selector step, shown below its error (see triage.ts). The rows join
    // pendingRows, so failure-first grouping keeps them with their test.
    for (const row of triageRows(s.triage)) {
      const triLi = document.createElement("li");
      triLi.classList.add("step-triage");
      const label = document.createElement("span");
      label.classList.add("triage-label");
      label.textContent = row.label;
      const text = document.createElement("span");
      text.classList.add("triage-text");
      text.textContent = row.text;
      triLi.append(label, text);
      if (row.label === "Suggested fix" && s.depth === 0 && s.line > 0) {
        // A line to add before the step: Studio checks it against the text the run read before the editor changes (insert-before-step design).
        const add = document.createElement("button");
        add.type = "button";
        add.classList.add("btn-mini", "triage-insert");
        add.textContent = "Insert before the step";
        add.title = INSERT_TITLE;
        add.disabled = runGoing;
        add.addEventListener("click", (ev) => {
          ev.stopPropagation(); // not a click on the row (which opens the line)
          document.dispatchEvent(new CustomEvent("studio:insert-before", { detail: { file: s.file, line: s.line } }));
        });
        triLi.append(add);
        setInsertButtons();
      }
      if (row.label === "On screen" && s.depth === 0 && s.line > 0) {
        // The same step with the text the screen showed: Studio checks it against the text the run read before the editor changes (replace-line-step design).
        const use = document.createElement("button");
        use.type = "button";
        use.classList.add("btn-mini", "triage-replace");
        use.textContent = `Use "${row.text}"`; // text, never markup
        use.title = REPLACE_TITLE;
        use.disabled = runGoing;
        use.addEventListener("click", (ev) => {
          ev.stopPropagation(); // not a click on the row (which opens the line)
          document.dispatchEvent(new CustomEvent("studio:replace-step", { detail: { file: s.file, line: s.line } }));
        });
        triLi.append(use);
        setInsertButtons();
      }
      triLi.addEventListener("click", () => jumpToStep(s, true));
      anchor.insertAdjacentElement("afterend", triLi);
      pendingRows.push(triLi);
      anchor = triLi;
    }
  }
  if (status === "fail") lastFailed = { step: s, anchor }; // the last failed step of the run: the one Studio explains, whatever the order the rows are listed in
  openSteps.delete(key);
}

// ---- Explain this step: a button under the last failed step of the run, and the row its answer goes in -------------------------------
//
// Studio explains one step: the last failed step of the last run, so only that step's row has the button. The button and the answer are
// rows of the list (they go with it when a new run clears it); what they say and do is main.ts's.

let lastFailed: { step: RunStep; anchor: HTMLElement } | null = null;
let stepExplainRow: HTMLLIElement | null = null;
let stepExplainCardRow: HTMLLIElement | null = null;

/** Shows the Explain this step button under the last failed step of the run, or takes it (and its answer) away. A run still going has none. */
export function offerStepExplain(on: boolean): void {
  if (!on || runGoing || !lastFailed || !lastFailed.anchor.isConnected) {
    stepExplainRow?.remove();
    stepExplainCardRow?.remove();
    stepExplainRow = stepExplainCardRow = null;
    return;
  }
  if (stepExplainRow?.isConnected) return; // already there: a refresh of the offer leaves the button, its status and its answer as they are
  stepExplainCardRow?.remove();
  stepExplainCardRow = null;
  const step = lastFailed.step;
  const li = document.createElement("li");
  li.classList.add("step-explain");
  const btn = document.createElement("button");
  btn.type = "button";
  btn.id = "btn-explain-step";
  btn.classList.add("btn-mini");
  btn.textContent = "Explain this step";
  btn.title = "Ask the AI provider why this step failed. You see what is sent first.";
  btn.addEventListener("click", (ev) => {
    ev.stopPropagation();
    document.dispatchEvent(new CustomEvent("studio:explain-step"));
  });
  const status = document.createElement("span");
  status.id = "explain-step-status";
  status.classList.add("dim");
  status.setAttribute("role", "status");
  li.append(btn, status);
  li.dataset.line = String(step.line);
  lastFailed.anchor.insertAdjacentElement("afterend", li);
  stepExplainRow = li;
}

/** The row under the button that holds the answer, made when it is first asked for; null when there is no button. */
export function stepExplainCardHost(): HTMLElement | null {
  if (!stepExplainRow?.isConnected) return null;
  if (!stepExplainCardRow?.isConnected) {
    stepExplainCardRow = document.createElement("li");
    stepExplainCardRow.classList.add("step-explain-card-row");
    stepExplainRow.insertAdjacentElement("afterend", stepExplainCardRow);
  }
  return stepExplainCardRow;
}

/** Removes the answer only (the button stays). */
export function clearStepExplainCard(): void {
  stepExplainCardRow?.remove();
  stepExplainCardRow = null;
}

/** Opens the line of a step (the same click as its row). Text a person has selected in an error or a hint to copy it is not a click on the row. */
function jumpToStep(s: RunStep, ignoreSelection = false): void {
  if (ignoreSelection && (window.getSelection()?.toString() ?? "") !== "") return;
  if (s.line > 0) document.dispatchEvent(new CustomEvent("studio:goto-line", { detail: { file: s.file, line: s.line } }));
}

function appendResult(res: RunResult): void {
  if (!listEl) return;

  // Drop the "running…" placeholder once real results start arriving.
  const placeholder = listEl.querySelector("li.running:not(.step)");
  if (placeholder) placeholder.remove();

  if (res.skipped) totals.skipped++;
  else if (res.passed) totals.passed++;
  else totals.failed++;

  const li = document.createElement("li");
  const status = res.skipped ? "skip" : res.passed ? "pass" : "fail";
  li.classList.add(status);
  // Accessible name carries the verdict so screen readers (and the Studio
  // E2E suite) can read "pass: <test>" without parsing colours.
  li.setAttribute("aria-label", `${status}: ${res.name}`);
  const dot = document.createElement("span");
  dot.classList.add("dot");
  const name = document.createElement("span");
  name.classList.add("name");
  name.textContent = res.name;
  const duration = document.createElement("span");
  duration.classList.add("duration");
  duration.textContent = `${Math.round(res.durationMs)}ms`;
  li.appendChild(dot);
  li.appendChild(name);
  li.appendChild(duration);

  // A failed test row opens the line where it failed: its first failed step, in that step's file (or, with no step, the test's file).
  if (status === "fail") {
    const failedStep = pendingRows.find((r) => r.classList.contains("step") && r.classList.contains("fail") && Number(r.dataset.line) > 0);
    const target = failedStep ? { file: failedStep.dataset.file || res.file, line: Number(failedStep.dataset.line) } : { file: res.file, line: 0 };
    li.classList.add("goto");
    li.tabIndex = 0;
    li.title = failedStep ? `Open line ${target.line}` : "Open the file";
    const open = () => document.dispatchEvent(new CustomEvent("studio:goto-line", { detail: target }));
    li.addEventListener("click", open);
    li.addEventListener("keydown", (e) => {
      if (e.key !== "Enter") return;
      e.preventDefault(); // the jump moves focus to the editor: without this the same Enter would type a new line into the file
      open();
    });
  }

  // The verdict row heads its step rows.
  if (firstStepOfTest && firstStepOfTest.parentElement === listEl) {
    listEl.insertBefore(li, firstStepOfTest);
  } else {
    listEl.appendChild(li);
  }
  firstStepOfTest = null;
  openSteps = new Map();
  currentTest = "";
  currentAttempt = 0;
  // The verdict heads the test's block, then its step rows, as the live view shows them.
  const rows: HTMLElement[] = [li, ...pendingRows];
  pendingRows = [];

  for (const m of res.perf ?? []) {
    const perfLi = document.createElement("li");
    perfLi.classList.add("perf");
    perfLi.textContent = `⏱ ${describePerf(m)}`;
    listEl.appendChild(perfLi);
    rows.push(perfLi);
  }

  if (res.error) {
    const errLi = document.createElement("li");
    errLi.classList.add("err");
    errLi.textContent = res.error;
    listEl.appendChild(errLi);
    rows.push(errLi);
  }

  for (const note of resultNotes(res)) {
    const noteLi = document.createElement("li");
    noteLi.classList.add("note", `note-${note.kind}`);
    noteLi.textContent = note.text;
    if (note.kind === "source" && res.source) {
      // "Open source" jumps to the Dart line in the editor on this computer; with no editor the message names the reference.
      const ref = res.source;
      const open = document.createElement("button");
      open.className = "btn-mini";
      open.textContent = "Open source";
      open.addEventListener("click", () => {
        OpenDartSource(ref).catch((err) => toast(String(err).replace(/^Error:\s*/, ""), "info", 6000));
      });
      noteLi.appendChild(open);
    }
    listEl.appendChild(noteLi);
    rows.push(noteLi);
  }

  blocks.push({ outcome: status, rows });
  updateSummary();
  listEl.scrollTop = listEl.scrollHeight;
}

function finishRun(_results: RunResult[]): void {
  // The "running…" placeholder may still be present if no results came back.
  if (!listEl) return;
  const placeholder = listEl.querySelector("li.running:not(.step)");
  if (placeholder) placeholder.remove();
  // A cancelled run can leave a step without a verdict.
  for (const li of openSteps.values()) {
    li.classList.remove("running");
    li.classList.add("skip");
    li.setAttribute("aria-label", `step cancelled: ${li.querySelector(".name")?.textContent ?? ""}`);
  }
  openSteps = new Map();
  regroupByOutcome();
  updateSummary();
  if (listEl.children.length === 0) {
    const empty = document.createElement("li");
    empty.classList.add("empty");
    empty.textContent = "Run completed with no test results.";
    listEl.appendChild(empty);
  }
}

// regroupByOutcome lists the finished tests failures first, then passes, then skips, so a long run's failures are at the
// top. A run whose tests all share one outcome keeps its run order and has no headings.
function regroupByOutcome(): void {
  if (!listEl || blocks.length === 0) return;
  const groups = groupByOutcome(blocks);
  const rows: HTMLElement[] = [];
  for (const group of groups) {
    if (groups.length > 1) {
      const heading = document.createElement("li");
      heading.classList.add("group-heading");
      heading.textContent = `${group.label} (${group.items.length})`;
      rows.push(heading);
    }
    for (const block of group.items) rows.push(...block.rows);
  }
  // Rows of a test that never reported a verdict (a cancelled run) stay at the end, in run order.
  rows.push(...pendingRows);
  pendingRows = [];
  listEl.replaceChildren(...rows);
}

function updateSummary(): void {
  if (!summaryEl) return;
  const parts: string[] = [];
  if (totals.passed) parts.push(`${totals.passed} passed`);
  if (totals.failed) parts.push(`${totals.failed} failed`);
  if (totals.skipped) parts.push(`${totals.skipped} skipped`);
  summaryEl.textContent = parts.join(", ");
}
