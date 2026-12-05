package visual_test

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-278: a baseline keeps the kind of capture it was recorded from, so a baseline taken one way is never compared with a capture taken the other.

func TestBaselineSource(t *testing.T) {
	for _, c := range []struct {
		name       string
		meta       *string // nil: no metadata file
		baseline   bool
		wantSource string
		wantExists bool
	}{
		{"no baseline yet", nil, false, "", false},
		{"a baseline with no metadata file is the app surface (every baseline before FP-278)", nil, true, visual.SourceApp, true},
		{"a device baseline", strp(`{"source":"device","width":10,"height":20}`), true, visual.SourceDevice, true},
		{"an explicit app baseline", strp(`{"source":"app"}`), true, visual.SourceApp, true},
		{"a damaged metadata file is the app surface, never a guess at the device", strp(`{"source":`), true, visual.SourceApp, true},
		{"an unknown source is the app surface", strp(`{"source":"screen"}`), true, visual.SourceApp, true},
		{"an empty metadata file", strp(""), true, visual.SourceApp, true},
		{"metadata without a baseline is no baseline", strp(`{"source":"device"}`), false, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmp := visual.NewComparator(t.TempDir())
			if err := os.MkdirAll(cmp.BaselineDir, 0o755); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(cmp.BaselineDir, "home.png")
			if c.baseline {
				createTestPNG(t, p, 10, 20, color.White)
			}
			if c.meta != nil {
				if err := os.WriteFile(p+".meta.json", []byte(*c.meta), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			src, ok, err := cmp.BaselineSource("home", visual.Options{})
			if err != nil || src != c.wantSource || ok != c.wantExists {
				t.Errorf("BaselineSource = %q, %v, %v; want %q, %v", src, ok, err, c.wantSource, c.wantExists)
			}
		})
	}
}

func strp(s string) *string { return &s }

func TestFirstRunRecordsTheSourceOfADeviceBaselineOnly(t *testing.T) {
	cmp := visual.NewComparator(t.TempDir())
	shot := filepath.Join(t.TempDir(), "a.png")
	createTestPNG(t, shot, 12, 24, color.White)

	if _, err := cmp.CompareWith("dev", shot, visual.Options{Source: visual.SourceDevice}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(cmp.BaselineDir, "dev.png.meta.json"))
	if err != nil || !strings.Contains(string(raw), `"source":"device"`) || !strings.Contains(string(raw), `"width":12`) {
		t.Fatalf("metadata = %q, %v; want the source and the size", raw, err)
	}
	if src, ok, _ := cmp.BaselineSource("dev", visual.Options{}); !ok || src != visual.SourceDevice {
		t.Errorf("source = %q, %v", src, ok)
	}

	// An app baseline gets no file: the baselines of before keep their exact shape.
	if _, err := cmp.CompareWith("app", shot, visual.Options{Source: visual.SourceApp}); err != nil {
		t.Fatal(err)
	}
	if _, err := cmp.CompareWith("plain", shot, visual.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"app", "plain"} {
		if _, err := os.Stat(filepath.Join(cmp.BaselineDir, n+".png.meta.json")); !os.IsNotExist(err) {
			t.Errorf("a %s baseline got a metadata file (%v)", n, err)
		}
	}
}

func TestExplicitBaselinePathKeepsItsMetadataBesideIt(t *testing.T) {
	proj := t.TempDir()
	cmp := visual.NewComparator(proj)
	shot := filepath.Join(t.TempDir(), "a.png")
	createTestPNG(t, shot, 12, 24, color.White)
	opts := visual.Options{BaselinePath: "shots/home", Source: visual.SourceDevice}
	if _, err := cmp.CompareWith("ignored", shot, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj, "shots", "home.png.meta.json")); err != nil {
		t.Fatalf("metadata is not beside the explicit baseline: %v", err)
	}
	if src, ok, _ := cmp.BaselineSource("ignored", visual.Options{BaselinePath: "shots/home"}); !ok || src != visual.SourceDevice {
		t.Errorf("source = %q, %v", src, ok)
	}
	if _, _, err := cmp.BaselineSource("x", visual.Options{BaselinePath: "../out.png"}); err == nil {
		t.Error("a baseline path outside the project was accepted")
	}
}

func TestUpdateBaselineDropsADeviceClaim(t *testing.T) {
	cmp := visual.NewComparator(t.TempDir())
	shot := filepath.Join(t.TempDir(), "a.png")
	createTestPNG(t, shot, 12, 24, color.White)
	if _, err := cmp.CompareWith("home", shot, visual.Options{Source: visual.SourceDevice}); err != nil {
		t.Fatal(err)
	}
	if err := cmp.UpdateBaseline("home", shot); err != nil {
		t.Fatal(err)
	}
	if src, _, _ := cmp.BaselineSource("home", visual.Options{}); src != visual.SourceApp {
		t.Errorf("source after UpdateBaseline = %q; want app (the new picture is not known to be a device capture)", src)
	}
}

func TestSizeNoteSaysWhenThePicturesDifferInSize(t *testing.T) {
	cmp := visual.NewComparator(t.TempDir())
	base := filepath.Join(t.TempDir(), "b.png")
	other := filepath.Join(t.TempDir(), "o.png")
	createTestPNG(t, base, 20, 40, color.White)
	createTestPNG(t, other, 20, 50, color.White)
	if _, err := cmp.Compare("home", base); err != nil {
		t.Fatal(err)
	}
	r, err := cmp.Compare("home", other)
	if err != nil {
		t.Fatal(err)
	}
	if n := r.SizeNote(); !strings.Contains(n, "20x40") || !strings.Contains(n, "20x50") || !strings.Contains(n, "differ in size") {
		t.Errorf("SizeNote = %q", n)
	}
	r2, _ := cmp.Compare("home", base)
	if r2.SizeNote() != "" {
		t.Errorf("same size: SizeNote = %q; want none", r2.SizeNote())
	}
	first, _ := visual.NewComparator(t.TempDir()).Compare("new", base)
	if first.SizeNote() != "" {
		t.Errorf("a first run has no baseline to differ from: %q", first.SizeNote())
	}
}
