// Turning a selected element (or a point on the screen) into a ProbeScript step at the editor cursor. The selector comes from
// selectorFor (escaped, never raw device text) and this module only places it, so text on the device screen cannot
// add a statement to the line. The VS Code extension has the same rule in vscode/src/deviceView/insertStep.ts.

import { RESERVED_NAMES } from "./reservedNames.ts";

export interface InsertPlan {
  /** Zero-based column in the line where the text goes. */
  column: number;
  text: string;
  /** Lines below the cursor's line that the text goes to (0 or absent: the cursor's line). */
  lineOffset?: number;
  /** How many characters from `column` the text takes the place of (absent: none). A blank line's own spaces are replaced by the body's indentation. */
  replace?: number;
}

/** The steps the device pane inserts for a selected element. */
export type InsertVerb = "tap" | "see";

/** The state words `see <selector> is <state>` reads (the grammar's `state-check`). */
export const STATES = ["enabled", "disabled", "checked", "focused", "selected", "filled", "empty"] as const;
export type State = (typeof STATES)[number];

/** Every step form the device pane can write. A `selector` comes from selectorFor, a `scope` from scopeFor. */
export type StepRequest =
  | { form: "tap" | "see" | "wait"; selector: string }
  | { form: "see-state"; selector: string; state: State }
  | { form: "tap-in"; selector: string; scope: string }
  | { form: "store"; selector: string; name: string }
  | { form: "tap-at"; xPct: number; yPct: number };

/**
 * A variable name `store text of ... as <name>` accepts: one lower-case word that is not a word of the language (RESERVED_NAMES: after `as` the
 * parser reads a keyword as a keyword, so the line would be two steps or an error) and that the parser does not manage itself (`clipboard`, `response...`).
 */
const NAME_RE = /^[a-z][a-z0-9_]*$/;
const MANAGED_NAME = /^(clipboard|response)/;
const RESERVED = new Set<string>(RESERVED_NAMES);
const NAME_MAX = 24;
const NAME_SUFFIX = "_text";

export function validName(name: string): boolean {
  return NAME_RE.test(name) && !MANAGED_NAME.test(name) && !RESERVED.has(name);
}

/**
 * A name for the stored text, taken from the selector (`#total-price` and `"Total price"` give `total_price`). When that is a word of the language
 * (`"Save"` gives `save`, which the parser reads as the verb), the name gets `_text` (`save_text`), so the offer always inserts. `value` when nothing usable is left.
 */
