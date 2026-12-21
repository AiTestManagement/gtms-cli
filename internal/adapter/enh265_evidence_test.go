package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// ENH-265 AC8: the copy and the execution record are an all-or-nothing pair. These
// Go tests cover what the CLI cannot set up -- a save that fails at the copy alone
// and at the execution record alone, and a link where the copy should go -- because
// the file name carries a task ID chosen during the execute.

func enh265TaskAndContract(copyResult string) (*task.TaskFile, *result.ResultContract) {
	tf := &task.TaskFile{
		ID:      "task-aaaa1111",
		Type:    "execute",
		Target:  "tc-bbbb2222",
		Created: "2026-12-03T10:00:00Z",
		Run:     "a",
	}
	rc := &result.ResultContract{
		Framework: "manual",
		Adapter:   "manual-execute",
		Result:    copyResult,
		Status:    "complete",
		Completed: "2026-12-03T10:00:01Z",
	}
	return tf, rc
}

const enh265Copy = `test_case_id: tc-bbbb2222
test_case_hash: 0123456789abcdef
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    name: "Open the basket"
    status: pass
    notes: "RUN-A-NOTE"
`

func enh265Paths(t *testing.T, root string) (recordPath, copyPath string) {
	t.Helper()
	rp, err := execution.ResultsFilePath(root, "task-aaaa1111", "tc-bbbb2222")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := execution.ManualResultFilePath(root, "task-aaaa1111", "tc-bbbb2222")
	if err != nil {
		t.Fatal(err)
	}
	return rp, cp
}

func TestENH265_WriteManualPair_Success(t *testing.T) {
	root := t.TempDir()
	tf, rc := enh265TaskAndContract("pass")
	if _, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy)); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	recordPath, copyPath := enh265Paths(t, root)
	if _, err := os.Stat(recordPath); err != nil {
		t.Fatalf("execution record missing: %v", err)
	}
	got, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatalf("copy missing: %v", err)
	}
	if string(got) != enh265Copy {
		t.Fatalf("copy is not byte-identical:\n got %q\nwant %q", string(got), enh265Copy)
	}
}

func TestENH265_WriteManualPair_RecordAloneFailsLeavesNeither(t *testing.T) {
	root := t.TempDir()
	restore := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "record" {
			return errors.New("injected record failure")
		}
		return nil
	})
	defer restore()

	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	me, ok := AsManualEvidenceSaveError(err)
	if !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	recordPath, copyPath := enh265Paths(t, root)
	if me.Path != "gtms/execution/task-aaaa1111--tc-bbbb2222.results.yaml" {
		t.Fatalf("error should name the record path, got %q", me.Path)
	}
	assertAbsent(t, recordPath)
	assertAbsent(t, copyPath)
}

func TestENH265_WriteManualPair_CopyAloneFailsLeavesNeither(t *testing.T) {
	root := t.TempDir()
	restore := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "copy" {
			return errors.New("injected copy failure")
		}
		return nil
	})
	defer restore()

	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	me, ok := AsManualEvidenceSaveError(err)
	if !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	if me.Path != "gtms/execution/task-aaaa1111--tc-bbbb2222.manual-result.yaml" {
		t.Fatalf("error should name the copy path, got %q", me.Path)
	}
	recordPath, copyPath := enh265Paths(t, root)
	// CODEX-002: the copy is written first, so its failure means the record is never
	// written; neither is left.
	assertAbsent(t, recordPath)
	assertAbsent(t, copyPath)
}

// CODEX-002: when the record write fails, the copy (written first) is removed so
// neither is left.
func TestENH265_WriteManualPair_RecordFailRemovesCopy(t *testing.T) {
	root := t.TempDir()
	restore := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "record" {
			return errors.New("injected record failure")
		}
		return nil
	})
	defer restore()
	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	me, ok := AsManualEvidenceSaveError(err)
	if !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	if me.Path != "gtms/execution/task-aaaa1111--tc-bbbb2222.results.yaml" {
		t.Fatalf("error should name the record path, got %q", me.Path)
	}
	recordPath, copyPath := enh265Paths(t, root)
	assertAbsent(t, recordPath)
	assertAbsent(t, copyPath)
	// CODEX-002 (one-user-reachable): the atomic record write leaves no partial
	// final record and no stray temp file (a partial record would stop every
	// gtms status --run under ENH-243).
	entries, _ := os.ReadDir(filepath.Dir(recordPath))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".results.yaml") {
			t.Fatalf("no partial/temp record should remain, found %q", e.Name())
		}
	}
}

// CODEX-002: a removal failure during rollback is folded into the returned error,
// and the orphan copy (which no reader takes for a recorded result) remains.
func TestENH265_WriteManualPair_RecordFailAndRemoveFail(t *testing.T) {
	root := t.TempDir()
	restoreWrite := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "record" {
			return errors.New("injected record failure")
		}
		return nil
	})
	defer restoreWrite()
	restoreRemove := InjectPairRemoveFailureForTest(func() error {
		return errors.New("injected remove failure")
	})
	defer restoreRemove()
	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	if _, ok := AsManualEvidenceSaveError(err); !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	if !strings.Contains(err.Error(), "removing the orphan copy") {
		t.Fatalf("error should mention the failed removal, got %q", err.Error())
	}
	recordPath, copyPath := enh265Paths(t, root)
	assertAbsent(t, recordPath)
	// The orphan copy remains because removal failed; it is never read for a
	// recorded result (no execution record names it).
	if _, serr := os.Stat(copyPath); serr != nil {
		t.Fatalf("the orphan copy should remain after a failed removal: %v", serr)
	}
}

