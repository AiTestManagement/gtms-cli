package importjunit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// TestIsNotThere locks the LINUX-001 fix: a remove/stat error that means the path
// does not exist includes ENOTDIR (a path under a non-directory parent, as on
// Linux when gtms/execution is a file), not just ENOENT.
func TestIsNotThere(t *testing.T) {
	if !isNotThere(syscall.ENOTDIR) {
		t.Error("ENOTDIR should be treated as not-there")
	}
	if !isNotThere(os.ErrNotExist) {
		t.Error("ErrNotExist should be treated as not-there")
	}
	if isNotThere(nil) {
		t.Error("nil is not not-there")
	}
	if isNotThere(syscall.EACCES) {
		t.Error("a permission error is a real error, not not-there")
	}
}

// TestWriteOne_TaskCreatePreservesPreexisting: when task.Create fails and the
// pending task path existed before the call, undo preserves and reports it rather
// than deleting an object this run did not create (CODEX-003 (a)).
func TestWriteOne_TaskCreatePreservesPreexisting(t *testing.T) {
	root := t.TempDir()
	orig := newTaskID
	newTaskID = func() string { return "task-deadbeef" }
	defer func() { newTaskID = orig }()

	tf := &task.TaskFile{ID: "task-deadbeef", Type: "execute", Target: "tc-11111111"}
	pendingPath := filepath.Join(root, "gtms", "tasks", "pending", tf.Filename())
	// Occupy the task path with a directory so task.Create's os.WriteFile fails and
	// the path "existed before".
	mustMkdir(t, pendingPath)

	werr := writeOne(root, Options{Framework: "fx", Run: "r1"},
		recordToWrite{tcID: "tc-11111111", outcome: "pass", summary: "s"},
		"2026-12-04T00:00:00Z", "")
	if werr == nil {
		t.Fatal("writeOne should fail when the task path is occupied")
	}
	if _, err := os.Lstat(pendingPath); err != nil {
		t.Fatalf("the pre-existing path must be preserved, not removed: %v", err)
	}
	if len(werr.leftBehind) == 0 {
		t.Fatal("the preserved task path must be reported in leftBehind")
	}
}

// seedProject builds a minimal project with one spec linked under framework "fx",
// enough for importjunit.Run to reach the write phase. It returns the project
// root and the test case id.
func seedProject(t *testing.T) (root, tcID string) {
	t.Helper()
	root = t.TempDir()
	tcID = "tc-11111111"

	casesDir := filepath.Join(root, "gtms", "test", "cases", "checkout")
	mustMkdir(t, casesDir)
	spec := "---\n" +
		"gtms_schema: \"test-case/v2\"\n" +
		"type: Test Case Spec\n" +
		"test_type: Functional\n" +
		"test_case_id: " + tcID + "\n" +
		"title: \"demo\"\n" +
		"requirement: \"REQ-1\"\n" +
		"priority: Medium\n" +
		"created: 2026-12-03\n" +
		"---\n\n## Test Objective\n\ndemo\n"
	mustWrite(t, filepath.Join(casesDir, tcID+"-demo.md"), spec)

	wiringDir := filepath.Join(root, "gtms", "automation", "wiring")
	mustMkdir(t, wiringDir)
	wiring := "testcase: " + tcID + "\n" +
		"testcase-hash: 39db7b5aaf49634c\n" +
		"framework: fx\n" +
		"adapter: fx-runner\n" +
		"artefact: tests/t.txt\n" +
		"artefact-hash: 73cb3858a687a849\n"
	mustWrite(t, filepath.Join(wiringDir, tcID+"--fx.wiring.yaml"), wiring)

	return root, tcID
}

