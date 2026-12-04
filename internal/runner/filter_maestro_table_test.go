package runner

import (
	"slices"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// The truth table of the Maestro "test discovery and tags" page: flow A is tagged [dev, pull-request], flow B [dev].
// Comma = OR inside one flag, include then exclude between the two, an untagged test is only kept when nothing is included.
func TestTagFilterTruthTable(t *testing.T) {
	tests := []parser.TestDef{
		{Name: "A", Tags: []string{"dev", "pull-request"}},
		{Name: "B", Tags: []string{"dev"}},
	}
	cases := []struct {
		command string
		opts    RunOptions
		want    []string
	}{
		{"--include-tags=dev", RunOptions{Tags: []string{"dev"}}, []string{"A", "B"}},
		{"--include-tags=dev,pull-request", RunOptions{Tags: []string{"dev", "pull-request"}}, []string{"A", "B"}},
		{"--exclude-tags=pull-request", RunOptions{ExcludeTags: []string{"pull-request"}}, []string{"B"}},
		{"--include-tags=dev --exclude-tags=pull-request", RunOptions{Tags: []string{"dev"}, ExcludeTags: []string{"pull-request"}}, []string{"B"}},
		{"--exclude-tags=dev", RunOptions{ExcludeTags: []string{"dev"}}, nil},
		// beyond the page's table
		{"no filter", RunOptions{}, []string{"A", "B"}},
		{"--include-tags=pull-request", RunOptions{Tags: []string{"pull-request"}}, []string{"A"}},
		{"--include-tags=none", RunOptions{Tags: []string{"none"}}, nil},
		{"--include-tags=dev --exclude-tags=dev", RunOptions{Tags: []string{"dev"}, ExcludeTags: []string{"dev"}}, nil},
		{"--exclude-tags=none", RunOptions{ExcludeTags: []string{"none"}}, []string{"A", "B"}},
	}
	for _, c := range cases {
		t.Run(c.command, func(t *testing.T) {
			r := &Runner{opts: c.opts}
			var got []string
			for _, def := range r.filterTests(tests) {
				got = append(got, def.Name)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%s selected %v, want %v", c.command, got, c.want)
			}
		})
	}
}

func TestTagFilterUntaggedTest(t *testing.T) {
	tests := []parser.TestDef{{Name: "tagged", Tags: []string{"dev"}}, {Name: "plain"}}
	r := &Runner{opts: RunOptions{ExcludeTags: []string{"dev"}}}
	if got := r.filterTests(tests); len(got) != 1 || got[0].Name != "plain" {
		t.Errorf("exclude only keeps an untagged test, got %v", got)
	}
	r = &Runner{opts: RunOptions{Tags: []string{"dev"}}}
	if got := r.filterTests(tests); len(got) != 1 || got[0].Name != "tagged" {
		t.Errorf("an include drops an untagged test, got %v", got)
	}
}
