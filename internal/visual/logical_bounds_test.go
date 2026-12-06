package visual

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// FP-307: a widget's box is in logical pixels, the picture in physical ones.

func TestPixelRectScalesTheBoxOntoThePicture(t *testing.T) {
	// the picture's size is the view's logical size times the ratio (what the agent's capture makes)
	cases := []struct {
		name string
		box  LogicalBox
		img  image.Point
		want image.Rectangle
	}{
		{"ratio 1", LogicalBox{X: 10, Y: 20, Width: 100, Height: 40, ViewWidth: 400, ViewHeight: 800}, image.Pt(400, 800), image.Rect(10, 20, 110, 60)},
		{"ratio 2", LogicalBox{X: 10, Y: 20, Width: 100, Height: 40, ViewWidth: 390, ViewHeight: 844}, image.Pt(780, 1688), image.Rect(20, 40, 220, 120)},
		{"ratio 3", LogicalBox{X: 24, Y: 64, Width: 120, Height: 40, ViewWidth: 402, ViewHeight: 874}, image.Pt(1206, 2622), image.Rect(72, 192, 432, 312)},
		// 2.625 (Android): 411 logical wide is 1078.875 physical, so the picture is 1079 or 1080 wide; the region rounds outward
		{"ratio 2.625 rounds outward", LogicalBox{X: 10.3, Y: 7.1, Width: 50.7, Height: 20, ViewWidth: 411.4285714, ViewHeight: 914.2857143}, image.Pt(1080, 2400), image.Rect(27, 18, 161, 72)},
		{"ratio 2.75", LogicalBox{X: 16, Y: 100, Width: 200, Height: 56, ViewWidth: 392.7272727, ViewHeight: 872.7272727}, image.Pt(1080, 2400), image.Rect(44, 275, 594, 429)},
		// the capture at half the size (the agent's `scale`): the scale is the picture over the view, so it follows
		{"a capture at half size", LogicalBox{X: 24, Y: 64, Width: 120, Height: 40, ViewWidth: 402, ViewHeight: 874}, image.Pt(603, 1311), image.Rect(36, 96, 216, 156)},
		// the layer fallback captures at a ratio of 2 whatever the device's (a ratio-3 phone gives a 2x picture)
		{"the fixed-2.0 fallback on a ratio-3 phone", LogicalBox{X: 24, Y: 64, Width: 120, Height: 40, ViewWidth: 402, ViewHeight: 874}, image.Pt(804, 1748), image.Rect(48, 128, 288, 208)},
		// landscape: both sizes are rotated together
		{"landscape ratio 3", LogicalBox{X: 100, Y: 20, Width: 200, Height: 50, ViewWidth: 874, ViewHeight: 402}, image.Pt(2622, 1206), image.Rect(300, 60, 900, 210)},
		// the left edge is rounded down, not to the nearest: 10.6 x 2.625 is 27.825 (27, not 28), and off the top -3.3 x 3 is -9.9 (-10, not -9)
		{"the left edge rounds down", LogicalBox{X: 10.6, Y: 0, Width: 20, Height: 10, ViewWidth: 411.4285714, ViewHeight: 914.2857143}, image.Pt(1080, 2400), image.Rect(27, 0, 81, 27)},
		{"a negative top edge rounds down", LogicalBox{X: 0, Y: -3.3, Width: 10, Height: 10, ViewWidth: 402, ViewHeight: 874}, image.Pt(1206, 2622), image.Rect(0, -10, 30, 21)},
		// 1.1 + 2.2 is 3.3000000000000003: at a scale of 10 that is 33.00000000000001, which must not become 34
		{"floating-point noise does not widen an edge", LogicalBox{X: 1.1, Y: 0, Width: 2.2, Height: 1, ViewWidth: 100, ViewHeight: 100}, image.Pt(1000, 1000), image.Rect(11, 0, 33, 10)},
		// the widget's box reaches outside the screen: not clamped here, the crop intersects it
		{"partly off screen", LogicalBox{X: -20, Y: 790, Width: 100, Height: 40, ViewWidth: 400, ViewHeight: 800}, image.Pt(800, 1600), image.Rect(-40, 1580, 160, 1660)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := PixelRect(c.box, c.img)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("rect = %v, want %v", got, c.want)
			}
		})
	}
}

