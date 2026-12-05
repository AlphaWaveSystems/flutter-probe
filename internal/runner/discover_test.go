package runner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

func writeProbeTree(t *testing.T, root string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test \"t\"\n  wait 1 seconds\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func relSlash(t *testing.T, root string, files []string) []string {
	t.Helper()
	var out []string
	for _, f := range files {
		r, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(r))
	}
	return out
}

func TestCollectFilesGlob(t *testing.T) {
	root := t.TempDir()
	writeProbeTree(t, root, "a.probe", "auth/login.probe", "auth/deep/mfa.probe", "wip/x.probe", "wip/keep.probe", "notes.txt")
	tests := []struct {
		name  string
		globs []string
		want  []string
	}{
		{"no globs: every file, recursively (as before)", nil, []string{"a.probe", "auth/deep/mfa.probe", "auth/login.probe", "wip/keep.probe", "wip/x.probe"}},
		{"star is the root only", []string{"*"}, []string{"a.probe"}},
		{"recursive folder", []string{"auth/**"}, []string{"auth/deep/mfa.probe", "auth/login.probe"}},
		{"include and exclude", []string{"**", "!wip/**"}, []string{"a.probe", "auth/deep/mfa.probe", "auth/login.probe"}},
		{"exclude one file", []string{"wip/*", "!wip/x.probe"}, []string{"wip/keep.probe"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CollectFilesGlob([]string{root}, tt.globs)
			if err != nil {
				t.Fatal(err)
			}
			if rel := relSlash(t, root, got); !reflect.DeepEqual(rel, tt.want) {
				t.Errorf("got %q, want %q", rel, tt.want)
			}
		})
	}
}

func TestCollectFilesGlobFileArgumentAlwaysRuns(t *testing.T) {
	root := t.TempDir()
	writeProbeTree(t, root, "a.probe", "wip/x.probe")
	file := filepath.Join(root, "wip", "x.probe")
	got, err := CollectFilesGlob([]string{file, root}, []string{"a.probe"})
	if err != nil {
		t.Fatal(err)
	}
	if rel := relSlash(t, root, got); !reflect.DeepEqual(rel, []string{"wip/x.probe", "a.probe"}) {
		t.Errorf("got %q", rel)
	}
}

func TestCollectFilesGlobRefusesOnlyNegations(t *testing.T) {
	root := t.TempDir()
	writeProbeTree(t, root, "a.probe")
	_, err := CollectFilesGlob([]string{root}, []string{"!a.probe"})
	if err == nil || !strings.Contains(err.Error(), "tests.include") || !strings.Contains(err.Error(), "does not start with an exclamation mark") {
		t.Errorf("err = %v", err)
	}
	if _, err := CollectFilesGlob([]string{filepath.Join(root, "missing")}, []string{"*"}); err == nil {
		t.Error("a missing path must fail")
	}
}

