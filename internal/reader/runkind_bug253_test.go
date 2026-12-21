package reader

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-253: the plain views of gtms status and gtms map must open only the execution
// records of the test cases they show, and list gtms/execution at most once per
// command. These tests count the listings and opens through the primeIndexListDir /
// primeIndexReadRec seams (AC1-AC4) -- the "counting reader" AC2 calls for -- and
// prove the Decision-4 gate on the index (AC7, AC8).

// countingSeams swaps the index seams for counting versions for the life of the
// test; the real os.ReadDir / os.ReadFile still run underneath, so behaviour is
// unchanged. It returns the listing count and per-record-name open counts.
type countingSeams struct {
	listCalls int
	reads     map[string]int
}

func installCountingSeams(t *testing.T) *countingSeams {
	t.Helper()
	cs := &countingSeams{reads: map[string]int{}}
	origList, origRead := primeIndexListDir, primeIndexReadFile
	primeIndexListDir = func(dir string) ([]os.DirEntry, error) {
		cs.listCalls++
		return origList(dir)
	}
	primeIndexReadFile = func(abs string) ([]byte, error) {
		cs.reads[filepath.Base(abs)]++
		return origRead(abs)
	}
	t.Cleanup(func() { primeIndexListDir, primeIndexReadFile = origList, origRead })
	return cs
}

func writeTCSpec(t *testing.T, root, tc string) {
	t.Helper()
	writeFile(t, root, filepath.Join("gtms/test/cases", "checkout", tc+".md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: "+tc+"\n---\n")
}

// bug253Project builds the record's fixture: a folder of test cases of each kind
// (a prime-path manual result with no wiring, a script result, one not run), plus a
// large number of execution records for a test case the view does not show.
func bug253Project(t *testing.T, outOfViewRecords int) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// In-view: a manual prime-path result with no wiring (opens its own record).
	writeTCSpec(t, root, "tc-aaaa1111")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-aaaa1111", Framework: "manual", Result: "pass"})
	writeExecutionResult(t, root, "task-a1a1a1a1", "tc-aaaa1111", "manual", "pass", "2026-07-30T12:00:00Z")

	// In-view: a script result (wired, non-manual: no prime-path read).
	writeTCSpec(t, root, "tc-bbbb2222")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-bbbb2222", Framework: "bats", Result: "pass"})

	// In-view: not run (spec only).
	writeTCSpec(t, root, "tc-cccc3333")

	// Out of view: many records for a test case that has NO spec, so no view shows it.
	for i := 0; i < outOfViewRecords; i++ {
		writeExecutionResult(t, root, fmt.Sprintf("task-0f0f%04d", i), "tc-0f0f0f0f", "manual", "pass", "2026-07-30T12:00:00Z")
	}
	return root
}

func assertNoOutOfViewReads(t *testing.T, reads map[string]int) {
	t.Helper()
	for name := range reads {
		if strings.Contains(name, "tc-0f0f0f0f") {
			t.Fatalf("an out-of-view record was opened: %s (AC2)", name)
		}
	}
}

// TestBUG253_Status_ReadsOnlyItsOwnRecords: AC1 (list once), AC2 (no out-of-view
// open), AC3 (each in-view record opened at most once, incl. the no-wiring row that
// took two scans before and the ENH-170 match).
func TestBUG253_Status_ReadsOnlyItsOwnRecords(t *testing.T) {
	root := bug253Project(t, 200)
	cs := installCountingSeams(t)

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 3)

	assert.Equal(t, 1, cs.listCalls, "AC1: gtms/execution is listed at most once per command")
	assertNoOutOfViewReads(t, cs.reads)
	for name, n := range cs.reads {
		assert.LessOrEqualf(t, n, 1, "AC3: %s opened more than once", name)
	}
	// The one in-view manual prime-path record IS opened, exactly once, even though
	// the no-wiring row drives two time/run joins and the ENH-170 match.
	assert.Equal(t, 1, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"],
		"AC3: the no-wiring prime-path record is opened exactly once across both joins and the match")
}