// A box that lands exactly on a pixel edge is not widened by floating-point noise.
func TestPixelRectDoesNotWidenAnExactEdge(t *testing.T) {
	got, err := PixelRect(LogicalBox{X: 0.1 * 3, Y: 0, Width: 0.7 * 3, Height: 1, ViewWidth: 3, ViewHeight: 3}, image.Pt(30, 30))
	if err != nil {
		t.Fatal(err)
	}
	if got.Min.X != 3 || got.Max.X != 24 {
		t.Errorf("x edges = %d..%d, want 3..24", got.Min.X, got.Max.X)
	}
}

func TestPixelRectRefusals(t *testing.T) {
	ok := LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 100, ViewHeight: 200}
	img := image.Pt(300, 600)
	cases := []struct {
		name string
		box  LogicalBox
		img  image.Point
		want error // nil: any error
	}{
		{"no width", func() LogicalBox { b := ok; b.Width = 0; return b }(), img, ErrEmptyBox},
		{"no height", func() LogicalBox { b := ok; b.Height = 0; return b }(), img, ErrEmptyBox},
		{"negative size", func() LogicalBox { b := ok; b.Width = -5; return b }(), img, ErrEmptyBox},
		{"the agent did not report the view size", func() LogicalBox { b := ok; b.ViewWidth, b.ViewHeight = 0, 0; return b }(), img, ErrNoScale},
		{"only one view axis reported", func() LogicalBox { b := ok; b.ViewHeight = 0; return b }(), img, ErrNoScale},
		{"a negative view size", func() LogicalBox { b := ok; b.ViewWidth = -1; return b }(), img, ErrNoScale},
		{"not a number", func() LogicalBox { b := ok; b.X = nanValue(); return b }(), img, nil},
		{"an infinite size", func() LogicalBox { b := ok; b.Width = infValue(); return b }(), img, nil},
		{"an empty picture", ok, image.Pt(0, 600), nil},
		{"a picture of another shape than the screen", ok, image.Pt(300, 700), nil},
		// 1.1 percent off the shape of the view: 30 rows the view does not cover, a box placed per axis would land 26 rows off
		{"a picture 1.1 percent taller than the view's shape", LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 411, ViewHeight: 903}, image.Pt(1080, 2400), nil},
		{"a picture with a system bar the view does not cover", LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 390, ViewHeight: 800}, image.Pt(1170, 2532), nil},
		// a wide view: one row off is within the tolerance in height but ten pixels off in width, so the second check is the one that sees it
		{"a wide view whose picture is one row too tall", LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 1000, ViewHeight: 100}, image.Pt(2000, 201), nil},
		{"a picture narrower than the view's shape", LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 400, ViewHeight: 800}, image.Pt(790, 1600), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := PixelRect(c.box, c.img)
			if err == nil {
				t.Fatal("no error")
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

// The shape check is about a pixel, not a percent: real captures of the devices of the checks pass, and a strip of two rows does not.
func TestPixelRectShapeToleranceIsAboutOnePixel(t *testing.T) {
	view := LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 402, ViewHeight: 874}
	for _, c := range []struct {
		name string
		img  image.Point
		ok   bool
	}{
		{"an iPhone Pro, ratio 3", image.Pt(1206, 2622), true},
		{"one row short or long", image.Pt(1206, 2623), true},
		{"two rows long", image.Pt(1206, 2624), false},
		{"two rows short", image.Pt(1206, 2620), false},
	} {
		if _, err := PixelRect(view, c.img); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok %v", c.name, err, c.ok)
		}
	}
	// Android, ratio 2.625: the view is the physical size over the ratio, so the picture is exactly the view's shape
	if _, err := PixelRect(LogicalBox{X: 1, Y: 1, Width: 10, Height: 10, ViewWidth: 1080 / 2.625, ViewHeight: 2400 / 2.625}, image.Pt(1080, 2400)); err != nil {
		t.Errorf("the Android check's picture is refused: %v", err)
	}
}

