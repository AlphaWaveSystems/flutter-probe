//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A named pipe inside the workspace is not a regular file: reading it would block the export, so it is refused before anything is opened.
func TestConfinedArtifactRefusesANamedPipe(t *testing.T) {
	ws := t.TempDir()
	real, _ := filepath.EvalSymlinks(ws)
	fifo := filepath.Join(ws, "pipe.png")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no named pipes here:", err)
	}
	if _, err := os.Lstat(fifo); err != nil {
		t.Fatal(err)
	}
	if _, ok := confinedArtifact(fifo, []string{real}); ok {
		t.Error("a named pipe was accepted as an artifact")
	}
}
