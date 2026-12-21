//go:build unix

package junitxml

import (
	"os"
	"syscall"
)

// openForRead opens path for reading, following symlinks. On Unix it opens with
// O_NONBLOCK so a special file such as a FIFO swapped in for the path cannot make
// the open hang (CODEX-006 / CLAUDE-001); the caller then rejects any non-regular
// file by its open handle before reading. O_NONBLOCK has no effect on reads of a
// regular file -- the only kind the caller goes on to read -- so it is left set.
func openForRead(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