// TestBUG253_Map_ReadsOnlyItsOwnRecords: the same for gtms map (AC1-AC3), which
// builds its rows through the same buildPipelineEntry.
func TestBUG253_Map_ReadsOnlyItsOwnRecords(t *testing.T) {
	root := bug253Project(t, 200)
	cs := installCountingSeams(t)

	report, _, err := MapWithDiagnostics(root, nil, "", false)
	require.NoError(t, err)
	require.NotNil(t, report)

	assert.Equal(t, 1, cs.listCalls, "AC1: gtms map lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	for name, n := range cs.reads {
		assert.LessOrEqualf(t, n, 1, "AC3: %s opened more than once", name)
	}
}

// TestBUG253_StatusSingleTestCase_ReadsOnlyItsOwnRecords: the single-test-case path
// (PipelineDetail) lists once and opens only that test case's own record (AC1-AC3).
func TestBUG253_StatusSingleTestCase_ReadsOnlyItsOwnRecords(t *testing.T) {
	root := bug253Project(t, 200)
	cs := installCountingSeams(t)

	detail, err := PipelineDetail(root, "tc-aaaa1111", "", false)
	require.NoError(t, err)
	require.NotNil(t, detail)

	assert.Equal(t, 1, cs.listCalls, "AC1: the single-test-case view lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	assert.Equal(t, 1, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"],
		"AC3: the shown test case's record is opened exactly once across both joins and the match")
	// No record named for another test case was opened.
	for name := range cs.reads {
		assert.Truef(t, strings.HasSuffix(name, "--tc-aaaa1111.results.yaml"),
			"AC2: a record not named for the shown test case was opened: %s", name)
	}
}

// TestBUG253_NoPrimePathResult_OpensNothing: AC4 -- a plain view with no prime-path
// result opens no execution record at all, even with many records present; the same
// for an empty folder.
func TestBUG253_NoPrimePathResult_OpensNothing(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	// Specs with no manual result (one wired script, one not run) -> no prime-path row.
	writeTCSpec(t, root, "tc-bbbb2222")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-bbbb2222", Framework: "bats", Result: "pass"})
	writeTCSpec(t, root, "tc-cccc3333")
	// Many execution records are present but belong to no shown test case.
	for i := 0; i < 200; i++ {
		writeExecutionResult(t, root, fmt.Sprintf("task-0f0f%04d", i), "tc-0f0f0f0f", "manual", "pass", "2026-07-30T12:00:00Z")
	}

	cs := installCountingSeams(t)
	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Empty(t, cs.reads, "AC4: a view with no prime-path result opens no execution record")

	// A folder that holds no test case also opens nothing.
	empty := t.TempDir()
	writeFile(t, empty, "gtms.config", "project:\n  name: x\n  repo: x\n")
	for i := 0; i < 50; i++ {
		writeExecutionResult(t, empty, fmt.Sprintf("task-0f0f%04d", i), "tc-0f0f0f0f", "manual", "pass", "2026-07-30T12:00:00Z")
	}
	cs2 := installCountingSeams(t)
	entries2, err := PipelineStatus(empty, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries2, 0)
	assert.Empty(t, cs2.reads, "AC4: an empty folder opens no execution record")
}

