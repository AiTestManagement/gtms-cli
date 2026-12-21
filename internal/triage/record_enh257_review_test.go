package triage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// REV-333 review fixes for ENH-257. Portable cases (no symlinks); the symlink
// containment cases live in the unix-tagged companion file.

func reviewRunRecord(run string) *Record {
	return &Record{
		Version:      SchemaVersion,
		TestCaseID:   "tc-11111111",
		Framework:    "bats",
		Run:          run,
		Status:       StatusActive,
		Value:        "environment",
		ClassifiedAt: "2026-12-02T10:00:00Z",
		Snapshot:     Snapshot{Task: "task-aaaa0001", Result: "fail"},
	}
}

// CLAUDE-003: a run name the ENH-240 rule accepts but that cannot be a raw
// directory component -- one containing ".." or ending in "." -- must round-trip
// through Write, Read and ListForTC. Before the fix the directory name failed the
// filename check ("nightly..2") or was silently stripped on Windows ("e2e."), and
// because scopedTriageRecords fails closed every triage view broke.
func TestREV333_RunNameDirRoundTrip(t *testing.T) {
	for _, run := range []string{"nightly..2", "e2e.", "n24"} {
		t.Run(run, func(t *testing.T) {
			root := t.TempDir()
			path, err := Write(root, reviewRunRecord(run))
			if err != nil {
				t.Fatalf("write run %q: %v", run, err)
			}
			// The on-disk directory component must be platform-safe.
			runDir := filepath.Base(filepath.Dir(path))
			if strings.Contains(runDir, "..") {
				t.Fatalf("run dir %q contains a path-traversal sequence", runDir)
			}
			if strings.HasSuffix(runDir, ".") {
				t.Fatalf("run dir %q ends in '.', which Windows strips", runDir)
			}
			got, err := Read(root, path)
			if err != nil {
				t.Fatalf("read run %q: %v", run, err)
			}
			if got.Run != run {
				t.Fatalf("run round-trip: got %q, want %q", got.Run, run)
			}
			// The enumerator must report the decoded run and the record must read
			// back through it (the view path).
			refs, err := ListForTC(root, "tc-11111111")
			if err != nil {
				t.Fatalf("ListForTC: %v", err)
			}
			found := false
			for _, r := range refs {
				if r.Run == run {
					found = true
					if _, rerr := Read(root, r.Path); rerr != nil {
						t.Fatalf("Read enumerated ref for run %q: %v", run, rerr)
					}
				}
			}
			if !found {
				t.Fatalf("ListForTC did not report a ref with run %q: %+v", run, refs)
			}
		})
	}
}

// CODEX-002: a stored v2 record whose run does not satisfy the run-name grammar is
// refused on read, even when the directory name and the body agree. A hand-made
// note under by-run/<bad name>/ must not pass read/validation and must not be
// rewritable by --resolve. The cases cover a space, uppercase, an over-long name,
// and names the filename check accepts but the run rule rejects.
func TestREV333_ReadRefusesStoredRunFailingGrammar(t *testing.T) {
	for _, bad := range []string{"Bad Name", "UPPER", strings.Repeat("a", 65)} {
		t.Run(bad, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(layout.TriageDir(root), RunSubdir, bad)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir %q: %v", bad, err)
			}
			path := filepath.Join(dir, "tc-11111111--bats.triage.yaml")
			body := "version: 2\ntest_case_id: tc-11111111\nframework: bats\nrun: \"" + bad +
				"\"\nstatus: active\nvalue: environment\nclassified_at: 2026-12-02T10:00:00Z\nsnapshot:\n  task: t\n  result: fail\n"
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatalf("write bad note: %v", err)
			}
			if _, err := Read(root, path); err == nil {
				t.Fatalf("Read must refuse a stored run %q that breaks the grammar", bad)
			} else if !strings.Contains(err.Error(), "run") {
				t.Fatalf("refusal for %q should name the run; got %v", bad, err)
			}
		})
	}
}

// CODEX-002 (path construction): PathForRun refuses a run that breaks the grammar,
// so a bad run can never be turned into a directory in the first place.
func TestREV333_PathForRunRejectsInvalidRunGrammar(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"Bad Name", "UPPER", strings.Repeat("a", 65), "-leading"} {
		if _, err := PathForRun(root, "tc-11111111", "bats", bad); err == nil {
			t.Fatalf("PathForRun must reject run %q", bad)
		}
	}
	// A valid run with dots still resolves to a path.
	if _, err := PathForRun(root, "tc-11111111", "bats", "e2e.2026"); err != nil {
		t.Fatalf("PathForRun must accept a valid dotted run: %v", err)
	}
}