// Maestro's sequential-execution rules: the listed flows run first in the listed order, the other flows after them; five flows A-E with
// only A and B listed run A, B, then C, D, E.
func TestOrderFilesTruthTable(t *testing.T) {
	all := []string{"t/a.probe", "t/b.probe", "t/c.probe", "t/d.probe", "t/e.probe", "t/sub/c.probe"}
	tests := []struct {
		name      string
		order     []string
		want      []string
		ordered   int
		unmatched []string
	}{
		{"no order keeps the given order", nil, all, 0, nil},
		{"partial sequencing: A and B first, the rest after", []string{"b", "a"}, []string{"t/b.probe", "t/a.probe", "t/c.probe", "t/d.probe", "t/e.probe", "t/sub/c.probe"}, 2, nil},
		{"a name with .probe", []string{"e.probe"}, []string{"t/e.probe", "t/a.probe", "t/b.probe", "t/c.probe", "t/d.probe", "t/sub/c.probe"}, 1, nil},
		{"a path picks one of two files with the same name", []string{"sub/c"}, []string{"t/sub/c.probe", "t/a.probe", "t/b.probe", "t/c.probe", "t/d.probe", "t/e.probe"}, 1, nil},
		{"a name that two files share selects both, in their order", []string{"c"}, []string{"t/c.probe", "t/sub/c.probe", "t/a.probe", "t/b.probe", "t/d.probe", "t/e.probe"}, 2, nil},
		{"a file listed twice runs once, at its first place", []string{"d", "a", "d"}, []string{"t/d.probe", "t/a.probe", "t/b.probe", "t/c.probe", "t/e.probe", "t/sub/c.probe"}, 2, nil},
		{"a name no file matches is reported, the run goes on", []string{"zzz", "a"}, []string{"t/a.probe", "t/b.probe", "t/c.probe", "t/d.probe", "t/e.probe", "t/sub/c.probe"}, 1, []string{"zzz"}},
		{"a partial name is not a match", []string{"sub/"}, all, 0, []string{"sub/"}},
		{"a suffix of a file name is not a match", []string{"c.probe/"}, all, 0, []string{"c.probe/"}},
		{"blank names are ignored", []string{"", "  "}, all, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := OrderFiles(all, tt.order)
			if !reflect.DeepEqual(got.Files, tt.want) || got.Ordered != tt.ordered || !reflect.DeepEqual(got.Unmatched, tt.unmatched) {
				t.Errorf("OrderFiles(%q) = %+v\nwant files %q ordered %d unmatched %q", tt.order, got, tt.want, tt.ordered, tt.unmatched)
			}
		})
	}
}

// continue_on_failure: Maestro runs the next ordered flow after a failure by default (true) and cancels the rest of the sequence when it
// is false. The flows outside the order run either way. A dry run fails a test that calls a recipe nothing defines, which stands in for a
// failed test here.
func TestRunContinueOnFailureTruthTable(t *testing.T) {
	root := t.TempDir()
	good := func(name string) string {
		writeProbeTree(t, root, name+".probe")
		return filepath.Join(root, name+".probe")
	}
	bad := func(name string) string {
		p := filepath.Join(root, name+".probe")
		if err := os.WriteFile(p, []byte("test \""+name+"\"\n  flow login\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	signup, verify, profile, other := bad("signup"), good("verify"), good("profile"), good("other")
	files := []string{signup, verify, profile, other} // order: signup, verify, profile; other is outside it
	tests := []struct {
		name       string
		stop       bool
		ordered    int
		wantRan    []string
		wantSkiped []string
	}{
		{"continue (default): every ordered flow runs after a failure", false, 3, []string{"signup", "verify", "profile", "other"}, nil},
		{"stop: the rest of the order is skipped, the flow outside it runs", true, 3, []string{"signup", "other"}, []string{"verify", "profile"}},
		{"stop without an order changes nothing", true, 0, []string{"signup", "verify", "profile", "other"}, nil},
		{"stop: a failure in the last ordered flow skips nothing", true, 1, []string{"signup", "verify", "profile", "other"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New(&config.Config{}, &fakeAIClient{}, &DeviceContext{}, RunOptions{
				Files: files, DryRun: true, Timeout: time.Second, OrderedFiles: tt.ordered, StopOrderOnFailure: tt.stop,
			})
			results, err := r.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var ran, skipped []string
			for _, res := range results {
				name := strings.TrimSuffix(filepath.Base(res.File), ".probe")
				if res.Skipped {
					skipped = append(skipped, name)
					if res.Error == nil || !strings.Contains(res.Error.Error(), "continue_on_failure") {
						t.Errorf("a skipped result must say why: %v", res.Error)
					}
				} else {
					ran = append(ran, name)
				}
			}
			if !reflect.DeepEqual(ran, tt.wantRan) || !reflect.DeepEqual(skipped, tt.wantSkiped) {
				t.Errorf("ran %q skipped %q; want ran %q skipped %q", ran, skipped, tt.wantRan, tt.wantSkiped)
			}
		})
	}
}
