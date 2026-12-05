// The Monarch tokenizer of ProbeScript, apart from Monaco so a test can run it under Node (probescript-tests/). probescript.ts hands it to Monaco.

import type { languages } from "monaco-editor";

export const probeMonarch: languages.IMonarchLanguage = {
  defaultToken: "",
  tokenPostfix: ".probe",
  unicode: true,

  keywords: [
    "test", "recipe", "use", "before", "after", "each", "all", "on", "failure",
    "if", "else", "repeat", "times", "with", "examples", "from",
    "tap", "double", "long", "press", "type", "clear", "swipe", "scroll",
    "see", "wait", "for", "until", "open", "link", "restart", "kill",
    "app", "data", "permission", "allow", "deny", "set", "location",
    "store", "as", "verify", "external", "browser", "opened",
    "call", "GET", "POST", "PUT", "DELETE", "body",
    "below", "above", "left", "right", "of",
    "is", "focused", "selected", "filled", "empty", "visible", "present",
    "take", "screenshot", "called",
    "animations", "to", "end",
    "copy", "paste", "clipboard",
  ],

  operators: ["@"],

  tokenizer: {
    root: [
      // The lexer (internal/parser/lexer.go) is the truth for what a # means. A # that is the first non-blank character of a line starts a
      // comment line. In the middle of a line a # starts an #id only before a letter, an underscore or a ${NAME}; anything else from the # to
      // the end of the line is a comment (`tap #1abc`, `tap #-x`, `tap # note`). An id is letters, digits and underscores and ${NAME}
      // parts, with a single - . or : allowed only before a name character or a ${NAME} (so `#save-` is the id `#save`, then a plain `-`);
      // a second # right after an id starts the next id. The literal carries the u flag for \p{L} and \p{Nd} (TypeScript requires it); Monarch compiles every rule with the language flags, so `unicode: true` (set above) is what makes it work.
      [/^\s*#.*$/, "comment"],
      [/#(?:\$\{[^\s"{}#]+\}|[\p{L}_])(?:\$\{[^\s"{}#]+\}|[\p{L}\p{Nd}_]|[-.:](?=\$\{[^\s"{}#]+\}|[\p{L}\p{Nd}_]))*/u, "selector"],
      [/#.*$/, "comment"],

      // Strings
      [/"([^"\\]|\\.)*$/, "string.invalid"],
      [/"/, { token: "string.quote", bracket: "@open", next: "@string" }],

      // Variables: <name>, ${name}
      [/<[a-zA-Z_][\w.]*>/, "variable"],
      [/\$\{[a-zA-Z_][\w.]*\}/, "variable"],

      // Tags: @smoke, @critical
      [/@[a-zA-Z_][\w-]*/, "annotation"],

      // Test / recipe declarations get a brighter color via "type"
      [/^\s*(test|recipe)\b/, "type"],

      // Numbers
      [/-?\d+(\.\d+)?/, "number"],

      // Keywords
      [/[a-zA-Z_][\w-]*/, {
        cases: {
          "@keywords": "keyword",
          "@default": "identifier",
        },
      }],

      // Whitespace
      [/[ \t\r\n]+/, ""],
    ],

    string: [
      [/[^\\"]+/, "string"],
      [/\\./, "string.escape"],
      [/"/, { token: "string.quote", bracket: "@close", next: "@pop" }],
    ],
  },
};
