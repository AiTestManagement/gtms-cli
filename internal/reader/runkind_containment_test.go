//go:build !windows

package reader

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// CODEX-001: matchPrimePathRecord must resolve gtms/execution through the
// containment boundary and read only ordinary files, as LoadRunResults does. A
// symlinked directory pointing outside the project, a symlinked record, or a FIFO
// at a *.results.yaml name must all be passed over -- giving an unknown kind (ok
// false), with no hang and no failure of the plain view (AC7h). These need symlinks
// and FIFOs, which the build tag skips on Windows where they cannot be made.

func TestMatchPrimePathRecord_SymlinkedExecutionDirPassedOver(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	tcID := "tc-11111111"

	// gtms/execution is a symlink pointing OUTSIDE the project.
	if err := os.MkdirAll(filepath.Join(root, "gtms"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "gtms", "execution")); err != nil {
		t.Skipf("symlink not supported here: %v", err)
	}

	// Write a record+copy that WOULD match (they land in outside, through the symlink).
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", body)
	live := writeLive(t, root, tcID, body)

	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("a gtms/execution symlinked outside the project must be refused, giving ok=false")
	}
}

func TestMatchPrimePathRecord_SymlinkedRecordPassedOver(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"

	// A real, matching record+copy, then the record is replaced by a symlink to the
	// (renamed-aside) real file, so the only *.results.yaml entry is a symlink.
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", body)

	execDir := filepath.Join(root, "gtms", "execution")
	realRec := filepath.Join(execDir, "task-aaaaaaaa--"+tcID+".results.yaml")
	hidden := realRec + ".real" // does not end in .results.yaml, so it is not a candidate
	if err := os.Rename(realRec, hidden); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hidden, realRec); err != nil {
		t.Skipf("symlink not supported here: %v", err)
	}

	live := writeLive(t, root, tcID, body)
	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("a symlinked record must be passed over, giving ok=false")
	}
}

func TestMatchPrimePathRecord_FifoRecordPassedOverNoHang(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"

	execDir := filepath.Join(root, "gtms", "execution")
	if err := os.MkdirAll(execDir, 0755); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(execDir, "task-aaaaaaaa--"+tcID+".results.yaml")
	if err := syscall.Mkfifo(fifo, 0644); err != nil {
		t.Skipf("mkfifo not supported here: %v", err)
	}
	// A FIFO with no writer blocks on open: the Lstat guard must skip it before any
	// read. Run under a timeout so a regression (a blocking open) fails instead of
	// hanging the suite.
	live := writeLive(t, root, tcID, manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass"))
	done := make(chan bool, 1)
	go func() {
		_, _, ok := matchPrimePathRecord(root, tcID, live)
		done <- ok
	}()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("a FIFO record must be passed over, giving ok=false")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("matchPrimePathRecord hung on a FIFO record instead of passing it over")
	}
}
