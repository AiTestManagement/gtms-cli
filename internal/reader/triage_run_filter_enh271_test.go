package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/triage"
)

// ENH-271: the run filter on gtms triage --list. These tests pin the three
// claims a BATS acceptance test cannot cheaply prove at the reader boundary:
//   - the filter keeps only the asked-for run's notes, in the unfiltered order,
//     with each kept view's result comparison unchanged (AC1, AC2, AC5);
//   - a filter that matches no note reads no stored result, so a damaged result
//     file cannot stop the empty list (AC7a);
//   - the filter does not narrow the fail-closed read: a damaged note under any
//     run stops the list whichever run was asked for (AC11 / Decision 9).

// putTriageRunRecord writes a valid triage note carrying the given run name
// ("" for a no-run note) and returns its on-disk path so a test can damage it.
func putTriageRunRecord(t *testing.T, root, tc, fw, run, value, snapResult string) string {
	t.Helper()
	path, err := triage.Write(root, &triage.Record{
		Version:      triage.SchemaVersion,
		TestCaseID:   tc,
		Framework:    fw,
		Run:          run,
		Status:       triage.StatusActive,
		Value:        value,
		ClassifiedAt: "2026-08-27T09:00:00Z",
		Snapshot: triage.Snapshot{
			Task:   "task-" + tc + "-" + run,
			Result: snapResult,
		},
	})
	require.NoError(t, err)
	return path
}

func viewKeys(views []TriageView) []string {
	out := make([]string, 0, len(views))
	for _, v := range views {
		out = append(out, v.Record.TestCaseID+"/"+v.Record.Framework+"/"+v.Record.Run)
	}
	return out
}

func TestListTriage_RunFilter_SelectsOnlyThatRun(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	writeTriageSpec(t, root, "tc-22222222")

	// A no-run result for the no-run note, so its ResultChanged is a real value
	// (not nil) and the AC5 equality check below is meaningful.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats", Result: "pass"})

	putTriageRunRecord(t, root, "tc-11111111", "bats", "a", "environment", "fail")
	putTriageRunRecord(t, root, "tc-11111111", "bats", "b", "app-wrong", "fail")
	putTriageRunRecord(t, root, "tc-11111111", "bats", "", "test-wrong", "fail")
	putTriageRunRecord(t, root, "tc-22222222", "bats", "a", "environment", "fail")

	unfiltered, diags, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{})
	require.NoError(t, err)
	require.False(t, diags.Affected())
	require.Equal(t, []string{
		"tc-11111111/bats/", "tc-11111111/bats/a", "tc-11111111/bats/b", "tc-22222222/bats/a",
	}, viewKeys(unfiltered), "unfiltered order is (tc, framework, run) with the no-run note first")

	// AC1: --run a keeps only run-a notes, in the unfiltered order.
	runA, _, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{Active: true, Run: "a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"tc-11111111/bats/a", "tc-22222222/bats/a"}, viewKeys(runA))

	// AC2: --no-run keeps only the no-run note.
	noRun, _, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{Active: true, NoRun: true})
	require.NoError(t, err)
	require.Equal(t, []string{"tc-11111111/bats/"}, viewKeys(noRun))

	// AC5: each kept view is byte-for-byte the unfiltered view for the same note,
	// result comparison included. The no-run note's comparison is a real value.
	byKey := map[string]*bool{}
	for _, v := range unfiltered {
		byKey[v.Record.TestCaseID+"/"+v.Record.Framework+"/"+v.Record.Run] = v.ResultChanged
	}
	require.NotNil(t, noRun[0].ResultChanged, "the no-run note has a no-run result to compare with")
	assert.Equal(t, byKey["tc-11111111/bats/"], noRun[0].ResultChanged)
	for _, v := range runA {
		assert.Equal(t, byKey[v.Record.TestCaseID+"/bats/"+v.Record.Run], v.ResultChanged,
			"a note's result comparison must not change because it was listed by run")
	}
}

func TestListTriage_RunFilter_NoMatch_ReadsNoResult_AC7a(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	putTriageRunRecord(t, root, "tc-11111111", "bats", "a", "environment", "fail")

	// An unsafe result leaf: a DIRECTORY at a handoff path is refused by the
	// results scan (RefusedHandoffError), unlike a malformed regular file which is
	// silently skipped. So if the list scans .gtms/results the diagnostics are
	// Affected (BUG-209).
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results", "task-bbbb0002.handoff.yaml"), 0755))

	// Control: the unfiltered list DOES scan .gtms/results, so the unsafe leaf is
	// genuinely refusable. Without this the test below could pass for the wrong reason.
	_, ctrlDiags, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{})
	require.NoError(t, err)
	require.True(t, ctrlDiags.Affected(), "the damaged result file must be refusable when scanned")

	// AC7a: --no-run matches no note here, so no result is scanned and the damaged
	// file cannot make the list fail. Empty, clean diagnostics, no error.
	noRun, diags, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{Active: true, NoRun: true})
	require.NoError(t, err)
	assert.Empty(t, noRun)
	assert.False(t, diags.Affected(), "a run filter that matches no note must read no stored result")

	// AC7a: the same for --run z9 (a run no note carries).
	runZ9, diags, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{Active: true, Run: "z9"})
	require.NoError(t, err)
	assert.Empty(t, runZ9)
	assert.False(t, diags.Affected())
}

