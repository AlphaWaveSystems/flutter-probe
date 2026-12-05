// The VS Code extension mirrors this file in vscode/src/deviceView/selector.ts.
// Selector chip rule: `#key`, else `"text"`, else label, else the quoted type
// name (a bare word after `tap` would parse as a second statement).
// String escaping follows the ProbeScript lexer: backslash, double quote,
// newline and tab are escaped with a backslash.

import type { DeviceNode } from "./protocol.ts";

/**
 * Keys written as a `#id`: ASCII letters, digits and underscores, joined by single `-`, `.` or `:` (`login-button`, `a.b`, `row:3`), starting with a
 * letter or underscore. A separator must be followed by a name character, so a trailing or doubled one is refused: the lexer would drop it or start
 * a second statement. A key with any character outside ASCII is not written as an id, because the JavaScript engine and the lexer (Go's unicode
 * tables) disagree about which of those characters are letters and digits; it falls back to the text, the label or the type name.
 */
const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*(?:[-.:][A-Za-z0-9_]+)*$/;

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