// TestBUG253_Gate_NameMismatchAndMultiRowPassedOver: AC8 / Decision 4 on the index
// -- a record whose file name names one test case but whose row names another, and a
// record with more than one row, are passed over by the plain-view index (no
// candidate), while a well-formed record of the test case is still found.
func TestBUG253_Gate_NameMismatchAndMultiRowPassedOver(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// A well-formed record of tc-aaaa1111 (one row, name agrees).
	writeExecutionResult(t, root, "task-good1111", "tc-aaaa1111", "manual", "pass", "2026-07-30T12:00:00Z")

	// A record NAMED for tc-aaaa1111 but whose single row is for tc-bbbb2222.
	writeFile(t, root, filepath.Join("gtms/execution", "task-mis00001--tc-aaaa1111.results.yaml"),
		"schema_version: \"1.0\"\ntask_id: task-mis00001\nframework: manual\ncompleted_at: 2026-07-30T13:00:00Z\nresults:\n  - tc_id: tc-bbbb2222\n    outcome: pass\n")

	// A record named for tc-aaaa1111 with TWO result rows.
	writeFile(t, root, filepath.Join("gtms/execution", "task-two00001--tc-aaaa1111.results.yaml"),
		"schema_version: \"1.0\"\ntask_id: task-two00001\nframework: manual\ncompleted_at: 2026-07-30T14:00:00Z\nresults:\n  - tc_id: tc-aaaa1111\n    outcome: pass\n  - tc_id: tc-aaaa1111\n    outcome: fail\n")

	idx := newPrimeRecordIndex(root)
	cands := idx.candidatesForTC("tc-aaaa1111")
	require.Len(t, cands, 1, "only the well-formed record is a candidate; the mismatch and the two-row record are passed over")
	require.Equal(t, "task-good1111", cands[0].rf.TaskID)

	// lastRunAt returns only the well-formed record's time (13:00/14:00 are passed over).
	runAt, _, _, _ := idx.lastRunAt("tc-aaaa1111", "pass")
	assert.Equal(t, "2026-07-30T12:00:00Z", runAt,
		"the name-mismatch (13:00) and two-row (14:00) records must not supply the time")
}

// TestBUG253_UnreadableRecordPassedOver: AC7 -- an unreadable record of a shown test
// case is passed over and the plain view does not fail.
func TestBUG253_UnreadableRecordPassedOver(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTCSpec(t, root, "tc-aaaa1111")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-aaaa1111", Framework: "manual", Result: "pass"})
	// The only execution record of the shown test case is not valid YAML.
	writeFile(t, root, filepath.Join("gtms/execution", "task-bad00001--tc-aaaa1111.results.yaml"),
		"{{{ not yaml\n")

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err, "AC7: an unreadable record must not fail the plain view")
	require.Len(t, entries, 1)
	assert.Equal(t, "pass", entries[0].LastResult, "the manual result file still supplies the outcome")
	assert.Empty(t, entries[0].LastRunAt, "the unreadable committed record supplies no time")
}

