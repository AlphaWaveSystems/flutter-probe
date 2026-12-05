package flowglob

import (
	"errors"
	"testing"
)

// The truth table of Maestro's workspace configuration: `*` is the root folder only, `**` is recursive, a `!` pattern removes what the
// positive patterns selected, and a list of only `!` patterns is refused.
func TestMatchTruthTable(t *testing.T) {
	files := []string{
		"root.probe",
		"auth/login.probe",
		"auth/deep/mfa.probe",
		"tests/a.probe",
		"tests/sub/b.probe",
		"featureA/skip.probe",
		"featureA/keep.probe",
		"ignored.probe",
		"config_dir/x.probe",
	}
	tests := []struct {
		name  string
		globs []string
		want  []string
	}{
		{"star is the root folder only", []string{"*"}, []string{"root.probe", "ignored.probe"}},
		{"folder star is that folder only", []string{"auth/*"}, []string{"auth/login.probe"}},
		{"folder double star is recursive", []string{"tests/**"}, []string{"tests/a.probe", "tests/sub/b.probe"}},
		{"double star is everything", []string{"**"}, files},
		{"a list unites its patterns", []string{"*", "auth/*"}, []string{"root.probe", "auth/login.probe", "ignored.probe"}},
		{"a bare folder name is the files directly inside", []string{"auth"}, []string{"auth/login.probe"}},
		{"a file name", []string{"auth/login.probe"}, []string{"auth/login.probe"}},
		{"a leading ./ and a trailing / are ignored", []string{"./auth/"}, []string{"auth/login.probe"}},
		{"question mark is one character in a folder", []string{"tests/?.probe"}, []string{"tests/a.probe"}},
		{"star inside a name", []string{"auth/lo*.probe"}, []string{"auth/login.probe"}},
		{"exclude a single file", []string{"**", "!ignored.probe"}, without(files, "ignored.probe")},
		{"exclude a whole folder", []string{"**", "!config_dir/**"}, without(files, "config_dir/x.probe")},
		{"exclude one file of an included folder", []string{"**", "!featureA/skip.probe"}, without(files, "featureA/skip.probe")},
		{"an exclusion before the pattern it removes still removes", []string{"!tests/sub/**", "tests/**"}, []string{"tests/a.probe"}},
		{"an exclusion that matches nothing changes nothing", []string{"auth/*", "!nothing/**"}, []string{"auth/login.probe"}},
		{"a pattern that matches nothing selects nothing", []string{"missing/*"}, nil},
		{"blank entries are ignored", []string{"", "  ", "auth/*"}, []string{"auth/login.probe"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, err := Compile(tt.globs, ".probe")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range files {
				if set.Match(f) {
					got = append(got, f)
				}
			}
			if !equal(got, tt.want) {
				t.Errorf("globs %q selected\n got %q\nwant %q", tt.globs, got, tt.want)
			}
		})
	}
}

func TestCompileRefusesOnlyNegations(t *testing.T) {
	for _, globs := range [][]string{{"!a/**"}, {"!x", "!y"}} {
		if _, err := Compile(globs, ".probe"); !errors.Is(err, ErrNoPositive) {
			t.Errorf("Compile(%q) = %v, want ErrNoPositive", globs, err)
		}
	}
	for _, globs := range [][]string{nil, {}, {"", " "}} {
		set, err := Compile(globs, ".probe")
		if err != nil || !set.Empty() {
			t.Errorf("Compile(%q) = %v, %v; want an empty set", globs, set, err)
		}
	}
}

func without(all []string, drop ...string) []string {
	var out []string
	for _, a := range all {
		keep := true
		for _, d := range drop {
			if a == d {
				keep = false
			}
		}
		if keep {
			out = append(out, a)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
