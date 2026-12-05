package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The environment editor of Settings (FP-270): the names and values of probe.yaml's environment: block, which a run reads as ${NAME} after
// -e and the shell's own environment (internal/runner EnvLayers). Studio shows them as written and changes one line per name.

// envNameRe is what a name may be: the same shape `probe test -e NAME=VALUE` and ${NAME} read.
var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// maxEnvValueRunes bounds one value the form writes. A value that is already in the file is shown whatever its size.
const maxEnvValueRunes = 4096

func copyEnvironment(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func envNamesSorted(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// environmentChanges is what the form changes in the environment: block, against the block it was loaded with. Names with a new or changed
// value go in set; names the person took out go in drop. Only a name that is being written is held to the rules, so a hand-written name
// that is outside them never blocks the save of another. A value is never put in an error message (it can be a credential).
func environmentChanges(form, base map[string]string) (set map[string]string, drop []string, err error) {
	set = map[string]string{}
	for name, value := range form {
		if old, ok := base[name]; ok && old == value {
			continue
		}
		if !envNameRe.MatchString(name) {
			return nil, nil, fmt.Errorf("environment variable name %q is not valid: use letters, digits and _, not starting with a digit", name)
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return nil, nil, fmt.Errorf("the value of %s must be on one line", name)
		}
		if len([]rune(value)) > maxEnvValueRunes {
			return nil, nil, fmt.Errorf("the value of %s is longer than %d characters", name, maxEnvValueRunes)
		}
		set[name] = value
	}
	for name := range base {
		if _, still := form[name]; !still {
			drop = append(drop, name)
		}
	}
	sort.Strings(drop)
	return set, drop, nil
}

// sameEnvEntry says whether probe.yaml still has, for name, what the form was loaded with (the same value, or the name absent from both).
func sameEnvEntry(disk, base map[string]string, name string) bool {
	d, dok := disk[name]
	b, bok := base[name]
	return dok == bok && d == b
}
