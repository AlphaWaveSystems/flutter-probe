package maestro

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/probe-convert/catalog"
)

// convertExample wraps a catalog Example in a flow and converts it.
func convertExample(t *testing.T, example string) (code string, warnings int) {
	t.Helper()
	res, err := New().Convert([]byte("appId: com.example.app\n---\n"+example+"\n"), "flow.yaml")
	if err != nil {
		t.Fatalf("convert %q: %v", example, err)
	}
	return res.ProbeCode, len(res.Warnings)
}

// TestConformanceCatalogMatchesConverter runs every Maestro catalog construct
// through the converter and checks the level the catalog claims against what
// the converter really produced. A Full construct must convert to its
// ProbeExample with no TODO line and no warning; a Partial one must say what it
// left out (a TODO comment or a warning). The numbers in
// website/src/content/docs/tools/probe-convert.md come from this table.
func TestConformanceCatalogMatchesConverter(t *testing.T) {
	for _, c := range catalog.Maestro().Constructs {
		t.Run(c.ID, func(t *testing.T) {
			code, warns := convertExample(t, c.Example)
			if strings.Contains(code, "map[") {
				t.Fatalf("output contains a Go map:\n%s", code)
			}
			hasTODO := strings.Contains(code, "TODO")
			switch c.Level {
			case catalog.Full:
				if hasTODO || warns > 0 {
					t.Errorf("catalog says Full but the converter reported %d warning(s) / TODO=%v:\n%s", warns, hasTODO, code)
				}
				for _, want := range strings.Split(c.ProbeExample, "\n") {
					if !hasLine(code, want) {
						t.Errorf("missing line %q in output:\n%s", strings.TrimSpace(want), code)
					}
				}
			case catalog.Partial:
				if !hasTODO && warns == 0 {
					t.Errorf("catalog says Partial but nothing marks what was left out:\n%s", code)
				}
			default:
				t.Errorf("level %s is not measured here", c.Level)
			}
		})
	}
}

func hasLine(code, want string) bool {
	want = strings.TrimSpace(want)
	for _, l := range strings.Split(code, "\n") {
		if strings.TrimSpace(l) == want {
			return true
		}
	}
	return false
}

// TestNeverEmitsGoMap feeds every selector shape the old converter could
// not express to each step that takes a selector, and fails when a Go map
// (printed as "map[...]") reaches the ProbeScript.
func TestNeverEmitsGoMap(t *testing.T) {
	selectors := map[string]string{
		"point":            "{point: \"50%,50%\"}",
		"point pixels":     "{point: \"120,300\"}",
		"point bad":        "{point: \"abc\"}",
		"point + text":     "{text: \"A\", point: \"50%,50%\"}",
		"containsChild":    "{containsChild: \"Hello\"}",
		"containsDesc":     "{containsDescendants: [{text: A}, {text: B}]}",
		"below only":       "{below: \"Y\"}",
		"id and index":     "{id: a, index: 2}",
		"text and state":   "{text: \"Save\", enabled: true}",
		"childOf":          "{text: \"X\", childOf: {id: card}}",
		"empty map":        "{}",
		"list":             "[a, b]",
		"number":           "5",
		"null":             "null",
		"regex text":       "\"Item.*\"",
		"nested repeat":    "{text: {nested: deep}}",
		"id non string":    "{id: 5}",
		"point out of box": "{point: \"150%,50%\"}",
	}
	steps := []string{"tapOn", "longPressOn", "doubleTapOn", "assertVisible", "assertNotVisible", "inputText"}
	for name, sel := range selectors {
		for _, step := range steps {
			t.Run(step+"/"+name, func(t *testing.T) {
				code, _ := convertExample(t, "- "+step+": "+sel)
				if strings.Contains(code, "map[") || strings.Contains(code, "[a b]") {
					t.Fatalf("Go value leaked into output:\n%s", code)
				}
			})
		}
	}
}

func TestPointAndDroppedKeys(t *testing.T) {
	tests := []struct {
		name, flow string
		want       []string
		warn       bool
	}{
		{"percent point", "- tapOn:\n    point: \"50%,50%\"", []string{"tap at 50%,50%"}, false},
		{"pixel point long press", "- longPressOn:\n    point: \"120,300\"", []string{"long press at 120,300"}, false},
		{"double tap point", "- doubleTapOn:\n    point: \"10%,90%\"", []string{"double tap at 10%,90%"}, false},
		{"mixed units", "- tapOn:\n    point: \"50%,300\"", []string{"# TODO: tapOn with a selector ProbeScript cannot express (point)"}, true},
		{"point past 100 percent", "- tapOn:\n    point: \"150%,50%\"", []string{"# TODO: tapOn with a selector ProbeScript cannot express (point)"}, true},
		{"contains child", "- tapOn:\n    containsChild: Hello", []string{"# TODO: tapOn with a selector ProbeScript cannot express (containsChild)"}, true},
		{"index dropped", "- tapOn:\n    id: a\n    index: 2", []string{"# TODO: tapOn selector key(s) index not converted", "tap on #a"}, true},
		{"state dropped", "- tapOn:\n    text: Save\n    enabled: true", []string{"# TODO: tapOn selector key(s) enabled not converted", `tap on "Save"`}, true},
		{"assert below dropped", "- assertVisible:\n    text: X\n    below: Y", []string{"# TODO: assertVisible selector key(s) below not converted", `see "X"`}, true},
		{"point assert has no point form", "- assertVisible:\n    point: \"50%,50%\"", []string{"# TODO: assertVisible with a selector ProbeScript cannot express (point)"}, true},
		{"stopApp kills", "- stopApp", []string{"kill the app"}, false},
		{"killApp map form", "- killApp: com.example.app", []string{"kill the app"}, false},
		{"killApp bare", "- killApp", []string{"kill the app"}, false},
		{"evalScript expression", "- evalScript: ${output.x = 1}", []string{"# TODO: evalScript uses Maestro expressions"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := New().Convert([]byte("---\n"+tt.flow+"\n"), "f.yaml")
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(res.ProbeCode, w) {
					t.Errorf("missing %q in:\n%s", w, res.ProbeCode)
				}
			}
			if (len(res.Warnings) > 0) != tt.warn {
				t.Errorf("warnings = %d, want warning=%v", len(res.Warnings), tt.warn)
			}
			if strings.Contains(res.ProbeCode, "map[") {
				t.Errorf("Go map in output:\n%s", res.ProbeCode)
			}
		})
	}
}
