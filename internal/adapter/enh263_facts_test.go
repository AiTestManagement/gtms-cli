package adapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// ENH-263 / REV-391: the execution record carries the small facts about what ran.
// The script hash + artefact come from the pair the execute CAPTURED AT LAUNCH on the
// task file (tf.ArtefactPath / tf.ArtefactHash), never re-read from the link record at
// write time. These Go tests cover the writer for each path; the CLI acceptance specs
// in gtms/test/cases/execution-record-says-what-ran/ read the record end to end.

func enh263Task(id, tc, framework string) *task.TaskFile {
	return &task.TaskFile{
		ID:        id,
		Type:      "execute",
		Target:    tc,
		Adapter:   "act",
		Created:   "2026-12-12T10:00:00Z",
		Run:       "r1",
		Framework: framework,
	}
}

func enh263Read(t *testing.T, root, taskID, tc string) *execution.ResultsFile {
	t.Helper()
	path, err := execution.ResultsFilePath(root, taskID, tc)
	if err != nil {
		t.Fatalf("resolving record path: %v", err)
	}
	rf, err := execution.Read(path)
	if err != nil {
		t.Fatalf("reading record: %v", err)
	}
	return rf
}

func enh263WriteWiring(t *testing.T, root, tc, framework, artefact, hash string) {
	t.Helper()
	rec := &wiring.WiringRecord{
		TestCase:     tc,
		TestCaseHash: "0123456789abcdef",
		Framework:    framework,
		Adapter:      "act",
		Artefact:     artefact,
		ArtefactHash: hash,
	}
	if _, err := wiring.Write(root, rec); err != nil {
		t.Fatalf("writing wiring: %v", err)
	}
}

// AC1/AC2/AC5/Decision 8: a script result takes artefact + artefact_hash from the
// launch-captured pair on the task file, carries result_reported, and has no
// test_case_hash. An adapter-reported path/hash on the contract never wins.
func TestENH263_ScriptRecord_HashAndPathFromSavedPair(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631aaaa"
	tf := enh263Task("task-2631aaaa", tc, "shell")
	tf.ArtefactPath = "gtms/scripts/tc-2631aaaa.yaml"
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Result: "pass", Status: "complete",
		Summary: "s", Completed: "2026-12-12T10:00:01Z",
		// an adapter-reported path and a different hash must NOT win over the saved pair
		Artefact: "reports/other.txt", ArtefactHash: "ffffffffffffffff",
		GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	warns, err := WriteExecuteResultsFile(root, tf, rc, nil)
	if err != nil {
		t.Fatalf("writer: %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	rf := enh263Read(t, root, "task-2631aaaa", tc)
	if rf.Artefact != "gtms/scripts/tc-2631aaaa.yaml" {
		t.Fatalf("artefact = %q, want the saved launch path", rf.Artefact)
	}
	if rf.ArtefactHash != "aaaabbbbccccdddd" {
		t.Fatalf("artefact_hash = %q, want the saved launch hash", rf.ArtefactHash)
	}
	if rf.TestCaseHash != "" {
		t.Fatalf("a script record must carry no test_case_hash; got %q", rf.TestCaseHash)
	}
	if rf.Results[0].ResultReported == nil || !*rf.Results[0].ResultReported {
		t.Fatalf("result_reported = %v, want true", rf.Results[0].ResultReported)
	}
	if rf.GitCommit != "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" {
		t.Fatalf("git_commit = %q, want the handoff value", rf.GitCommit)
	}
}

// CLAUDE-001 / CODEX-001: the link record changing between launch and finalisation
// does not change the record -- it uses the launch-captured pair, never the current
// link record. (Models the background path, where the record is written much later.)
func TestENH263_ScriptRecord_LinkRecordChangeIgnored(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631aa02"
	// The link record now holds a DIFFERENT path and hash (a later link --refresh /
	// re-automate / drift accept by another shell).
	enh263WriteWiring(t, root, tc, "shell", "gtms/scripts/NEW.yaml", "9999888877776666")
	tf := enh263Task("task-2631aa02", tc, "shell")
	tf.ArtefactPath = "gtms/scripts/tc-2631aa02.yaml" // captured at launch
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Result: "pass", Status: "complete",
		Completed: "2026-12-12T10:00:01Z", GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("writer: %v", err)
	}
	rf := enh263Read(t, root, "task-2631aa02", tc)
	if rf.ArtefactHash != "aaaabbbbccccdddd" || rf.Artefact != "gtms/scripts/tc-2631aa02.yaml" {
		t.Fatalf("record used the current link record (%q/%q); it must use the launch pair", rf.Artefact, rf.ArtefactHash)
	}
}

// CLAUDE-003 / CODEX-001: with no saved pair, a script record carries NO artefact and
// NO artefact_hash -- never the adapter-reported path -- and the loss is reported.
func TestENH263_ScriptRecord_NoSavedPair_NoArtefactAndWarns(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631aa03"
	tf := enh263Task("task-2631aa03", tc, "shell") // no ArtefactPath/ArtefactHash
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Result: "pass", Status: "complete",
		Artefact: "reports/adapter-said-this.txt", Completed: "2026-12-12T10:00:01Z",
		GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	warns, err := WriteExecuteResultsFile(root, tf, rc, nil)
	if err != nil {
		t.Fatalf("writer: %v", err)
	}
	if len(warns) == 0 {
		t.Fatalf("expected a warning that the record carries no artefact/hash")
	}
	rf := enh263Read(t, root, "task-2631aa03", tc)
	if rf.Artefact != "" {
		t.Fatalf("artefact = %q, want empty (never the adapter path)", rf.Artefact)
	}
	if rf.ArtefactHash != "" {
		t.Fatalf("artefact_hash = %q, want empty", rf.ArtefactHash)
	}
}

// AC4/Decision 8: a prime-path result takes test_case_hash from the manual copy and
// carries no artefact_hash; the saved pair is irrelevant (not a script run).
func TestENH263_PrimeRecord_TestCaseHashFromCopy(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631bbbb"
	tf := enh263Task("task-2631bbbb", tc, "manual")
	tf.Adapter = "manual-execute"
	rc := &result.ResultContract{
		Framework: "manual", Adapter: "manual-execute", Result: "pass", Status: "complete",
		Completed: "2026-12-12T10:00:01Z",
		Artefact:  "gtms/manual/records/tc-2631bbbb--manual.result.yaml",
		GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	copyBytes := []byte("test_case_id: " + tc + "\ntest_case_hash: 1111222233334444\nframework: manual\nresult: pass\n")
	if _, err := WriteExecuteResultsFile(root, tf, rc, copyBytes); err != nil {
		t.Fatalf("writer: %v", err)
	}
	rf := enh263Read(t, root, "task-2631bbbb", tc)
	if rf.TestCaseHash != "1111222233334444" {
		t.Fatalf("test_case_hash = %q, want the manual copy value", rf.TestCaseHash)
	}
	if rf.ArtefactHash != "" {
		t.Fatalf("a prime-path record must carry no artefact_hash; got %q", rf.ArtefactHash)
	}
	if rf.Artefact != "gtms/manual/records/tc-2631bbbb--manual.result.yaml" {
		t.Fatalf("artefact = %q, want the manual result file", rf.Artefact)
	}
}

// AC5/Decision 9: an errored run that reported no result marks result_reported false.
func TestENH263_ResultReportedFalse_OnErroredNoResult(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631cccc"
	tf := enh263Task("task-2631cccc", tc, "shell")
	tf.ArtefactPath = "gtms/scripts/tc-2631cccc.yaml"
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Status: "error", Summary: "broke",
		Completed: "2026-12-12T10:00:01Z", GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("writer: %v", err)
	}
	rf := enh263Read(t, root, "task-2631cccc", tc)
	if rf.Results[0].Outcome != "error" {
		t.Fatalf("outcome = %q, want error", rf.Results[0].Outcome)
	}
	if rf.Results[0].ResultReported == nil || *rf.Results[0].ResultReported {
		t.Fatalf("result_reported = %v, want false", rf.Results[0].ResultReported)
	}
}

// AC6 / CLAUDE-002: git_commit present but dirty state unknown -> git_commit only, no
// git_dirty (never git_dirty: false).
func TestENH263_GitCommitOnly_WhenDirtyUnknown(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631c202"
	tf := enh263Task("task-2631c202", tc, "shell")
	tf.ArtefactPath = "gtms/scripts/tc-2631c202.yaml"
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Result: "pass", Status: "complete",
		Completed: "2026-12-12T10:00:01Z",
		GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
		// GitDirty deliberately nil: the dirty state is unknown.
	}
	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("writer: %v", err)
	}
	path, _ := execution.ResultsFilePath(root, "task-2631c202", tc)
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "git_commit:") {
		t.Fatalf("expected git_commit; got:\n%s", data)
	}
	if strings.Contains(string(data), "git_dirty") {
		t.Fatalf("git_dirty must be omitted when the dirty state is unknown; got:\n%s", data)
	}
}

