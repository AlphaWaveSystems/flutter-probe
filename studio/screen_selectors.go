package main

import (
	"context"
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// ScreenSelectors is what the editor offers after `tap`, `see` and the like (FP-270): the texts and the keys that are on the connected app's
// screen right now, as the agent's visible summary lists them. The frontend turns a key into `#key` and a text into a quoted string; nothing
// here is a statement.
type ScreenSelectors struct {
	Texts []string `json:"texts"`
	Keys  []string `json:"keys"`
	// Partial is true when the list is not the whole screen: an item was left out (too long, a control character, a masked secret), or the agent
	// capped a list. An older agent that does not say what it left out is partial too.
	Partial bool `json:"partial"`
}

// The bounds of what one answer offers. An item longer than maxSelectorRunes is not a useful selector (and a page of text is not a label).
const (
	maxSelectorItems = 200
	maxSelectorRunes = 80
	screenSelectorTO = 3 * time.Second
)

type visibleSummarizer interface {
	VisibleSummary(ctx context.Context) (probelink.VisibleSummaryResult, error)
}

// GetScreenSelectors lists the texts and keys on the connected app's screen. It fails when no device is connected or the agent cannot report its
// screen (an older agent): the editor then offers its keywords only.
func (a *App) GetScreenSelectors() (ScreenSelectors, error) {
	client, err := a.activeClient()
	if err != nil {
		return ScreenSelectors{}, err
	}
	vs, ok := client.(visibleSummarizer)
	if !ok {
		return ScreenSelectors{}, fmt.Errorf("this agent connection cannot list what is on screen")
	}
	ctx, cancel := context.WithTimeout(a.ctx, screenSelectorTO)
	defer cancel()
	res, err := vs.VisibleSummary(ctx)
	if err != nil {
		return ScreenSelectors{}, fmt.Errorf("the screen could not be read: %w", err)
	}
	return screenSelectorsFrom(res), nil
}

// screenSelectorsFrom keeps the items that are safe and useful as a selector, each once, in the agent's order. Texts also include the visible
// text fields the summary lists apart from its texts. A key is kept only when the ProbeScript lexer reads it after `#` (letters, digits, _).
func screenSelectorsFrom(res probelink.VisibleSummaryResult) ScreenSelectors {
	out := ScreenSelectors{Texts: []string{}, Keys: []string{}}
	texts := append([]string(nil), res.Texts...)
	partial := res.Detail == nil
	if d := res.Detail; d != nil {
		texts = append(texts, d.EditableTexts...)
		texts = append(texts, d.RichTexts...)
		partial = partial || d.Truncated
	}
	var dropped bool
	out.Texts, dropped = pickSelectors(texts, selectorTextOK)
	partial = partial || dropped
	out.Keys, dropped = pickSelectors(res.Keys, selectorKeyOK)
	partial = partial || dropped
	out.Partial = partial
	return out
}

func pickSelectors(in []string, ok func(string) bool) (kept []string, dropped bool) {
	kept = []string{}
	seen := map[string]bool{}
	for _, s := range in {
		if !ok(s) {
			dropped = true
			continue
		}
		if seen[s] {
			continue
		}
		if len(kept) >= maxSelectorItems {
			dropped = true
			continue
		}
		seen[s] = true
		kept = append(kept, s)
	}
	return kept, dropped
}

func selectorTextOK(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxSelectorRunes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	// A text the masking changed is not what is on screen: it would match nothing.
	if sysdialog.ScrubKnown(s) != s {
		return false
	}
	return true
}

func selectorKeyOK(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > maxSelectorRunes {
		return false
	}
	for i, r := range s {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}