// TestBUG253_Match_DamagedRecordNeverWinsTheKind: CLAUDE-001 -- the ENH-170 match
// must keep passing over a damaged execution record even though the relaxed
// Decision-4 gate (for the time/run join) now admits it. Four damaged records, each
// with a matching kept copy and NEWER than one valid record, must not win: the valid
// record decides the adapter and name.
func TestBUG253_Match_DamagedRecordNeverWinsTheKind(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")

	// One valid record (older), agent-execute.
	writeRecordAndCopy(t, root, "task-valid000", tcID, "manual", "agent-execute", "claude-opus-5-5", "n1", "pass", "2026-12-07T02:10:00Z", body)

	exec := filepath.Join("gtms/execution")
	writeCopy := func(task string) {
		writeFile(t, root, filepath.Join(exec, task+"--"+tcID+".manual-result.yaml"), body)
	}
	// Each damaged record is NEWER (later completed_at) and carries a matching copy, so
	// without the strict gate resulttime.More would pick it.
	// schema_version not one GTMS writes.
	writeFile(t, root, filepath.Join(exec, "task-dmg00001--"+tcID+".results.yaml"),
		"schema_version: \"9.9\"\ntask_id: task-dmg00001\nframework: manual\nadapter: agent-execute\nexecuted_by: bot\nrun: n1\ncompleted_at: 2026-12-07T05:00:00Z\nresults:\n  - tc_id: "+tcID+"\n    outcome: pass\n")
	writeCopy("task-dmg00001")
	// A second YAML document appended.
	writeFile(t, root, filepath.Join(exec, "task-dmg00002--"+tcID+".results.yaml"),
		"schema_version: \"0.1\"\ntask_id: task-dmg00002\nframework: manual\nadapter: agent-execute\nexecuted_by: bot\nrun: n1\ncompleted_at: 2026-12-07T06:00:00Z\nresults:\n  - tc_id: "+tcID+"\n    outcome: pass\n---\nextra: document\n")
	writeCopy("task-dmg00002")
	// completed_at not a time.
	writeFile(t, root, filepath.Join(exec, "task-dmg00003--"+tcID+".results.yaml"),
		"schema_version: \"0.1\"\ntask_id: task-dmg00003\nframework: manual\nadapter: agent-execute\nexecuted_by: bot\nrun: n1\ncompleted_at: not a time\nresults:\n  - tc_id: "+tcID+"\n    outcome: pass\n")
	writeCopy("task-dmg00003")
	// No top-level adapter.
	writeFile(t, root, filepath.Join(exec, "task-dmg00004--"+tcID+".results.yaml"),
		"schema_version: \"0.1\"\ntask_id: task-dmg00004\nframework: manual\nrun: n1\ncompleted_at: 2026-12-07T07:00:00Z\nresults:\n  - tc_id: "+tcID+"\n    outcome: pass\n")
	writeCopy("task-dmg00004")

	live := writeLive(t, root, tcID, body)
	adapter, name, ok := matchPrimePathRecord(root, tcID, live)
	require.True(t, ok, "the valid record must still match")
	assert.Equal(t, "agent-execute", adapter, "a damaged record must never win the kind (CLAUDE-001)")
	assert.Equal(t, "claude-opus-5-5", name, "the older VALID record decides the name, not a newer damaged one")
}

// TestBUG253_MapSingleTarget_ReadsOnlyItsGroup: CODEX-001 -- `gtms map <tc-id>`
// prints only the target's requirement group, so it must open execution records only
// for that group, never for a prime-path test case in another requirement group (AC2).
func TestBUG253_MapSingleTarget_ReadsOnlyItsGroup(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// Target group REQ-A: a prime-path manual result.
	writeFile(t, root, filepath.Join("gtms/test/cases", "tc-aaaa1111.md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: tc-aaaa1111\ntitle: A\nrequirement: REQ-A\n---\n")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-aaaa1111", Framework: "manual", Result: "pass"})
	writeExecutionResult(t, root, "task-a1a1a1a1", "tc-aaaa1111", "manual", "pass", "2026-07-30T12:00:00Z")

	// Another group REQ-B: a prime-path manual result whose record must NOT be opened.
	writeFile(t, root, filepath.Join("gtms/test/cases", "tc-bbbb2222.md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: tc-bbbb2222\ntitle: B\nrequirement: REQ-B\n---\n")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-bbbb2222", Framework: "manual", Result: "pass"})
	writeExecutionResult(t, root, "task-b2b2b2b2", "tc-bbbb2222", "manual", "pass", "2026-07-30T12:00:00Z")

	snap := mustSnapshot(t, root)
	cs := installCountingSeams(t)
	report, targetErr, _, err := MapTargetDiagnosticsWithSnapshot(snap, root, "tc-aaaa1111", "", false)
	require.NoError(t, err)
	require.NoError(t, targetErr)
	require.NotNil(t, report)

	assert.Equal(t, 1, cs.listCalls, "AC1: gtms map <tc-id> lists gtms/execution at most once")
	assert.Equal(t, 0, cs.reads["task-b2b2b2b2--tc-bbbb2222.results.yaml"],
		"AC2: map <tc-id> must not open a record of a test case in another requirement group")
	assert.Equal(t, 1, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"],
		"AC3: the target group's record is opened exactly once")
}
