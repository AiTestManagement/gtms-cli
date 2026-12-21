package pathsafe

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// ENH-265 CODEX-003 (REV-348): ErrorCauseNoPath drops the absolute path an
// os.PathError / os.LinkError carries, leaving only a path-free cause.
func TestErrorCauseNoPath(t *testing.T) {
	abs := `C:\Users\someone\secret\gtms\execution\x.yaml`
	pe := &os.PathError{Op: "open", Path: abs, Err: fs.ErrPermission}
	got := ErrorCauseNoPath(pe)
	if strings.Contains(got, abs) || strings.Contains(got, "secret") || strings.Contains(got, `\`) {
		t.Fatalf("PathError cause still leaks the path: %q", got)
	}
	if got != "open: "+fs.ErrPermission.Error() {
		t.Fatalf("PathError cause = %q, want %q", got, "open: "+fs.ErrPermission.Error())
	}

	le := &os.LinkError{Op: "rename", Old: abs, New: abs + ".tmp", Err: fs.ErrExist}
	got = ErrorCauseNoPath(le)
	if strings.Contains(got, abs) || strings.Contains(got, `\`) {
		t.Fatalf("LinkError cause still leaks the path: %q", got)
	}
	if got != "rename: "+fs.ErrExist.Error() {
		t.Fatalf("LinkError cause = %q, want %q", got, "rename: "+fs.ErrExist.Error())
	}

	// A wrapped PathError is still unwrapped.
	wrapped := errors.New("plain cause")
	if ErrorCauseNoPath(wrapped) != "plain cause" {
		t.Fatalf("a plain error should pass through: %q", ErrorCauseNoPath(wrapped))
	}
	if ErrorCauseNoPath(nil) != "" {
		t.Fatal("nil should give an empty cause")
	}
}
