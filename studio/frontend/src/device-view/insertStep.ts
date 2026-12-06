// Turning a selected element (or a point on the screen) into a ProbeScript step at the editor cursor. The selector comes from
// selectorFor (escaped, never raw device text) and this module only places it, so text on the device screen cannot
// add a statement to the line. The VS Code extension has the same rule in vscode/src/deviceView/insertStep.ts.

export interface InsertPlan {
  /** Zero-based column in the line where the text goes (the end of that line). */
  column: number;
  text: string;
  /** Lines below the cursor's line that the text goes to (0 or absent: the cursor's line). */
  lineOffset?: number;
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

/** A variable name `store text of ... as <name>` accepts: one lower-case word that the parser does not manage itself (`clipboard`, `response...`). */
const NAME_RE = /^[a-z][a-z0-9_]*$/;
const RESERVED_NAME = /^(clipboard|response)/;

export function validName(name: string): boolean {
  return NAME_RE.test(name) && !RESERVED_NAME.test(name);
}

/** A name for the stored text, taken from the selector (`#total-price` and `"Total price"` give `total_price`); `value` when nothing usable is left. */
export function nameFor(selector: string): string {
  const slug = selector
    .replace(/^#/, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 24)
    .replace(/_+$/, "");
  return validName(slug) ? slug : "value";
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

/** The indentation of the steps of the block that the header at `at` opens: that of its first step, else one level below the header. */
function bodyIndent(lines: readonly string[], at: number): string {
  const head = indentOf(lines[at]);
  for (let i = at + 1; i < lines.length; i++) {
    if (lines[i].trim() === "") continue;
    const ind = indentOf(lines[i]);
    if (ind.length > head.length) return ind;
    break;
  }
  return head + unitOf(lines);
}

/**
 * Where a step line goes, given the document and the cursor's line (zero-based).
 *  - On a step: a new line below it, indented like it.
 *  - On a test header (`test "..."`, `recipe`, `before`, `after`): the first line of its body, indented like the body (FP-312). A body that starts
 *    with a line of tags (`@smoke`) keeps them first, so the step goes after them.
 *  - On a blank line: the step takes the line. A line with only spaces keeps them; an empty one gets the indentation of the line above (or of the
 *    body, below a header), so the step is never put outside the body it sits in.
 */
export function planInsert(step: string, lines: readonly string[], index: number): InsertPlan | undefined {
  if (!oneLine(step) || index < 0 || index >= lines.length) return undefined;
  const cur = lines[index];
  if (cur.trim() === "" && cur.length > 0) return { column: cur.length, text: step };
  if (cur.trim() === "") {
    const indent = codeIndentAbove(lines, index);
    return indent === undefined ? { column: 0, text: step } : { column: 0, text: indent + step };
  }
  if (isComment(cur)) {
    // A comment is not a step: the new line takes the indentation of the code above it, so a comment at column 0 inside a test does not put the step outside it.
    return { column: cur.length, text: `\n${codeIndentAbove(lines, index) ?? indentOf(cur)}${step}` };
  }
  if (HEADER.test(cur)) {
    let at = index;
    // The first body line may be the tags of the test; the step goes after them.
    while (at + 1 < lines.length && /^\s+@/.test(lines[at + 1])) at++;
    return { column: lines[at].length, text: `\n${bodyIndent(lines, index)}${step}`, lineOffset: at - index };
  }
  return { column: cur.length, text: `\n${indentOf(cur)}${step}` };
}

function isComment(line: string): boolean {
  return line.trimStart().startsWith("#");
}

/** The indentation of a step put below line `index`: that of the nearest line above that holds code (a header gives the indent of its body), or undefined when none. */
function codeIndentAbove(lines: readonly string[], index: number): string | undefined {
  for (let i = index - 1; i >= 0; i--) {
    if (lines[i].trim() === "" || isComment(lines[i])) continue;
    return HEADER.test(lines[i]) ? bodyIndent(lines, i) : indentOf(lines[i]);
  }
  return undefined;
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

/**
 * A blank cursor line receives the step in place (keeping its indentation); otherwise the step goes on a new line
 * below, indented like the current line. `selector` must come from selectorFor.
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
