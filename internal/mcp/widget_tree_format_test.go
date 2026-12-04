//go:build !windows

package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetWidgetTreeJSON(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "widget_tree_login.txt"))
	if err != nil {
		t.Fatal(err)
	}
	useStructuredFakeProbe(t, string(raw))
	s := &Server{}
	text, isErr, _ := call(t, s, "get_widget_tree", map[string]string{"format": "json"})
	if isErr {
		t.Fatalf("error: %s", text)
	}
	var v struct {
		Widgets []struct {
			Type     string `json:"type"`
			Children []any  `json:"children"`
		} `json:"widgets"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("not JSON: %v\n%.200s", err, text)
	}
	if len(v.Widgets) != 1 || v.Widgets[0].Type != "MyApp" || len(v.Widgets[0].Children) == 0 {
		t.Errorf("tree root wrong: %+v", v.Widgets)
	}
	// compact + json: only the kept widgets, still valid JSON.
	compact, isErr, _ := call(t, s, "get_widget_tree", map[string]string{"format": "json", "compact": "true"})
	if isErr || !json.Valid([]byte(compact)) || strings.Contains(compact, "Listener") || !strings.Contains(compact, "[<'email'>]") {
		t.Errorf("compact json = %.300s", compact)
	}
	if _, isErr, rpcErr := call(t, s, "get_widget_tree", map[string]string{"format": "yaml"}); !isErr && rpcErr == nil {
		t.Error("an unknown format must be refused")
	}
}
