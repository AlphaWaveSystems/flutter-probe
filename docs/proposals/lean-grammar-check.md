# Design: check the ProbeScript grammar and dictionary with Lean 4

Status: proposal, target 0.32.0. No code yet. The open decisions below need the owner's answers before the work starts.

## The goal

Use the Lean 4 theorem prover to machine-check the parts of the ProbeScript grammar that tests over examples cannot check: the order in which the parser picks a statement, and the consistency of the keyword, compound-keyword and filler tables. The grammar page (`website/src/content/docs/probescript/grammar.md`) stays the normative source. The Lean model is generated from it, so the two cannot drift apart without the check failing.

## What is already checked

`internal/parser/grammar_test.go` already:

- parses every `probe` block on the grammar page;
- requires at least one example for every statement production;
- checks the keyword, compound-keyword and filler tables against `token.go` and `lexer.go`.

It does not check the statement order. The statement-dispatch table on the grammar page ("Statement dispatch") has 33 rows, and the page says "the first matching row wins". Some rows overlap: `tap` appears in the webview row and in the native-or-plain row; `wait` appears in the webview row, the plain row and the response row; `see` appears in four rows. Today the order is documented in prose and tested only through the examples.

## Why Lean

- A first-match function over the table can be checked for every overlap. Examples show that a line parses, not which rule won against the others.
- Lean checks proofs, and `decide` and `#eval` check finite data. Both run without a server, so they can run in CI.

## Scope for 0.32.0

**Phase 1: the tables.** Extract the keyword, compound-keyword and filler sets from the grammar page and check them in Lean against data generated from `token.go` and `lexer.go`. The generator runs in CI and the job fails if its output differs from the committed data file.

**Phase 2: the statement order.** Model the 33 dispatch rows as a first-match function over the token list of a line. The conditions in the table ("followed by `in webview`", "outside strings", "a line ending in `within N seconds`") become predicates over that list. Prove two things:

1. Totality: every token list matches at least one row. The catch-all row ("anything else") makes this hold; the proof shows it.
2. Overlaps: for each overlap listed in this proposal, the model's winner equals the winner the proposal documents.

**Phase 3: not in 0.32.0** unless Phase 2 finishes early. See "What it does not check".

## What it does not check

- That the Go dispatcher in `internal/parser` does what the table says. Lean checks the table, not the Go code. A bridge would feed each example line to the parser and compare the chosen production with the table row. That is a separate, smaller task and is a candidate for a later phase.
- The lexical rules in section 1 of the grammar page. They use informal `? ... ?` classes ("any Unicode letter") that need precise definitions before they can be modelled.
- Semantics beyond first-match. The model implements what the page says, not a general theory of ordered choice.
- The friendly dictionary page (`website/src/content/docs/probescript/dictionary.md`). It is prose, and `token.go` stays its authoritative source.

## Open decisions (owner)

1. **Location.** `formal/lean/` in this repository, which is public and would add a Lean toolchain and a CI job; or a separate project. Either way the model and the generator must not contain business or customer names.
2. **CI.** Is the Lean check required on pull requests, or only on pushes to `main`?
3. **Toolchain.** Which Lean release to pin, and how often to upgrade it. The proposal uses core Lean only, without Mathlib, to keep the build small.
4. **Scope.** Confirm Phases 1 and 2 for 0.32.0.

## Acceptance for 0.32.0

- `lake build` passes in CI on the pull request head.
- The generator runs in CI and the job fails if its output differs from the committed data.
- The Phase 2 proofs cover all 33 rows. Each overlap in this proposal is listed with its winner, and the model computes that winner.
- A negative test: a row added without a documented overlap fails the check.
- The grammar page says which parts are machine-checked and which are not.

## Risks

- **Toolchain churn.** A Lean upgrade can break proofs. Pinning limits the damage and makes upgrades deliberate.
- **Model versus parser.** The model can be right while the Go parser differs. The bridge described above is the answer, and it is outside 0.32.0 by default.
- **CI cost.** Installing Lean and building the project on every pull request adds time. Decision 2 sets how often it runs.
