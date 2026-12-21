package importjunit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/aitestmanagement/gtms-cli/internal/adapter"
	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/id"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// removeFile is the file-removal used during undo. It is a package variable so a
// test can make the undo itself fail (AC3f undo-failure branch), mirroring the
// var persistUpdate = result.Update seam in internal/adapter/terminal.go.
var removeFile = os.Remove

// newTaskID generates the task ID for one recorded result. It is a package
// variable so a test can pin the ID (e.g. to stage a handoff collision, CODEX-001).
var newTaskID = func() string { return "task-" + id.New() }

// isNotThere reports whether a remove/stat error means the path does not exist.
// On Linux, acting on a path UNDER a non-directory parent (e.g. when gtms/execution
// is a regular file) returns ENOTDIR rather than ENOENT, so a path that genuinely
// does not exist would otherwise be reported as left behind (LINUX-001). Treat
// ENOTDIR the same as not-exist.
func isNotThere(err error) bool {
	if err == nil {
		return false
	}
	return os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR)
}

// recordWriteError describes a failure while writing one result's three records.
// leftBehind names files the undo could not clean up (or must preserve), and
// errorTaskWritten reports whether the failed test case ended in the expected
// clean task state: for an undo, that the errored task naming the cause was
// written; for a STEP 1 (task.Create) failure it is true, since no committed task
// needed an errored copy. A clean (safe-retry) failure is leftBehind empty AND
// errorTaskWritten.
type recordWriteError struct {
	cause            error
	leftBehind       []string
	errorTaskWritten bool
}

func (e *recordWriteError) Error() string { return e.cause.Error() }
func (e *recordWriteError) Unwrap() error { return e.cause }

// writeOne writes the three records for one result as a finished execute, all or
// nothing (Decision 3a, 3c). On a failure after the task file is created it undoes
// the half-written set: no completed handoff and no execution record survive for
// the test case, and the task file, if written, ends as an errored task naming
// the cause.
func writeOne(projectRoot string, opts Options, r recordToWrite, recordedTime, branch string) *recordWriteError {
	taskID := newTaskID()
	tf := &task.TaskFile{
		ID:         taskID,
		Type:       "execute",
		Target:     r.tcID,
		Adapter:    AdapterName,
		Status:     "pending",
		Created:    recordedTime,
		Branch:     branch,
		Framework:  opts.Framework,
		Run:        opts.Run,
		ExecutedAt: r.timeRan,
	}

	// STEP 1: task file (pending). task.Create uses os.WriteFile, which can create
	// or truncate the file before returning an error (CODEX-003), so clean up a
	// partial pending task -- but only when it did not exist before this call. The
	// fresh random task ID makes "did not exist before" a safe proof that any file
	// now there is ours to remove; a pre-existing file is preserved and reported.
	pendingPath := filepath.Join(layout.TasksDir(projectRoot), "pending", tf.Filename())
	taskExistedBefore := fileExists(pendingPath)
	if _, err := task.Create(projectRoot, tf, ""); err != nil {
		var leftBehind []string
		if taskExistedBefore {
			leftBehind = append(leftBehind, pendingPath)
		} else if rmErr := removeFile(pendingPath); rmErr != nil && !isNotThere(rmErr) {
			leftBehind = append(leftBehind, pendingPath)
		}
		return &recordWriteError{cause: fmt.Errorf("writing the task file: %w", err), leftBehind: leftBehind, errorTaskWritten: true}
	}
	onDisk := "pending"

	// STEP 2: handoff, written complete in one shot (status complete + result).
	rc := &result.ResultContract{
		Task:       taskID,
		Command:    "execute",
		Target:     r.tcID,
		Adapter:    AdapterName,
		Mode:       "sync",
		Created:    recordedTime,
		Status:     "complete",
		Result:     r.outcome,
		Summary:    r.summary,
		Completed:  recordedTime,
		Framework:  opts.Framework,
		Run:        result.RunLabel(opts.Run),
		ExecutedAt: result.ExecutedAtLabel(r.timeRan),
	}
	resultPath := result.ResultPath(projectRoot, taskID)
	if _, err := result.Create(projectRoot, rc); err != nil {
		// result.Create writes through writeHandoff, which stages to
		// `<handoff>.tmp-<hex>` and renames it (BUG-209), so a failed Create leaves
		// nothing partial and refuses an existing/unsafe handoff without touching
		// it. We created no handoff here, so undo is given no handoff path to remove
		// (CODEX-001 / TR-3).
		return undo(projectRoot, tf, onDisk, "", nil, fmt.Errorf("writing the handoff: %w", err))
	}

	// STEP 3: move the task to complete.
	if err := task.Move(projectRoot, tf, "complete"); err != nil {
		return undo(projectRoot, tf, onDisk, resultPath, nil, fmt.Errorf("completing the task file: %w", err))
	}
	onDisk = "complete"

	// STEP 4: the committed execution record. ENH-263 Decision 6: an import does not
	// know which file ran, what state the code was in, or whether a run reported a
	// result, so it uses the import entry, which writes none of the five new fields.
	if err := adapter.WriteImportResultsFile(projectRoot, tf, rc); err != nil {
		execPath, _ := execution.ResultsFilePath(projectRoot, taskID, r.tcID)
		return undo(projectRoot, tf, onDisk, resultPath, []string{execPath}, fmt.Errorf("writing the execution record: %w", err))
	}

	return nil
}

