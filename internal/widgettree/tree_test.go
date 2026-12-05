package widgettree

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []*Node
	}{
		{"empty", "", nil},
		{"one root without a key", "MaterialApp(key=null)", []*Node{{Type: "MaterialApp"}}},
		{"nesting and keys", "Scaffold(key=null)\n  AppBar(key=null)\n    Text(key=null)\n  Column(key=[<'list'>])\n    Text(key=null)",
			[]*Node{{Type: "Scaffold", Children: []*Node{
				{Type: "AppBar", Children: []*Node{{Type: "Text"}}},
				{Type: "Column", Key: "[<'list'>]", Children: []*Node{{Type: "Text"}}},
			}}}},
		{"generic type and parenthesis in the key", "ValueListenableBuilder<int>(key=[<'a(b)'>])",
			[]*Node{{Type: "ValueListenableBuilder<int>", Key: "[<'a(b)'>]"}}},
		{"two roots and CRLF", "A(key=null)\r\nB(key=null)\r\n", []*Node{{Type: "A"}, {Type: "B"}}},
		{"compact form", "Scaffold\n  TextField key=[<'email'>]\n  Text", []*Node{{Type: "Scaffold", Children: []*Node{{Type: "TextField", Key: "[<'email'>]"}, {Type: "Text"}}}}},
		{"a line in no known shape is kept", "[truncated]", []*Node{{Type: "[truncated]"}}},
		{"a jump of two levels hangs under the previous widget", "A(key=null)\n      B(key=null)\n  C(key=null)",
			[]*Node{{Type: "A", Children: []*Node{{Type: "B"}, {Type: "C"}}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Parse(%q) = %s, want %s", tc.in, dump(got), dump(tc.want))
			}
		})
	}
}

func dump(n []*Node) string { b, _ := json.Marshal(n); return string(b) }

func TestJSONIsValidAndNeverNull(t *testing.T) {
	for _, in := range []string{"", "Scaffold(key=null)\n  Text(key=[<'t'>])"} {
		out, err := JSON(in)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Widgets []*Node `json:"widgets"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		if v.Widgets == nil {
			t.Errorf("widgets is null for %q:\n%s", in, out)
		}
	}
}

func TestJSONKeepsAngleBracketsReadable(t *testing.T) {
	out, err := JSON("TextField(key=[<'email'>])")
	if err != nil || !strings.Contains(out, `"key": "[<'email'>]"`) {
		t.Errorf("%v\n%s", err, out)
	}
}
