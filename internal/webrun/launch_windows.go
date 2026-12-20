//go:build windows

package webrun

import (
	"context"
	"errors"
)

// Browser is not available on Windows yet: the debugging pipe needs file descriptors the Go runtime cannot pass to a child there.
type Browser struct{}

// Launch always fails on Windows.
func Launch(string) (*Browser, error) {
	return nil, errors.New("web runs are not supported on Windows yet")
}

// LaunchWith always fails on Windows.
func LaunchWith(string, func(*Browser)) (*Browser, error) { return Launch("") }

func (b *Browser) Navigate(context.Context, string) error { return errors.New("not supported") }
func (b *Browser) Close() error                           { return nil }
func (b *Browser) SetViewport(int, int) error             { return errors.New("not supported") }
func (b *Browser) Viewport() (int, int)                   { return 0, 0 }
func (b *Browser) Screenshot(context.Context) ([]byte, error) {
	return nil, errors.New("not supported")
}

func (b *Browser) Done() <-chan struct{} { return nil }
