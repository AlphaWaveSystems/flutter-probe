package runner

import "sync/atomic"

var looseMatching atomic.Bool

// SetLooseMatching turns loose text matching on for this process: text selectors then fold case,
// accents, typographic apostrophes/dashes, full-width forms and whitespace on both sides
// (`--match-loose`, `defaults.match: loose`). Ids (#key) are never folded.
func SetLooseMatching(on bool) { looseMatching.Store(on) }

// LooseMatching reports whether loose text matching is on.
func LooseMatching() bool { return looseMatching.Load() }

var wholeMatching atomic.Bool

// SetWholeMatching turns whole-text matching on for this process: a text selector without its own `exact` or `regex` then has to equal the text of the
// widget, not just be part of it (`--match-whole`, `defaults.match: whole`). Maestro's text selectors compare the whole text. It combines with loose
// matching, which folds both sides before the comparison. Ids (#key) and widget types are not text and are not affected.
func SetWholeMatching(on bool) { wholeMatching.Store(on) }

// WholeMatching reports whether whole-text matching is on for selectors that do not say how they match.
func WholeMatching() bool { return wholeMatching.Load() }
