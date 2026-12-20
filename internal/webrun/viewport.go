package webrun

import (
	"fmt"
	"strconv"
	"strings"
)

// DefaultViewportWidth and DefaultViewportHeight are the size of the page when nothing else is asked for: wide enough for a desktop layout. (A
// phone-sized window painted a blank page with the headless Chrome this was tried with, so the default is not phone-sized.)
const (
	DefaultViewportWidth  = 1280
	DefaultViewportHeight = 800
)

// Largest and smallest page size accepted, in CSS pixels. Chrome's own limit is higher; a bigger picture is rarely wanted and costs memory.
const (
	MinViewport = 200
	MaxViewport = 4096
)

// Viewport is the size of the page in CSS pixels. The zero value means the default.
type Viewport struct{ Width, Height int }

// Or returns v, or the default size when v is the zero value.
func (v Viewport) Or() Viewport {
	if v.Width == 0 && v.Height == 0 {
		return Viewport{DefaultViewportWidth, DefaultViewportHeight}
	}
	return v
}

// String is "1280x800".
func (v Viewport) String() string { return fmt.Sprintf("%dx%d", v.Width, v.Height) }

// Valid says why v cannot be used, nil when it can.
func (v Viewport) Valid() error {
	if v.Width < MinViewport || v.Width > MaxViewport || v.Height < MinViewport || v.Height > MaxViewport {
		return fmt.Errorf("the page size %dx%d is outside %d to %d pixels", v.Width, v.Height, MinViewport, MaxViewport)
	}
	return nil
}

// ParseViewport reads "WIDTHxHEIGHT" ("1280x800", "1280X800"). An empty string is the default size.
func ParseViewport(s string) (Viewport, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Viewport{}.Or(), nil
	}
	w, h, ok := strings.Cut(strings.ToLower(s), "x")
	if !ok {
		return Viewport{}, fmt.Errorf("%q is not a page size: write WIDTHxHEIGHT, for example 1280x800", s)
	}
	wi, err1 := strconv.Atoi(strings.TrimSpace(w))
	hi, err2 := strconv.Atoi(strings.TrimSpace(h))
	if err1 != nil || err2 != nil {
		return Viewport{}, fmt.Errorf("%q is not a page size: write WIDTHxHEIGHT, for example 1280x800", s)
	}
	v := Viewport{wi, hi}
	if err := v.Valid(); err != nil {
		return Viewport{}, err
	}
	return v, nil
}
