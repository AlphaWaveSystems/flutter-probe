// Where Save as step puts its lines: inside a test (or a recipe or a hook), after the line the cursor is on, at the indent of the steps
// there. A cursor that is not inside one (a blank or comment line before the first test, a `use` line, a file with no test) gets no
// insertion and a sentence that says why, so the step never lands where ProbeScript would read it as something else.

// The headers a step can sit under, as the grammar writes them: `test "…"`, `recipe "…" (a, b)`, `composite test "…"`, the hooks that start with
// `before` or `after`, and `on failure`.
const HEADER = /^(?:test|recipe|before|after|composite)\b|^on[ \t]+failure\b/i;

/** A test header that carries its tags on its own line (`test "t" @smoke`): the parser then reads no tags from the line under it. */
const HEADER_TAGS = /^test\s*"(?:[^"\\]|\\.)*"\s*@/i;

/** A line the parser reads as the tags of a test when it is the first one of the body: its first word starts with `@`. The rest of the line does
 * not change that: `  @smoke # slow` is tags and a comment, `  @smoke open the app` and `  @smoke #slow` are tags and a step on one line. */
const TAGS = /^\s+@/;

export interface Place {
  after: number; // the 1-based line the new lines go after
  indent: string;
}

/** The place for a step, or a sentence that says why there is none. cursor is a 1-based line number. */
export function placeStep(source: string[], cursor: number): Place | { reason: string } {
  // A file with CRLF line ends, split at "\n", keeps a "\r" at the end of every line: it is not part of the line.
  const lines = source.map((l) => (l.endsWith("\r") ? l.slice(0, -1) : l));
  const at = Math.min(Math.max(cursor, 1), Math.max(lines.length, 1));
  const code = (i: number) => lines[i] !== undefined && lines[i].trim() !== "" && !lines[i].trimStart().startsWith("#");
  // The nearest line at or above the cursor that holds code.
  let anchor = -1;
  for (let i = at - 1; i >= 0; i--) {
    if (code(i)) {
      anchor = i;
      break;
    }
  }
  if (anchor < 0) return { reason: "Put the cursor inside a test first: there is no test above it." };
  // The header of the block that line is in: the nearest line at column 0 that holds code.
  let header = anchor;
  while (header >= 0 && !(code(header) && !/^\s/.test(lines[header]))) header--;
  if (header < 0 || !HEADER.test(lines[header])) return { reason: "Put the cursor inside a test first: the line above it is not in a test." };
  const lead = /^\s*/.exec(lines[anchor])![0];
  if (anchor !== header) return { after: at, indent: lead.length > 0 ? lead : "  " };
  // The cursor is on the header (or on blank and comment lines right under it): the new lines are the first of the body. A test whose header has no
  // tags may carry them on the first indented line under it (`test "t"` then `  @smoke @ui`): the parser reads that line as tags only when it is the
  // first one of the body, so the new lines go after it, never between the header and the tags (FP-319). That line may hold a step after the tags
  // (`  @smoke open the app`); no place keeps both the tags and "first step" then, so the new lines still go after it, as the second step.
  let first = -1;
  for (let i = header + 1; i < lines.length; i++) {
    if (code(i)) {
      first = i;
      break;
    }
  }
  const indented = first >= 0 && /^\s/.test(lines[first]);
  const bodyLead = indented ? /^\s*/.exec(lines[first])![0] : fileIndent(lines);
  const tagsUnder = indented && /^test\b/i.test(lines[header]) && !HEADER_TAGS.test(lines[header]) && TAGS.test(lines[first]);
  if (tagsUnder) return { after: first + 1, indent: bodyLead };
  return { after: at, indent: bodyLead };
}

/** What the body of an empty test is indented with: the indent of the first indented line of code in the file (the unit the file uses: a tab,
 * four spaces), and two spaces when the file has none. */
function fileIndent(lines: string[]): string {
  const first = lines.find((l) => /^\s+\S/.test(l) && !l.trimStart().startsWith("#"));
  return first ? /^\s+/.exec(first)![0] : "  ";
}
