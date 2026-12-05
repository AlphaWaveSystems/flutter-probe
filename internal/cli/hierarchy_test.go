package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRenderHierarchy(t *testing.T) {
	out := "running\n[widget_tree]\nScaffold(key=null)\n  Text(key=[<'t'>])\n[/widget_tree]\nPASS\n"
	text, err := renderHierarchy(out, nil, "text")
	if err != nil || text != "Scaffold(key=null)\n  Text(key=[<'t'>])" {
		t.Errorf("text = %q, %v", text, err)
	}
	j, err := renderHierarchy(out, nil, "json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Widgets []struct {
			Type     string `json:"type"`
			Children []struct {
				Type, Key string
			} `json:"children"`
		} `json:"widgets"`
	}
	if err := json.Unmarshal([]byte(j), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, j)
	}
	if len(v.Widgets) != 1 || v.Widgets[0].Type != "Scaffold" || len(v.Widgets[0].Children) != 1 || v.Widgets[0].Children[0].Key != "[<'t'>]" {
		t.Errorf("tree = %+v", v)
	}
	if _, err := renderHierarchy("no connection", errors.New("exit 1"), "json"); err == nil || !strings.Contains(err.Error(), "probe agent") {
		t.Errorf("a failed run must say the agent is needed: %v", err)
	}
	if _, err := renderHierarchy("ok", nil, "text"); err == nil {
		t.Error("output without a tree must be an error")
	}
}

func TestHierarchyAndDeviceStartFlags(t *testing.T) {
	for _, f := range []string{"format", "device"} {
		if hierarchyCmd.Flags().Lookup(f) == nil {
			t.Errorf("probe hierarchy has no --%s", f)
		}
	}
	if hierarchyCmd.Parent() != rootCmd {
		t.Error("probe hierarchy is not registered")
	}
	for _, f := range []string{"device-model", "device-os", "device-locale", "force-create"} {
		if deviceStartCmd.Flags().Lookup(f) == nil {
			t.Errorf("probe device start has no --%s", f)
		}
	}
}

func TestStartOptionsFromFlags(t *testing.T) {
	cmd := deviceStartCmd
	for k, v := range map[string]string{"device-model": "pixel_6", "device-os": "android-35", "device-locale": "de_DE", "force-create": "true"} {
		if err := cmd.Flags().Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, k := range []string{"device-model", "device-os", "device-locale", "force-create"} {
			f := cmd.Flags().Lookup(k)
			_ = cmd.Flags().Set(k, f.DefValue)
		}
	}()
	o := startOptionsFromFlags(cmd)
	if o.Model != "pixel_6" || o.OS != "android-35" || o.Locale != "de_DE" || !o.ForceCreate || !o.Requested() {
		t.Errorf("opts = %+v", o)
	}
}