// AC6/Decision 10 / CLAUDE-005: with no commit the record carries neither git value.
// Runs git, so it is skipped under -short and uses a folder outside any repository.
func TestENH263_NoCommit_NoGit(t *testing.T) {
	skipIfShort(t)
	root := t.TempDir()
	// Stop git from finding any repository above the temp folder, so HeadCommit fails
	// here exactly as it does in a fresh, uncommitted project.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	tc := "tc-2631dddd"
	tf := enh263Task("task-2631dddd", tc, "shell")
	tf.ArtefactPath = "gtms/scripts/tc-2631dddd.yaml"
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "shell", Adapter: "act", Result: "pass", Status: "complete",
		Completed: "2026-12-12T10:00:01Z",
		// no GitCommit, and root is outside any repository, so HeadCommit fails
	}
	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("writer: %v", err)
	}
	path, _ := execution.ResultsFilePath(root, "task-2631dddd", tc)
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "git_commit") || strings.Contains(string(data), "git_dirty") {
		t.Fatalf("record must carry neither git value with no commit; got:\n%s", data)
	}
}

// AC7/Decision 6: an import writes none of the five new fields, even though the task
// carries a saved pair and the handoff a commit.
func TestENH263_Import_WritesNoneOfTheNewFields(t *testing.T) {
	root := t.TempDir()
	tc := "tc-2631eeee"
	tf := enh263Task("task-2631eeee", tc, "fx")
	tf.Adapter = "import-junit"
	tf.ArtefactPath = "tests/tc-2631eeee.txt"
	tf.ArtefactHash = "aaaabbbbccccdddd"
	rc := &result.ResultContract{
		Framework: "fx", Adapter: "import-junit", Result: "pass", Status: "complete",
		Completed: "2026-12-12T10:00:01Z",
		GitCommit: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
	}
	if err := WriteImportResultsFile(root, tf, rc); err != nil {
		t.Fatalf("import writer: %v", err)
	}
	path, _ := execution.ResultsFilePath(root, "task-2631eeee", tc)
	data, _ := os.ReadFile(path)
	for _, k := range []string{"artefact_hash", "test_case_hash", "git_commit", "git_dirty", "result_reported"} {
		if strings.Contains(string(data), k) {
			t.Fatalf("an import record must carry no %s; got:\n%s", k, data)
		}
	}
}
