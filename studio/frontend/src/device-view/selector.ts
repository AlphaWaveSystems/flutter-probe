// The VS Code extension mirrors this file in vscode/src/deviceView/selector.ts.
// Selector chip rule: `#key`, else `"text"`, else label, else the quoted type
// name (a bare word after `tap` would parse as a second statement).
// String escaping follows the ProbeScript lexer: backslash, double quote,
// newline and tab are escaped with a backslash.

import type { DeviceNode } from "./protocol.ts";

/**
 * Keys the ProbeScript lexer reads as one whole `#id`: letters, digits and underscores, joined by single `-`, `.` or `:` (`login-button`,
 * `a.b`, `row:3`). A separator must be followed by a name character, so a trailing or doubled one is refused: the lexer would drop it or
 * start a second statement. The key must start with a letter or underscore.
 */
const KEY_RE = /^[\p{L}_][\p{L}\p{Nd}_]*(?:[-.:][\p{L}\p{Nd}_]+)*$/u;

export function quoteString(s: string): string {
  const body = s
    .replace(/\\/g, "\\\\")
    .replace(/"/g, '\\"')
    .replace(/\r\n|\r|\n/g, "\\n")
    .replace(/\t/g, "\\t");
  return `"${body}"`;
}

function usable(s: string | null | undefined): s is string {
  return typeof s === "string" && s.trim() !== "";
}

export function selectorFor(node: Pick<DeviceNode, "key" | "text" | "label" | "type">): string {
  if (usable(node.key) && KEY_RE.test(node.key)) return `#${node.key}`;
  if (usable(node.text)) return quoteString(node.text.trim());
  if (usable(node.label)) return quoteString(node.label.trim());
  return quoteString(node.type);
}
