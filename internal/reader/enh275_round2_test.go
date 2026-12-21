package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-275 fix round 2 (REV-378): CODEX-001/002 and TP-001/002.

func writeExecTaskAt(t *testing.T, root, tc, statusDir, taskID, adapter, created string) {
	t.Helper()
	dir := filepath.Join(root, "gtms/tasks", statusDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := "---\nid: " + taskID + "\ntype: execute\ntarget: " + tc +
		"\nadapter: " + adapter + "\nstatus: " + statusDir +
		"\ncreated: " + created + "\nframework: manual\n---\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, taskID+"-execute-"+tc+".md"), []byte(content), 0o644))
}

// TestENH275_ScriptTaskDoesNotLeakIntoRunKindViews (CODEX-001): a test case wired to a script
// framework that also has a selected prime-path result, plus a script execute task
// (in-progress / pending / errored), must under a run-kind filter show the prime-path result
// and NOT count the script task in in_flight.
func TestENH275_ScriptTaskDoesNotLeakIntoRunKindViews(t *testing.T) {
	for _, taskStatus := range []string{"in-progress", "pending", "error"} {
		t.Run(taskStatus, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
			tc := "tc-11111111"
			writeTCSpec(t, root, tc)
			// A committed person prime-path result (the current manual result).
			body := manualBody(tc, "aaaaaaaaaaaaaaaa", "n1", "pass")
			writeRecordAndCopy(t, root, "task-person01", tc, "manual", "manual-execute", "Sam Tester", "n1", "pass", "2026-12-07T02:10:00Z", body)
			writeLive(t, root, tc, body)
			// The same test case is ALSO wired to a script framework, with a script execute task.
			seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "shell", Adapter: "act"})
			writeExecTaskFile(t, root, tc, taskStatus, "task-script1", "act")

			// --framework manual: the person result shows; the script task does not count.
			man, err := PipelineStatus(root, nil, "manual", true)
			require.NoError(t, err)
			me := findEntry(man, tc)
			require.NotNil(t, me)
			assert.False(t, me.FilteredOut, "the person result is selected under manual")
			assert.Equal(t, "pass", me.LastResult)
			assert.Equal(t, "complete", me.ExecuteStatus, "the script task must not overwrite the prime-path result")
			assert.Equal(t, 0, folderCount(t, root, "manual").InFlight, "a script task must not count in in_flight under manual")

			// --framework agent: a person result is not selected -> dash; the script task still
			// does not count.
			ag, err := PipelineStatus(root, nil, "agent", true)
			require.NoError(t, err)
			ae := findEntry(ag, tc)
			require.NotNil(t, ae)
			assert.True(t, ae.FilteredOut, "a person result is not selected under agent")
			assert.Equal(t, 0, folderCount(t, root, "agent").InFlight, "a script task must not count in in_flight under agent")
		})
	}
}

// TestENH275_CompletedScriptTaskDoesNotHidePrimePathError (CODEX-001): a completed script
// execute task newer than a prime-path error on the same test case must not suppress the error
// under --framework manual (the script task is left out of the run-kind view before precedence).
func TestENH275_CompletedScriptTaskDoesNotHidePrimePathError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-22222222"
	writeTCSpec(t, root, tc)
	// A primed manual result with a filled value; the prime-path run errored (no committed
	// record), so the error comes from a Mode-3 error task.
	writeLive(t, root, tc, manualBody(tc, "bbbbbbbbbbbbbbbb", "n1", "fail"))
	writeExecTaskAt(t, root, tc, "error", "task-merr01", "manual-execute", "2026-12-08T00:00:00Z")
	// A COMPLETED script task, newer than the error.
	writeExecTaskAt(t, root, tc, "complete", "task-sok01", "act", "2026-12-08T01:00:00Z")

	man, err := PipelineStatus(root, nil, "manual", true)
	require.NoError(t, err)
	me := findEntry(man, tc)
	require.NotNil(t, me)
	assert.False(t, me.FilteredOut, "the unknown-kind errored prime-path run is shown under manual")
	assert.Equal(t, "error", me.ExecuteStatus, "a newer completed script task must not hide the prime-path error under manual")
}

// TestENH275_MapManualJSONLastResultEqualsNoFilter (CODEX-002): with an in-progress Mode-3
// rerun over an earlier agent result, gtms map --framework manual --json last_result must equal
// the no-filter value (Decision 11: map --json short fields unchanged under every filter).
func TestENH275_MapManualJSONLastResultEqualsNoFilter(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-33333333"
	writeTCSpec(t, root, tc)
	body := manualBody(tc, "cccccccccccccccc", "n2", "pass")
	writeRecordAndCopy(t, root, "task-agent01", tc, "manual", "agent-execute", "claude-opus-5-5", "n2", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)
	writeExecTaskFile(t, root, tc, "in-progress", "task-rerun01", "agent-execute")

	findMap := func(fw string, strict bool) MapEntry {
		report, _, err := MapWithDiagnostics(root, nil, fw, strict)
		require.NoError(t, err)
		for i := range report.Unlinked {
			if report.Unlinked[i].TestCaseID == tc {
				return report.Unlinked[i]
			}
		}
		t.Fatalf("fw=%q: test case not found in map", fw)
		return MapEntry{}
	}
	noFilter := findMap("", false)
	manual := findMap("manual", true)
	assert.Equal(t, noFilter.LastResult, manual.LastResult, "map --json last_result must be unchanged under --framework manual")
	assert.Equal(t, "pass", noFilter.LastResult, "the no-filter map last_result is the committed agent result")
}

// TestENH275_FilteredOutDetailDropsRunName (TP-001): the detail of a test case the filter does
// not select shows a dash with no run name -- its result carriers, including Run, are cleared.
func TestENH275_FilteredOutDetailDropsRunName(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-44444444"
	writeTCSpec(t, root, tc)
	body := manualBody(tc, "dddddddddddddddd", "n1", "pass")
	writeRecordAndCopy(t, root, "task-person01", tc, "manual", "manual-execute", "Sam Tester", "n1", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)

	// --framework agent does not select a person result: the detail dashes, with no run name.
	detail, err := PipelineDetail(root, tc, "agent", true)
	require.NoError(t, err)
	assert.True(t, detail.FilteredOut)
	assert.Equal(t, "none", detail.ExecuteStatus)
	assert.Equal(t, "", detail.Run, "TP-001: a filtered-out detail must not carry the run name")
}

// TestManualNoteSelectedByFilter (TP-002): a manual-stored triage note follows the RESULT the
// filter selects, not the note's stored framework. The full behaviour is pinned by the BATS
// spec tc-bad429f8; this pins the predicate the attach uses.
func TestManualNoteSelectedByFilter(t *testing.T) {
	cases := []struct {
		filter     string
		filteredO  bool
		selectedFw string
		want       bool
	}{
		{"", false, "", true},            // no filter: attaches (BUG-193)
		{"", true, "", true},             // no filter: always
		{"agent", false, "manual", true}, // agent selects the agent-kind prime-path result
		{"agent", true, "", false},       // agent does not select a person/unknown result
		{"manual", false, "manual", true},// manual selects a person/unknown result
		{"manual", true, "", false},      // manual does not select an agent result
		{"shell", false, "shell", false}, // a script filter never attaches the manual note
		{"bats", true, "", false},
	}
	for _, c := range cases {
		if got := manualNoteSelectedByFilter(c.filter, c.filteredO, c.selectedFw); got != c.want {
			t.Errorf("manualNoteSelectedByFilter(%q,%v,%q) = %v, want %v", c.filter, c.filteredO, c.selectedFw, got, c.want)
		}
	}
}