// A link where the copy should go is a save failure; nothing is written through it.
func TestENH265_WriteManualPair_LinkAtCopyPathFails(t *testing.T) {
	root := t.TempDir()
	recordPath, copyPath := enh265Paths(t, root)
	if err := os.MkdirAll(filepath.Dir(copyPath), 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(copyPath), "elsewhere.yaml")
	if err := os.WriteFile(target, []byte("x: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, copyPath); err != nil {
		t.Skipf("cannot create a symlink on this platform/privilege: %v", err)
	}
	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	if _, ok := AsManualEvidenceSaveError(err); !ok {
		t.Fatalf("a link at the copy path must fail the save, got %v", err)
	}
	assertAbsent(t, recordPath)
	// The symlink's target is untouched (nothing written through it).
	b, _ := os.ReadFile(target)
	if string(b) != "x: 1\n" {
		t.Fatalf("the link target was written through: %q", string(b))
	}
}

// An earlier result's pair is untouched when a later result's save fails.
func TestENH265_WriteManualPair_EarlierResultUntouched(t *testing.T) {
	root := t.TempDir()
	// First result succeeds.
	tf1 := &task.TaskFile{ID: "task-cccc3333", Type: "execute", Target: "tc-bbbb2222", Created: "2026-12-03T10:00:00Z", Run: "a"}
	rc1 := &result.ResultContract{Framework: "manual", Adapter: "manual-execute", Result: "pass", Status: "complete", Completed: "2026-12-03T10:00:01Z"}
	if _, err := WriteExecuteResultsFile(root, tf1, rc1, []byte(enh265Copy)); err != nil {
		t.Fatalf("first result should succeed: %v", err)
	}
	rp1, _ := execution.ResultsFilePath(root, "task-cccc3333", "tc-bbbb2222")
	cp1, _ := execution.ManualResultFilePath(root, "task-cccc3333", "tc-bbbb2222")
	recBefore, _ := os.ReadFile(rp1)
	copyBefore, _ := os.ReadFile(cp1)

	// Second result fails at the copy.
	restore := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "copy" {
			return errors.New("injected copy failure")
		}
		return nil
	})
	defer restore()
	tf2, rc2 := enh265TaskAndContract("pass")
	_, tf2SaveErr := WriteExecuteResultsFile(root, tf2, rc2, []byte(enh265Copy))
	if _, ok := AsManualEvidenceSaveError(tf2SaveErr); !ok {
		t.Fatal("second result should fail")
	}

	recAfter, _ := os.ReadFile(rp1)
	copyAfter, _ := os.ReadFile(cp1)
	if string(recBefore) != string(recAfter) || string(copyBefore) != string(copyAfter) {
		t.Fatal("the earlier result's files were changed")
	}
}

// A result GTMS records as an error itself gets no copy (Decision 3).
func TestENH265_ErrorOutcomeMakesNoCopy(t *testing.T) {
	root := t.TempDir()
	tf, rc := enh265TaskAndContract("")
	rc.Result = ""
	rc.Status = "error"
	rc.Summary = "invalid result value"
	if _, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy)); err != nil {
		t.Fatalf("an error outcome still writes the execution record: %v", err)
	}
	_, copyPath := enh265Paths(t, root)
	assertAbsent(t, copyPath)
}

// CLAUDE-001 (REV-347): a failed Close on the copy removes the copy, so a failed
// save leaves neither file.
func TestENH265_WriteManualPair_CopyCloseFailLeavesNeither(t *testing.T) {
	root := t.TempDir()
	restore := InjectPairWriteFailureForTest(func(stage string) error {
		if stage == "copy-close" {
			return errors.New("injected close failure")
		}
		return nil
	})
	defer restore()
	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	me, ok := AsManualEvidenceSaveError(err)
	if !ok {
		t.Fatalf("want *ManualEvidenceSaveError, got %v", err)
	}
	if me.Path != "gtms/execution/task-aaaa1111--tc-bbbb2222.manual-result.yaml" {
		t.Fatalf("error should name the copy path, got %q", me.Path)
	}
	recordPath, copyPath := enh265Paths(t, root)
	assertAbsent(t, copyPath)
	assertAbsent(t, recordPath)
}

// CODEX-002 (REV-348): the final manual execution record mode respects the umask.
// Unix-only test lives in enh265_evidence_unix_test.go (needs syscall.Umask).

// CODEX-001: a linked execution directory (or a linked folder above it inside the
// project) is refused; nothing is written through it.
func TestENH265_WriteManualPair_LinkedExecutionDirRefused(t *testing.T) {
	root := t.TempDir()
	execDir := filepath.Join(root, "gtms", "execution")
	if err := os.MkdirAll(filepath.Join(root, "gtms"), 0755); err != nil {
		t.Fatal(err)
	}
	// Make gtms/execution a symlink to an external directory.
	external := t.TempDir()
	if err := os.Symlink(external, execDir); err != nil {
		t.Skipf("cannot create a directory symlink on this platform/privilege: %v", err)
	}
	tf, rc := enh265TaskAndContract("pass")
	_, err := WriteExecuteResultsFile(root, tf, rc, []byte(enh265Copy))
	if _, ok := AsManualEvidenceSaveError(err); !ok {
		t.Fatalf("a linked execution directory must refuse the save, got %v", err)
	}
	// Nothing was written into the external target.
	entries, _ := os.ReadDir(external)
	if len(entries) != 0 {
		t.Fatalf("nothing should be written through the linked execution dir; found %d entries", len(entries))
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Fatalf("expected %s to be absent", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("unexpected stat error for %s: %v", path, err)
	}
}