// REV-334 CODEX-002: the run rule accepts the Windows reserved device names (con,
// nul, aux, prn, com1-9, lpt1-9), which cannot be a directory on Windows. The
// directory encoding escapes them one-to-one so they round-trip and the on-disk name
// is no longer a reserved name. (A Windows-only companion test creates the dir.)
func TestREV334_ReservedDeviceNameRunRoundTrip(t *testing.T) {
	reserved := []string{
		"con", "prn", "aux", "nul",
		"com1", "com5", "com9", "lpt1", "lpt5", "lpt9",
		"con.2", // a reserved first dot-segment with a suffix
	}
	for _, run := range reserved {
		t.Run(run, func(t *testing.T) {
			enc := encodeRunDir(run)
			if got := decodeRunDir(enc); got != run {
				t.Fatalf("round-trip failed: run %q -> enc %q -> dec %q", run, enc, got)
			}
			if isReservedDeviceName(enc) {
				t.Fatalf("encoded name %q is still a Windows reserved device name", enc)
			}
			// The encoding is canonical (the CODEX-004 listing guard relies on it).
			if enc != encodeRunDir(decodeRunDir(enc)) {
				t.Fatalf("encoding of %q is not canonical: %q", run, enc)
			}
			// Full Write/Read round-trip (directory creation works off Windows too).
			root := t.TempDir()
			path, err := Write(root, reviewRunRecord(run))
			if err != nil {
				t.Fatalf("write reserved run %q: %v", run, err)
			}
			got, err := Read(root, path)
			if err != nil {
				t.Fatalf("read reserved run %q: %v", run, err)
			}
			if got.Run != run {
				t.Fatalf("reserved run round-trip: got %q want %q", got.Run, run)
			}
		})
	}
}

// REV-334 CODEX-004: a non-canonical run directory (by-run/n.4) and the canonical
// encoding of the same run (by-run/n%2e4) both decode to n.4, which would let one
// logical run hold two notes. The enumerators must refuse the non-canonical name
// loudly and name it, not migrate it.
func TestREV334_ListRefusesNonCanonicalRunDir(t *testing.T) {
	root := t.TempDir()
	byRun := filepath.Join(layout.TriageDir(root), RunSubdir)
	for _, d := range []string{"n%2e4", "n.4"} { // canonical and non-canonical for run n.4
		if err := os.MkdirAll(filepath.Join(byRun, d), 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", d, err)
		}
	}
	if _, err := ListAll(root); err == nil {
		t.Fatal("ListAll must refuse a non-canonical run directory")
	} else if !strings.Contains(err.Error(), "canonical") {
		t.Fatalf("refusal should name the non-canonical directory; got %v", err)
	}
	if _, err := ListForTC(root, "tc-11111111"); err == nil {
		t.Fatal("ListForTC must refuse a non-canonical run directory")
	}
}

// REV-336 CLAUDE-001: a stray plain regular file directly under by-run/ (a .DS_Store,
// Thumbs.db or desktop.ini) is incidental clutter and must be SKIPPED, not refuse the
// whole store. The real run notes still list.
func TestREV336_StrayRegularFileUnderByRunIsSkipped(t *testing.T) {
	root := t.TempDir()
	if _, err := Write(root, reviewRunRecord("n24")); err != nil {
		t.Fatalf("write real note: %v", err)
	}
	byRun := filepath.Join(layout.TriageDir(root), RunSubdir)
	for _, junk := range []string{".DS_Store", "Thumbs.db", "desktop.ini"} {
		if err := os.WriteFile(filepath.Join(byRun, junk), []byte("junk"), 0o644); err != nil {
			t.Fatalf("write %s: %v", junk, err)
		}
	}
	refs, err := ListAll(root)
	if err != nil {
		t.Fatalf("ListAll must skip stray files, not refuse: %v", err)
	}
	if len(refs) != 1 {
		t.Fatalf("expected exactly the one real note, got %d refs", len(refs))
	}
	tcRefs, err := ListForTC(root, "tc-11111111")
	if err != nil {
		t.Fatalf("ListForTC must skip stray files, not refuse: %v", err)
	}
	found := false
	for _, r := range tcRefs {
		if r.Run == "n24" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the real n24 note must still be listed: %+v", tcRefs)
	}
}
