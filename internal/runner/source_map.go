package runner

import (
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/srcmap"
)

// annotateSource sets SourceFile and SourceLine on the results of a generated file, from the "# Source: file:line"
// comments flutter_probe_gen writes above each block. The reports and the terminal then name the Dart line a failed
// test comes from. A file with no such comments (a hand-written test) is left as it is.
func annotateSource(results []TestResult, prog *parser.Program, src string) {
	if len(results) == 0 || prog == nil {
		return
	}
	m := srcmap.Parse(src)
	if m.Len() == 0 {
		return
	}
	lines := make(map[string]int, len(prog.Tests)+len(prog.CompositeTests))
	for _, t := range prog.Tests {
		if _, seen := lines[t.Name]; !seen {
			lines[t.Name] = t.Line
		}
	}
	for _, c := range prog.CompositeTests {
		if _, seen := lines[c.Name]; !seen {
			lines[c.Name] = c.Line
		}
	}
	for i := range results {
		line, ok := lines[results[i].DefName()]
		if !ok {
			continue
		}
		if loc, ok := m.At(line); ok {
			results[i].SourceFile, results[i].SourceLine = loc.File, loc.Line
		}
	}
}

// SourceRef is the Dart location of a generated test as "file:line", or "" when the test has none.
func (r TestResult) SourceRef() string {
	if r.SourceFile == "" || r.SourceLine < 1 {
		return ""
	}
	return srcmap.Loc{File: r.SourceFile, Line: r.SourceLine}.String()
}
