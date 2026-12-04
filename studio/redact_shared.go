package main

import (
	"github.com/alphawavesystems/flutter-probe/internal/netredact"
)

// The text helpers Studio shares with the request monitor live in internal/netredact, with the redactor they belong to: one rule for
// the hidden characters, the credential shapes and the home folder, whoever reads the text. These are the names the rest of the package
// uses for them.

// redactedMark replaces what must not leave the machine.
const redactedMark = netredact.Mark

const (
	explainTailRun = netredact.TailRun // the longest token-like run at the bound that is dropped with it
	explainTailCut = netredact.TailCut // and the characters dropped after it
)

func hiddenRune(r rune) bool { return netredact.HiddenRune(r) }
func withoutInvisible(s string, keepLines bool) string {
	return netredact.WithoutInvisible(s, keepLines)
}
func capRunes(s string, max int) string     { return netredact.CapRunes(s, max) }
func boundRunes(s string, limit int) string { return netredact.BoundRunes(s, limit) }
func scrubPersonal(s string) string         { return netredact.ScrubPersonal(s) }
func scrubPersonalText(s string) string     { return netredact.ScrubPersonalText(s) }
func redactCredentials(s string) string     { return netredact.RedactCredentials(s) }
func scrubOwnHome(s string) string          { return netredact.ScrubOwnHome(s) }