// undo removes the half-written handoff and execution record THIS run created
// (handoffPath is empty when result.Create refused, so a refused handoff is never
// touched -- CODEX-001), then settles the task file.
//
// task.Move writes the destination before removing the source, so a failed source
// remove can leave a task file in BOTH pending and complete (CODEX-001). Before
// deleting any pending/complete copy, undo reads the errored task back and checks
// it names the cause (CODEX-003): only then is a pending/complete copy an orphan
// safe to remove. If the errored task cannot be read or does not name the cause
// (a failed or partial move to error), the surviving copy is the only record of
// the failed test case -- it is preserved, reported in leftBehind, and
// errorTaskWritten is false, so the caller says the errored task could not be
// written and does not claim a safe retry (CLAUDE-002 / CODEX-003).
func undo(projectRoot string, tf *task.TaskFile, onDisk, handoffPath string, execPaths []string, cause error) *recordWriteError {
	var leftBehind []string

	if handoffPath != "" {
		if err := removeFile(handoffPath); err != nil && !isNotThere(err) {
			leftBehind = append(leftBehind, handoffPath)
		}
	}
	for _, p := range execPaths {
		if err := removeFile(p); err != nil && !isNotThere(err) {
			leftBehind = append(leftBehind, p)
		}
	}

	tf.Status = onDisk
	tf.Error = sanitizeControl(cause.Error())
	_ = task.Move(projectRoot, tf, "error")

	fname := tf.Filename()
	tasksDir := layout.TasksDir(projectRoot)
	errorPath := filepath.Join(tasksDir, "error", fname)

	errorTaskWritten := false
	if et, rerr := task.Read(errorPath); rerr == nil && et.Status == "error" && et.Error == tf.Error {
		errorTaskWritten = true
	}

	for _, status := range []string{"pending", "complete"} {
		p := filepath.Join(tasksDir, status, fname)
		if !fileExists(p) {
			continue
		}
		if errorTaskWritten {
			if err := removeFile(p); err != nil && !isNotThere(err) {
				leftBehind = append(leftBehind, p)
			}
		} else {
			// Preserve the only surviving record; do not delete it.
			leftBehind = append(leftBehind, p)
		}
	}

	return &recordWriteError{cause: cause, leftBehind: leftBehind, errorTaskWritten: errorTaskWritten}
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// formatWriteFailure builds the import's stop message (Decision 3c / AC3f). It
// says importing again is safe ONLY when the undo was clean: no files were left
// behind AND the failed test case ended in the expected clean task state.
func formatWriteFailure(safeFile, tcID string, recordedBefore int, werr *recordWriteError) error {
	count := "no results were recorded before it"
	if recordedBefore == 1 {
		count = "1 result was recorded before it"
	} else if recordedBefore > 1 {
		count = fmt.Sprintf("%d results were recorded before it", recordedBefore)
	}

	if len(werr.leftBehind) == 0 && werr.errorTaskWritten {
		return fmt.Errorf("importing %s stopped while recording %s: %v. %s. Importing the same file again once the cause is fixed is safe",
			safeFile, tcID, werr.cause, count)
	}

	msg := fmt.Sprintf("importing %s stopped while recording %s: %v. %s.", safeFile, tcID, werr.cause, count)
	if !werr.errorTaskWritten {
		msg += " The errored task recording the cause could not be written."
	}
	if len(werr.leftBehind) > 0 {
		msg += " These files could not be cleaned up and should be removed by hand before importing again: " + strings.Join(werr.leftBehind, ", ") + "."
	}
	return errors.New(msg)
}
