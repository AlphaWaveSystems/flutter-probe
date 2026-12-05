package visual

import (
	"path/filepath"
	"testing"
)

func TestMaxDiff(t *testing.T) {
	c := &Comparator{Threshold: 0.5}
	for _, tc := range []struct {
		name string
		o    Options
		want float64
	}{
		{"default keeps the threshold", Options{}, 0.5},
		{"95 percent allows 5", Options{MatchPercent: 95}, 5},
		{"100 percent allows none", Options{MatchPercent: 100}, 0},
		{"99.5 percent", Options{MatchPercent: 99.5}, 0.5},
	} {
		if got := c.MaxDiff(tc.o); got < tc.want-1e-9 || got > tc.want+1e-9 {
			t.Errorf("%s: MaxDiff = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveBaseline(t *testing.T) {
	c := &Comparator{ProjectDir: "/proj"}
	good := []struct{ in, want string }{
		{"home.png", "/proj/home.png"},
		{"home", "/proj/home.png"},
		{"./home.png", "/proj/home.png"},
		{"refs/ios/home.PNG", "/proj/refs/ios/home.PNG"},
		{"a/../b.png", "/proj/b.png"},
	}
	for _, tc := range good {
		got, err := c.ResolveBaseline(tc.in)
		if err != nil || filepath.ToSlash(got) != tc.want {
			t.Errorf("ResolveBaseline(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []string{"", ".", "..", "../x.png", "a/../../x.png", "/abs.png", `\share\x.png`, "x.jpg", "x.txt"} {
		if got, err := c.ResolveBaseline(in); err == nil {
			t.Errorf("ResolveBaseline(%q) = %q, want an error", in, got)
		}
	}
	// no project folder: the working directory
	if got, err := (&Comparator{}).ResolveBaseline("a.png"); err != nil || got != "a.png" {
		t.Errorf("empty ProjectDir: %q, %v", got, err)
	}
}
