// The Monarch tokenizer of ProbeScript, apart from Monaco so a test can run it under Node (probescript-tests/). probescript.ts hands it to Monaco.

import type { languages } from "monaco-editor";

export const probeMonarch: languages.IMonarchLanguage = {
  defaultToken: "",
  tokenPostfix: ".probe",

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
      // Comments: a # before a space, a tab or the end of the line. Any other # starts an #id selector, the way the runner reads it.
      [/#(?=[ \t]|$).*$/, "comment"],
      [/#[\w.:-]+/, "selector"],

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
