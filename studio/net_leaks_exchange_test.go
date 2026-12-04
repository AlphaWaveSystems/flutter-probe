package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// The exchange's error text can hold a URL with a query: the values are not shown, and the filter searches what is shown.
func TestLeakTableErrorText(t *testing.T) {
	e := probelink.HTTPEntry{Seq: 1, Method: "GET", URL: "https://h.example.test/p", Error: `Get "https://bob:` + netPlain + `@h.example.test/p?token=` + netPlain + `&id=7": dial tcp 10.0.0.5:443: connect: refused; password=` + netPlain + ` ` + netJWTHS256}
	r := netRow(e)
	mustNotContain(t, "error text", r.Error, netPlain, "eyJ", "bob")
	if !strings.Contains(r.Error, "id=[redacted]") || !strings.Contains(r.Error, "dial tcp") {
		t.Errorf("error = %q", r.Error)
	}
	if (NetFilter{Text: netPlain}).matches(r) || !(NetFilter{Text: "dial tcp"}).matches(r) {
		t.Error("the filter must search what is shown")
	}
}

// A filter text longer than the limit is cut by characters, not bytes.
func TestFilterTextIsCutByCharacters(t *testing.T) {
	needle := filterNeedle("  " + strings.Repeat("É€", 400) + "  ")
	if !utf8.ValidString(needle) || len([]rune(needle)) != netMaxFilter || needle != strings.ToLower(strings.Repeat("É€", netMaxFilter/2)) {
		t.Errorf("needle: %d characters, valid %v", len([]rune(needle)), utf8.ValidString(needle))
	}
	if filterNeedle("   ") != "" || filterNeedle("AbC") != "abc" {
		t.Error("filterNeedle trims and lower-cases")
	}
	// A row that holds the first 200 characters matches a text that runs on past them.
	row := NetRow{URL: strings.Repeat("é", netMaxFilter)}
	if !(NetFilter{Text: strings.Repeat("é", netMaxFilter+50)}).matches(row) {
		t.Error("a long filter text does not match after being cut")
	}
}
