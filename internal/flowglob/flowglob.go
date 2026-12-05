// Package flowglob matches the test-file globs of a workspace: Maestro's `flows` list in config.yaml and probe.yaml's
// `tests.include`. A pattern is relative to the workspace folder; `*` and `?` stay inside one folder, `**` crosses
// folders, and a leading `!` removes the files an earlier pattern would have selected.
package flowglob

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
)

// Set is a compiled list of globs: the files it selects are those a positive pattern matches and no `!` pattern matches.
type Set struct {
	includes []*regexp.Regexp
	excludes []*regexp.Regexp
}

// ErrNoPositive is returned for a list that holds only `!` patterns (Maestro refuses it too): nothing would be selected.
var ErrNoPositive = errors.New("needs at least one glob that does not start with an exclamation mark")

// Compile builds a Set from globs. exts are the file extensions (".probe") that a pattern naming a folder, without a
// wildcard, selects the files of: "auth" is the files directly inside auth/. A list with no patterns at all compiles
// to a Set with Empty() true; a list with only `!` patterns is ErrNoPositive.
func Compile(globs []string, exts ...string) (*Set, error) {
	s := &Set{}
	for _, g := range globs {
		g = strings.TrimSpace(g)
		switch {
		case g == "":
		case strings.HasPrefix(g, "!"):
			s.excludes = append(s.excludes, Pattern(strings.TrimSpace(g[1:]), exts))
		default:
			s.includes = append(s.includes, Pattern(g, exts))
		}
	}
	if len(s.includes) == 0 && len(s.excludes) > 0 {
		return nil, ErrNoPositive
	}
	return s, nil
}

// Empty reports whether the Set holds no pattern, so the caller keeps its own default.
func (s *Set) Empty() bool { return len(s.includes) == 0 && len(s.excludes) == 0 }

// Match reports whether the file at rel (a path relative to the workspace folder) is selected.
func (s *Set) Match(rel string) bool {
	rel = filepath.ToSlash(rel)
	return matchAny(s.includes, rel) && !matchAny(s.excludes, rel)
}

func matchAny(res []*regexp.Regexp, rel string) bool {
	for _, re := range res {
		if re.MatchString(rel) {
			return true
		}
	}
	return false
}

// Pattern compiles one glob (without a leading !) to an anchored regular expression over slash-separated relative paths.
func Pattern(g string, exts []string) *regexp.Regexp {
	g = strings.TrimPrefix(filepath.ToSlash(g), "./")
	g = strings.TrimSuffix(g, "/")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(g); i++ {
		switch c := g[i]; c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				i++
				if i+1 < len(g) && g[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	// "dir" selects the files inside dir, "dir/*.ext" selects by pattern.
	if !strings.ContainsAny(g, "*?") && !hasExt(g, exts) {
		b.WriteString("/[^/]*")
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func hasExt(g string, exts []string) bool {
	for _, e := range exts {
		if strings.HasSuffix(g, e) {
			return true
		}
	}
	return false
}
