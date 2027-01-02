---
title: ProbeScript Grammar (EBNF)
description: The complete formal grammar of ProbeScript in ISO-style EBNF - lexical rules, layout, every statement, selector, modifier and block form the parser accepts - with a runnable example for each production.
---

This page is the normative grammar of ProbeScript. It was derived from the parser source
(`internal/parser/lexer.go`, `token.go`, `parser.go`, `ast.go`), not from the other docs, and it is
kept honest by a conformance test (`internal/parser/grammar_test.go`) that:

- parses every code block on this page that is tagged `probe`,
- parses at least one example for every statement production defined below,
- fails when a keyword, compound keyword or filler word is added to or removed from `token.go`
  without this page being updated.

A second test (`scripts/grammar_annotation_coverage_test.go`) keeps the [annotation DSL](/probescript/annotations/)
in step with this page: every statement production (a `-step` production that is not only a choice between other
productions) is mapped to the annotation step class that writes it in `probe_gen/test/grammar_annotation_map.txt`, or
is listed with a reason in `probe_gen/test/grammar_exclusions.txt`. A production with neither, an entry for a class or
production that no longer exists, and a production in both files fail the build.

The [Syntax](/probescript/syntax/) and [Dictionary](/probescript/dictionary/) pages are the friendly
reference; where they disagree with the parser, see [Where the docs and the parser disagree](#where-the-docs-and-the-parser-disagree).

## Notation

The grammar uses ISO/IEC 14977 style EBNF.

| Symbol | Meaning |
|---|---|
| `name = ... ;` | production; every production ends with `;` |
| `a , b` | concatenation (a followed by b) |
| `a \| b` | alternation |
| `[ a ]` | optional |
| `{ a }` | zero or more repetitions |
| `( a )` | grouping |
| `"text"` | terminal; a keyword or word, matched **case-insensitively** (except where noted) |
| `'"'` | a terminal containing a double quote |
| `a - b` | `a` except anything that matches `b` |
| `? ... ?` | special sequence: an informal description of a character or token class |
| `(* ... *)` | comment |

Two levels are described. Section 1 turns characters into tokens. Sections 2 onward are written over
tokens. The token classes are `STRING`, `INT`, `FLOAT`, `ORDINAL`, `ID`, `TAG`, `COLON`, `PUNCT`, `WORD`,
`NEWLINE`, `INDENT` and `DEDENT`. A quoted terminal in a syntactic production denotes the keyword token
with that spelling, or - for words that are not in the keyword table, such as `"native"` or `"visible"` -
a `WORD` token with that spelling. A terminal with spaces, such as `"go back"`, is a
[compound keyword](#compound-keywords) and is a single token.

The parser is a hand-written recursive-descent parser that dispatches on the first token of a line.
Where two alternatives overlap, **the alternative listed first wins** (ordered choice); the
[dispatch table](#statement-dispatch) gives the exact order.

## 1. Lexical grammar

### Characters, lines and comments

```ebnf
letter      = ? any Unicode letter ? ;
digit       = ? any Unicode decimal digit ? ;
TAB         = ? U+0009 ? ;
LF          = ? U+000A ? ;
CR          = ? U+000D ? ;
line-break  = CR , LF | LF | CR ;
not-eol     = ? any character except CR and LF ? ;
blank       = " " | TAB ;

source      = { source-line } ;
source-line = indent , [ comment | token-run ] , ( line-break | ? end of input ? ) ;
indent      = { blank } ;                       (* width = number of spaces + 4 per TAB *)
comment     = "#" , { not-eol } ;               (* a line whose first non-blank character is "#" is always a comment *)
token-run   = { blank | lexeme } , [ inline-comment ] ;
inline-comment = "#" , { not-eol } ;            (* only where the "#" is NOT followed by a letter or "_" ; otherwise it starts an ID *)
```

A line that is empty, blank or comment-only produces no tokens at all. Every other line produces its
tokens followed by one `NEWLINE`.

### Lexemes

```ebnf
lexeme  = STRING | FLOAT | ORDINAL | INT | ID | TAG | COLON | PUNCT | identifier | ignored ;
          (* FLOAT, ORDINAL and INT all start with a digit: the longest form wins, tried in that order *)

STRING  = quoted-string | l10n-string ;
quoted-string = '"' , { string-char } , '"' ;
l10n-string   = "l10n" , blank , { blank } , quoted-string ;   (* a string whose text comes from the app's ARB files *)
string-char = ? any character except '"', "\" and LF ? | escape ;
escape  = "\" , ( '"' | "n" | "t" | ? any other character, which stands for itself ? ) ;

INT     = digit , { digit } ;
FLOAT   = digit , { digit } , "." , digit , { digit } ;
ORDINAL = digit , { digit } , ( "st" | "nd" | "rd" | "th" ) ;   (* lower case, not followed by another letter *)

ID      = "#" , ( letter | "_" | env-reference ) , { letter | digit | "_" | env-reference | ( ( "-" | "." | ":" ) , ( letter | digit | "_" ) ) } ;
TAG     = "@" , { letter | digit | "_" | ( "-" , ( letter | digit | "_" ) ) } ;
COLON   = ":" ;
PUNCT   = "(" | ")" | "," | "-" ;

identifier = ( letter | "_" | "'" ) ,
             { letter | digit | "_" | "'" | "-" , ( letter | digit ) } ;
             (* a hyphen is part of a word only when a letter or digit follows it: "looking-for" *)

ignored = ? any other character except "<": it is silently dropped, e.g. / . = ; { } [ ] > ! * + $ ? ;
          (* an unquoted "<" outside a string is a lexical error: write "<email>" with quotes *)
```

An `identifier` whose lower-cased spelling is in the [keyword table](#keywords) becomes a keyword
token; any other identifier becomes a `WORD`. `PUNCT`, `TAG` and the four listed words
(`verify`, `set`, `location`, `clipboard`) are also `WORD`-class tokens. Keywords are
case-insensitive (`TAP "x"` is `tap "x"`).

```ebnf
WORD = identifier - keyword ;
```

`l10n "key"` is a `STRING` wherever a string may appear (`tap l10n "saveButton"`, `see l10n "title"`): the lexer
keeps the key, and the runner replaces it with the text of that key from the ARB file of the language the app currently
runs in (`probe.yaml` `l10n.dir`; see [Testing localized apps](/advanced/multi-language/)). The word `l10n` followed by anything
other than blanks and a quote is an ordinary `WORD`.

Strings cannot contain a raw line break. Placeholders such as `"<email>"` are ordinary string content;
see [Placeholders and variables](#placeholders-and-variables).

### Layout: NEWLINE, INDENT, DEDENT

```ebnf
(* For every token-run, compare its indent width w with the top s of the indent stack (initially 0):
     w > s : push w and emit INDENT
     w < s : pop while w < top of stack, emitting one DEDENT per pop (a width that matches no
             enclosing level is NOT an error: it is treated as the next lower level)
     w = s : nothing
   then emit the line's tokens and one NEWLINE.
   At end of input emit one DEDENT per open level, then EOF. *)
```

```ebnf
block = INDENT , { statement | NEWLINE } , DEDENT ;
body  = [ block ] ;          (* a header line is followed by NEWLINE; a missing block is an empty body *)
```

### Keywords

```ebnf
keyword = "test" | "recipe" | "use" | "before" | "after" | "on" | "open" | "tap" | "type"
        | "see" | "assert" | "wait" | "swipe" | "scroll" | "clear" | "close" | "drag"
        | "pinch" | "rotate" | "toggle" | "shake" | "press" | "if" | "otherwise" | "else"
        | "repeat" | "retry" | "times" | "optional" | "for" | "each" | "when" | "respond"
        | "the" | "a" | "an" | "in" | "into" | "at" | "of" | "to" | "from" | "is" | "are"
        | "that" | "this" | "it" | "with" | "as" | "and" | "until" | "appears" | "disappears"
        | "enabled" | "disabled" | "checked" | "contains" | "exactly" | "button" | "field"
        | "app" | "page" | "network" | "idle" | "load" | "seconds" | "second" | "dart" | "run"
        | "get" | "post" | "put" | "delete" | "body" | "examples" | "matching" | "between"
        | "take" | "compare" | "screenshot" | "called" | "dump" | "widget" | "tree" | "save"
        | "device" | "logs" | "pause" | "log" | "back" | "home" | "failure" | "restart"
        | "allow" | "deny" | "grant" | "revoke" | "permission" | "permissions" | "all"
        | "kill" | "copy" | "paste" | "call" | "below" | "above" | "left" | "right"
        | "focused" | "link" | "animations" | "animation" | "store" | "composite" | "sync"
        | "biometric" | "enroll" | "deliver" | "signal" | "read" | "travel" | "over" ;

listed-word = "verify" | "set" | "location" | "language" | "clipboard" ;
              (* in the keyword table, but they lex as plain WORD tokens *)
```

`"else"` is an alias of `"otherwise"`, `"animation"` of `"animations"`, `"permissions"` of `"permission"`.
Because every `keyword` is reserved, a keyword cannot be used where a plain `WORD` is required (a recipe
parameter, a `store ... as` variable, a type selector); quote it or choose another word. Keywords are
fine inside recipe-call names and inside strings. A number of keywords (`pinch`, `between`,
`home`, `back`, `load`, `widget`, ...) have no built-in statement of their own; a line starting with
one is a [recipe call](#recipe-calls). `press` is the exception only for a line that is exactly `press <key>` with one of the eight keys (see `press-key-step`). Every other line that starts with `press` is a recipe call, as before, so a recipe named `press <word>` still works unless its name is exactly one of the keys.

### Compound keywords

The lexer joins these word sequences, separated by one or more spaces, into a single token before
keyword lookup:

```ebnf
compound-keyword = "don't see" | "dont see" | "go back" | "press enter" | "long press" | "double tap"
                 | "before all tests" | "after all tests" | "before all" | "after all"
                 | "before each test" | "after each test" | "before each" | "after each" | "on failure" | "with examples"
                 | "clear app data" | "grant all permissions" | "revoke all permissions" | "unset all permissions" | "unset permission"
                 | "allow permission" | "deny permission" | "set location" | "set language" | "set appearance" | "set airplane mode"
                 | "set dark mode" | "set orientation" | "set font scale"
                 | "toggle appearance" | "toggle airplane mode" | "start recording" | "stop recording"
                 | "verify external browser" | "add media" ;
```

`"dont see"` (no apostrophe) is an alias of `"don't see"`. Matching is greedy in the order above, so
`before all tests` wins over `before all`.

### Filler words

Filler words are skipped by the forgiving parser at fixed positions (the start of a statement and
between operands). They make steps read like English: `tap the "Login" button` is
meant to read the same as `tap "Login"`.

```ebnf
filler  = "the" | "a" | "an" | "on" | "in" | "into" | "at" | "of" | "from" | "is" | "are"
        | "that" | "this" | "it" | "for" | "to" ;
fillers = { filler } ;
```

Fillers are only skipped where a production below writes `fillers`; they are not stripped
everywhere, and a few of them are given meaning by the production that follows
(`"in"` in a positional selector, `"of"` in `left of`, `"into"` in `read ... into`).

## 2. File structure

```ebnf
program      = { top-item } ;
top-item     = use-decl | recipe-def | test-def | composite-def | hook-def | NEWLINE | skipped-token ;
skipped-token = ? any other token at file level (for example a stray statement); it is ignored, not an error ? ;

text-operand = STRING | WORD | ID ;      (* a "string-ish" operand: quoted, a bare word, or an #id *)
```

### Imports

```ebnf
use-decl = "use" , text-operand , NEWLINE ;
```

```probe
use "recipes/auth.probe"

test "file imports a recipe file"
  open the app
  see "Welcome"
```

### Recipes

```ebnf
recipe-def = "recipe" , text-operand , [ param-list ] , NEWLINE , body ;
param-list = "(" , [ param , { [ "," ] , param } ] , ")" ;
param      = WORD | STRING ;
```

```probe
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "Dashboard"

test "calls a recipe with parameters"
  sign in as "user@test.com" with "secret123"
```

A recipe without parameters:

```probe
recipe "dismiss onboarding"
  if "Skip" appears
    tap "Skip"
  wait for the page to load

test "calls a recipe without parameters"
  dismiss onboarding
  see "Home"
```

### Tests, tags and data tables

```ebnf
test-def  = "test" , text-operand , test-head , [ examples-block ] ;
test-head = TAG , { TAG } , NEWLINE , body                                   (* tags on the header line *)
          | NEWLINE , INDENT , TAG , { TAG } , NEWLINE , { statement | NEWLINE } , DEDENT
                                                                              (* tags as the first body line *)
          | NEWLINE , body ;

examples-block = ( "with examples" | "examples" ) , [ COLON ] ,
                 ( "from" , fillers , [ STRING ] , NEWLINE                    (* external CSV file *)
                 | NEWLINE , examples-table ) ;
examples-table = INDENT , example-row , { example-row } , DEDENT ;
example-row    = example-cell , { example-cell } , NEWLINE ;
example-cell   = ? any token except NEWLINE and DEDENT; STRING cells contribute their unquoted content ? ;
```

The first row of an inline table holds the column names; every following row is one run of the test.
The examples block must directly follow the test it belongs to.

```probe
test "test with a name only"
  open the app
```

```probe
test "tags on the header line" @smoke @critical
  open the app
  see "Home"
```

```probe
test "tags on the first body line"
  @regression @ui
  open the app
  see "Home"
```

```probe
test "login validation"
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "<expected>"

with examples:
  email             password    expected
  "user@test.com"   "pass123"   "Dashboard"
  ""                "pass123"   "Email is required"
```

```probe
test "login with CSV data"
  type "<email>" into "Email"
  tap "Sign In"
  see "<expected>"

with examples from "fixtures/users.csv"
```

### Hooks

```ebnf
hook-def  = hook-head , NEWLINE , body
          | hook-head , ignored-word , { ignored-word } , NEWLINE ;   (* a header with a word after it: the parser drops the words, the hook has no body, and the indented lines after it are not its steps: a test keyword among the words makes them a test with no name, otherwise they are dropped and do not run; probe lint says which *)
ignored-word = ? any token except NEWLINE and EOF, and except the word "test" right after "before all" or "after all" ? ;   (* that one is an error: "before all test" is refused, see below *)
hook-head = "before all tests" | "before all" | "after all tests" | "after all"
          | "before each test" | "after each test" | "before each" | "after each" | "on failure"
          | ( "before" | "after" ) , fillers ;       (* bare form: a before-each / after-each hook *)
```

`before each` and `after each` (with or without `test`) are the same hook; `before all` / `after all`
likewise. Before 0.16.7 the forms without `test` were accepted but their body was silently discarded.

A word after a hook header is accepted: the parser drops it, and `probe lint` warns with "unexpected word(s) after
the hook header are ignored". The indented lines under such a header are never the hook's: a test keyword among the words makes them a test with no name, and any other words drop them. Write the header on
its own line. The singular `before all test` and `after all test` is an error, because it used to read as a hook
with no body and its steps as a test with no name; write `before all tests`. A file that used the singular form
must be changed to the plural.

```probe
before all tests
  open the app
  tap "Accept Terms"

before each test
  see "Home"

after each test
  take screenshot "after_test"

after all tests
  log "suite done"

on failure
  take screenshot "failure_state"
  save logs
  dump tree

test "hooks wrap this test"
  tap "Settings"
  see "Account"
```

The short suite forms:

```probe
before all
  open the app

after all
  log "done"

test "short suite hooks"
  see "Home"
```

### Composite (multi-device) tests

```ebnf
composite-def = "composite" , [ "test" ] , text-operand , { TAG } , NEWLINE ,
                [ INDENT , [ devices-block ] , { composite-item | NEWLINE } , DEDENT ] ;
devices-block = "devices" , [ COLON ] , NEWLINE , [ INDENT , { device-decl | NEWLINE } , DEDENT ] ;
device-decl   = alias , COLON , { ? any token except NEWLINE ? } , NEWLINE ;   (* the rest is the device target *)
composite-item = sync-step | device-block | skipped-token ;
device-block  = alias , COLON , NEWLINE , [ INDENT , { statement | NEWLINE } , DEDENT ] ;
alias         = ? any single token directly followed by COLON ? ;
sync-step     = "sync" , [ text-operand ] , NEWLINE ;
```

Steps in a composite test are only recognised inside an `alias:` block (and `sync` between blocks).
Anything else at composite level is skipped.

```probe
composite test "alice messages bob" @smoke
  devices:
    A: iPhone 15 Simulator
    B: Pixel 9 Emulator
  A:
    open the app
    tap "Sign in as Alice"
  B:
    open the app
    tap "Sign in as Bob"
  sync "both signed in"
  A:
    tap "New message"
    type "hello bob" into "Message"
    tap "Send"
  B:
    wait until "hello bob" appears
```

## 3. Statements

```ebnf
statement  = fillers , ( system-dialog-step | line-step ) , NEWLINE
           | fillers , block-step ;

line-step  = tap-webview-step | tap-native-step | tap-step | type-webview-step | type-native-step | type-step
           | long-press-step | double-tap-step | clear-step | toggle-step | drag-step
           | point-step | swipe-point-step | swipe-step | scroll-step
           | see-webview-step | see-native-step | see-step | dont-see-step | assert-value-step | assert-defects-step | fail-step
           | wait-step | wait-optional-step
           | open-app-step | open-link-step | close-step | restart-step | kill-step | clear-data-step | clear-keychain-step
           | go-back-step | press-enter-step | press-key-step | press-home-step | background-app-step | foreground-app-step | shake-step | pause-step | log-step | rotate-step
           | permission-step | grant-revoke-step
           | go-back-step | press-enter-step | press-key-step | press-home-step | background-app-step | shake-step | pause-step | log-step | rotate-step
           | permission-step | grant-revoke-step | unset-permission-step
           | copy-text-step | copy-step | paste-step | erase-step | set-location-step | set-language-step | set-appearance-step | set-airplane-step
           | set-dark-mode-step | set-orientation-step | set-font-scale-step
           | toggle-appearance-step | toggle-airplane-step | start-recording-step | stop-recording-step
           | verify-browser-step | add-media-step
           | take-screenshot-step | compare-screenshot-step | dump-tree-step | save-logs-step
           | store-webview-step | store-text-step | store-step | read-ai-step | deliver-signal-step
           | biometric-step | enroll-biometric-step
           | http-call-step | wait-response-step | see-response-step | store-response-step
           | see-requests-step | clear-requests-step
           | start-measuring-step | stop-measuring-step | see-metric-step | recipe-call-step ;

timed-step = line-step , "within" , ( INT | FLOAT ) , ( "seconds" | "second" | "s" | "ms" | "milliseconds" ) ;
             (* a line-step except recipe-call-step, with its own time budget *)

block-step = if-step | repeat-step | retry-step | dart-step | mock-step | travel-step ;

wait-optional-step = wait-step , optional-mod ;                  (* FP-180: any `wait ...` line may end with `optional`: a wait that times out is a warning, not a failure *)

wait-step  = wait-webview-step | wait-until-step | wait-any-step | wait-idle-step | wait-animations-step
           | wait-network-step | wait-duration-step | wait-id-step | wait-page-step ;

any-token  = ? any token except NEWLINE and end of input ? ;
rest-of-line = { any-token } ;
```

### Statement dispatch

The parser reads the first token of a statement (after leading fillers) and chooses as follows.
The first matching row wins.

| First token / condition | Production |
|---|---|
| line contains `system dialog`, `system field` or `sign in sandbox tester` (outside strings) | `system-dialog-step` |
| `open` followed by `app` or `link` | `open-app-step`, `open-link-step` |
| `open` followed by anything else | `recipe-call-step` (a recipe whose name starts with "open") |
| `tap`, `type`, `see`, `don't see` or `wait until` whose operand is followed by `in webview` | `tap-webview-step`, `type-webview-step`, `see-webview-step`, `wait-webview-step` (checked before the rows below) |
| `tap` followed by the word `native` | `tap-native-step`; otherwise `tap-step` |
| `type` followed by the word `native` | `type-native-step`; otherwise `type-step` |
| a line ending in `within N seconds` (or `s`, `ms`, `milliseconds`) | the step before it, as `timed-step` (not for recipe calls or block steps) |
| `see` / `don't see` / `dont see` followed by the word `native` | `see-native-step`; otherwise `see-step` / `dont-see-step` |
| `assert` followed by a quoted text | `assert-value-step` |
| `assert` otherwise | `assert-defects-step` |
| `fail` followed by one quoted text and the end of the line | `fail-step` (any other line starting with `fail` is a recipe call) |
| `wait` | `wait-step` (see below for its order) |
| `swipe`, `scroll`, `long press`, `double tap`, `drag`, `toggle` | the step of the same name |
| `clear` followed by a bare `WORD` | `recipe-call-step` (a recipe whose name starts with "clear") |
| `clear` followed by the word `keychain` | `clear-keychain-step` |
| `clear` otherwise | `clear-step` |
| `clear app data` | `clear-data-step` |
| `close`, `restart`, `kill`, `go back`, `press enter`, `shake`, `pause`, `log`, `rotate` | the step of the same name |
| `allow`, `deny`, `allow permission`, `deny permission` | `permission-step` |
| `grant`, `revoke`, `grant all permissions`, `revoke all permissions` | `grant-revoke-step` |
| `unset permission`, `unset all permissions` | `unset-permission-step` |
| `copy` followed by `text of` and a selector, or by an `#id` | `copy-text-step` (checked before `copy-step`) |
| `erase` followed by an optional number and `characters`, then the end of the line | `erase-step` (any other line that starts with `erase` is a recipe call, as before) |
| `copy`, `paste`, `set location`, `set language`, `set appearance`, `set airplane mode`, `set dark mode`, `set orientation`, `set font scale`, `toggle appearance`, `toggle airplane mode`, `start recording`, `stop recording`, `verify external browser`, `add media` | the step of the same name |
| `take`, `compare`, `dump`, `save` | `take-screenshot-step`, `compare-screenshot-step`, `dump-tree-step`, `save-logs-step` |
| `store` followed by `text` and a `css:"..."` (or a quoted text) and `in webview` | `store-webview-step` (checked before `store-step`) |
| `store` followed by `text of` and a selector | `store-text-step` (checked after `store-webview-step`, before `store-step`) |
| `store`, `read`, `deliver` | `store-step`, `read-ai-step`, `deliver-signal-step` |
| `biometric`, `enroll` | `biometric-step`, `enroll-biometric-step` |
| `call` | `http-call-step` |
| `wait` followed by `response` and a response reference | `wait-response-step` (before the other `wait` forms) |
| `see` followed by `response` and a response reference; `see exactly N request(s)` / `see no request(s)` and a reference | `see-response-step`, `see-requests-step` (before the other `see` forms) |
| `store` followed by `response` and a response reference | `store-response-step` |
| `clear recorded request(s)` | `clear-requests-step` |
| `start measuring` / `stop measuring` | `start-measuring-step` / `stop-measuring-step` |
| `see` followed by a performance phrase (`memory below`, `cpu below`, `slow frames below`, ...) and a number | `see-metric-step` (before the other `see` forms) |
| `if`, `repeat`, `retry`, `run`, `when`, `travel` | `if-step`, `repeat-step`, `retry-step`, `dart-step`, `mock-step`, `travel-step` |
| an empty line (NEWLINE) | nothing (ignored) |
| `press home`: exactly these two words | `press-home-step` |
| `background` followed by optional fillers and `app` | `background-app-step` (any other line starting with `background` is a recipe call, as before) |
| `bring` followed by `app` and `foreground` or `front` (the words `the` and `to` are optional) | `foreground-app-step` (any other line starting with `bring` is a recipe call, as before) |
| `press lock`, `press power`, `press volume up`, `press volume down`: exactly these words and then the end of the line | `press-device-key-step` (before `press-key-step`; a longer line such as `press lock screen` is a recipe call, as before) |
| `press <key>`: `press` directly followed by one of the eight keys and then the end of the line | `press-key-step` (`press enter` is above); any other line that starts with `press` is a recipe call, as before |
| anything else, including `pinch`, `sync` outside composite tests, unknown words | `recipe-call-step` |

Inside `wait-step` the order is: `until` (then `any`, then `network`, `idle`, otherwise a text target),
`idle`, `animations`, `network`, `page`, a number, an `#id`, and finally the catch-all `wait-page-step`.

### Selectors

```ebnf
selector         = fillers , ( ordinal-selector | id-selector | text-selector | type-selector ) ;
action-selector  = selector , [ state-filter ] ;       (* tap, long press, double tap, clear and toggle: the widget must also be in the state *)
state-filter     = "enabled" | "disabled" | "checked" | "focused" | "selected" | "filled" | "empty" ;   (* a bare word after the selector; `see` has its own `is <state>` check *)
target-selector  = id-selector | text-selector ;      (* the only forms accepted by type, swipe, scroll and "until" *)

id-selector      = ID , [ scoped-suffix ] ;                          (* #buy in "Alpha", #buy below #header, #card containing "Alpha" *)
text-selector    = [ match-mode ] , STRING , [ scoped-suffix ] ;
match-mode       = "exact" | "regex" ;                              (* how the quoted text is compared; only before a STRING, and case-insensitive as a word *)
scoped-suffix    = positional-suffix | relational-suffix | containing-suffix ;
scope-operand    = STRING | ID ;                                    (* the container, the anchor or the inner widget: a text or an #id *)
positional-suffix = "in" , fillers , scope-operand , { "in" , fillers , scope-operand } ;   (* "Price" in "Product Card", "Buy" in #card_a, "Buy" in #row in #list: each further container holds the one before it (FP-241) *)
relational-suffix = ( "below" | "above" | ( "left" | "right" ) , [ "of" ] ) , fillers , [ scope-operand ] ;   (* the operand may be missing only after a STRING *)
containing-suffix = "containing" , fillers , scope-operand , { "and" , fillers , scope-operand } ;   (* #card containing "Alpha": the widget whose subtree holds the operand; with "and" it holds every one of them (FP-241) *)
ordinal-selector = ORDINAL , fillers , [ [ match-mode ] , STRING | ID | WORD ] , [ "in" , fillers , [ STRING ] ] ;
type-selector    = WORD ;                                           (* widget type name: ElevatedButton *)
```

- `text-selector`: matches a widget whose text contains the string (case-sensitive; `--match-loose` folds case, accents and whitespace).
- `match-mode`: how the quoted text of the selector is compared (FP-258). `exact "Item 1"` matches a widget whose whole text is `Item 1` (so it does not find `Item 10`); `regex "Item \\d+"` matches a widget whose whole text matches the regular expression, as Maestro's text selector does (full match, `.` also matches a line break). The word counts as a mode only when a quoted text follows it, so `tap regex` with nothing after it reads as before. It applies to the selector's own text, never to the container or the anchor of a scoped selector, which stay substrings; it composes with `2nd`, `in`, `below` and the other forms, and with `see exactly N` and every action verb. In a ProbeScript string a backslash is written twice (`"\\d"` is the expression `\d`) and `\"` is a quote. A pattern that is no valid regular expression fails the step with the reason. `--match-loose` makes both modes ignore case. `--match-whole` (`defaults.match: whole`) turns every text selector that has no mode of its own into `exact`. The modes need an agent that reports the `text_match` capability; the CLI refuses the step before sending it to an older one. They are not available on `wait until` or `if ... appears`, which keep `appears matching "<regex>"`.
- `state-filter`: the widgets the selector names that are not in the state are left out (FP-259), so a duplicated label is told apart by its state: `tap "Save" enabled` taps the enabled one of two "Save" buttons, `tap #agree checked`, `tap "Home" selected`. The state is read as `see ... is <state>` reads it (a button's `onPressed`, a switch or checkbox value, a tab's selection, focus, whether a text field holds a character), so a widget whose state cannot be read is not in it (a plain `Text` is in neither `enabled` nor `disabled`: for those two words the widget has to be a control the agent reads, or sit inside one; `see ... is enabled` is an assertion and keeps passing for a widget with no control around it, FP-279). It composes with the other forms: an ordinal counts only the widgets in the state (`tap 2nd "Item" enabled` is the second enabled one), and a scoped selector filters the widget it names. It filters the widget of `tap`, `long press`, `double tap`, `clear`, `toggle` and the field of `type ... into`; `see` and `don't see` keep `is <state>`, which asserts. A step that finds no widget in the state fails with the number of widgets the selector names without it. An agent has to report the `selector_state` capability; the CLI refuses the step before sending it to an older one.
- A text AND an id (Maestro's `text` with `id`) is `"Save" in #save`: the text of a widget at or inside the one with that key.
- `id-selector`: matches `Key('name')` or `Semantics(identifier: 'name')`.
- `positional-suffix`: the text (or `#id`) must be inside the container widget, which is a text or an `#id`. A further `in` names a container of that container, nearest first: `tap "Buy" in #row in #list` is a "Buy" inside a "Row" that is inside the list, each at any depth (FP-241; Maestro's nested `childOf`, which there means a direct child). An `in` with no text or `#id` after it is not a container (`see "x" in "Page" in webview`).
- `relational-suffix`: the text (or `#id`) is below / above / left of / right of the anchor, which is a text or an `#id`.
- `containing-suffix`: the widget (a text or an `#id`) whose subtree holds the operand, a text or an `#id`: `tap #card_a containing "Alpha"`. The widget itself does not count as its own content. A further `and` adds an operand the subtree must hold as well: `tap #card containing "A" and "B"` is a card that holds both, and a card that holds only one of them does not match (FP-241; Maestro's `containsDescendants` with several items).
- After an `#id`, a suffix with no operand (`see #x in webview`, `see #x below 5 ms`) is not a scoped selector: the line reads as it always did.
- A scoped selector with an `#id` or `containing` needs an agent that reports the `scoped_selectors` capability, and one with several containers or several `containing` operands the `selector_chains` capability; the CLI refuses the step before sending it to an older one.
- An `#id` may hold `${NAME}` (`tap #card_${N}`, `tap #${ROW_ID}`, `"Buy" in #${ROW_ID}`), put in at run time like the `${NAME}` of a quoted text; the value comes from `-e`, the process environment, `environment:` in probe.yaml or a recipe argument.
- `ordinal-selector`: the n-th match; it composes with a text, an `#id` or a bare type word.
  A trailing `in "Container"` is parsed but **ignored** by the parser (the container is dropped).
- `type-selector`: a bare widget-type word (`tap ElevatedButton`). It is **not** written with angle brackets.

```probe
test "selector forms"
  tap "Login"
  tap #login_button
  tap ElevatedButton
  tap 2nd "Add"
  tap 1st #card
  tap 3rd item
  tap "Edit" in "Settings"
  tap "Submit" below "Email"
  tap "Submit" above "Footer"
  tap "Cancel" left of "Submit"
  tap "Help" right of "Submit"
  tap exact "Item 1"
  tap regex "Item \\d+"
  tap 2nd regex "Order #\\d+"
  tap "Save" enabled
  tap #agree checked
  tap "Home" selected
  tap 2nd "Item" enabled
  tap "Buy" in #card_a enabled
  type "x" into "Email" focused
  clear #name filled
  tap "Save" in #save
  tap "Buy" in #card_a
  tap #buy_b in #card_b
  tap "Buy" below #header
  tap #footer above "Done"
  tap #card_a containing "Alpha"
  see "Row" containing #badge
  tap "Buy" in #row in #list
  tap #card containing "A" and "B"
  tap #card_${N}
```

### Modifiers

```ebnf
if-visible   = "if" , ( "visible" | "present" ) ;       (* exactly lower case; skips the step when the target is absent *)
optional-mod = "optional" ;                             (* always attempts the step; a failure becomes a warning *)
```

The modifiers are written at the end of a step, `if visible` first, then `optional`. Which steps
accept them is listed on each production.

### Tap and gestures

```ebnf
tap-step         = "tap" , action-selector , [ element-point ] , [ tap-repeat ] , [ if-visible ] , [ optional-mod ] ;
point-step       = ( "tap" | "double tap" | "long press" ) , "at" , point , [ tap-repeat ] ;   (* a place on the screen; only `tap at` takes the repeat *)
tap-repeat       = INT , "times" , [ "every" , INT , "ms" ] ;   (* 2 to 50 taps in all; the wait between two is 1 to 10000 ms, 100 when `every` is left out *)
element-point    = "at" , percent-point ;                       (* a place inside the target: only percent, because pixels mean nothing inside an element that changes size *)
point            = percent-point | pixel-point ;
percent-point    = number , "%" , "," , number , "%" ;           (* a share of the screen (or of the target), each number from 0 to 100 *)
pixel-point      = number , "," , number ;                       (* logical pixels from the top-left of the screen; both numbers use the same unit *)
swipe-point-step = "swipe" , "from" , point , "to" , point , [ "over" , INT , "ms" ] ;  (* both points use the same unit; the time is 1 to 10000 ms *)
tap-native-step  = "tap" , "native" , fillers , text-operand ;           (* Android native UI *)
long-press-step  = "long press" , action-selector , [ element-point ] , [ if-visible ] , [ optional-mod ] ;
double-tap-step  = "double tap" , action-selector , [ element-point ] , [ if-visible ] , [ optional-mod ] ;
clear-step       = "clear" , action-selector , [ if-visible ] , [ optional-mod ] ;
toggle-step      = "toggle" , action-selector ;
drag-step        = "drag" , selector , fillers , selector ;
swipe-step       = "swipe" , fillers , [ direction ] , fillers , [ target-selector , [ swipe-start ] ] , [ swipe-distance ] ;
swipe-start      = "from" , INT , "percent" ;          (* where the swipe starts, counted from the edge it starts at, a whole number from 1 to 100; only after a target-selector, and before swipe-distance; without it the swipe starts at the centre *)
swipe-distance   = "over" , INT , "percent" ;          (* a whole number from 1 to 100, ending the line; without it the swipe travels 50 percent *)
scroll-step      = "scroll" , fillers , [ direction ] , fillers , [ target-selector ] ,
                   [ "until" , fillers , target-selector , fillers , [ "appears" | "visible" | "present" ] ] ;
direction        = "up" | "down" | "left" | "right" ;       (* default: down *)
```

`drag` separates its two selectors with the filler `"to"`. `scroll ... until` keeps scrolling until
the target is on screen and is an error without a target.

```probe
test "tap family"
  tap "Submit"
  tap "Rate this app" optional
  tap "Aceptar" if visible
  tap "Cerrar" if visible optional
  tap native "Choose from Gallery"
  long press "Item"
  long press #row if visible
  double tap "Image" optional
  clear "Search"
  clear #email if visible
  clear 2nd "Field"
  toggle "Dark Mode"
  toggle #unit_toggle
  drag "Item A" to "Item B"
  drag #source to #target
```

```probe
test "swipe and scroll"
  swipe left
  swipe up on "Card"
  swipe down
  swipe right on #pager
  swipe down over 30 percent
  scroll down
  scroll
  scroll up on "ListView"
  scroll down until "Rate this app" appears
  scroll until #share_button is visible
  scroll down on "Feed" until "Footer" appears
```

### Typing

```ebnf
type-step        = "type" , text-operand , fillers , [ target-selector , [ state-filter ] ] ,
                   { "field" | "button" } , [ state-filter ] , [ if-visible ] , [ optional-mod ] ;
type-native-step = "type" , "native" , fillers , text-operand , fillers , text-operand ;
```

```probe
test "typing"
  type "hello@world.com" into "Email"
  type "secret123" into the "Password" field
  type "42" into #age
  type "x" into "Field" if visible
  type "x" into "Field" optional
  type "no target"
  type native "wifi" into "Search settings"
```

### Assertions

```ebnf
see-step      = "see" , ( see-tail , [ "with" , "ai" ] | see-any-tail ) , [ optional-mod ] ;
dont-see-step = ( "don't see" | "dont see" ) , ( see-tail | see-any-tail ) , [ optional-mod ] ;
see-any-tail  = fillers , "any" , fillers , [ "of" ] , alt-list ;       (* passes when any alternative is on screen; don't see: when none is *)
see-appearance-step = ( "see" | "don't see" | "dont see" ) , ( "appearance" , ( "dark" | "light" ) | ( "dark" | "light" ) , "mode" ) , [ optional-mod ] ;   (* the platform brightness, no selector; `see dark mode` is the Maestro spelling (FP-255) and needs the unquoted words *)
see-native-step = ( "see" | "don't see" | "dont see" ) , "native" , fillers , text-operand ;

see-tail      = fillers , [ "exactly" , [ INT ] , fillers ] , selector ,
                { "button" | "field" | filler } , [ state-check ] , [ "matching" , text-operand ] ;
state-check   = "enabled" | "disabled" | "checked" | "focused" | "selected" | "filled" | "empty" | "contains" , text-operand ;
```

- At most **one** `state-check` is allowed, optionally followed by one `matching` pattern (a regular expression).
- `with ai` is only valid on `see`; `don't see ... with ai` is a parse error. Quote the sentence as the selector text.
- `with ai` is written in lower case and needs an `ai:` block in `probe.yaml`.
- A text selector matches substrings. For an exact count or zero-state check, write `see exact "0 ml"` (or `regex "..."`), or anchor the pattern: `see "0 ml" matching "^0 ml$"`. `probe lint` warns, without failing, about a count or zero-state check that has no anchored `matching` pattern.

```probe
test "assertions"
  see "Dashboard"
  see the "Submit" button
  see "Submit" is enabled
  see "Submit" is disabled
  see "Terms" is checked
  see "Email" is focused
  see "Home" is selected
  see appearance dark
  see #password_field is filled
  see #password_field is empty
  see "Price" contains "$9.99"
  see "Email" matching ".*@.*"
  see "Price" contains "$" matching "[0-9]+"
  see "0 ml" matching "^0 ml$"
  see exact "0 ml"
  see regex "Item \\d+"
  see exactly 3 regex "Item \\d+"
  see exactly 3 "Item"
  see any of "Create Your Account", "Confirm Your Details"
  don't see any of "Error", "Failed"
  see exactly 2 2nd "Row"
  see #welcome_banner
  see 2nd "Item"
  see "Price" in "Product Card"
  see "Submit" below "Email"
  see "Maybe there" optional
```

```probe
test "negative assertions"
  don't see "Error"
  dont see #spinner
  don't see exactly 3 "Item"
  don't see "Promo" optional
  see native "IMG_0001.jpg"
  don't see native "Error"
```

### WebView steps

```ebnf
webview-operand   = STRING | "css" , ":" , STRING ;      (* a quoted string is the visible text of an element; css:"..." is a CSS selector *)
webview-target    = "in" , "webview" , [ STRING ] ;      (* ends the step: no modifier may follow; STRING names the page *)
tap-webview-step  = "tap" , fillers , webview-operand , webview-target ;
type-webview-step = "type" , STRING , fillers , webview-operand , webview-target ;
see-webview-step  = ( "see" | "don't see" | "dont see" ) , fillers , webview-operand , webview-target ;
wait-webview-step = "wait" , fillers , "until" , fillers , webview-operand , "appears" , webview-target ;
store-webview-step = "store" , fillers , "text" , fillers , [ "of" ] , fillers , "css" , ":" , STRING , "in" , "webview" , [ STRING ] , "as" , fillers , ( WORD | STRING ) ;   (* reads the visible text of one element into a variable; a quoted text instead of css:"..." is an error, because the stored value would be the operand itself *)
store-text-step    = "store" , fillers , "text" , "of" , fillers , selector , [ fillers ] , "as" , fillers , ( WORD | STRING ) ;   (* reads the text of a widget of the app (FP-170) into a variable; `as <name>` ends the step; a name the parser manages (`clipboard`, `response...`) is an error; needs an agent that reports `read_text` *)
```

These steps reach content inside an app's WebView (Android and iOS). The kind of the operand comes from the
syntax: a quoted string is **text**, `css:"..."` is a **CSS selector**, so a text such as `#1 Item` or
`.5 off` is text. `in webview` is recognised only when the bare word `webview` follows `in`; with a
quoted container (`tap "Item" in "List"`) the line is an ordinary `tap-step`. The optional quoted page
name is a part of the page's title or URL, for an app with more than one page. Nothing may follow it on
the line except a trailing `within N seconds`, which wraps the step like any other timed step: `if visible`,
`optional`, a second string or any other word are errors there, not ignored. The words `in`, `webview` and
`css` are matched without regard to case (`In Webview`, `CSS:"x"`), and spaces around the colon of
`css : "x"` are allowed. `store text of css:"#total" in webview as total` reads the visible text of one element into a variable (the value of a password input is never read: it stores an empty string). The operand is a CSS selector only (a quoted text would only give back itself, and is an error that says so); the optional page name comes after `in webview` as in the other forms, and `as <name>` ends the step: nothing may follow it, not even `if visible` or `optional`, though a trailing `within N seconds` is accepted as on the other steps. On Android the runner runs it: the text is cleaned of hidden characters (control, format, bidi and zero-width characters, separators, invalid UTF-8), cut at 1000 characters (hidden characters include variation selectors, Hangul fillers and the braille blank), and stored as a variable whose value came from a page: later steps may type it, look for it and use it in selectors, but the steps that send a string out of the device's UI (`open link`, `add media`, `set language`, `type native`, screenshot names, `call`, `mock`, `start measuring`, system dialogs) refuse it. A name the parser or the runner manages (`clipboard`, `response...`) cannot be used. If the variable's name has a secret word (`token`, `password`, `pin`, ...), the whole stored text is also masked wherever it could be printed, when it has 3 or more characters; a part of it shown elsewhere is not masked on its own. A quoted string follows the lexer's rules for every STRING: `\"` is a quote, `\\` a
backslash, `\n` and `\t` a new line and a tab, and any other `\x` is the character `x` (so `\:` is `:`; a CSS
id such as `#a\:b` is written `"#a\\:b"`); a raw new line inside a string is a parse error. A text that
starts with `css:` stays text when it is quoted (`tap "css:x" in webview`). On Android the runner runs
these steps in the app's own WebView (the app must have WebView debugging on); on iOS it runs them through the app's agent
(a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` 0.36.0 or newer); an older agent is refused with a message that names it), and in a cloud run they are skipped like the other device-only steps.

```probe
test "webview steps"
  tap "Contact support" in webview
  tap css:"#submit" in webview
  tap "Pay" in webview "checkout"
  type "hello" into css:"#message" in webview
  type "42" into "Quantity" in webview "order form"
  see "Getting Started" in webview
  don't see css:".error" in webview
  wait until "Message sent" appears in webview
  wait until css:"#result" appears in webview "help"
  store text of css:"#total" in webview as total
  store text of css:"#total" in webview "checkout" as "order total"
```

### AI-assisted steps

```ebnf
assert-defects-step = "assert" , fillers , "no" , fillers , [ "visual" , fillers ] ,
                      "defects" , "with" , "ai" , [ optional-mod ] ;                   (* "no", "visual", "defects", "ai": lower case *)
assert-value-step   = "assert" , fillers , STRING , fillers , value-check ;   (* FP-171: compares text the script holds, never the screen; both sides expand <variable> placeholders *)
value-check         = ( "equals" | "equal" ) , fillers , STRING
                    | ( "does" , "not" , ( "equal" | "contain" | "contains" ) | "not" , ( "equals" | "equal" | "contains" ) ) , fillers , STRING
                    | "contains" , fillers , STRING
                    | [ "not" , fillers ] , "empty" ;                   (* "is" is a filler, so `is empty` and `is not empty` read as written *)
fail-step           = "fail" , STRING ;                                 (* FP-171: the test fails at once with the message, which expands placeholders *)
read-ai-step        = "read" , fillers , text-operand , fillers , "with" , "ai" , "into" , fillers ,
                      ( WORD | STRING ) , [ optional-mod ] ;
```

`see "..." with ai` is described under [Assertions](#assertions). All three steps need `ai:` configured in
`probe.yaml`. `read ... with ai into <var>` stores the extracted text in a variable that later steps read as
`"<var>"`.

```probe
test "ai steps"
  see "the checkout total looks correct" with ai
  see "the banner is readable" with ai optional
  assert no visual defects with ai
  assert no defects with ai
  read "the 6-digit OTP code" with ai into otp
  type "<otp>" into "Code"
```

### Waits

```ebnf
wait-duration-step   = "wait" , fillers , ( INT | FLOAT ) , fillers , [ "seconds" | "second" ] ;
wait-until-step      = "wait" , fillers , "until" , fillers , text-operand , fillers ,
                       [ "appears" , fillers , [ "matching" , fillers , STRING ]
                       | "disappears" ] ;                            (* default: appears; matching = regex the text must match *)
wait-any-step        = "wait" , fillers , "until" , fillers , "any" , fillers ,
                       alt-list , fillers , [ "appears" ] ;
alt-list             = STRING , { alt-sep } , STRING , { { alt-sep } , STRING } ;
alt-sep              = filler | "," | "or" ;
wait-idle-step       = "wait" , fillers , ( "until" , fillers , "idle" | "idle" , rest-of-line ) ;
wait-animations-step = "wait" , fillers , ( "animations" | "animation" ) , rest-of-line ;
wait-network-step    = "wait" , fillers , ( "until" , fillers , "network" , fillers
                                          | "network" , rest-of-line ) ;
wait-id-step         = "wait" , fillers , ID , fillers , [ "appears" | "disappears" ] ;
wait-page-step       = "wait" , fillers , [ "page" ] , rest-of-line ;   (* "page ..." and the catch-all *)
```

- `wait-any-step` needs at least two quoted alternatives, separated by commas, `or` or just spaces.
- `wait-page-step` is the catch-all: **any** `wait ...` line that no earlier form matched
  (`wait for the page to load`, `wait for the app to be idle`, `wait for "Foo"`) waits for the page to settle.
- `wait until network` is the only until-form for the network; a trailing `is idle` leaves the word
  `idle` behind as a stray recipe call. Write `wait for network idle`.
- Numbers need no unit: `wait 2` equals `wait 2 seconds`.

```probe
test "waits"
  wait 5 seconds
  wait 1 second
  wait 1.5 seconds
  wait 2
  wait until "Dashboard" appears
  wait until "0 ml" appears matching "^0 ml$"
  wait until "Loading" disappears
  wait until Dashboard
  wait until #spinner disappears
  wait until #home_title appears
  wait #toast disappears
  wait until any of "Got it", "Login", "Home" appears
  wait until any of "A" or "B" or "C"
  wait for idle
  wait until idle
  wait for animations to end
  wait for network idle
  wait until network
  wait for the page to load
  wait for the app to be idle
```

### System dialogs

OS-level dialogs live outside the Flutter widget tree. The parser recognises these statements by
scanning the whole line (outside strings) for `system dialog`, `system field` or
`sign in sandbox tester`; the plain words around the quoted strings are ignored. The first word picks
the operation, the quoted strings are taken in order.

```ebnf
system-dialog-step = system-tap-step | system-type-step | system-see-step
                   | system-wait-step | system-dismiss-step | system-sandbox-step ;
system-tap-step     = "tap" , STRING , fillers , "system" , "dialog" , [ STRING ] , [ optional-mod ] ;
system-type-step    = "type" , STRING , fillers , "system" , "field" , STRING ,
                      [ fillers , "system" , "dialog" , STRING ] , [ optional-mod ] ;
system-see-step     = ( "see" | "don't see" | "dont see" ) , "system" , "dialog" , [ STRING ] , [ optional-mod ] ;
system-wait-step    = "wait" , fillers , "system" , "dialog" , [ STRING ] ,
                      [ "appears" | "disappears" ] , [ optional-mod ] ;
system-dismiss-step = "dismiss" , "system" , "dialog" , [ STRING ] , [ optional-mod ] ;
system-sandbox-step = "sign" , "in" , "sandbox" , "tester" , [ optional-mod ] ;
```

The optional trailing string is a dialog-title filter. A value typed into a system field may be an
environment variable (`"$NAME"` or `"${NAME}"`) and is always masked in output.

```probe
test "system dialogs"
  tap "Allow" in system dialog
  tap "OK" in system dialog "Apple Account"
  type "$PROBE_SANDBOX_PASSWORD" into system field "Password"
  see system dialog "Sign in to Apple Account"
  don't see system dialog "Notifications"
  wait for system dialog "Notifications" appears
  wait for system dialog "Notifications" disappears
  dismiss system dialog
  sign in sandbox tester
  tap "Allow" in system dialog optional
```

### App lifecycle, device actions and utilities

```ebnf
open-app-step   = "open" , fillers , "app" , [ STRING ] , [ "with" , STRING , { STRING } ] ;   (* STRING = another app's id; the strings after "with" are launch arguments *)
open-link-step  = "open" , fillers , "link" , fillers , text-operand , [ fillers , "app" ] ;
close-step      = "close" , fillers , [ "app" | WORD | STRING ] ;
restart-step    = "restart" , fillers , [ "app" ] ;
kill-step       = "kill" , fillers , [ "app" ] , [ STRING ] ;   (* STRING = another app's id *)
clear-data-step = "clear app data" , [ STRING ] ;           (* STRING = another app's id *)
clear-keychain-step = "clear keychain" ;                    (* iOS simulator only: resets the keychain, keeps the app data *)
go-back-step    = "go back" ;   (* takes no arguments: words after it on the same line are a separate step *)
press-key-step = "press" , key-name ;   (* a key the agent presses, ending the line: the list below; no fillers, so "press the tab" is a recipe call *)
key-name = "tab" | "escape" | "backspace" | "space" | "up" | "down" | "left" | "right" ;   (* the eight keys; a line that is press and another word is a recipe call *)
press-enter-step = "press enter" ;                  (* the keyboard action key on the focused text field *)
shake-step      = "shake" ;
pause-step      = "pause" ;
log-step        = "log" , [ STRING ] ;
press-device-key-step = "press" , device-key ;   (* a hardware key pressed from the host, ending the line: Android takes all four, an iOS simulator takes lock only, a physical iPhone none; the step fails where the key cannot be pressed *)
device-key = "lock" | "power" | "volume up" | "volume down" ;
press-home-step = "press home" ;                                    (* the Home button: the app goes to the background *)
background-app-step = "background" , fillers , "app" , [ "for" , NUMBER , [ "seconds" | "second" ] ] ;   (* Home, wait (default 1 second, at most 600), the app returns to the front without a restart *)
foreground-app-step = "bring" , fillers , "app" , [ "to" ] , fillers , ( "foreground" | "front" ) ;   (* FP-262: the app under test comes to the front without a restart; the agent connection and the app's state stay *)
rotate-step     = "rotate" , fillers , [ WORD | STRING ] ;           (* default: portrait; portrait | landscape | reverse-portrait | reverse-landscape | left | right *)

permission-step   = ( "allow permission" | "deny permission" | "allow" | "deny" ) , fillers ,
                    [ "permission" | "permissions" ] , fillers , STRING , fillers ,
                    [ "permission" | "permissions" ] ;
grant-revoke-step = ( "grant all permissions" | "revoke all permissions" | "grant" | "revoke" ) , fillers ,
                    [ "all" ] , fillers , [ "permission" | "permissions" ] ;
unset-permission-step = ( "unset permission" , fillers , STRING , fillers , [ "permission" | "permissions" ] )
                      | "unset all permissions" ;               (* back to "not asked yet": the OS prompts again (FP-257) *)
                                                                (* STRING of permission-step and unset-permission-step: a name (camera, location, medialibrary ...),
                                                                   a full Android id (android.permission.CAMERA) or a name with a level: "location always" | "location inuse"
                                                                   | "location never" | "photos limited"; the platform rules are in the permissions section of the dictionary *)

copy-step            = "copy" , fillers , [ STRING ] , rest-of-line ;    (* "to clipboard" is swallowed *)
copy-text-step       = "copy" , fillers , ( "text" , "of" , fillers , selector | ID ) , fillers , [ "clipboard" ] ;   (* FP-250: the text a widget shows goes on the device clipboard and into <clipboard>, as Maestro's copyTextFrom; nothing else may follow the selector; needs an agent that reports `read_text` *)
erase-step           = "erase" , [ NUMBER ] , ( "characters" | "character" | "chars" | "char" ) ;   (* FP-250: backspaces the focused field NUMBER times (1 to 100, default 50 like Maestro's eraseText); a line that is erase and anything else is a recipe call *)
paste-step           = "paste" , rest-of-line ;                         (* "from clipboard" is swallowed *)
set-location-step    = "set location" , fillers , coordinate ;
set-language-step    = "set language" , fillers , STRING ;               (* "de", "pt-BR", "system" *)
set-appearance-step  = "set appearance" , fillers , ( "light" | "dark" | "auto" | STRING ) ;   (* the STRING must be one of those three; "auto" is refused on iOS when the step runs *)
set-airplane-step    = "set airplane mode" , [ "to" ] , ( "on" | "off" | STRING ) ;   (* the STRING must be "on" or "off"; a state is not restored at the end of the test *)
set-dark-mode-step   = "set dark mode" , [ "to" ] , ( "on" | "off" | STRING ) ;   (* FP-255, Maestro's setDarkMode: the same step as `set appearance dark` (on) or `set appearance light` (off); the STRING must be "on" or "off" *)
set-orientation-step = "set orientation" , fillers , ( WORD | STRING ) ;   (* FP-255, Maestro's setOrientation: the same step as `rotate`, with the value required; portrait | landscape | reverse-portrait | reverse-landscape | left | right *)
set-font-scale-step  = "set font scale" , fillers , ( number | WORD | STRING ) ;   (* FP-255: Android takes a factor from 0.5 to 3.0 ("1.3"), an iOS simulator takes a content size category ("accessibility-large"); which one fits is checked when the step runs; a physical iOS device is refused *)
toggle-appearance-step = "toggle appearance" ;            (* light becomes dark and dark becomes light; refused when the night mode is auto (iOS never is) *)
toggle-airplane-step = "toggle airplane mode" ;          (* on becomes off and off becomes on; an Android emulator only, as set-airplane-step *)
start-recording-step = "start recording" , [ STRING ] ;  (* records the screen into the video folder; the STRING is the file name without its extension, the test name when omitted *)
stop-recording-step  = "stop recording" ;                (* ends the recording `start recording` began; a recording left running ends with the test *)
verify-browser-step  = "verify external browser" , rest-of-line ;       (* "opened" is swallowed *)
add-media-step       = "add media" , fillers , text-operand ;

coordinate = [ "-" ] , number , ( "," , [ "-" ] , number | number ) ;
number     = INT | FLOAT ;
```

- `open-link-step` ends with an optional `in the app` (also `into the app`, `in app`): the URL is routed
  through the OS intent / URL handler instead of the external browser.
- `open "x"` (anything after `open` that is not `app` or `link`) is a recipe call.
- `close` takes the word `keyboard`, the word `app`, or a quoted name.
- `rotate` lower-cases its argument. On an Android device or emulator it sets the screen rotation through adb (portrait, landscape, reverse-portrait, reverse-landscape; `left` is landscape, `right` is reverse-landscape) and turns auto-rotate off. On an iOS simulator it presses Rotate Left or Rotate Right in the Simulator app (simctl has no rotate command) until the simulator reports the orientation, and fails if it does not get there; `landscape` is the Rotate Left side. A physical iPhone prints a warning and does nothing.
- `coordinate` is `latitude, longitude`. The comma may be omitted only when the longitude is positive
  (`37 -122` is rejected, `37, -122` is fine). Values are validated at run time, not by the parser.

```probe
test "app lifecycle"
  open the app
  open app
  restart the app
  restart
  kill the app
  kill
  kill the app "com.example.other"
  clear app data
  clear app data "com.example.other"
  clear keychain
  open the app with "-ui_test" "key=value"
  open the app "com.example.other"
  close the app
  close keyboard
  close "Dialog"
  close
  go back
  press enter
  shake
  pause
  log "checkpoint reached"
  log
  rotate landscape
  rotate portrait
  rotate
  press home
  background the app for 3 seconds
```

```probe
test "deep links and browser"
  open link "https://example.com"
  verify external browser opened
  open link "myapp://profile/42" in the app
  open link "myapp://profile/43" into the app
  open link "myapp://profile/44" in app
```

```probe
test "permissions"
  allow permission "notifications"
  deny permission "camera"
  allow "microphone"
  grant all permissions
  revoke all permissions
  unset permission "camera"
  unset all permissions
  allow permission "location always"
  allow permission "android.permission.CAMERA"
```

```probe
test "clipboard"
  copy "user@example.com" to clipboard
  paste from clipboard
  type "<clipboard>" into "Email"
```

```probe
test "copy a generated id and type it elsewhere"
  copy text of #orderId to clipboard
  tap on #search_field
  erase 5 characters
  type "<clipboard>"
```

```probe
test "location and media"
  set location 37.7749, -122.4194
  set language "de"
  tap l10n "saveButton"
  set location -33.8688, 151.2093
  add media "fixtures/photo.jpg"
```

```probe
test "device state and screen recording"
  start recording "dark-offline"
  toggle appearance
  toggle airplane mode
  see "You are offline"
  toggle airplane mode
  toggle appearance
  stop recording
```

```probe
test "dark mode, orientation and font scale"
  set dark mode on
  see dark mode
  set dark mode to off
  see light mode
  set orientation landscape
  set orientation to "reverse-portrait"
  set font scale 1.3
  set font scale "2.0"
  set font scale accessibility-large
```

### Screenshots, diagnostics and variables

```ebnf
take-screenshot-step    = "take" , fillers , [ "screenshot" ] ,
                          [ "called" , text-operand | STRING ] , [ screenshot-crop ] ;
screenshot-crop         = "of" , selector ;   (* FP-263: also saves the picture cropped to that widget, <name>_cropped.png *)
compare-screenshot-step = "compare" , fillers , [ "screenshot" ] , fillers ,
                          ( "called" , text-operand | STRING ) , [ "of" , selector ] ,
                          [ "against" , STRING ] , [ "within" , NUMBER , "percent" ] ;
dump-tree-step          = "dump" , fillers , [ "widget" ] , [ "tree" ] ;
save-logs-step          = "save" , fillers , [ "device" ] , [ "logs" ] ;
store-step              = "store" , fillers , text-operand , fillers , [ "as" ] , fillers , [ WORD | STRING ] ;
deliver-signal-step     = "deliver" , fillers , "signal" , fillers , text-operand , fillers , [ STRING ] ;
```

`compare screenshot` requires a name. `of <selector>` scopes it to one widget, and on `take screenshot` it
also saves the picture cropped to that widget (`<name>_cropped.png`). `against "<path>"` names the baseline
image, a `.png` path relative to the project folder (`.png` is added when there is no extension; an absolute
path, a path that leaves the project folder with `..`, and any other extension are errors). `within N percent`
is the share of the picture that must be unchanged, above 0 up to 100 (`within 95 percent` allows 5 percent of
the pixels to differ); without it the `visual.threshold` of `probe.yaml` applies. The clauses come in this order
and end the line. `deliver signal` defaults its value to `"true"`.

```probe
test "screenshots and diagnostics"
  take screenshot "checkout_page"
  take screenshot called "named"
  take screenshot
  compare screenshot "baseline"
  compare screenshot "price_tag" of "Price Label"
  compare screenshot called "hero"
  take screenshot "price_crop" of "Price Label"
  compare screenshot "hero" against "baselines/hero.png"
  compare screenshot "hero" within 95 percent
  compare screenshot "price_tag" of "Price Label" against "baselines/price.png" within 99 percent
  dump tree
  dump the widget tree
  save logs
  save device logs
```

```probe
test "variables and signals"
  store "Alice" as username
  type "<username>" into "Name"
  deliver signal "payment_ready"
  deliver signal "payment_ready" "true"
```

### Biometrics

```ebnf
biometric-step        = "biometric" , fillers , [ "no" ] , fillers , [ "match" ] ;
enroll-biometric-step = "enroll" , fillers , [ "biometric" ] ;
```

```probe
test "biometrics"
  enroll biometric
  biometric match
  biometric no match
```

### HTTP calls

```ebnf
http-call-step   = "call" , fillers , [ call-method ] , fillers , [ STRING ] ,
                   { fillers , ( "with" | "and" ) , fillers , call-part } ;      (* method default: GET *)
call-method      = "get" | "post" | "put" | "delete" | "patch" | "head" | "options" ;
call-part        = [ "body" ] , fillers , STRING                                 (* the request body; one per call *)
                 | "header" , fillers , STRING                                   (* "Name: value" *)
                 | "field" , fillers , STRING , fillers , STRING                 (* multipart: name, text *)
                 | "file" , fillers , STRING , fillers , STRING                  (* multipart: name, path of a file *)
                 | "store" , fillers , "json" , fillers , STRING , fillers , "as" , fillers , ( WORD | STRING ) ;
```

Calls run on the CLI, not on the device. The response is available as `"<response.status>"` and
`"<response.body>"`. Any `<variable>` in the url, a header, a body, a field, a file path or a JSON path is expanded
when the step runs (a value read from a page is refused, as for every step that sends text out of the UI).

- `with header "Name: value"` adds a request header; repeat it (`and header "..."`) for more. The text before the first
  colon is the name. `Host` sets the host the server sees. A body gets `Content-Type: application/json` unless a
  `Content-Type` header says otherwise.
- `with field "name" "text"` and `with file "name" "path"` build a `multipart/form-data` body, in the order written. A file
  is sent under its own file name with a content type taken from its extension (`application/octet-stream` when unknown).
  A call sends a body or form parts, not both (a parse error), and a `Content-Type` header cannot be combined with form parts
  (the type carries the boundary), so that fails when the step runs.
- `and store json "path" as name` keeps the value at a dotted JSON path of the response body (`data.id`, `items[0].id`, the
  same paths as [`store response`](#backend-responses)) in a variable, usable as `<name>` afterwards. A path that is not in
  the body fails the step. The status is not checked for you: `see "<response.status>"` (or `assert "<response.status>" equals "201"`)
  does that.
- A word after `with` or `and` that is none of the above is a parse error, so a header can never be dropped silently.

```probe
test "http calls"
  call GET "https://api.example.com/health"
  call POST "https://api.example.com/seed" with body "{\"env\":\"test\"}"
  call PUT "https://api.example.com/users/1" with body "{\"name\":\"updated\"}"
  call PATCH "https://api.example.com/users/1" with header "Authorization: Bearer <token>" and body "{\"name\":\"new\"}"
  call DELETE "https://api.example.com/sessions"
  call POST "https://api.example.com/login" with body "{\"user\":\"a\"}" and store json "data.token" as token
  call POST "https://api.example.com/avatar" with header "X-Token: <token>" and field "caption" "me" and file "avatar" "fixtures/me.png"
  see "<response.status>"
```

## 4. Block statements

A block statement is a header line followed by an indented block (`body`).

### Conditionals

```ebnf
if-step = "if" , fillers , ( text-operand , fillers , [ "appears" ]
                          | STRING , fillers , value-check                       (* FP-251: compares text the script holds, as assert does *)
                          | "response" , response-ref , response-check
                          | "platform" , fillers , ( "android" | "ios" | string ) ) , NEWLINE , body ,
          [ ( "otherwise" | "else" ) , NEWLINE , body ] ;
```

The condition is a text (or `#id`) that may be on screen, or the newest recorded backend response matching a
[response reference](#backend-responses) (`if response "/api/me" json "data.plan" equals "pro"`; false when there is none), a comparison of text the script holds
(`if "<count>" equals "3"`, with the checks of [`assert`](#ai-assisted-steps): `equals`, `does not equal`, `contains`, `does not contain`, `is empty`, `is not empty`; both sides expand `<variable>` placeholders when the line runs, and nothing on the screen is read), or the platform of the connected device (`if platform is android` / `if platform is ios`; the value is
`android` or `ios`, bare or quoted; any other value is a parse error, and a run with no connected device fails the step instead of picking a branch).
`otherwise` / `else` must follow the `if`
body directly, at the same indentation as the `if`.

```probe
test "conditionals"
  if "Accept Cookies" appears
    tap "Accept Cookies"
  if "Welcome Back" appears
    tap "Continue"
  otherwise
    tap "Sign In"
  if platform is ios
    tap "Allow"
  otherwise
    tap "While using the app"
  store text of #count as n
  if "<n>" equals "3"
    tap "Done"
  if #promo_banner appears
    tap "Close"
  else
    log "no promo"
  if "Outer" appears
    if "Inner" appears
      tap "Inner"
```

### Loops and retries

```ebnf
repeat-step = "repeat" , [ INT ] , fillers , [ "times" ] , NEWLINE , body            (* count default: 1 *)
            | "repeat" , ( "while" | "until" ) , fillers , ( ( STRING | ID ) , fillers , [ "appears" ]
                                                         | STRING , fillers , value-check ) ,   (* FP-251: value-check as in assert and if *)
              [ "up" , "to" , INT , fillers , [ "times" ] ] , NEWLINE , body ;      (* bound default: 10, at least 1 *)
retry-step  = "retry" , [ INT ] , fillers , [ "times" ] , NEWLINE , body ;    (* attempts default: 1 *)
```

`repeat` always runs every iteration. `repeat while "X" appears` checks the text (or `#id`) before each
iteration and stops when it is gone; `repeat until "X" appears` stops as soon as it shows. Both run at most
`up to N times` (10 when not written), so a test cannot hang: `until` then fails when the text is still not
there, `while` just ends at the bound. Both loops also take a comparison of text the script holds instead of a screen text
(`repeat until "<n>" equals "3" up to 8 times`): the condition expands its `<variable>` placeholders again before every
iteration, so a body that ends with `store text of #count as n` is read back by the next check; `until` then fails with the
condition as written when it still does not hold at the bound. A dropped connection ends neither loop quietly. `retry` re-runs the whole block on failure, up to N attempts, and
stops at the first success.

```probe
test "loops and retries"
  repeat 3 times
    swipe left
    wait 1 second
  repeat 2
    tap "Next"
  retry 3 times
    tap "Submit"
    see "Success"
  retry
    tap "Refresh"
  repeat while "Load more" appears up to 5 times
    tap "Load more"
  repeat until "Done" appears
    swipe up
  repeat until "<n>" equals "3" up to 8 times
    tap "Add"
    store text of #count as n
```

### Dart escape hatch

```ebnf
dart-step = "run" , fillers , [ "dart" ] , [ COLON ] , NEWLINE ,
            [ INDENT , { dart-line | NEWLINE } , DEDENT ] ;
dart-line = { ? any token except NEWLINE and DEDENT ? } , NEWLINE ;
```

The block must start with `run` (a bare `dart:` is not a statement). Each line is rebuilt from its tokens
joined by single spaces, so the lexer's [ignored characters](#lexemes) (`=`, `;`, `.`, braces, ...)
are not part of the captured code.

```probe
test "dart block"
  open the app
  run dart:
    print("hello")
  see "Dashboard"
```

### HTTP mocking

```ebnf
mock-step = "when" , { ? any token except get, post, put, delete, STRING, ID and NEWLINE ? } ,
            [ "get" | "post" | "put" | "delete" ] , [ STRING | WORD ] , NEWLINE ,
            [ INDENT , [ respond-clause ] , NEWLINE , DEDENT ] ;
respond-clause = "respond" , fillers , [ "with" ] , [ INT | "network" , fillers , [ "failure" ] ] , fillers ,
                 [ "and" ] , [ "body" ] , [ STRING ] , [ "after" , INT , [ "seconds" | "second" | "ms" ] ] ;
```

The words between `when` and the method (`the app calls`) are ignored. The method (`get`, `post`, `put`,
`delete`, or the plain words `patch`, `head`, `options`) defaults to `GET`, the status to `200`. The indented body
is exactly one `respond` line. `after N seconds` delays the answer; `respond with network failure` drops the
connection instead of answering. The path is matched like a [response reference](#backend-responses). Mocks are
real: the app's `dart:io` HTTP client gets the status, body and delay (agent 0.22+), they last for one test and
are re-applied if the app restarts.

```probe
test "http mocking"
  when the app calls POST "/api/auth/login"
    respond with 503 and body "{ \"error\": \"Service Unavailable\" }"
  when the app calls GET "/api/users"
    respond with 200 and body "[]"
  when the app calls DELETE "/api/session"
    respond with 204
  when the app calls GET "/api/orders"
    respond with 200 and body "[]" after 3 seconds
  when the app calls patch "/api/profile"
    respond with network failure
  tap "Sign In"
```

### Time budget

`within` gives one step its own time budget: it becomes the step's timeout and the window in which a missing target is
retried (like `--implicit-wait` for that step only). It is a plain word recognised only at the end of a line.
Inside `within`, a state check (`see "Save" is enabled`, `is checked`, `is selected`, `is focused`, `is filled`, `is empty`,
`contains "x"`) whose target is on screen but not in the asked state yet is retried until the budget is spent, so
`see "Save" is enabled within 10 seconds` waits for the button to turn enabled. Without `within` a state check is
evaluated once.

```probe
test "time budgets"
  tap "Export" within 5 seconds
  wait until "Report ready" appears within 90 seconds
  wait for response "/api/export" status 200 within 120 seconds
  see "Done" within 500 ms
```

### Performance

```ebnf
start-measuring-step = "start" , "measuring" , [ STRING ] ;
stop-measuring-step  = "stop" , "measuring" ;
see-metric-step      = "see" , metric-phrase , number , [ unit ] ;
metric-phrase = "memory" , "below"                  (* peak memory of the app, MB *)
              | "memory" , "growth" , "below"       (* memory at the end minus at the start, MB *)
              | "cpu" , "below"                     (* average CPU, percent of one core *)
              | "cpu" , "peak" , "below"            (* busiest second *)
              | "slow" , "frames" , "below"         (* percent of frames over 16.7 ms *)
              | "frame" , "time" , "below"          (* 95th percentile frame time, ms *)
              | "slowest" , "frame" , "below"       (* slowest frame, ms *)
              | "data" , "transferred" , "below" ;  (* request + response bytes, KB *)
unit = "MB" | "KB" | "GB" | "ms" | "percent" | "%" ;
```

`start measuring` opens a window that records, until `stop measuring`, the CPU of the app (read by the CLI from the device),
its memory and frame timings (read by the agent) and the HTTP traffic. A `see ...` metric step checks the window that is open
(the numbers so far) or else the last one that was closed. All limits are upper bounds. `start`, `stop`, `measuring`, `growth`,
`peak`, `slow`, `frames`, `slowest`, `transferred` and the other words are plain words recognised only in these positions.

```probe
test "checkout stays light"
  open the app
  start measuring "checkout"
  tap "Pay"
  wait for response POST "/api/pay" status 200 within 10 seconds
  stop measuring
  see memory below 300 MB
  see memory growth below 20 MB
  see cpu below 60 percent
  see slow frames below 5 percent
  see data transferred below 500 KB
  see response POST "/api/pay" below 2000 ms
```

### Backend responses

The agent records the app's `dart:io` HTTP traffic (the `http` package, dio's default adapter and most Dart clients; not
WebViews, `dart:html` or native SDK calls) so a test can react to what the backend returned.

```ebnf
response-ref   = [ http-method ] , fillers , STRING ;       (* GET "/api/orders", "/api/me", "/api/orders/*" *)
http-method    = "get" | "post" | "put" | "delete" | "patch" | "head" | "options" ;
response-check = "status" , INT
               | "below" , number , [ "ms" | "milliseconds" | "s" | "seconds" ]       (* the response took less *)
               | "contains" , STRING
               | "json" , STRING , ( "equals" , ( STRING | number ) | "exists" )
               | "json" , STRING , fillers , [ "not" , fillers ] , json-type           (* the value at the path is / is not of that JSON type *)
               | "matches" , "contract" ;                                              (* status, content type and body against contracts.openapi *)
json-type      = "number" | "string" | "boolean" | "array" | "object" | "null" ;

wait-response-step  = "wait" , fillers , "response" , response-ref , [ "status" , INT ] , [ optional-mod ] ;
see-response-step   = "see" , fillers , "response" , response-ref , response-check , [ optional-mod ] ;
store-response-step = "store" , fillers , "response" , response-ref , "json" , STRING , fillers , "as" ,
                      fillers , ( WORD | STRING ) ;
see-requests-step   = "see" , ( "exactly" , INT | "no" ) , fillers , ( "request" | "requests" ) , response-ref ;
clear-requests-step = "clear" , "recorded" , ( "request" | "requests" ) ;
```

The `STRING` of a reference is a path with `*` wildcards that must match the whole path (`"/api/orders"` does not match
`/api/orders/42`; use `"/api/orders/*"`), or a full URL when it contains `://`; the query is ignored unless the pattern
contains `?`. The method is optional. `response`, `request`, `requests`, `status`, `json`, `equals`, `exists`, `recorded` and
`no`, `matches`, `contract`, `not` and the six JSON type names are plain words recognised only in these positions.

`see response <ref> json "path" is <type>` checks the JSON type of the value at the path (`is` and `a`/`an` are fillers, so `is an array`
reads naturally): `number` (integers and decimals), `string` (also `""`), `boolean`, `array`, `object` or `null` (the key is present with
the value `null`). `is not <type>` negates it, so `json "data.plan" is not null` holds for any present, non-null value. A path that does not
exist, or a body that is not JSON, fails both forms as "no such path": a missing key is neither null nor not-null. The type must be a bare word;
a quoted type or any other word is a parse error. `if response <ref> json "path" is <type>` is false in the same cases.

`see response <ref> matches contract` checks the newest matching exchange against the OpenAPI 3.x file(s) named by `contracts.openapi`
in `probe.yaml` (the same check as [`probe lint --contract`](/tools/cli-reference/#checking-mocks-against-an-openapi-contract), applied to
what the app really sent and received): the operation (method and path template), that the status and content type are declared and that
a JSON body matches the response schema. It fails when the response disagrees with the contract, and it fails as **not checked** when
it cannot decide: no `contracts.openapi`, a url the contract does not declare, a request that failed with no response, or a body the
agent cut at 64 KiB (the status and content type are still checked first). `if response <ref> matches contract` is false in those cases too.

`wait for response` waits for a matching exchange that no earlier `wait for response` has taken (so
`tap` then `wait for response` works even when the answer came quickly); `see response`, `store response` and
`if response` look at the newest matching exchange. A JSON path is dotted with optional `[n]` indexes
(`data.plan`, `items[0].id`); `equals` compares the value as text (`42`, `true`, `null`). `store response` puts the value in a
variable usable as `<name>` afterwards. The log and the [mocks](#http-mocking) start empty in every test.

```probe
test "premium users see the premium badge"
  open the app
  wait for response GET "/api/me" status 200
  store response "/api/me" json "data.plan" as plan
  see exactly 1 request GET "/api/me"
  see response GET "/api/orders" json "items" is array
  see response "/api/me" json "data.plan" is not null
  see response GET "/api/orders" matches contract    # needs contracts.openapi in probe.yaml
  if response "/api/me" json "data.plan" equals "pro"
    see "Premium"
  otherwise
    see "Upgrade"
  clear recorded requests
```

### GPS routes

```ebnf
travel-step   = "travel" , fillers , NEWLINE , [ INDENT , { waypoint-line | NEWLINE } , DEDENT ] ,
                [ "over" , [ number ] , fillers , [ "seconds" | "second" ] , NEWLINE ] ;
waypoint-line = coordinate , NEWLINE ;
```

The optional `over N seconds` line is a **sibling** of `travel to`, at the same indentation, not part
of the waypoint block.

```probe
test "gps route"
  travel to
    37.7749, -122.4194
    37.7849, -122.4094
    37.7949, -122.3994
  over 10 seconds
  see "Arrived"
```

## 5. Recipe calls

```ebnf
recipe-call-step = call-token , { call-token } ;
call-token       = STRING | INT | named-argument | ? any other token except NEWLINE and DEDENT ? ;
named-argument   = ARG-NAME , "=" , ( STRING | NUMBER ) ;   (* FP-260: no space before or after the "=" *)
ARG-NAME         = ( LETTER | "_" ) , { LETTER | DIGIT | "_" } ;   (* ASCII letters; the word directly before an "=" that is directly followed by a quote or a digit *)
```

Any line that is not one of the statements above is a recipe call. The parser records the words
lower-cased and joined by spaces; every quoted string becomes the placeholder `<arg>` in the name and an
argument in order. A bare number is kept both ways: as part of the name (`step 2 of onboarding`) and as
an argument (`increment counter "Likes" 3`); the runtime tries the name first.

A `named-argument` (`NAME="text"` or `NAME=3`, written without spaces around the `=`) is not part of the
name and not a positional argument: the parser keeps it apart, in the order written, and a name given twice in
one call is an error. The call `sign in as with email="a@b.co" password="pw"` has the plain name
`sign in as with`, which the runtime reads as `sign in as` (the filler words `with`, `and`, `the` and `then` are
dropped when a name is looked up). A line where an `=` has a space next to it is read as before, the `=` being
skipped.

```probe
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"

recipe "dismiss onboarding"
  tap "Skip"

recipe "increment counter" (label, amount)
  tap "<label>"
  log "<amount>"

recipe "step 2 of onboarding"
  tap "Next"

recipe "clear search"
  clear "Search"

recipe "open most recent post"
  tap 1st "Post"

test "recipe call forms"
  dismiss onboarding
  sign in as "a@b.co" with "pw"
  sign in as "a@b.co" and "pw"
  increment counter "Likes" 3
  step 2 of onboarding
  clear search
  open most recent post
  the dismiss onboarding
  sign in as with email="a@b.co" password="pw"
  sign in as "a@b.co" with password="pw"
```

## 6. Lexical conventions in practice

```probe
# A comment line: ignored, may start with anything, even a letter
test "comments and strings"   # inline comment: "#" followed by a space
  tap "Submit"               # trailing comment
  tap #submit_button         # "#id" (a letter after #) is a selector, not a comment
  type "line one\nline two" into "Notes"
  type "tab\there" into "Notes"
  type "say \"hi\"" into "Notes"
  tap "has # hash inside a string"
  wait 1.5 seconds
  tap 3rd "Item"
```

```probe
test "case-insensitive keywords"
  TAP "Login"
  Wait Until "Dashboard" Appears
  Don't See "Error"
  See Exactly 2 "Item"
```

```probe
test "tabs count as four spaces"
	tap "Tab indented"
	if "Dialog" appears
		tap "OK"
```

```probe
recipe "looking-for item"
  tap "Search"

test "hyphens and apostrophes in words"
  looking-for item
  don't see "Error"
```

## 7. Placeholders and variables

Variables are written inside strings as `"<name>"`; the parser never looks inside a string, the runtime
substitutes them when the step runs.

```ebnf
placeholder      = "<" , placeholder-name , ">" ;     (* only inside the content of a STRING *)
placeholder-name = variable | "clipboard" | "response.status" | "response.body" | random ;
variable         = identifier ;                       (* recipe parameter, example column, store target, read-into target *)
random           = "random.email" | "random.name" | "random.phone" | "random.uuid"
                 | "random.number" , [ "(" , INT , "," , INT , ")" ]
                 | "random.text" , [ "(" , INT , ")" ] ;
```

| Source of a variable | How it is bound |
|---|---|
| recipe parameter | by position from the quoted arguments of the call, or by name (`NAME="value"`); read in the caller's scope when the call starts, and put back to what it was when the recipe ends |
| named argument of a call that is no parameter | a variable `"<NAME>"` and the environment value `${NAME}` for the length of the call (and the recipes it calls) |
| `with examples` column | one value per row, by column header |
| `store "v" as name`, `read ... into name` | assigned when the step runs |
| `paste from clipboard`, `copy text of ... to clipboard` | `"<clipboard>"` |
| `call ...` | `"<response.status>"`, `"<response.body>"` |
| `"<random.*>"` | generated fresh each time the string is resolved |

An unquoted `<name>` is a lexical error, because it would otherwise be typed or matched as literal text.

```probe
recipe "fill profile" (name, city)
  type "<name>" into "Name"
  type "<city>" into "City"

test "placeholders"
  fill profile "Alice" with "Lisbon"
  type "<random.email>" into "Email"
  type "<random.name>" into "Full Name"
  type "<random.phone>" into "Phone"
  type "<random.uuid>" into "Reference"
  type "<random.number(1,100)>" into "Age"
  type "<random.text(8)>" into "Code"
  store "Alice" as username
  see "<username>"
```

Filler words around operands are skipped:

```probe
test "filler words"
  the tap "Login"
  tap the "Login"
  type "x" into the "Email" field
  see the "Welcome" button
  scroll down on the "Feed"
  wait for the page to load
```

## 8. Semantic notes that EBNF cannot express

**Environment variables.** At run time `${NAME}` and `${NAME:-default}` inside any quoted text (a `STRING`, including
selectors) are replaced by the value of `NAME`; the step line prints the template and the value is scrubbed from
errors. The parser does not see this: a `${...}` is ordinary string content to the grammar. The text the runtime reads
inside a `STRING` is (an `ID` may hold one too, `#card_${N}` or `#${ROW_ID}`, and a `#` followed by `${` starts an `ID`, not a comment; an id has no space, quote or `{` inside the braces):

```ebnf
env-reference = "${" , env-name , [ ":-" , env-default ] , "}" ;   (* inside the content of a STRING, and in an ID (#card_${N}, FP-241) *)
env-name      = ( letter | "_" ) , { letter | digit | "_" } ;
env-default   = { any character except "}" } ;                    (* may be empty *)
```

`${NAME:-default}` takes the default when `NAME` is unset or empty (the shell's meaning); a default holds no `}`
and no `"`. `NAME` is looked up in this order, the first that has it winning: `probe test -e NAME=VALUE` (repeatable),
the process environment, the `environment:` block of probe.yaml, then the built-ins `PROBE_DEVICE_ID` (the serial or
UDID of the device the test runs on), `PROBE_SHARD_INDEX` (`N` of `--shard N/M`, or the device's number 1..N of `--shard-split N` / `--shard-all N`) and `PROBE_SHARD_COUNT` (`M`, or `N`; both unset when the run is not sharded). The same names are visible in
every recipe a test calls with `use`. An unset `${NAME}` without a default stays as written, with one warning.

```probe
test "sign in with a default"
  type "${TEST_USER:-guest@example.com}" into "Email"
  open link "${BASE_URL:-https://example.com}/login"
```

**Bare `type` and `clear` act on the focused field.** `type "x"` without `into`, and `clear` without a
selector, target the text field that has focus (an error when none has). Bare `type` inserts the text at the caret
(it replaces a selection), as the keyboard and Maestro's `inputText` do (FP-279), so `erase 3 characters` followed by
`type "XY"` leaves the rest of the text plus `XY`; `type "x" into #field` sets the whole text of that field. The
insertion needs an agent that reports `type_at_caret`; on an older agent the bare `type` replaces the whole text, and the CLI
warns each time (a field that was empty ends up the same).

**Loose text matching.** With `--match-loose` (or `defaults.match: loose`) text selectors compare after folding case,
accents and other diacritics, typographic apostrophes and dashes, full-width forms, invisible characters and whitespace
(the same folding on both sides; ids are never folded). It is a run setting, not syntax.

**Implicit wait.** With `--implicit-wait <d>` (or `defaults.implicit_wait`) a `tap`, `type`, `long press`, `double tap`,
`clear`, `drag` or plain `see` whose target is not on screen is retried for up to `<d>` before it fails. It is a run
setting, not syntax; steps with `if visible` / `optional`, `don't see` and the `wait` steps are never retried.

**Text selectors match substrings.** A `STRING` selector matches every widget whose text contains it
(`see "0 ml"` is satisfied by "250 ml"). `matching "<regex>"` then requires that at least one of the matched
widgets has text matching the regular expression, so `see "0 ml" matching "^0 ml$"` is the exact form.

**Statement boundaries.** A statement ends at the end of its line. A built-in step consumes only what its
production names; any tokens left on the line are parsed as a **separate** statement, which is usually a
recipe call that fails at run time with "unknown recipe call". This is how `tap the "Login" button`
(trailing `button`), `wait 1 minute` (trailing `minute`) and `wait until "x" is gone` (trailing `gone`)
go wrong. Lines never continue onto the next line.

**Ordered choice and lookahead.** The grammar is ambiguous as written; the parser resolves it by the
dispatch order above, by peeking at the rest of the line (system dialogs, `open`, `clear`), and by the
lexer's compound-keyword lookahead (`before all tests` is one token, `before all` another).

**Case.** Keywords and contextual words (`native`, `dismiss`, `system`, `dialog`, `devices`, `any`, `or`,
`match`) match case-insensitively. The words `visible`, `present`, `ai`, `no`, `visual` and `defects`
must be lower case. A recipe call is lower-cased and compared with the recipe's name in lower case, so
`recipe "Sign In"` is called as `Sign In` or `sign in`; a name that matches as written is taken first.

**Filler stripping.** At parse time fillers are skipped only where the grammar says `fillers`, and at the
start of every statement. Inside a recipe call they are kept as words. At run time the recipe lookup
additionally ignores the words `and`, `with`, `the`, `then` and the `<arg>` markers, in both the call and
the definition name, so `sign in as "a" with "b"` finds `recipe "sign in as"`. The other connecting words
(`into`, `to`, ...) are **not** ignored by the lookup.

**Recipe resolution.** Recipes come from the file itself and from `use`d files and the project's
`recipes_folder`. A call is resolved by exact name, then with `<arg>` and the words above stripped, then
with the same stripping applied to definition names; a call containing a bare number is tried with the
number as part of the name first and as an argument second. No match is a run-time error. Arguments are
bound to parameter names by position into a flat variable map; there is no per-recipe scope.

**Swipe direction.** The direction is optional: a bare `swipe` runs a down swipe. In its place the parser takes up, down, left or right (in any case), or else a quoted name or `#id` that starts the target, `over` that starts the distance, or the end of the line. Any other token there is a parse error that lists the four: a bare word (`swipe sideways`, `swipe Menu`), a number (`swipe 5`) or a keyword (`swipe tap`), and a word followed by a target too (`swipe sideways on "Menu"`). Before, those ran a down swipe and the token was read as the next step. An element name goes in quotes: `swipe up on "Menu"`. The EBNF's `direction` rule lists these four words, and the parser now enforces that in this place. A word after the direction is not checked: `swipe up sideways` still reads `sideways` as the next step, and a quoted `swipe "up"` is read as the up direction, not as an element named up.

**Swipe distance.** The range (a whole number from 1 to 100) and the line end of `over N percent` are checked by the parser, which the EBNF cannot express; anything else after `over` is a parse error. The agent travels the distance from the element the swipe starts on, or from the screen, and runs 50 percent when the step leaves it out. The swipe starts at the centre of that element or screen, so above 50 percent the finger ends outside it: 50 percent ends at the edge and 100 percent ends one half-size past it. The travelled distance has not been measured on a device yet.

**Swipe start.** `from N percent` (a whole number from 1 to 100) sets where a swipe starts, counted from the edge it starts at: the bottom for `swipe up`, the top for `swipe down`, the left for `swipe right` and the right for `swipe left`. It applies only to a swipe on a target written in quotes (`swipe right on "Menu" from 2 percent`): a bare swipe with `from`, or a name without quotes before it, is a parse error. The parser checks the range and that `from` comes before `over` and ends the line after `over N percent`, which the EBNF cannot express. Without it the swipe starts at the centre of the target, as before. An agent that does not report the `swipe_from` capability in its handshake refuses the step, so an older probe_agent never swipes from the centre by mistake. The start is computed in the target's own (local) coordinates, so a target under a scale transform starts at the wrong point: under a 2x scale, `from 50 percent` lands at x = 50 instead of 100. Rotated targets are untested, the same as for `over N percent`.

**Silent leniency.** The parser prefers to accept and default over reporting an error. These are accepted
without complaint and yield empty values: `use`, `recipe`, `test` or `composite` without a name; `if`
without a condition; a missing selector (`tap`); `store` without a name; `log` without a message; a
`with examples from` without a file name; a `recipe` parameter list that is never closed (it swallows the
rest of the file); unexpected tokens at file level and inside `composite` bodies;
Inconsistent indentation does not raise an error
either: an over-indented line becomes a recipe call named `<indent> ...` and a stray dedent can end a
block early.

**Hooks.** Hooks are file-scoped. `before all` and `after all` run once; `before each` / `after each`
run around every test; `on failure` runs after a failed test.

**Examples.** `with examples` repeats the preceding test once per row; `"<column>"` placeholders in the
body are replaced by that row's cells. Row width is not validated against the header.

**Platform notes.** Native UI steps (`tap native`, `type native`, `see native`) are Android only. The WebView steps (`in webview`) run on Android and on iOS (on iOS through the app's agent; run on a simulator, not yet on a physical iPhone).
Location, travel, media, biometric and permission steps apply to simulators and emulators.

## Where the docs and the parser disagree

These are behaviours of the parser at the time of writing, found by cross-checking the
[Syntax](/probescript/syntax/), [Dictionary](/probescript/dictionary/), [Recipes](/probescript/recipes/),
[Hooks](/probescript/hooks/) and [Data-driven](/probescript/data-driven/) pages against the source.
The grammar above follows the parser.

| Documented | What the parser does | Use instead |
|---|---|---|
| `type <email> into "Email"`, `see <expected>` (unquoted placeholders in Recipes and Data-driven pages) | lexical error: "unquoted placeholder" | `type "<email>" into "Email"` |
| a recipe named `log in as`, called as `log in as "u" with "p"` (earlier versions of the Recipes, Hooks and tutorial pages and of the `probe init` scaffold) | `log` is a keyword: parsed as `log` plus a call named `as <arg> with <arg>`; `probe lint` warns on the declaration | name recipes so the first word is not a keyword (`sign in as`) |
| `tap the "Login" button` "is equivalent to" `tap "Login"` (Dictionary, Filler Words) | trailing `button` / `field` is only consumed by `type`, `see` and `don't see`; after `tap` it becomes a stray recipe call | `tap "Login"` |
| `see 3 "Item"` (Syntax, Assertions) | no count is parsed; an empty assertion plus a recipe call `3 <arg>` | `see exactly 3 "Item"` |
| `tap <ElevatedButton>` (Syntax, Selectors table) | lexical error (unquoted `<`) | `tap ElevatedButton` |
| `dart:` on its own line (Syntax, Dart Escape Hatch) | not a statement; becomes junk recipe calls | `run dart:` |
| state suffixes "compose": `see "F" is enabled contains "y" matching "z"` (Dictionary) | one state check, then optional `matching`; the second state word starts a stray recipe call | `see "F" is enabled`, or `see "F" contains "y" matching "z"` |
| `wait until network is idle`, `wait for the app to be idle` (parser comments) | the first leaves a stray `idle` recipe call; the second is the page-load catch-all | `wait for network idle`, `wait for idle` |
| filler words list lacks `to` (Dictionary) | `to` is a filler (needed by `drag A to B`, `travel to`) | n/a |
| recipe args "matched using connecting words like and, with, or into" (Recipes) | the run-time lookup ignores `and`, `with`, `the`, `then` only | use `and` / `with` |
| `Press` and `Pinch` DSL steps (Annotations) | `press <key>` is a step for tab, escape, backspace, space, up, down, left and right on a line of its own (a recipe named exactly one of those keys is shadowed); other `press` lines are recipe calls; `pinch` is a reserved word with no statement | `go back` |
| a `Dart` block "executes arbitrary Dart" (Syntax) | code is re-assembled from tokens; characters such as `=`, `;`, `.` and braces never reach the agent | keep Dart snippets to token-safe code |
| `ordinal ... in "Container"` (Annotations: `Ordinal(2, 'Item', container: 'List')`) | the container is parsed but dropped | use a positional selector |
| `rotate landscape` / `rotate portrait` (Dictionary) | any word or string is accepted; unknown values are rejected at run time | `portrait`, `landscape`, `reverse-portrait`, `reverse-landscape`, `left`, `right` |

## Keyword reference

All reserved words are in the [`keyword`](#keywords) production; the compound forms are in
[`compound-keyword`](#compound-keywords). The words below are not reserved, but the parser gives them
a meaning in one position: `native`, `visible`, `present`, `ai`, `any`, `or`, `no`, `match`, `visual`,
`defects`, `devices`, `system`, `dialog`, `dismiss`, `sign`, `sandbox`, `tester`, `up`, `down`.
