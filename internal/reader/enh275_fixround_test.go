package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-275 fix round (REV-377 + peer review): regressions for the four reader-side findings.

// writeExecTaskFile writes an execute task with a chosen adapter and status, so a test can
// place a pending/in-progress/error prime-path (Mode 3) execute task for a test case.
func writeExecTaskFile(t *testing.T, root, tc, statusDir, taskID, adapter string) {
	t.Helper()
	dir := filepath.Join(root, "gtms/tasks", statusDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := "---\nid: " + taskID + "\ntype: execute\ntarget: " + tc +
		"\nadapter: " + adapter + "\nstatus: " + statusDir +
		"\ncreated: 2026-12-08T00:00:00Z\nframework: manual\n---\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, taskID+"-execute-"+tc+".md"), []byte(content), 0o644))
}

func findEntry(entries []PipelineEntry, tc string) *PipelineEntry {
	for i := range entries {
		if entries[i].TestCaseID == tc {
			return &entries[i]
		}
	}
	return nil
}

func folderCount(t *testing.T, root, filter string) FolderSummaryEntry {
	t.Helper()
	sum, _, err := PipelineFolderSummaryWithDiagnostics(root, filter, false)
	require.NoError(t, err)
	require.Len(t, sum, 1, "fixture has one folder")
	return sum[0]
}

// TestENH275_ActiveTaskClassifiedFromTask (CLAUDE-002 / CODEX-002): an agent-recorded result
// plus a NEW in-progress prime-path (agent-execute) task. The active task is of unknown kind
// (Decision 8), classified from the task itself, not the prior result's framework:
//   - under --framework agent the task is hidden and the agent result's state is kept, in_flight 0;
//   - under --framework manual the task is shown, in_flight 1.
func TestENH275_ActiveTaskClassifiedFromTask(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-11111111"
	writeTCSpec(t, root, tc)
	body := manualBody(tc, "aaaaaaaaaaaaaaaa", "n2", "pass")
	// A committed agent result (run_kind agent) for the current manual result file.
	writeRecordAndCopy(t, root, "task-agent001", tc, "manual", "agent-execute", "claude-opus-5-5", "n2", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)
	// A new in-progress prime-path execute (unknown kind until it finishes).
	writeExecTaskFile(t, root, tc, "in-progress", "task-rerun01", "agent-execute")

	// --framework agent: the active task is hidden; the committed agent result shows.
	agentEntries, err := PipelineStatus(root, nil, "agent", true)
	require.NoError(t, err)
	ae := findEntry(agentEntries, tc)
	require.NotNil(t, ae)
	assert.False(t, ae.FilteredOut, "agent selects the agent-recorded result")
	assert.Equal(t, "complete", ae.ExecuteStatus, "the in-progress task is hidden under agent; the agent result's state is kept")
	assert.Equal(t, "pass", ae.LastResult)
	assert.Equal(t, 0, folderCount(t, root, "agent").InFlight, "in_flight is 0 under agent (the task is of unknown kind)")

	// --framework manual: the active unknown-kind task is shown.
	manualEntries, err := PipelineStatus(root, nil, "manual", true)
	require.NoError(t, err)
	me := findEntry(manualEntries, tc)
	require.NotNil(t, me)
	assert.False(t, me.FilteredOut, "manual shows the unknown-kind active task")
	assert.Equal(t, "in-progress", me.ExecuteStatus)
	assert.Equal(t, 1, folderCount(t, root, "manual").InFlight, "in_flight is 1 under manual")
}

// TestENH275_ScriptFilterSummaryExcludesPrimePath (CLAUDE-001 / PEER-002): under a script
// framework's filter the summary counts what the rows show -- no prime-path in-flight task
// and no manual coverage. A pending agent-execute task plus a primed (not filled) file give
// in_flight 0 and manual_prepared 0 under --framework bats.
func TestENH275_ScriptFilterSummaryExcludesPrimePath(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-22222222"
	writeTCSpec(t, root, tc)
	// A primed-but-not-filled manual result file (result empty).
	writeLive(t, root, tc, manualBody(tc, "bbbbbbbbbbbbbbbb", "", ""))
	// A pending prime-path execute task.
	writeExecTaskFile(t, root, tc, "pending", "task-pend01", "agent-execute")

	bats := folderCount(t, root, "bats")
	assert.Equal(t, 0, bats.InFlight, "a prime-path in-flight task is not counted under a script filter")
	assert.Equal(t, 0, bats.ManualPrepared, "manual coverage is not counted under a script filter")
	assert.Equal(t, 0, bats.ManualRecorded, "manual coverage is not counted under a script filter")

	// Sanity: with no filter the prime-path state DOES count (default view).
	none := folderCount(t, root, "")
	assert.Equal(t, 1, none.InFlight, "with no filter the in-flight prime-path task counts")
	assert.Equal(t, 1, none.ManualPrepared, "with no filter the primed file counts as prepared")
}

// TestENH275_MapJSONExecuteStatusUnfilteredForErroredRun (PEER-001): gtms map --json keeps
// each test case's execute_status as today under every filter. An errored prime-path run
// (a manual file with a result plus an errored execute task, no committed record) reads
// execute_status "error" with no filter and under --framework shell and --framework agent.
func TestENH275_MapJSONExecuteStatusUnfilteredForErroredRun(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-33333333"
	writeTCSpec(t, root, tc)
	writeLive(t, root, tc, manualBody(tc, "cccccccccccccccc", "n1", "fail"))
	// An errored prime-path run records no committed result; only the error task survives.
	writeExecTaskFile(t, root, tc, "error", "task-err01", "manual-execute")

	for _, fw := range []string{"", "shell", "agent", "manual"} {
		report, _, err := MapWithDiagnostics(root, nil, fw, fw != "")
		require.NoError(t, err, "fw=%q", fw)
		var found *MapEntry
		for i := range report.Unlinked {
			if report.Unlinked[i].TestCaseID == tc {
				found = &report.Unlinked[i]
			}
		}
		require.NotNil(t, found, "fw=%q: test case present in map", fw)
		assert.Equal(t, "error", found.ExecuteStatus, "fw=%q: map --json execute_status is unfiltered (as today)", fw)
		assert.Equal(t, "fail", found.LastResult, "fw=%q: map --json last_result is unfiltered", fw)
	}
}
