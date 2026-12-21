package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-234: gtms triage --value must refuse to classify when the latest execute
// for a (test case, framework) pair errored and reported no result, and must
// write nothing. Because the latest result is the one classified, a fail
// followed by an errored run is refused too, and the older fail is never
// classified nor named in the message. See AC1-AC3 and tc-f85a9318 /
// tc-a9af5313 in gtms/test/cases/triage-errored-run-refused/.

// TestBUG234_ClassifyRefusesErroredRunWithoutResult covers AC1 (and AC10: by
// refusing before any record is built, the success line can never print an
// empty result).
func TestBUG234_ClassifyRefusesErroredRunWithoutResult(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	// Wiring plus one terminal execute handoff that errored with no result.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats", AdapterError: true})

	_, err := ClassifyTriage(root, "tc-11111111", "environment", "", "", "bats", "", triageTestValues())
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "errored and reported no result", "message must state the run errored with no result")
	assert.Contains(t, msg, "task-tc-11111111-bats", "message must name the errored run's task ID")
	assert.Contains(t, msg, "fail-exit-codes", "message must point at the Tier 1 remedy")

	_, statErr := os.Lstat(triageRecordPath(root, "tc-11111111", "bats"))
	assert.True(t, os.IsNotExist(statErr), "a refused classification must not write a record")
}

// TestBUG234_ClassifyRefusesLaterErroredRunNotEarlierFail covers AC3: a fail
// followed by an errored run with no result is refused the same way; the older
// fail is not classified and its task ID does not appear in the message.
func TestBUG234_ClassifyRefusesLaterErroredRunNotEarlierFail(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	// First: wiring + an earlier handoff that completed with result: fail.
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-11111111", Framework: "bats", Result: "fail",
		ExecutedAt: "2026-05-19T10:00:00Z",
	})
	// Then: a later handoff (distinct task) that errored with no result.
	_, err := result.Create(root, &result.ResultContract{
		Task:      "task-err-90000000",
		Command:   "execute",
		Target:    "tc-11111111",
		Adapter:   "bats-runner",
		Mode:      "sync",
		Created:   "2026-05-19T11:00:00Z",
		Framework: "bats",
		Completed: "2026-05-19T11:01:00Z",
		Status:    "error",
	})
	require.NoError(t, err)

	_, cerr := ClassifyTriage(root, "tc-11111111", "app-wrong", "", "", "bats", "", triageTestValues())
	require.Error(t, cerr)
	msg := cerr.Error()
	assert.Contains(t, msg, "errored and reported no result")
	assert.Contains(t, msg, "task-err-90000000", "message must name the LATEST (errored) run's task")
	assert.NotContains(t, msg, "task-tc-11111111-bats", "message must not name or offer the earlier fail")

	_, statErr := os.Lstat(triageRecordPath(root, "tc-11111111", "bats"))
	assert.True(t, os.IsNotExist(statErr), "a refused classification must not write a record")
}

// TestBUG234_ClassifyNamesLegacyRecordBeforeRefusing covers AC7 for --value
// (tc-9502e2c1 step 2): when a legacy record (otherwise valid, empty
// snapshot.result) is on disk and the latest run errored with no result,
// --value meets the record through the overwrite guard and reports it by name
// with the delete advice, rather than the errored-run refusal. The file is
// left unchanged.
func TestBUG234_ClassifyNamesLegacyRecordBeforeRefusing(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats", AdapterError: true})

	legacy := "version: 1\ntest_case_id: tc-11111111\nframework: bats\nstatus: active\nvalue: environment\n" +
		"classified_at: 2026-08-27T09:00:00Z\nsnapshot:\n  task: task-tc-11111111-bats\n  result: \"\"\n"
	path := triageRecordPath(root, "tc-11111111", "bats")
	writeFile(t, root, filepath.Join("gtms", "triage", "tc-11111111--bats.triage.yaml"), legacy)

	_, err := ClassifyTriage(root, "tc-11111111", "app-wrong", "", "", "bats", "", triageTestValues())
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "tc-11111111--bats.triage.yaml", "message must name the legacy file")
	assert.Contains(t, msg, "written against a run that reported no result")
	assert.Contains(t, msg, "delete the file")
	assert.NotContains(t, msg, "errored and reported no result", "the record is met first")

	got, rerr := os.ReadFile(path)
	require.NoError(t, rerr)
	assert.Equal(t, legacy, string(got), "the legacy record must be left unchanged")

	// Once deleted, the errored-run refusal applies and nothing is written.
	require.NoError(t, os.Remove(path))
	_, err = ClassifyTriage(root, "tc-11111111", "app-wrong", "", "", "bats", "", triageTestValues())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "errored and reported no result")
	_, statErr := os.Lstat(path)
	assert.True(t, os.IsNotExist(statErr), "a refused classification must not write a record")
}
