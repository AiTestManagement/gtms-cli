//go:build !unix

package junitxml

import "os"

// openForRead opens path for reading, following symlinks. Platforms without the
// Unix FIFO open-blocking concern use a plain open; the caller still rejects a
// directory or non-regular file through the open handle.
func openForRead(path string) (*os.File, error) {
	return os.Open(path)
}