func TestListTriage_RunFilter_DamagedNoteStopsList_AC11(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")
	writeTriageSpec(t, root, "tc-22222222")

	putTriageRunRecord(t, root, "tc-11111111", "bats", "a", "environment", "fail")
	bPath := putTriageRunRecord(t, root, "tc-22222222", "bats", "b", "app-wrong", "fail")

	// Damage the run-b note. It is in the scope of a whole-project list.
	require.NoError(t, os.WriteFile(bPath, []byte("value: [\n"), 0644))

	// AC11 / Decision 9: a --run a list still reads every in-scope note first, so
	// the damaged run-b note stops the list although it is not run a.
	_, _, err := ListTriageWithDiagnostics(root, nil, "", false, TriageRunFilter{Active: true, Run: "a"})
	require.Error(t, err, "a damaged note under another run must stop a filtered list")
	assert.Contains(t, err.Error(), "tc-22222222", "the error names the damaged note's file")
}

// newTriageSnapshot builds a fresh testcase snapshot for the test-case list path,
// which resolves ownership and the orphan marker against one snapshot per call.
func newTriageSnapshot(t *testing.T, root string) *testcase.Snapshot {
	t.Helper()
	snap, err := testcase.NewSnapshot(root)
	require.NoError(t, err)
	return snap
}

// TestListTriageForTC_RunFilter mirrors the scope-list test on the test-case
// target path (ListTriageForTCWithSnapshot): the filter selects only the asked
// run's notes (AC1/AC2/AC5), and a filter that matches no note returns before the
// result overlay is built, so a damaged result file cannot stop the empty list
// (AC7a). It is the per-path twin the scope test does not cover (peer review L1).
func TestListTriageForTC_RunFilter(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")

	// A no-run result so the no-run note's ResultChanged is a real value (AC5).
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats", Result: "pass"})
	putTriageRunRecord(t, root, "tc-11111111", "bats", "a", "environment", "fail")
	putTriageRunRecord(t, root, "tc-11111111", "bats", "b", "app-wrong", "fail")
	putTriageRunRecord(t, root, "tc-11111111", "bats", "", "test-wrong", "fail")

	// AC1: --run a keeps only the run-a note.
	runA, _, err := ListTriageForTCWithSnapshot(newTriageSnapshot(t, root), root, "tc-11111111", "", false, TriageRunFilter{Active: true, Run: "a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"tc-11111111/bats/a"}, viewKeys(runA))

	// AC2/AC5: --no-run keeps only the no-run note, with a real result comparison.
	noRun, _, err := ListTriageForTCWithSnapshot(newTriageSnapshot(t, root), root, "tc-11111111", "", false, TriageRunFilter{Active: true, NoRun: true})
	require.NoError(t, err)
	require.Equal(t, []string{"tc-11111111/bats/"}, viewKeys(noRun))
	assert.NotNil(t, noRun[0].ResultChanged, "the no-run note has a no-run result to compare with")

	// An unsafe result leaf: a directory at a handoff path is refused when scanned.
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results", "task-bbbb0002.handoff.yaml"), 0755))

	// Control: an unfiltered test-case list scans .gtms/results, so the leaf is
	// genuinely refusable on this path too.
	_, ctrlDiags, err := ListTriageForTCWithSnapshot(newTriageSnapshot(t, root), root, "tc-11111111", "", false, TriageRunFilter{})
	require.NoError(t, err)
	require.True(t, ctrlDiags.Affected(), "the damaged result leaf must be refusable when scanned")

	// AC7a: --run z9 matches no note, so no result is scanned and the damaged leaf
	// cannot make the empty list fail.
	runZ9, diags, err := ListTriageForTCWithSnapshot(newTriageSnapshot(t, root), root, "tc-11111111", "", false, TriageRunFilter{Active: true, Run: "z9"})
	require.NoError(t, err)
	assert.Empty(t, runZ9)
	assert.False(t, diags.Affected(), "a run filter that matches no note must read no stored result")
}

// TestListTriageForTC_RunFilter_DamagedNoteStopsList_AC11 pins Decision 9 on the
// test-case path: a damaged in-scope note stops the filtered list although it is
// filed under a run other than the one asked for.
func TestListTriageForTC_RunFilter_DamagedNoteStopsList_AC11(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTriageSpec(t, root, "tc-11111111")

	putTriageRunRecord(t, root, "tc-11111111", "bats", "a", "environment", "fail")
	bPath := putTriageRunRecord(t, root, "tc-11111111", "bats", "b", "app-wrong", "fail")

	// Damage the run-b note. It belongs to tc-11111111, so it is in the scope of a
	// tc-11111111 list whichever run is asked for.
	require.NoError(t, os.WriteFile(bPath, []byte("value: [\n"), 0644))

	_, _, err := ListTriageForTCWithSnapshot(newTriageSnapshot(t, root), root, "tc-11111111", "", false, TriageRunFilter{Active: true, Run: "a"})
	require.Error(t, err, "a damaged note under another run must stop a filtered test-case list")
	assert.Contains(t, err.Error(), "tc-11111111", "the error names the damaged note's file")
}
