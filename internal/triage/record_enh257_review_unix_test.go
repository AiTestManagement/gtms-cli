//go:build unix

package triage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// REV-333 CLAUDE-001 / CODEX-001: the by-run/<run>/ intermediate directories must
// be containment-checked. A repository-carried symlink or junction at by-run or
// by-run/<run> whose target escapes the project must not let a write land outside
// the project, and a symlinked run directory must be refused loudly on read, not
// silently skipped. Symlink creation is unprivileged on unix; the cases skip where
// it is not permitted.

// An escaping symlink AT by-run must make triage --value (Write) refuse before any
// filesystem change.
func TestREV333_EscapingByRunSymlinkRefusedOnWrite(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	triageDir := layout.TriageDir(root)
	if err := os.MkdirAll(triageDir, 0o755); err != nil {
		t.Fatalf("mkdir triage: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(triageDir, RunSubdir)); err != nil {
		t.Skipf("symlink not permitted here: %v", err)
	}
	rec := reviewRunRecord("n24")
	if _, err := Write(root, rec); err == nil {
		t.Fatal("Write must refuse an escaping by-run symlink")
		// And nothing may be created outside the project.
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("Write created %d entries outside the project", len(entries))
	}
}

// A symlinked <run> directory under by-run/ must be refused loudly by the
// enumerators rather than silently skipped (its notes must never just vanish).
func TestREV333_SymlinkedRunDirRefusedByEnumerators(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	byRun := filepath.Join(layout.TriageDir(root), RunSubdir)
	if err := os.MkdirAll(byRun, 0o755); err != nil {
		t.Fatalf("mkdir by-run: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(byRun, "n24")); err != nil {
		t.Skipf("symlink not permitted here: %v", err)
	}
	if _, err := ListAll(root); err == nil {
		t.Fatal("ListAll must refuse a symlinked run directory, not skip it")
	}
	if _, err := ListForTC(root, "tc-11111111"); err == nil {
		t.Fatal("ListForTC must refuse a symlinked run directory, not skip it")
	}
}

// REV-334 CODEX-001: a by-run link to another folder INSIDE the project but OUTSIDE
// gtms/triage must be refused on write -- a record written there would be rejected by
// every read (withinStore). Containment is against the store, not merely the project.
func TestREV334_ByRunLinkInProjectOutsideStoreRefused(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, "other") // inside the project, outside gtms/triage
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatalf("mkdir other: %v", err)
	}
	triageDir := layout.TriageDir(root)
	if err := os.MkdirAll(triageDir, 0o755); err != nil {
		t.Fatalf("mkdir triage: %v", err)
	}
	if err := os.Symlink(other, filepath.Join(triageDir, RunSubdir)); err != nil {
		t.Skipf("symlink not permitted here: %v", err)
	}
	if _, err := Write(root, reviewRunRecord("n24")); err == nil {
		t.Fatal("Write must refuse a by-run link to an in-project folder outside the store")
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 {
		t.Fatalf("Write created %d entries outside the store", len(entries))
	}
}

// REV-335 CODEX-001: a run directory that is a link to ANOTHER run directory
// (by-run/n24 -> n25) must be refused on write -- the alias is accepted only for the
// whole store, not per run -- and the linked target must be left unchanged.
func TestREV335_RunDirLinkToAnotherRunDirRefused(t *testing.T) {
	root := t.TempDir()
	byRun := filepath.Join(layout.TriageDir(root), RunSubdir)
	n25 := filepath.Join(byRun, "n25")
	if err := os.MkdirAll(n25, 0o755); err != nil {
		t.Fatalf("mkdir n25: %v", err)
	}
	if err := os.Symlink(n25, filepath.Join(byRun, "n24")); err != nil {
		t.Skipf("symlink not permitted here: %v", err)
	}
	if _, err := Write(root, reviewRunRecord("n24")); err == nil {
		t.Fatal("Write must refuse a run directory that links to another run directory")
	}
	if entries, _ := os.ReadDir(n25); len(entries) != 0 {
		t.Fatalf("Write wrote %d entries into the linked target run directory", len(entries))
	}
}

// REV-336 CODEX-001: by-run itself being a symlink (even to another folder INSIDE the
// store) is refused on both write and listing -- only the whole-store alias is
// supported, not an alias at by-run.
func TestREV336_ByRunItselfSymlinkRefused(t *testing.T) {
	root := t.TempDir()
	store := layout.TriageDir(root)
	alt := filepath.Join(store, "alt") // a real folder inside the store
	if err := os.MkdirAll(alt, 0o755); err != nil {
		t.Fatalf("mkdir alt: %v", err)
	}
	if err := os.Symlink(alt, filepath.Join(store, RunSubdir)); err != nil {
		t.Skipf("symlink not permitted here: %v", err)
	}
	if _, err := Write(root, reviewRunRecord("n24")); err == nil {
		t.Fatal("Write must refuse a by-run that is itself a symlink")
	}
	if _, err := ListAll(root); err == nil {
		t.Fatal("ListAll must refuse a by-run that is itself a symlink")
	}
	if entries, _ := os.ReadDir(alt); len(entries) != 0 {
		t.Fatalf("Write created %d entries through the by-run symlink", len(entries))
	}
}
