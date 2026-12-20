package webrun

import "testing"

func TestParseViewport(t *testing.T) {
	for in, want := range map[string]Viewport{
		"":          {1280, 800},
		"1280x800":  {1280, 800},
		"1024X600":  {1024, 600},
		" 412x860 ": {412, 860},
		"200x4096":  {200, 4096},
	} {
		got, err := ParseViewport(in)
		if err != nil || got != want {
			t.Errorf("ParseViewport(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"1280", "x", "1280x", "x800", "axb", "199x800", "1280x199", "4097x800", "0x0", "-1x800", "1280*800", "1280x800x3"} {
		if v, err := ParseViewport(bad); err == nil {
			t.Errorf("ParseViewport(%q) = %v, want an error", bad, v)
		}
	}
	if (Viewport{}).Or().String() != "1280x800" {
		t.Error("the default is not 1280x800")
	}
}
