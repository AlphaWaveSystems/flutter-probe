// Package srcmap reads the source map that flutter_probe_gen writes into a generated .probe file.
//
// The generator puts a comment above every block it writes (test, recipe, hook, composite test):
//
//	# Source: lib/screens/login.dart:12
//
// naming the Dart file and the 1-based line the block comes from. The file's first lines also carry a bare
// "# Source: lib/screens/login.dart" header; it has no line, so it is not a map entry. A hand-written .probe file has
// neither, and its map is empty.
package srcmap

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Loc is a place in a Dart source file.
type Loc struct {
	File string // the path the generator wrote, relative to the Dart package (lib/screens/login.dart)
	Line int    // 1-based
}

// String is the usual file:line form.
func (l Loc) String() string { return fmt.Sprintf("%s:%d", l.File, l.Line) }

// Map gives the Dart location of each block of one generated file.
type Map struct {
	byLine map[int]Loc
}

var marker = regexp.MustCompile(`^\s*#\s*Source:\s*(\S.*?):(\d+)\s*$`)

// Parse reads the markers of a generated file. A marker belongs to the first line after it that is neither blank nor a
// comment (the block header). A marker with nothing after it, or with a line below 1, is dropped.
func Parse(src string) Map {
	m := Map{}
	var pending *Loc
	for i, line := range strings.Split(src, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if mm := marker.FindStringSubmatch(line); mm != nil {
			n, err := strconv.Atoi(mm[2])
			if err == nil && n >= 1 {
				pending = &Loc{File: mm[1], Line: n}
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if pending != nil {
			if m.byLine == nil {
				m.byLine = map[int]Loc{}
			}
			m.byLine[i+1] = *pending
			pending = nil
		}
	}
	return m
}

// At returns the Dart location of the block whose header is on generated line (1-based), the Line a parsed test,
// recipe, hook or composite test carries.
func (m Map) At(line int) (Loc, bool) {
	l, ok := m.byLine[line]
	return l, ok
}

// Len is the number of blocks the map covers.
func (m Map) Len() int { return len(m.byLine) }

// Block is one entry of the map: the generated line a block header is on and the Dart place it comes from.
type Block struct {
	Line int // 1-based line of the block header in the generated file
	Loc  Loc
}

// Blocks lists every entry of the map in file order. It is what an editor needs to jump from a place in the generated file to its Dart source.
func (m Map) Blocks() []Block {
	out := make([]Block, 0, len(m.byLine))
	for line, loc := range m.byLine {
		out = append(out, Block{Line: line, Loc: loc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// Enclosing returns the entry of the block that holds generated line (1-based): the last header at or above it. A line above the first block has none.
func (m Map) Enclosing(line int) (Block, bool) {
	var best Block
	found := false
	for l, loc := range m.byLine {
		if l <= line && (!found || l > best.Line) {
			best = Block{Line: l, Loc: loc}
			found = true
		}
	}
	return best, found
}

// ParseRef splits a "lib/screens/login.dart:12" reference (Loc.String) back into its parts. It refuses a reference with no line, a line below 1, or
// an empty file.
func ParseRef(ref string) (Loc, bool) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 {
		return Loc{}, false
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil || n < 1 {
		return Loc{}, false
	}
	file := strings.TrimSpace(ref[:i])
	if file == "" {
		return Loc{}, false
	}
	return Loc{File: file, Line: n}, true
}
