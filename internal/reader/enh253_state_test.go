package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// ENH-253: the four-valued recording state of a prime-path result file. These Go
// tests cover the AC6 / AC6a rows an acceptance test cannot set up cleanly (the
// unusable record/copy pairs), plus the folder-state counts (AC13) and the read-count
// discipline (AC16). The command-line paths are pinned by the canonical specs in
// gtms/test/cases/result-file-filled-or-recorded/.

// enh253State builds the shared index and returns manualResultState for tc, exactly as
// buildPipelineEntry does on the plain path.
func enh253State(t *testing.T, root, tc string) string {
	t.Helper()
	mr := scanManualByTC(root)[tc]
	idx := newPrimeRecordIndex(root)
	return manualResultState(root, tc, mr, idx)
}

// enh253Project seeds a minimal manual project.
func enh253Project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	return root
}

func TestENH253State_NoFileAndPrepared(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-11111111")
	// No result file at all.
	assert.Equal(t, "", enh253State(t, root, "tc-11111111"), "no result file -> no state (AC1)")

	// Primed, no result typed in.
	writeLive(t, root, "tc-11111111", "test_case_id: tc-11111111\nframework: manual\nresult:\n")
	assert.Equal(t, ManualStatePrepared, enh253State(t, root, "tc-11111111"), "empty result -> prepared (AC1)")
}

func TestENH253State_RecordedAndFilledBasics(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-rec00001")
	writeTCSpec(t, root, "tc-fil00001")

	// Recorded: live file byte-matches the kept copy of a strictValid manual record.
	body := manualBody("tc-rec00001", "hhhhhhhhhhhhhhhh", "a", "pass")
	writeRecordAndCopy(t, root, "task-rec00001", "tc-rec00001", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, "tc-rec00001", body)
	assert.Equal(t, ManualStateRecorded, enh253State(t, root, "tc-rec00001"), "match -> recorded (AC1)")

	// Filled: a result typed in, no execution record at all.
	writeLive(t, root, "tc-fil00001", manualBody("tc-fil00001", "hhhhhhhhhhhhhhhh", "", "pass"))
	assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-fil00001"), "typed in, no record -> filled (AC6a)")
}

// TestENH253State_UnknownRows covers the AC6 rows that make a filled file unknown:
// a plausible record with no usable copy, and a record that cannot be read at all.
func TestENH253State_UnknownRows(t *testing.T) {
	t.Run("plausible record, no kept copy", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-11111111")
		body := manualBody("tc-11111111", "hhhhhhhhhhhhhhhh", "a", "pass")
		// record under run a, same result, NO copy (copyBody "").
		writeRecordAndCopy(t, root, "task-aaaa0001", "tc-11111111", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", "")
		writeLive(t, root, "tc-11111111", body)
		assert.Equal(t, ManualStateUnknown, enh253State(t, root, "tc-11111111"))
	})

	t.Run("file with no run against a record under a run, no copy", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-22222222")
		writeRecordAndCopy(t, root, "task-aaaa0002", "tc-22222222", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", "")
		writeLive(t, root, "tc-22222222", manualBody("tc-22222222", "hhhhhhhhhhhhhhhh", "", "pass"))
		assert.Equal(t, ManualStateUnknown, enh253State(t, root, "tc-22222222"), "no-run file is compatible with any run (AC6)")
	})

	t.Run("record present, kept copy unreadable", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-33333333")
		body := manualBody("tc-33333333", "hhhhhhhhhhhhhhhh", "a", "pass")
		writeRecordAndCopy(t, root, "task-aaaa0003", "tc-33333333", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
		// Corrupt the kept copy so it cannot be read.
		copyPath := filepath.Join(layout.ExecutionDir(root), "task-aaaa0003"+execution.ManualResultFileSuffix("tc-33333333"))
		require.NoError(t, os.WriteFile(copyPath, []byte("not: [yaml"), 0644))
		writeLive(t, root, "tc-33333333", body)
		assert.Equal(t, ManualStateUnknown, enh253State(t, root, "tc-33333333"))
	})

	t.Run("execution record cannot be read at all", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-44444444")
		// A *.results.yaml named for the test case whose bytes are not valid YAML.
		recPath := filepath.Join(layout.ExecutionDir(root), "task-aaaa0004--tc-44444444.results.yaml")
		require.NoError(t, os.MkdirAll(layout.ExecutionDir(root), 0755))
		require.NoError(t, os.WriteFile(recPath, []byte("not: [yaml"), 0644))
		writeLive(t, root, "tc-44444444", manualBody("tc-44444444", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateUnknown, enh253State(t, root, "tc-44444444"), "an unreadable record always counts (AC6)")
	})

	t.Run("record and copy disagree on the result", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-55555555")
		// record pass, but the kept copy says fail -> the pair disagrees (ENH-265).
		recordBody := manualBody("tc-55555555", "hhhhhhhhhhhhhhhh", "a", "pass")
		copyBody := manualBody("tc-55555555", "hhhhhhhhhhhhhhhh", "a", "fail")
		writeRecordAndCopy(t, root, "task-aaaa0005", "tc-55555555", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", copyBody)
		writeLive(t, root, "tc-55555555", recordBody)
		assert.Equal(t, ManualStateUnknown, enh253State(t, root, "tc-55555555"))
	})
}