func writeResults(t *testing.T, root, tcID string) string {
	t.Helper()
	path := filepath.Join(root, "results.xml")
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<testsuites><testsuite name="s">
  <testcase name="t" classname="c"><properties><property name="gtms" value="%s"/></properties></testcase>
</testsuite></testsuites>`, tcID)
	mustWrite(t, path, xml)
	return path
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runImport(root, file string) (Summary, error) {
	return Run(context.Background(), &config.Config{}, root, Options{
		File:      file,
		Framework: "fx",
		Run:       "r1",
		Target:    "checkout",
	})
}

// TestRun_HappyPath confirms the seeded project imports cleanly (so the failure
// tests below isolate the injected fault).
func TestRun_HappyPath(t *testing.T) {
	root, tcID := seedProject(t)
	file := writeResults(t, root, tcID)
	summary, err := runImport(root, file)
	if err != nil {
		t.Fatalf("happy path failed: %v", err)
	}
	if summary.TotalRecorded != 1 || summary.Recorded["pass"] != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	assertExecutionRecords(t, root, 1)
}

// TestRun_TaskFileWriteFails: the task file cannot be written (its status folder
// is occupied by a regular file). Nothing is recorded (AC3f, task-file point).
func TestRun_TaskFileWriteFails(t *testing.T) {
	root, tcID := seedProject(t)
	file := writeResults(t, root, tcID)
	mustMkdir(t, filepath.Join(root, "gtms", "tasks"))
	// Occupy gtms/tasks/pending with a regular file so task.Create's MkdirAll fails.
	mustWrite(t, filepath.Join(root, "gtms", "tasks", "pending"), "x")

	_, err := runImport(root, file)
	if err == nil {
		t.Fatal("expected a write failure")
	}
	assertNoHandoff(t, root)
	assertExecutionRecords(t, root, 0)
}

// TestRun_HandoffWriteFails: the handoff cannot be written (.gtms/results is a
// regular file). The task ends errored, no handoff and no execution record
// survive (AC3f, handoff point).
func TestRun_HandoffWriteFails(t *testing.T) {
	root, tcID := seedProject(t)
	file := writeResults(t, root, tcID)
	mustMkdir(t, filepath.Join(root, ".gtms"))
	mustWrite(t, filepath.Join(root, ".gtms", "results"), "x")

	_, err := runImport(root, file)
	if err == nil {
		t.Fatal("expected a write failure")
	}
	assertExecutionRecords(t, root, 0)
	assertErroredTask(t, root)
}

// TestRun_ExecutionRecordWriteFails: the execution record cannot be written
// (gtms/execution is a regular file). The handoff is removed and the task ends
// errored; the message says importing again is safe (AC3f, execution point).
func TestRun_ExecutionRecordWriteFails(t *testing.T) {
	root, tcID := seedProject(t)
	file := writeResults(t, root, tcID)
	mustMkdir(t, filepath.Join(root, "gtms"))
	mustWrite(t, filepath.Join(root, "gtms", "execution"), "x")

	_, err := runImport(root, file)
	if err == nil {
		t.Fatal("expected a write failure")
	}
	if !strings.Contains(err.Error(), "safe") {
		t.Errorf("message should say importing again is safe after a clean undo: %v", err)
	}
	assertNoHandoff(t, root)
	assertErroredTask(t, root)
}

// TestRun_UndoFails: the execution record fails AND the undo cannot remove the
// half-written records. The message names the files left behind and does NOT say
// importing again is safe (AC3f, undo-failure branch).
func TestRun_UndoFails(t *testing.T) {
	root, tcID := seedProject(t)
	file := writeResults(t, root, tcID)
	mustMkdir(t, filepath.Join(root, "gtms"))
	mustWrite(t, filepath.Join(root, "gtms", "execution"), "x")

	orig := removeFile
	removeFile = func(string) error { return fmt.Errorf("injected removal failure") }
	defer func() { removeFile = orig }()

	_, err := runImport(root, file)
	if err == nil {
		t.Fatal("expected a write failure")
	}
	if strings.Contains(err.Error(), "safe") {
		t.Errorf("message must NOT say safe when undo failed: %v", err)
	}
	if !strings.Contains(err.Error(), "by hand") {
		t.Errorf("message should name files to remove by hand: %v", err)
	}
}

// TestRun_FolderLinkEscapingTheTree: a symlink inside the target folder pointing
// to a spec OUTSIDE the cases tree must not smuggle that external spec's result
// in. The shared ADR-024 walk does not follow it, so the escaping spec's id is
// never recorded (the safety property behind AC3h's folder-link check).
//
// NOTE: AC3h says such a link should FAIL the import; the reused ADR-024
// machinery silently skips it instead. This is an open question for the owner
// (see the PRP / handoff). This test asserts the SAFETY property that holds today.
func TestRun_FolderLinkEscapingTheTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privilege on Windows")
	}
	root, tcID := seedProject(t)

	// An external spec whose id collides with nothing in-project but would be a
	// result if the walk followed the link.
	external := t.TempDir()
	extSpec := "---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: tc-99999999\ntitle: external\n---\n"
	mustWrite(t, filepath.Join(external, "tc-99999999-ext.md"), extSpec)

	link := filepath.Join(root, "gtms", "test", "cases", "checkout", "escape")
	if err := os.Symlink(external, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	// Import a file that mentions BOTH the legit in-folder tc and the external one.
	path := filepath.Join(root, "results.xml")
	xml := fmt.Sprintf(`<?xml version="1.0"?>
<testsuites><testsuite name="s">
  <testcase name="a"><properties><property name="gtms" value="%s"/></properties></testcase>
  <testcase name="b"><properties><property name="gtms" value="tc-99999999"/></properties></testcase>
</testsuite></testsuites>`, tcID)
	mustWrite(t, path, xml)

	summary, err := runImport(root, path)
	if err != nil {
		// A refusal is also acceptable (and would satisfy AC3h literally).
		return
	}
	// The escaping spec must never be recorded.
	for _, p := range listExecutionRecords(t, root) {
		if strings.Contains(p, "tc-99999999") {
			t.Fatalf("the external spec was recorded via the escaping link: %s", p)
		}
	}
	_ = summary
}

// partialMoveTask writes a task file in BOTH pending and complete (the state a
// task.Move leaves when it wrote the destination but could not remove the source
// -- CODEX-001), plus a handoff, and returns the task and the handoff path.
func partialMoveTask(t *testing.T, root string) (*task.TaskFile, string) {
	t.Helper()
	tf := &task.TaskFile{
		ID: "task-abc12345", Type: "execute", Target: "tc-11111111",
		Adapter: AdapterName, Status: "pending", Created: "2026-12-04T00:00:00Z",
		Framework: "fx", Run: "r1",
	}
	fname := tf.Filename()
	fm := "---\nid: " + tf.ID + "\ntype: execute\ntarget: " + tf.Target +
		"\nadapter: " + AdapterName + "\nstatus: pending\ncreated: \"2026-12-04T00:00:00Z\"\n---\nbody\n"
	for _, status := range []string{"pending", "complete"} {
		dir := filepath.Join(root, "gtms", "tasks", status)
		mustMkdir(t, dir)
		mustWrite(t, filepath.Join(dir, fname), fm)
	}
	resultsDir := filepath.Join(root, ".gtms", "results")
	mustMkdir(t, resultsDir)
	handoff := filepath.Join(resultsDir, tf.ID+".handoff.yaml")
	mustWrite(t, handoff, "task: "+tf.ID+"\n")
	return tf, handoff
}

// TestUndo_OrphanCompleteFromPartialMoveIsCleaned: after a partial task.Move
// leaves the task in both pending and complete, a clean undo cleans both and
// leaves the task only as an errored task (AC3f, CODEX-001).
func TestUndo_OrphanCompleteFromPartialMoveIsCleaned(t *testing.T) {
	root := t.TempDir()
	tf, handoff := partialMoveTask(t, root)
	fname := tf.Filename()

	werr := undo(root, tf, "pending", handoff, nil, fmt.Errorf("disk full"))
	if len(werr.leftBehind) != 0 {
		t.Fatalf("clean undo should leave nothing behind, got %v", werr.leftBehind)
	}
	assertNoFile(t, filepath.Join(root, "gtms", "tasks", "pending", fname))
	assertNoFile(t, filepath.Join(root, "gtms", "tasks", "complete", fname))
	assertNoHandoff(t, root)
	assertErroredTask(t, root)
}

// TestUndo_UnremovableSurvivorSuppressesSafeRetry: when undo cannot remove a
// surviving task file, it is reported in leftBehind and the stop message does
// NOT say importing again is safe (AC3f undo-failure branch, CODEX-001).
func TestUndo_UnremovableSurvivorSuppressesSafeRetry(t *testing.T) {
	root := t.TempDir()
	tf, handoff := partialMoveTask(t, root)

	orig := removeFile
	removeFile = func(string) error { return fmt.Errorf("held open by another process") }
	defer func() { removeFile = orig }()

	werr := undo(root, tf, "pending", handoff, nil, fmt.Errorf("disk full"))
	if len(werr.leftBehind) == 0 {
		t.Fatal("an unremovable survivor must be reported in leftBehind")
	}
	msg := formatWriteFailure("results.xml", tf.Target, 0, werr).Error()
	if strings.Contains(msg, "safe") {
		t.Errorf("message must NOT say importing again is safe when a survivor was left: %s", msg)
	}
	if !strings.Contains(msg, "by hand") {
		t.Errorf("message should name files to remove by hand: %s", msg)
	}
}

// TestWriteOne_HandoffCollisionLeavesExistingUntouched: a task-ID collision makes
// result.Create refuse the existing handoff; undo must NOT delete it (CODEX-001).
func TestWriteOne_HandoffCollisionLeavesExistingUntouched(t *testing.T) {
	root := t.TempDir()
	orig := newTaskID
	newTaskID = func() string { return "task-deadbeef" }
	defer func() { newTaskID = orig }()

	resultsDir := filepath.Join(root, ".gtms", "results")
	mustMkdir(t, resultsDir)
	existing := filepath.Join(resultsDir, "task-deadbeef.handoff.yaml")
	const existingContent = "task: task-deadbeef\ncommand: execute\nstatus: complete\nresult: pass\n"
	mustWrite(t, existing, existingContent)

	werr := writeOne(root, Options{Framework: "fx", Run: "r1"},
		recordToWrite{tcID: "tc-11111111", outcome: "pass", summary: "s"},
		"2026-12-04T00:00:00Z", "")
	if werr == nil {
		t.Fatal("writeOne should fail on a handoff collision")
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != existingContent {
		t.Errorf("the pre-existing handoff was modified by undo: %q", string(got))
	}
	// The failed import's own task must end as an errored task, not linger.
	assertErroredTask(t, root)
}

// TestUndo_ErrorTaskUnwritableIsReportedAndPreserved: when the move to the error
// folder fails, the task file is preserved (not deleted), reported in leftBehind,
// and the message says the errored task could not be written and is not safe to
// retry (CLAUDE-002 / CODEX-003).
func TestUndo_ErrorTaskUnwritableIsReportedAndPreserved(t *testing.T) {
	root := t.TempDir()
	tf := &task.TaskFile{
		ID: "task-abc12345", Type: "execute", Target: "tc-11111111",
		Adapter: AdapterName, Status: "pending", Created: "2026-12-04T00:00:00Z",
		Framework: "fx", Run: "r1",
	}
	fname := tf.Filename()
	pendingDir := filepath.Join(root, "gtms", "tasks", "pending")
	mustMkdir(t, pendingDir)
	fm := "---\nid: " + tf.ID + "\ntype: execute\ntarget: " + tf.Target +
		"\nstatus: pending\ncreated: \"2026-12-04T00:00:00Z\"\n---\nbody\n"
	pendingPath := filepath.Join(pendingDir, fname)
	mustWrite(t, pendingPath, fm)
	// Occupy gtms/tasks/error with a regular file so task.Move's MkdirAll fails.
	mustWrite(t, filepath.Join(root, "gtms", "tasks", "error"), "x")

	werr := undo(root, tf, "pending", "", nil, fmt.Errorf("disk full"))
	if werr.errorTaskWritten {
		t.Fatal("errorTaskWritten must be false when the error folder cannot be written")
	}
	if _, err := os.Lstat(pendingPath); err != nil {
		t.Fatalf("the task file must be preserved when the errored task cannot be written: %v", err)
	}
	if len(werr.leftBehind) == 0 {
		t.Fatal("the preserved task file must be reported in leftBehind")
	}
	msg := formatWriteFailure("results.xml", tf.Target, 0, werr).Error()
	if strings.Contains(msg, "safe") {
		t.Errorf("message must not say safe: %s", msg)
	}
	if !strings.Contains(msg, "could not be written") {
		t.Errorf("message should say the errored task could not be written: %s", msg)
	}
}

// TestRun_FolderQualifiedWrongFolderRefused: a folder-qualified single-test-case
// target whose spec does not live under the named folder is refused before
// anything is written (CLAUDE-001).
func TestRun_FolderQualifiedWrongFolderRefused(t *testing.T) {
	root, tcID := seedProject(t) // tcID lives under checkout/
	file := writeResults(t, root, tcID)
	_, err := Run(context.Background(), &config.Config{}, root, Options{
		File: file, Framework: "fx", Run: "r1", Target: "smoke/" + tcID,
	})
	if err == nil {
		t.Fatal("a folder-qualified target naming the wrong folder must be refused")
	}
	assertExecutionRecords(t, root, 0)
	assertNoHandoff(t, root)
}

// TestRun_FileErrorMessageHasNoControlChars: a missing-file path containing
// control characters must not leak them into the error message (CODEX-004).
func TestRun_FileErrorMessageHasNoControlChars(t *testing.T) {
	root := t.TempDir()
	badPath := "bad\x1b[31m\tname\n.xml" // missing file, with control characters
	_, err := Run(context.Background(), &config.Config{}, root, Options{
		File: badPath, Framework: "fx", Run: "r1",
	})
	if err == nil {
		t.Fatal("a missing file should fail the import")
	}
	for _, c := range err.Error() {
		if c < 0x20 || c == 0x7f {
			t.Fatalf("error message contains control character %#x: %q", c, err.Error())
		}
	}
}

// --- assertions ---

func assertNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Fatalf("file should not exist after undo: %s", path)
	}
}

func assertExecutionRecords(t *testing.T, root string, want int) {
	t.Helper()
	got := listExecutionRecords(t, root)
	if len(got) != want {
		t.Fatalf("want %d execution records, got %d: %v", want, len(got), got)
	}
}

func listExecutionRecords(t *testing.T, root string) []string {
	t.Helper()
	dir := filepath.Join(root, "gtms", "execution")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".results.yaml") {
			out = append(out, e.Name())
		}
	}
	return out
}

func assertNoHandoff(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, ".gtms", "results")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // no results dir -> no handoff
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".handoff.yaml") {
			t.Fatalf("a handoff survived a failed import: %s", e.Name())
		}
	}
}

func assertErroredTask(t *testing.T, root string) {
	t.Helper()
	errDir := filepath.Join(root, "gtms", "tasks", "error")
	entries, err := os.ReadDir(errDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected an errored task file in %s", errDir)
	}
	// It must NOT be in complete/ or pending/.
	for _, status := range []string{"complete", "pending"} {
		d := filepath.Join(root, "gtms", "tasks", status)
		es, _ := os.ReadDir(d)
		for _, e := range es {
			if strings.HasSuffix(e.Name(), ".md") {
				t.Fatalf("a task file was left in %s after a failed import: %s", status, e.Name())
			}
		}
	}
}
