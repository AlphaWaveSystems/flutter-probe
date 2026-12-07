// The words of ProbeScript that cannot be the name in `store text of ... as <name>`: after `as` the parser reads each as the keyword it is, so the line
// would be two steps or a parse error. The list is testdata/store-names.json's `reserved`, which a Go test (internal/parser/store_names_test.go) holds equal to
// what the lexer's keyword table and the parser do; device-view-tests/insertStep.test.ts holds this file equal to the fixture.
export const RESERVED_NAMES: readonly string[] = [
  "a", "above", "after", "all", "allow", "an", "and", "animation", "animations", "app", "appears", "are", "as", "assert", "at", "back", "before",
  "below", "between", "biometric", "body", "button", "call", "called", "checked", "clear", "clipboard", "close", "compare", "composite", "contains",
  "copy", "dart", "delete", "deliver", "deny", "device", "disabled", "disappears", "drag", "dump", "each", "else", "enabled", "enroll", "exactly",
  "examples", "failure", "field", "focused", "for", "from", "get", "grant", "home", "idle", "if", "in", "into", "is", "it", "kill", "left", "link",
  "load", "log", "logs", "matching", "network", "of", "on", "open", "optional", "otherwise", "over", "page", "paste", "pause", "permission",
  "permissions", "pinch", "post", "press", "put", "read", "recipe", "repeat", "respond", "restart", "retry", "revoke", "right", "rotate", "run",
  "save", "screenshot", "scroll", "second", "seconds", "see", "shake", "signal", "store", "swipe", "sync", "take", "tap", "test", "that", "the",
  "this", "times", "to", "toggle", "travel", "tree", "type", "until", "use", "wait", "when", "widget", "with",
];