// TestENH253State_FilledRows covers the AC6a rows: a record that could NOT be the
// file's record leaves it filled.
func TestENH253State_FilledRows(t *testing.T) {
	t.Run("record of another result", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-11111111")
		writeRecordAndCopy(t, root, "task-bbbb0001", "tc-11111111", "manual", "manual-execute", "Sam", "a", "fail", "2026-12-07T02:10:00Z", "")
		writeLive(t, root, "tc-11111111", manualBody("tc-11111111", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-11111111"), "a fail record cannot be the record of a pass file")
	})

	t.Run("record under another run than the file names", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-22222222")
		writeRecordAndCopy(t, root, "task-bbbb0002", "tc-22222222", "manual", "manual-execute", "Sam", "b", "pass", "2026-12-07T02:10:00Z", "")
		writeLive(t, root, "tc-22222222", manualBody("tc-22222222", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-22222222"))
	})

	t.Run("record whose run reported no result", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-33333333")
		no := false
		rf := &execution.ResultsFile{
			SchemaVersion: "0.1", TaskID: "task-bbbb0003", Framework: "manual",
			Adapter: "manual-execute", ExecutedBy: "Sam", Run: "a",
			StartedAt: "2026-12-07T02:10:00Z", CompletedAt: "2026-12-07T02:10:00Z",
			Results: []execution.TestResult{{TCID: "tc-33333333", Outcome: "pass", ResultReported: &no}},
		}
		_, err := execution.Write(root, rf)
		require.NoError(t, err)
		writeLive(t, root, "tc-33333333", manualBody("tc-33333333", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-33333333"), "result_reported:false recorded nothing (ENH-263)")
	})

	t.Run("record of another framework", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-44444444")
		writeRecordAndCopy(t, root, "task-bbbb0004", "tc-44444444", "shell", "act", "Sam", "a", "pass", "2026-12-07T02:10:00Z", "")
		writeLive(t, root, "tc-44444444", manualBody("tc-44444444", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-44444444"))
	})

	t.Run("record whose row names another test case", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-55555555")
		// File named for tc-55555555 but whose row's tc_id is tc-00000000 -> the name
		// disagrees with the content, so it is not a record of this test case (AC6a).
		recPath := filepath.Join(layout.ExecutionDir(root), "task-bbbb0005--tc-55555555.results.yaml")
		require.NoError(t, os.MkdirAll(layout.ExecutionDir(root), 0755))
		rec := "schema_version: \"0.1\"\ntask_id: task-bbbb0005\nframework: manual\nadapter: manual-execute\ncompleted_at: 2026-12-07T02:10:00Z\nresults:\n  - tc_id: tc-00000000\n    outcome: pass\n"
		require.NoError(t, os.WriteFile(recPath, []byte(rec), 0644))
		writeLive(t, root, "tc-55555555", manualBody("tc-55555555", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-55555555"))
	})

	t.Run("usable copy, live edited after the record", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-66666666")
		body := manualBody("tc-66666666", "hhhhhhhhhhhhhhhh", "a", "pass")
		writeRecordAndCopy(t, root, "task-bbbb0006", "tc-66666666", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
		// Live file edits the step notes: the usable pair no longer matches the live file.
		edited := manualBody("tc-66666666", "hhhhhhhhhhhhhhhh", "a", "pass")
		edited += "extra: changed\n"
		writeLive(t, root, "tc-66666666", edited)
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-66666666"), "a usable pair that simply does not match the live file is filled, not unknown")
	})

	t.Run("orphan kept copy with no record", func(t *testing.T) {
		root := enh253Project(t)
		writeTCSpec(t, root, "tc-77777777")
		require.NoError(t, os.MkdirAll(layout.ExecutionDir(root), 0755))
		copyPath := filepath.Join(layout.ExecutionDir(root), "task-bbbb0007"+execution.ManualResultFileSuffix("tc-77777777"))
		require.NoError(t, os.WriteFile(copyPath, []byte(manualBody("tc-77777777", "hhhhhhhhhhhhhhhh", "a", "pass")), 0644))
		writeLive(t, root, "tc-77777777", manualBody("tc-77777777", "hhhhhhhhhhhhhhhh", "a", "pass"))
		assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-77777777"), "a kept copy with no record is not a record")
	})
}

// TestENH253State_InvalidResultValueIsFilled covers AC17b: a result: value that is not
// a valid result is still "filled" (something is typed in, nothing was recorded).
func TestENH253State_InvalidResultValueIsFilled(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-11111111")
	writeLive(t, root, "tc-11111111", "test_case_id: tc-11111111\nframework: manual\nresult: maybe\n")
	assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-11111111"))
}

// TestENH253State_FolderCountsAllFour covers AC13: the plain folder summary counts each
// state, with manual_recorded only for a truly recorded result.
func TestENH253State_FolderCountsAllFour(t *testing.T) {
	root := enh253Project(t)
	dir := filepath.Join("gtms", "test", "cases", "demo")
	for _, tc := range []string{"tc-11111111", "tc-22222222", "tc-33333333", "tc-44444444"} {
		writeFile(t, root, filepath.Join(dir, tc+".md"),
			"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: "+tc+"\n---\n")
	}
	// prepared
	writeLive(t, root, "tc-11111111", "test_case_id: tc-11111111\nframework: manual\nresult:\n")
	// filled
	writeLive(t, root, "tc-22222222", manualBody("tc-22222222", "hhhhhhhhhhhhhhhh", "", "pass"))
	// recorded
	body := manualBody("tc-33333333", "hhhhhhhhhhhhhhhh", "a", "pass")
	writeRecordAndCopy(t, root, "task-rec33333", "tc-33333333", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, "tc-33333333", body)
	// unknown (record, no copy)
	writeRecordAndCopy(t, root, "task-unk44444", "tc-44444444", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", "")
	writeLive(t, root, "tc-44444444", manualBody("tc-44444444", "hhhhhhhhhhhhhhhh", "a", "pass"))

	summaries, err := PipelineFolderSummary(root, "")
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	s := summaries[0]
	assert.Equal(t, 1, s.ManualPrepared, "prepared")
	assert.Equal(t, 1, s.ManualFilled, "filled")
	assert.Equal(t, 1, s.ManualRecorded, "recorded (only the truly recorded one)")
	assert.Equal(t, 1, s.ManualUnknown, "unknown")
	// executed/passing still count typed-in results (Decision 4): filled + recorded +
	// unknown all carry a pass/outcome through the carrier.
	assert.Equal(t, 3, s.Executed, "executed still counts every file with a result")
}

// TestENH253State_NoExtraRecordReads covers AC16: computing the state reuses the shared
// per-command index, so the per-TC plain view opens each execution record at most once.
func TestENH253State_NoExtraRecordReads(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-11111111")
	body := manualBody("tc-11111111", "hhhhhhhhhhhhhhhh", "a", "pass")
	writeRecordAndCopy(t, root, "task-rd111111", "tc-11111111", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, "tc-11111111", body)

	cs := installCountingSeams(t)
	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, 1, cs.listCalls, "AC16: gtms/execution listed once per command")
	for name, n := range cs.reads {
		assert.LessOrEqualf(t, n, 1, "AC16: %s opened more than once despite state computation", name)
	}
}

// --- REV-397 fix-round tests ---

// enh253WriteSpecIn writes a minimal v2 spec for tc in the given folder under gtms/test/cases.
func enh253WriteSpecIn(t *testing.T, root, folder, tc string) {
	t.Helper()
	writeFile(t, root, filepath.Join("gtms/test/cases", folder, tc+".md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: "+tc+"\n---\n")
}

// enh253SeedRecorded seeds a recorded manual result for tc in folder: spec, an execution
// record under run a with a byte-matching kept copy, and the live file.
func enh253SeedRecorded(t *testing.T, root, folder, tc, task string) {
	t.Helper()
	enh253WriteSpecIn(t, root, folder, tc)
	body := manualBody(tc, "hhhhhhhhhhhhhhhh", "a", "pass")
	writeRecordAndCopy(t, root, task, tc, "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)
}

// TestENH253State_FilledCountedByFilter covers CLAUDE-001 (REV-397): the filtered plain
// folder summary counts a filled result as manual_filled under --framework manual, and
// does not count it at all under --framework agent (a filled result's kind is unknown, so
// the agent filter does not select it -- Decision 5).
func TestENH253State_FilledCountedByFilter(t *testing.T) {
	root := enh253Project(t)
	enh253WriteSpecIn(t, root, "demo", "tc-11111111")
	writeLive(t, root, "tc-11111111", manualBody("tc-11111111", "hhhhhhhhhhhhhhhh", "", "pass")) // filled

	underManual, err := PipelineFolderSummary(root, "manual")
	require.NoError(t, err)
	require.Len(t, underManual, 1)
	assert.Equal(t, 1, underManual[0].ManualFilled, "filled is counted under --framework manual")
	assert.Equal(t, 0, underManual[0].ManualRecorded)

	underAgent, err := PipelineFolderSummary(root, "agent")
	require.NoError(t, err)
	require.Len(t, underAgent, 1)
	assert.Equal(t, 0, underAgent[0].ManualFilled, "a filled result is not counted under --framework agent")
	assert.Equal(t, 0, underAgent[0].ManualRecorded)
	assert.Equal(t, 0, underAgent[0].ManualUnknown)
}

// TestENH253State_ResultReportedFalseIsFilled covers CODEX-001 (REV-397): a record whose
// row says the run reported no result (ENH-263 result_reported: false) cannot make the
// file recorded, even with a usable kept copy that byte-matches the live file, and does
// not make it unknown either -- the file is filled.
func TestENH253State_ResultReportedFalseIsFilled(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-11111111")
	body := manualBody("tc-11111111", "hhhhhhhhhhhhhhhh", "a", "pass")
	no := false
	rf := &execution.ResultsFile{
		SchemaVersion: "0.1", TaskID: "task-rr111111", Framework: "manual",
		Adapter: "manual-execute", ExecutedBy: "Sam", Run: "a",
		StartedAt: "2026-12-07T02:10:00Z", CompletedAt: "2026-12-07T02:10:00Z",
		Results: []execution.TestResult{{TCID: "tc-11111111", Outcome: "pass", ResultReported: &no}},
	}
	_, err := execution.Write(root, rf)
	require.NoError(t, err)
	// A usable kept copy that byte-matches the live file: without the fix, match() would
	// call this recorded.
	copyPath := filepath.Join(layout.ExecutionDir(root), "task-rr111111"+execution.ManualResultFileSuffix("tc-11111111"))
	require.NoError(t, os.WriteFile(copyPath, []byte(body), 0644))
	writeLive(t, root, "tc-11111111", body)

	assert.Equal(t, ManualStateFilled, enh253State(t, root, "tc-11111111"),
		"result_reported:false is neither recorded nor unknown")
}

// TestENH253State_StatusFolderReadsInScopeOnly covers CODEX-002 / CLAUDE-002 / CLAUDE-003
// (REV-397): for `gtms status <folder>` with subfolders, the rows view and the subfolder
// table each list gtms/execution at most once and open a record only for a test case in
// their own view; no record of an unrelated folder is opened.
func TestENH253State_StatusFolderReadsInScopeOnly(t *testing.T) {
	root := enh253Project(t)
	enh253SeedRecorded(t, root, "demo", "tc-aaaa1111", "task-a1a1a1a1")     // demo's own row
	enh253SeedRecorded(t, root, "demo/sub", "tc-bbbb2222", "task-b2b2b2b2") // a subfolder row
	enh253SeedRecorded(t, root, "other", "tc-0f0f0f0f", "task-0f0f0f0f")    // unrelated folder

	cs := installCountingSeams(t)

	// Rows view (shallow): opens demo's own record only.
	_, err := PipelineStatus(root, scopeForFolder(root, "demo", false), "", false)
	require.NoError(t, err)
	assert.LessOrEqual(t, cs.listCalls, 1, "rows view lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	assert.Equal(t, 1, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"], "the folder's own record is read once")
	assert.Equal(t, 0, cs.reads["task-b2b2b2b2--tc-bbbb2222.results.yaml"], "the rows view does not read a subfolder record")

	// Subfolder table: opens the subfolder record only.
	cs.listCalls = 0
	cs.reads = map[string]int{}
	_, err = FolderSubfolders(root, scopeForFolder(root, "demo", false), "", false)
	require.NoError(t, err)
	assert.LessOrEqual(t, cs.listCalls, 1, "subfolder table lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	assert.Equal(t, 1, cs.reads["task-b2b2b2b2--tc-bbbb2222.results.yaml"], "the subfolder record is read once")
	assert.Equal(t, 0, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"], "the subfolder table does not re-read the folder's own record")
}

// TestENH253State_ScopedGapsReadsInScopeOnly covers CODEX-002 (REV-397): a scoped
// `gtms gaps <folder>` opens a record only for a test case in scope; no record of an
// unrelated folder is opened, and the folder is listed at most once.
func TestENH253State_ScopedGapsReadsInScopeOnly(t *testing.T) {
	root := enh253Project(t)
	enh253SeedRecorded(t, root, "demo", "tc-aaaa1111", "task-a1a1a1a1")
	enh253SeedRecorded(t, root, "other", "tc-0f0f0f0f", "task-0f0f0f0f")

	cs := installCountingSeams(t)
	_, err := Gaps(root, scopeForFolder(root, "demo", false), "", false)
	require.NoError(t, err)
	assert.LessOrEqual(t, cs.listCalls, 1, "scoped gaps lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	assert.Equal(t, 1, cs.reads["task-a1a1a1a1--tc-aaaa1111.results.yaml"], "the in-scope record is read once")
}