export function nameFor(selector: string): string {
  const slug = selector
    .replace(/^#/, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, NAME_MAX)
    .replace(/_+$/, "");
  if (validName(slug)) return slug;
  const suffixed = slug.slice(0, NAME_MAX - NAME_SUFFIX.length).replace(/_+$/, "") + NAME_SUFFIX;
  return RESERVED.has(slug) && validName(suffixed) ? suffixed : "value";
}

function oneLine(s: string): boolean {
  return s !== "" && !/[\r\n]/.test(s);
}

/** The percent a `tap at` takes: a whole number from 0 to 100, or undefined for anything else. */
function percent(v: number): number | undefined {
  if (!Number.isFinite(v)) return undefined;
  return Math.min(100, Math.max(0, Math.round(v)));
}

/** The text of one step, or undefined when the request cannot be written safely. It never contains a line break. */
export function buildStep(req: StepRequest): string | undefined {
  switch (req.form) {
    case "tap":
    case "see":
      return oneLine(req.selector) ? `${req.form} ${req.selector}` : undefined;
    case "wait":
      return oneLine(req.selector) ? `wait until ${req.selector} appears` : undefined;
    case "see-state":
      return oneLine(req.selector) && (STATES as readonly string[]).includes(req.state) ? `see ${req.selector} is ${req.state}` : undefined;
    case "tap-in":
      return oneLine(req.selector) && /^#\S+$/.test(req.scope) && req.selector !== req.scope ? `tap ${req.selector} in ${req.scope}` : undefined;
    case "store":
      return oneLine(req.selector) && validName(req.name) ? `store text of ${req.selector} as ${req.name}` : undefined;
    case "tap-at": {
      const x = percent(req.xPct);
      const y = percent(req.yPct);
      return x === undefined || y === undefined ? undefined : `tap at ${x}%,${y}%`;
    }
  }
}

// The lexer reads the words of a header in any case (`TEST "t"` is a test), so this does too: a header it did not recognise would put the step at column 0, where
// ProbeScript drops it without an error.
const HEADER = /^(test|recipe|before|after)\b/i;

function indentOf(line: string): string {
  return /^[ \t]*/.exec(line)?.[0] ?? "";
}

/** The indentation of one level: a tab when the file uses tabs for indentation, else two spaces. */
function unitOf(lines: readonly string[]): string {
  return lines.some((l) => /^\t/.test(l)) ? "\t" : "  ";
}

function isBlank(line: string): boolean {
  return line.trim() === "";
}

function isComment(line: string): boolean {
  return line.trimStart().startsWith("#");
}

function isCode(line: string): boolean {
  return !isBlank(line) && !isComment(line);
}

/** The first line below `at` that holds code, or -1. */
function codeBelow(lines: readonly string[], at: number): number {
  for (let i = at + 1; i < lines.length; i++) if (isCode(lines[i])) return i;
  return -1;
}

/** The nearest line above `at` that holds code, or -1. */
function codeAbove(lines: readonly string[], at: number): number {
  for (let i = at - 1; i >= 0; i--) if (isCode(lines[i])) return i;
  return -1;
}

/**
 * The indentation of the body that the line at `at` opens, or undefined when it opens none: the next line with code is indented deeper than it. That is how
 * the parser sees a block too (`if`, `otherwise`/`else`, `repeat`, `retry`, a test header): the deeper lines are the body of the line above them.
 */
function openedBody(lines: readonly string[], at: number): string | undefined {
  const below = codeBelow(lines, at);
  if (below < 0) return undefined;
  const ind = indentOf(lines[below]);
  return ind.length > indentOf(lines[at]).length ? ind : undefined;
}

/** The indentation of the steps of the block that the header at `at` opens: that of its first step, else one level below the header. */
function bodyIndent(lines: readonly string[], at: number): string {
  return openedBody(lines, at) ?? indentOf(lines[at]) + unitOf(lines);
}

/**
 * The indentation of a step written on, or below, the line at `index` when that line is blank or a comment: that of the body the line sits in, read from the
 * code around it and never from the line's own spaces. Below a line that opens a body (a header, an `if`) it is the body's; otherwise that of the nearest code
 * above. Undefined when no code is above.
 */
function indentAround(lines: readonly string[], index: number): string | undefined {
  const above = codeAbove(lines, index);
  if (above < 0) return undefined;
  if (HEADER.test(lines[above])) return bodyIndent(lines, above);
  return openedBody(lines, above) ?? indentOf(lines[above]);
}

/**
 * Where a step line goes, given the document and the cursor's line (zero-based).
 *  - On a step: a new line below it, indented like it.
 *  - On a line that opens a block (`if ...`, `otherwise`/`else`, `repeat ...`, `retry ...`: the next line with code is indented deeper): the first line of
 *    that block, indented like the block. A step at the line's own indentation would end the block before its body.
 *  - On a test header (`test "..."`, `recipe`, `before`, `after`): the first line of its body, indented like the body (FP-312). A body that starts
 *    with a line of tags (`@smoke`) keeps them first, so the step goes after them.
 *  - On a blank line (empty, or only spaces or tabs): the step takes the line, indented like the body the line sits in. The line's own spaces are not kept
 *    when code is above it: two spaces between two steps indented by four would end their block.
 *  - On a comment: a new line below it, indented like the body the comment sits in.
 * The lines may come from a text split at "\n" whose line ends are "\r\n": a "\r" at the end of a line is not part of the line, and the new line then ends
 * with "\r\n" too.
 */
export function planInsert(step: string, rawLines: readonly string[], index: number): InsertPlan | undefined {
  if (!oneLine(step) || index < 0 || index >= rawLines.length) return undefined;
  const crlf = rawLines.some((l) => l.endsWith("\r"));
  const lines = crlf ? rawLines.map((l) => (l.endsWith("\r") ? l.slice(0, -1) : l)) : rawLines;
  const nl = crlf ? "\r\n" : "\n";
  const cur = lines[index];
  if (isBlank(cur)) {
    const indent = indentAround(lines, index);
    // With no code above there is no body to read the indentation from: the line keeps what it has.
    if (indent === undefined) return { column: cur.length, text: step };
    return cur.length === 0 ? { column: 0, text: indent + step } : { column: 0, text: indent + step, replace: cur.length };
  }
  if (isComment(cur)) {
    // A comment is not a step: a comment at column 0 inside a test does not put the step outside it.
    return { column: cur.length, text: `${nl}${indentAround(lines, index) ?? indentOf(cur)}${step}` };
  }
  if (HEADER.test(cur)) {
    let at = index;
    // The first body line may be the tags of the test; the step goes after them.
    while (at + 1 < lines.length && /^\s+@/.test(lines[at + 1])) at++;
    return { column: lines[at].length, text: `${nl}${bodyIndent(lines, index)}${step}`, lineOffset: at - index };
  }
  return { column: cur.length, text: `${nl}${openedBody(lines, index) ?? indentOf(cur)}${step}` };
}

/** The lines of the document after the plan is carried out (split at "\n", like the lines given). */
export function applyPlan(lines: readonly string[], index: number, plan: InsertPlan): string[] {
  const at = index + (plan.lineOffset ?? 0);
  const out = [...lines];
  out[at] = out[at].slice(0, plan.column) + plan.text + out[at].slice(plan.column + (plan.replace ?? 0));
  return out.join("\n").split("\n");
}

/** What Studio says when the cursor is not inside a test, a recipe or a hook: a step put there would be dropped by ProbeScript without an error. */
export const NOT_IN_BODY = "Put the cursor inside a test first: a step placed outside a test, a recipe, a before or an after block would be dropped.";

/**
 * Whether the cursor's line (zero-based) is in the body of a test, a recipe, a `before` or an `after` block: the nearest line at or above it that holds code
 * at column 0 must be the header of one of those. A `use` line, a `composite test` (its device blocks are not a place this inserts into), a blank or comment
 * line before the first test, and a file with no test are not. The blank lines after the last step of a test belong to it, as they do for `planInsert`.
 */
export function inBody(lines: readonly string[], index: number): boolean {
  if (index < 0 || index >= lines.length) return false;
  const code = (l: string) => l.trim() !== "" && !l.trimStart().startsWith("#");
  for (let i = index; i >= 0; i--) {
    if (code(lines[i]) && !/^\s/.test(lines[i])) return HEADER.test(lines[i]);
  }
  return false;
}

/** `planInsert` for the editor: the plan, or the sentence that says why the step is not put anywhere (a cursor outside a body, or a step that cannot be written). */
export function placeInsert(step: string, lines: readonly string[], index: number): InsertPlan | { reason: string } {
  if (!inBody(lines, index)) return { reason: NOT_IN_BODY };
  return planInsert(step, lines, index) ?? { reason: "That step cannot be written here." };
}

/** The answer of Studio's CheckStepInsert: whether a text is the text before plus exactly the one step, as the parser reads both, or why not. */
export interface InsertVerdict {
  ok: boolean;
  why: string;
}
export type InsertCheck = (before: string, after: string, step: string) => Promise<InsertVerdict>;

/** What Studio says when the step, at the place the cursor gives it, would not be exactly one more step: it would break a block, be dropped, or be read as something else. */
export const NOT_ONE_STEP = "Nothing was inserted: the step would not become one more step of a test there. Put the cursor on a step inside a test.";
/** What Studio says when the file does not parse, with or without the step: there is nothing to check the step's place against. */
export const FILE_UNPARSED = "Nothing was inserted: the file does not parse, so the place of the step cannot be checked. Fix the error the editor shows first.";
/** What Studio says when the step's own text is not one step for the parser. */
export const NOT_A_STEP = "Nothing was inserted: ProbeScript does not read that as one step.";
/** What Studio says when the check itself did not answer. */
export const CHECK_FAILED = "Nothing was inserted: the step could not be checked.";

function refusal(why: string): string {
  if (why === "file-unparsed") return FILE_UNPARSED;
  if (why === "not-a-step") return NOT_A_STEP;
  return NOT_ONE_STEP;
}

/** One edit of the editor: `text` takes the place of `replace` characters at `column` of the line `line` (both zero-based). */
export interface CheckedInsert {
  line: number;
  column: number;
  replace: number;
  text: string;
  /** The whole text the check saw before the insert, and with it. */
  before: string;
  after: string;
}

/**
 * The edit that puts `step` at the cursor's line (`index`, zero-based) of a document given as its lines without line ends and its line end (`eol`), or
 * the sentence that says why nothing is put anywhere. The place comes from `placeInsert`; then `check` (the parser, through Studio's CheckStepInsert)
 * must say that the document with the step is the document before plus exactly that step. Anything else, an answer that is not a yes, and a check that
 * fails all leave the document as it is.
 */
export async function checkedInsert(step: string, lines: readonly string[], index: number, eol: string, check: InsertCheck): Promise<CheckedInsert | { reason: string }> {
  const plan = placeInsert(step, lines, index);
  if ("reason" in plan) return plan;
  const before = lines.join(eol);
  const after = applyPlan(lines, index, plan).join(eol);
  let verdict: InsertVerdict;
  try {
    verdict = await check(before, after, step);
  } catch {
    return { reason: CHECK_FAILED };
  }
  // Only a plain no with its reason is the parser's refusal; anything else is not an answer.
  if (verdict?.ok !== true) return { reason: verdict?.ok === false && typeof verdict.why === "string" ? refusal(verdict.why) : CHECK_FAILED };
  return { line: index + (plan.lineOffset ?? 0), column: plan.column, replace: plan.replace ?? 0, text: plan.text.replace(/\r?\n/g, eol), before, after };
}

/**
 * The plan for one line on its own (no document around it): a blank line receives the step in place, after the spaces it has; otherwise the step goes
 * on a new line below, indented like the line. `selector` must come from selectorFor.
 */
export function planStepInsert(verb: InsertVerb, lineText: string, selector: string): InsertPlan | undefined {
  const step = buildStep({ form: verb, selector });
  return step === undefined ? undefined : planInsert(step, [lineText], 0);
}

/** `+ tap`: the same plan for a `tap` step. */
export function planTapInsert(lineText: string, selector: string): InsertPlan | undefined {
  return planStepInsert("tap", lineText, selector);
}

/** What the last click chose: a selector when a widget was hit, the nearest keyed widget above it, and where the click was (percent of the screen). */
export interface StepTarget {
  selector: string | null;
  scope?: string;
  xPct: number;
  yPct: number;
}

/**
 * The extra steps the "+ more" menu offers for a target, as the exact line each would insert. Every state check is offered for a widget, whatever its
 * state is now: the device view does not know a widget's state, and the check is the author's to choose. A click on no widget offers the point tap only.
 */
export function offersFor(t: StepTarget): string[] {
  const reqs: StepRequest[] = [];
  if (t.selector !== null) {
    if (t.scope !== undefined) reqs.push({ form: "tap-in", selector: t.selector, scope: t.scope });
    reqs.push({ form: "wait", selector: t.selector });
    reqs.push({ form: "store", selector: t.selector, name: nameFor(t.selector) });
    for (const state of STATES) reqs.push({ form: "see-state", selector: t.selector, state });
  }
  reqs.push({ form: "tap-at", xPct: t.xPct, yPct: t.yPct });
  return reqs.map(buildStep).filter((s): s is string => s !== undefined);
}
