package device

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// These tests RUN findFunction, in node, against a small stand-in for a page (probe_agent/test/webview_fake_dom.js, the same file the agent's Dart test uses),
// because what the function does with a password field is a matter of what it returns, which reading its source does not show. They are skipped where node
// is not installed.

type fakeEl struct {
	Tag      string            `json:"tag,omitempty"`
	Type     string            `json:"type,omitempty"`
	ID       string            `json:"id,omitempty"`
	Value    string            `json:"value,omitempty"`
	Text     string            `json:"text,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Children []fakeEl          `json:"children,omitempty"`
}

// runFind runs findFunction on a page made of dom and returns what the template answered, as a map.
func runFind(t *testing.T, dom []fakeEl, kind, query, mode string) (map[string]any, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; the template is run in node against a fake page")
	}
	args, _ := json.Marshal([]any{kind, query, 4000, mode})
	script := "JSON.stringify((" + findFunction + ").apply(null, " + string(args) + "))"
	in, _ := json.Marshal(map[string]any{"script": script, "dom": dom})
	cmd := exec.Command(node, "../../probe_agent/test/webview_fake_dom.js")
	cmd.Stdin = bytes.NewReader(in)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("node failed: %v\n%s", err, errb.String())
	}
	var res struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("the fake page answered something that is not JSON: %v\n%s", err, out.String())
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(res.Result), &got); err != nil {
		t.Fatalf("the template answered something that is not a JSON object: %v\n%s", err, res.Result)
	}
	return got, res.Result
}

func loginPage() []fakeEl {
	return []fakeEl{
		{Tag: "label", Text: "Password"},
		{Tag: "input", Type: "password", ID: "pw", Value: "hunter2", Attrs: map[string]string{"placeholder": "Secret"}},
		{Tag: "input", Type: "text", ID: "user", Value: "ana@example.test", Attrs: map[string]string{"placeholder": "Email"}},
	}
}

func TestTheValueOfAPasswordFieldIsNeverReturned(t *testing.T) {
	for _, mode := range []string{"find", "focus", "read"} {
		got, raw := runFind(t, loginPage(), "css", "input[type=password]", mode)
		if got["visible"] != true || got["inputType"] != "password" {
			t.Fatalf("mode %s: the password field must still be found by a css selector: %s", mode, raw)
		}
		if strings.Contains(raw, "hunter2") {
			t.Errorf("mode %s: the template returned the typed value of a password field: %s", mode, raw)
		}
		if got["text"] != "" || got["textLength"] != float64(0) {
			t.Errorf("mode %s: text of a password field must be empty with length 0, got %q (%v)", mode, got["text"], got["textLength"])
		}
	}
}

func TestAPasswordFieldIsNotMatchedByItsValue(t *testing.T) {
	for _, query := range []string{"hunter2", "hunter", "unter2"} {
		got, raw := runFind(t, loginPage(), "text", query, "find")
		if got["visible"] != false || got["count"] != float64(0) {
			t.Errorf("a text lookup for %q matched the value of a password field: %s", query, raw)
		}
	}
}

func TestAPasswordFieldIsStillFoundByAnAttributeAndFocused(t *testing.T) {
	got, raw := runFind(t, loginPage(), "css", "input[placeholder=Secret]", "focus")
	if got["visible"] != true || got["focused"] != true || got["inputType"] != "password" || got["tag"] != "input" {
		t.Errorf("a password field found by its placeholder must be visible and take the focus: %s", raw)
	}
	got, raw = runFind(t, loginPage(), "css", "#pw", "focus")
	if got["visible"] != true || got["focused"] != true {
		t.Errorf("a password field found by its id must take the focus: %s", raw)
	}
}

func TestThePasswordRuleReadsTheTypeInAnyCase(t *testing.T) {
	dom := []fakeEl{{Tag: "input", Type: "PassWord", ID: "pw", Value: "hunter2"}}
	got, raw := runFind(t, dom, "css", "#pw", "read")
	if strings.Contains(raw, "hunter2") || got["text"] != "" {
		t.Errorf("a type written in upper case is still a password: %s", raw)
	}
}

func TestATextFieldIsUnchanged(t *testing.T) {
	got, raw := runFind(t, loginPage(), "css", "#user", "read")
	if got["text"] != "ana@example.test" || got["textLength"] != float64(len("ana@example.test")) {
		t.Errorf("a text input must still return its value: %s", raw)
	}
	got, raw = runFind(t, loginPage(), "text", "ana@example.test", "find")
	if got["visible"] != true || got["count"] != float64(1) || got["inputType"] != "text" {
		t.Errorf("a text input must still be found by its value: %s", raw)
	}
	got, raw = runFind(t, loginPage(), "text", "Password", "find")
	if got["visible"] != true || got["tag"] != "label" {
		t.Errorf("a label that says Password must still be found by its text: %s", raw)
	}
}
