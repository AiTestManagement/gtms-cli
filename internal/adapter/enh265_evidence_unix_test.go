//go:build !windows

package adapter

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// CODEX-002 (REV-348): the final manual execution record is created through an
// O_EXCL path with mode 0644, so the kernel applies the process umask -- a
// restrictive umask keeps the record private, as os.WriteFile did before.
func TestENH265_RecordMode_RespectsUmask(t *testing.T) {
	cases := []struct {
		umask int
		want  os.FileMode
	}{
		{umask: 022, want: 0644},
		{umask: 077, want: 0600},
	}
	for _, c := range cases {
		old := syscall.Umask(c.umask)
		func() {
			defer syscall.Umask(old)
			root := t.TempDir()
			tf, rc := enh265TaskAndContract("pass")
			if _, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy)); err != nil {
				t.Fatalf("umask %04o: expected success, got %v", c.umask, err)
			}
			recordPath, _ := enh265Paths(t, root)
			info, err := os.Stat(recordPath)
			if err != nil {
				t.Fatalf("umask %04o: execution record missing: %v", c.umask, err)
			}
			if perm := info.Mode().Perm(); perm != c.want {
				t.Fatalf("umask %04o: record mode = %04o, want %04o", c.umask, perm, c.want)
			}
		}()
	}
}

// CODEX-003 (REV-348): a save failure caused by a filesystem error names only the
// project-relative copy/record path and a path-free cause -- never the absolute
// path (with no backslash). Forced here by making gtms/execution unwritable so the
// copy's O_EXCL create fails with a permission PathError.
func TestENH265_SaveErrorHasNoAbsolutePath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory write permission")
	}
	root := t.TempDir()
	execDir := filepath.Join(root, "gtms", "execution")
	if err := os.MkdirAll(execDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(execDir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(execDir, 0755)

	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	me, ok := AsManualEvidenceSaveError(err)
	if !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	msg := me.Error()
	if strings.Contains(msg, root) {
		t.Fatalf("save error leaks the absolute project path: %q", msg)
	}
	if strings.Contains(msg, "\\") {
		t.Fatalf("save error contains a backslash: %q", msg)
	}
	if !strings.Contains(msg, "gtms/execution/") {
		t.Fatalf("save error should name the project-relative path: %q", msg)
	}
}
