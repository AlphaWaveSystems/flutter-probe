package visual

import (
	"errors"
	"fmt"
	"image"
	"math"
)

// FP-307: the agent measures a widget in logical pixels (the unit of a Flutter layout) and its screenshot is in physical ones, so a box that is applied to
// a picture without the scale between the two lands on the wrong place: on a phone with a pixel ratio of 3 a 120x40 widget at (24, 64) is a region
// three times larger, three times further from the corner. The scale is the picture's size over the view's size in logical pixels, both read from
// the same answer of the agent (probe.screenshot says them), so it holds for any pixel ratio, a capture at a reduced scale, and the fallback capture
// that always uses a ratio of 2.

// LogicalBox is a widget's box in logical pixels with the logical size of the view it is measured in. ViewWidth and ViewHeight are 0 when the agent
// did not say.
type LogicalBox struct {
	X, Y, Width, Height   float64
	ViewWidth, ViewHeight float64
}

var (
	// ErrNoScale means the scale between the box and the picture could not be established: the agent did not report the view's size.
	ErrNoScale = errors.New("the scale between the widget's box and the picture is not known")
	// ErrEmptyBox means the widget has no size on screen (zero or negative), so it has no region to take.
	ErrEmptyBox = errors.New("the widget has no size on screen")
)

// shapeTolerancePx is how many pixels the picture's size may differ from the view's size at the scale of the other axis before the box is refused: a
// capture of the whole view has the same scale on both axes (to a rounding of about one pixel), and a picture of another shape is not a picture of
// this view (it leaves out a strip the view has, such as a system bar), so a box placed on it would land on the wrong rows. The answer to a picture
// that is not the whole view is to know where the view sits in it, not a wider tolerance.
const shapeTolerancePx = 1.5

const roundEps = 1e-6

// PixelRect places box on a picture of img's size. Each edge is rounded outward (the left and top down, the right and bottom up), so the region always
// contains the whole widget, at any pixel ratio (2.625 and 2.75 give fractions). The rectangle is not clamped: a widget partly or wholly off the screen
// gives a rectangle that reaches outside the picture, and the caller intersects it (CropToBounds does).
func PixelRect(box LogicalBox, img image.Point) (image.Rectangle, error) {
	for _, v := range []float64{box.X, box.Y, box.Width, box.Height, box.ViewWidth, box.ViewHeight} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return image.Rectangle{}, fmt.Errorf("the widget's box has a value that is not a number")
		}
	}
	if box.Width <= 0 || box.Height <= 0 {
		return image.Rectangle{}, fmt.Errorf("%w (%gx%g)", ErrEmptyBox, box.Width, box.Height)
	}
	if !(box.ViewWidth > 0) || !(box.ViewHeight > 0) {
		return image.Rectangle{}, ErrNoScale
	}
	if img.X <= 0 || img.Y <= 0 {
		return image.Rectangle{}, fmt.Errorf("the picture has no size")
	}
	sx := float64(img.X) / box.ViewWidth
	sy := float64(img.Y) / box.ViewHeight
	if math.Abs(float64(img.Y)-box.ViewHeight*sx) > shapeTolerancePx || math.Abs(float64(img.X)-box.ViewWidth*sy) > shapeTolerancePx {
		return image.Rectangle{}, fmt.Errorf("the picture (%dx%d pixels) and the screen (%gx%g logical pixels) are not the same shape, so the widget cannot be placed on it",
			img.X, img.Y, box.ViewWidth, box.ViewHeight)
	}
	return image.Rect(
		int(math.Floor(box.X*sx+roundEps)),
		int(math.Floor(box.Y*sy+roundEps)),
		int(math.Ceil((box.X+box.Width)*sx-roundEps)),
		int(math.Ceil((box.Y+box.Height)*sy-roundEps)),
	), nil
}

// CropToLogicalBounds crops the picture at path to the widget box, scaled onto the picture (PixelRect), and returns the path of the cropped file.
// The file is read once: its size and the crop come from the same bytes.
func CropToLogicalBounds(path string, box LogicalBox) (string, error) {
	img, err := loadPNG(path)
	if err != nil {
		return "", fmt.Errorf("crop: load %s: %w", path, err)
	}
	b := img.Bounds()
	rect, err := PixelRect(box, image.Point{X: b.Dx(), Y: b.Dy()})
	if err != nil {
		return "", err
	}
	return cropImage(path, img, rect)
}
