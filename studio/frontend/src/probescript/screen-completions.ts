// Screen-aware completion (FP-270): after a step word that takes a selector (`tap`, `see`, `long press` ...) the editor offers the
// texts and keys that are on the connected app's screen right now, as `"text"` and `#key`. This module is pure (no editor, no Wails): it finds the
// place in a line where a selector goes, and turns the screen's items into the text to insert. Device text is untrusted, so every text goes through
// quoteString (the lexer's escaping) and every key through the lexer's identifier rule: nothing from the screen can end the string, start a
// second statement or add a modifier.

import { quoteString } from "../device-view/selector.ts";

/** What the agent reported on screen (the Go side of GetScreenSelectors). */
export interface ScreenItems {
  texts: readonly string[];
  keys: readonly string[];
}

/** The part of the line a suggestion replaces. Columns are Monaco's: one-based, the end exclusive. */
export interface SelectorSlot {
  startColumn: number;
  endColumn: number;
  /** How the selector was started: nothing yet, `#` (a key) or `"` (a text). */
  prefix: "" | "#" | '"';
  /** What is typed in the slot so far, without the leading quote or `#`. */
  typed: string;
}

export interface ScreenSuggestion {
  kind: "key" | "text";
  /** What the list shows. */
  label: string;
  /** What replaces the slot. */
  insertText: string;
  /** What the editor matches the typed word against. */
  filterText: string;
}

// The words after which a selector goes, with the filler words the grammar allows between (`tap on "X"`).
const SELECTOR_VERB = /^(\s*)(?:tap|double\s+tap|long\s+press|clear|toggle|see|don't\s+see|dont\s+see|wait\s+until)(?:\s+(?:on|the|a|an))*\s+/;
const KEY_CHARS = /^[\p{L}\p{Nd}_]*$/u;
/** Keys the lexer accepts after `#`: letters, digits, underscore, not starting with a digit. */
const KEY_RE = /^[\p{L}_][\p{L}\p{Nd}_]*$/u;

/**
 * Where a selector is being typed: the line must be a step word that takes one, then at most a `#key` or an open `"text` up to the cursor. A
 * closing quote that the editor added right after the cursor is part of the slot. Returns undefined anywhere else (after a complete selector,
 * inside a comment, on a line that is not such a step).
 */
export function selectorSlot(lineText: string, column: number): SelectorSlot | undefined {
  const cursor = column - 1; // zero-based offset
  if (cursor < 0 || cursor > lineText.length) return undefined;
  const head = lineText.slice(0, cursor);
  const verb = SELECTOR_VERB.exec(head);
  if (!verb) return undefined;
  const typedPart = head.slice(verb[0].length);
  if (typedPart === "") {
    // nothing typed after the step word: a closing quote right after the cursor would belong to something else
    return { startColumn: column, endColumn: column, prefix: "", typed: "" };
  }
  if (typedPart.startsWith("#")) {
    const key = typedPart.slice(1);
    if (!KEY_CHARS.test(key)) return undefined;
    return { startColumn: column - typedPart.length, endColumn: column, prefix: "#", typed: key };
  }
  if (typedPart.startsWith('"')) {
    const body = typedPart.slice(1);
    // a quote that is already closed (not escaped) means the selector is complete
    if (/(^|[^\\])(\\\\)*"/.test(body)) return undefined;
    const closes = lineText[cursor] === '"';
    return { startColumn: column - typedPart.length, endColumn: closes ? column + 1 : column, prefix: '"', typed: body };
  }
  return undefined;
}

/** Whether `candidate` is offered for what is typed: a case-insensitive substring match, so `log` finds "Login" and "catalog". */
function matches(candidate: string, typed: string): boolean {
  return typed === "" || candidate.toLowerCase().includes(typed.toLowerCase());
}

/**
 * The suggestions for a slot: keys first (they are the stable selector), then texts, each once, in the order the screen gave them. A text the
 * lexer cannot carry on one line (a control character) and a key it would not read after `#` are left out.
 */
export function screenSuggestions(items: ScreenItems, slot: SelectorSlot, limit = 100): ScreenSuggestion[] {
  const out: ScreenSuggestion[] = [];
  const seen = new Set<string>();
  const add = (s: ScreenSuggestion) => {
    if (out.length < limit && !seen.has(s.insertText)) {
      seen.add(s.insertText);
      out.push(s);
    }
  };
  // Typing `"` means a text; typing `#` means a key; nothing typed means both.
  if (slot.prefix !== '"') {
    for (const key of items.keys) {
      if (!KEY_RE.test(key) || !matches(key, slot.typed)) continue;
      add({ kind: "key", label: `#${key}`, insertText: `#${key}`, filterText: `#${key}` });
    }
  }
  if (slot.prefix !== "#") {
    for (const raw of items.texts) {
      const text = raw.trim();
      if (text === "" || /[\u0000-\u001f\u007f-\u009f]/.test(text) || !matches(text, slot.typed)) continue;
      const q = quoteString(text);
      add({ kind: "text", label: q, insertText: q, filterText: q });
    }
  }
  return out;
}
