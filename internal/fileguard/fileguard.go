// Package fileguard is the low-level shared guard that decides whether a path is
// a plain, single-link regular file: not a symbolic link, not a Windows junction
// or other reparse point, not a file with more than one hard link, and not a
// directory, FIFO, device or socket.
//
// ENH-265 Decisions 5 and 9 reuse one definition of "link" on both the write side
// (the manual-result copy is never written through a link) and the read side (a
// copy that is a link is not shown as evidence). It is the same class of object
// internal/result refuses for a handoff under .gtms/results; this package keeps the
// decision in one low-level primitive so the two sides can never drift.
package fileguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Reason is the stable, human reason a path is not a plain regular file.
type Reason string

const (
	ReasonIsLink     Reason = "is a link"
	ReasonHardLinked Reason = "has more than one hard link"
	ReasonNotRegular Reason = "is not a regular file"
)

// NotPlainError says a path exists but is not a plain single-link regular file.
// Callers render Reason; Path is the path as given.
type NotPlainError struct {
	Path   string
	Reason Reason
}

func (e *NotPlainError) Error() string {
	return fmt.Sprintf("%s %s", e.Path, e.Reason)
}

// AsNotPlain reports whether err is (or wraps) a *NotPlainError.
func AsNotPlain(err error) (*NotPlainError, bool) {
	var np *NotPlainError
	if errors.As(err, &np) {
		return np, true
	}
	return nil, false
}

// InspectPlain inspects path without following a final-component link.
//
// It returns:
//   - (true, nil)  when path is a plain, single-link regular file;
//   - (false, nil) when path does not exist (os.IsNotExist);
//   - (false, *NotPlainError) when path exists but is a link, a reparse point, a
//     hard-linked file, or any non-regular file;
//   - (false, err) when path cannot be inspected for any other reason.
//
// os.Lstat is used so a symbolic link (and, on Windows, a junction/reparse point
// reported as a symlink) is seen as the link itself, not what it names.
func InspectPlain(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 {
		return false, &NotPlainError{Path: path, Reason: ReasonIsLink}
	}
	if !mode.IsRegular() {
		return false, &NotPlainError{Path: path, Reason: ReasonNotRegular}
	}
	// Platform check: a Windows reparse point reported as a regular file, and the
	// hard-link count on both platforms.
	if reason, perr := inspectRegular(path, info); perr != nil {
		return false, perr
	} else if reason != "" {
		return false, &NotPlainError{Path: path, Reason: reason}
	}
	return true, nil
}

// NoLinkedAncestor reports whether dir, and every folder between dir and
// projectRoot (dir inclusive, projectRoot exclusive), is an ordinary directory
// and not a symbolic link or Windows junction/reparse point. It returns a
// *NotPlainError naming the first linked ancestor, nil when the whole chain is
// ordinary, or another error when a component cannot be inspected. A component
// that does not exist yet is fine (it will be created inside the project).
//
// ENH-265 Decision 5 (CODEX-001): the manual-result copy and its execution record
// must not be written through a linked directory, so GTMS refuses the save when
// gtms/execution, or any folder above it inside the project, is a link -- an
// O_EXCL create only guards the final component.
func NoLinkedAncestor(projectRoot, dir string) error {
	root := filepath.Clean(projectRoot)
	cur := filepath.Clean(dir)
	for {
		if cur == root || cur == filepath.Dir(cur) {
			return nil
		}
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				// This component does not exist yet; keep walking up to the root.
				cur = filepath.Dir(cur)
				continue
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// os.Lstat reports a Windows junction as a symlink too (winsymlink=0),
			// so this catches a symbolic link and a junction on both platforms.
			return &NotPlainError{Path: cur, Reason: ReasonIsLink}
		}
		cur = filepath.Dir(cur)
	}
}