func TestPixelRectToleratesTheRoundingOfARealCapture(t *testing.T) {
	// 411 logical x 914 logical at 2.625 is 1078.875 x 2399.25: the capture is 1079 x 2399, which is not the exact ratio on both axes
	if _, err := PixelRect(LogicalBox{X: 0, Y: 0, Width: 10, Height: 10, ViewWidth: 411, ViewHeight: 914}, image.Pt(1079, 2399)); err != nil {
		t.Fatal(err)
	}
}

func nanValue() float64 { z := 0.0; return z / z }
func infValue() float64 { z := 0.0; return 1 / z }

// The crop takes the region of the widget (known colours), not a region of the same numbers read as physical pixels.
func TestCropToLogicalBoundsTakesTheWidgetAtRatioThree(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	// a 120x240 picture of a 40x80 view (ratio 3); the widget is at (10, 20) size 10x5 logical => (30, 60) size 30x15 physical, painted red
	img := image.NewRGBA(image.Rect(0, 0, 120, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{B: 255, A: 255})
		}
	}
	for y := 60; y < 75; y++ {
		for x := 30; x < 60; x++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := CropToLogicalBounds(path, LogicalBox{X: 10, Y: 20, Width: 10, Height: 5, ViewWidth: 40, ViewHeight: 80})
	if err != nil {
		t.Fatal(err)
	}
	g, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	got, err := png.Decode(g)
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 30 || b.Dy() != 15 {
		t.Fatalf("cropped size = %v, want 30x15", b)
	}
	for y := 0; y < 15; y++ {
		for x := 0; x < 30; x++ {
			if r, g2, b2, _ := got.At(x, y).RGBA(); r>>8 != 255 || g2 != 0 || b2 != 0 {
				t.Fatalf("pixel (%d,%d) is not the widget's red", x, y)
			}
		}
	}
	// without the scale (what the code did before) the same numbers pick another region of the picture
	old, err := CropToBounds(path, image.Rect(10, 20, 20, 25))
	if err != nil {
		t.Fatal(err)
	}
	h, _ := os.Open(old)
	defer h.Close()
	oimg, _ := png.Decode(h)
	if r, _, _, _ := oimg.At(0, 0).RGBA(); r>>8 == 255 {
		t.Error("the unscaled region unexpectedly holds the widget: the test would not tell the scaled crop from the old one")
	}
}

func TestCropToLogicalBoundsWithoutAScaleIsRefusedAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	img := image.NewRGBA(image.Rect(0, 0, 30, 60))
	f, _ := os.Create(path)
	_ = png.Encode(f, img)
	f.Close()
	_, err := CropToLogicalBounds(path, LogicalBox{X: 1, Y: 1, Width: 5, Height: 5})
	if !errors.Is(err, ErrNoScale) {
		t.Fatalf("err = %v, want ErrNoScale", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "shot_cropped.png")); err == nil {
		t.Error("a cropped file was written without a scale")
	}
}

func TestCropToLogicalBoundsOfAWidgetWhollyOffScreen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	f, _ := os.Create(path)
	_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 30, 60)))
	f.Close()
	if _, err := CropToLogicalBounds(path, LogicalBox{X: 500, Y: 500, Width: 5, Height: 5, ViewWidth: 10, ViewHeight: 20}); err == nil {
		t.Fatal("a widget wholly off the screen was cropped")
	}
}
