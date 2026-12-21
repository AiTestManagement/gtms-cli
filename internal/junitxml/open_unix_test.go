//go:build unix

package junitxml

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestParseFile_FIFODoesNotHang: a FIFO swapped in for the path must be rejected
// as a non-regular file without blocking the open (CODEX-006 / CLAUDE-001).
func TestParseFile_FIFODoesNotHang(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "p.xml")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("cannot create a FIFO on this platform: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := ParseFile(fifo, MaxFileSizeBytes)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Errorf("a FIFO should be rejected, not parsed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ParseFile hung on a FIFO (the open blocked)")
	}
}
