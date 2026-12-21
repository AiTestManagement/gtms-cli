package reader

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-240 AC10 / AC10b (Owner Decision 7): the run label is a STATUS-only read view.
// gtms status --json (overview and single-test-case detail) shows `run` on the framework
// entry of the latest finished result; gtms map and gtms gaps -- JSON and on screen --
// never show it. This test seeds a wired bats test case whose terminal execute handoff
// carries run: rel-7, then marshals the three read views and asserts the run KEY appears
// only in the status views. It is the regression guard for the AC10b leak where MapEntry
// reused FrameworkEntry (which gained a `run` field) and `gtms map --json` wrongly carried
// it; buildMapEntry now strips Run from the frameworks the map carries.
func TestENH240_RunKeyOnlyInStatusJSON(t *testing.T) {
	root := t.TempDir()

	const (
		tc        = "tc-11111111"
		framework = "bats"
		artefact  = "test/acceptance/probe.bats"
		taskID    = "task-0a0f57cf"
		runName   = "rel-7" // distinctive; cannot appear by accident
	)

	specPath := filepath.Join(root, "gtms", "test", "cases", "runview", tc+"-probe.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(specPath), 0o755))
	require.NoError(t, os.WriteFile(specPath,
		[]byte("---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\n---\n\n## Test Objective\nProbe.\n"), 0o644))

	artefactPath := filepath.Join(root, filepath.FromSlash(artefact))
	require.NoError(t, os.MkdirAll(filepath.Dir(artefactPath), 0o755))
	require.NoError(t, os.WriteFile(artefactPath, []byte("# probe\n"), 0o644))

	seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: framework, Result: "pass", Artefact: artefact})

	// Overwrite the seeded handoff with a terminal execute pass carrying the run label.
	resultsDir := filepath.Join(root, ".gtms", "results")
	require.NoError(t, os.MkdirAll(resultsDir, 0o755))
	entries, err := os.ReadDir(resultsDir)
	require.NoError(t, err)
	for _, e := range entries {
		require.NoError(t, os.Remove(filepath.Join(resultsDir, e.Name())))
	}
	handoff := "task: " + taskID + "\n" +
		"command: execute\n" +
		"target: " + tc + "\n" +
		"adapter: " + framework + "-runner\n" +
		"mode: sync\n" +
		"created: \"2026-08-25T09:40:00Z\"\n" +
		"status: complete\n" +
		"result: pass\n" +
		"framework: " + framework + "\n" +
		"artefact: " + artefact + "\n" +
		"run: \"" + runName + "\"\n" +
		"completed: \"2026-08-25T09:42:00Z\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(resultsDir, taskID+".handoff.yaml"), []byte(handoff), 0o644))

	jsonOf := func(v interface{}) string {
		b, mErr := json.Marshal(v)
		require.NoError(t, mErr)
		return string(b)
	}

	// Status overview --json: the run KEY is present on the bats framework entry.
	status, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	statusJSON := jsonOf(status)
	assert.Contains(t, statusJSON, `"run":"`+runName+`"`,
		"gtms status --json must carry the run label on the framework entry (AC10)")

	// Single-test-case detail --json: likewise carries run.
	detail, err := PipelineDetail(root, tc, "", false)
	require.NoError(t, err)
	assert.Contains(t, jsonOf(detail), `"run":"`+runName+`"`,
		"gtms status <tc> --json must carry the run label (AC10a)")

	// Map --json: no run KEY anywhere, and the distinctive name does not leak.
	mapReport, err := Map(root, nil, "", false)
	require.NoError(t, err)
	mapJSON := jsonOf(mapReport)
	assert.False(t, strings.Contains(mapJSON, `"run":`),
		"gtms map --json must NOT carry a run key (AC10b); got: %s", mapJSON)
	assert.NotContains(t, mapJSON, runName,
		"the run name must not leak into gtms map --json")

	// Gaps --json: no run KEY anywhere.
	gapReport, err := Gaps(root, nil, "", false)
	require.NoError(t, err)
	gapsJSON := jsonOf(gapReport)
	assert.False(t, strings.Contains(gapsJSON, `"run":`),
		"gtms gaps --json must NOT carry a run key (AC10b); got: %s", gapsJSON)
	assert.NotContains(t, gapsJSON, runName,
		"the run name must not leak into gtms gaps --json")
}

func seedManualSpec(t *testing.T, root, tc string) {
	t.Helper()
	specPath := filepath.Join(root, "gtms", "test", "cases", "runview", tc+"-manual.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(specPath), 0o755))
	require.NoError(t, os.WriteFile(specPath,
		[]byte("---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\n---\n\n## Test Objective\nManual.\n"), 0o644))
}

// seedManualResultFile writes gtms/manual/records/<tc>--manual.result.yaml with the given
// result value and NO run line -- the file stays unnamed (Owner Decision 3 row 4). result
// "" means primed-but-not-executed.
func seedManualResultFile(t *testing.T, root, tc, resultVal string) {
	t.Helper()
	dir := filepath.Join(root, "gtms", "manual", "records")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	body := "test_case_id: " + tc + "\ntest_case_hash: 0123456789abcdef\nframework: manual\nresult: " + resultVal + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, tc+"--manual.result.yaml"), []byte(body), 0o644))
}

// writeManualExecRecord writes a committed manual execution record carrying a top-level run
// label -- the effective run the execution was filed under (what the reader shows).
func writeManualExecRecord(t *testing.T, root, taskID, tc, outcome, completedAt, run string) {
	t.Helper()
	rel := filepath.Join("gtms/execution", taskID+"--"+tc+".results.yaml")
	body := "schema_version: \"0.1\"\n" +
		"task_id: " + taskID + "\n" +
		"framework: manual\n" +
		"adapter: manual-execute\n"
	if run != "" {
		body += "run: \"" + run + "\"\n"
	}
	body += "completed_at: " + completedAt + "\n" +
		"results:\n" +
		"  - tc_id: " + tc + "\n" +
		"    outcome: " + outcome + "\n"
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "execution"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), 0o644))
}

func readerJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// ENH-240 (cycle-3 refix / CODEX): the manual EXECUTE-line and status run come from the
// COMMITTED execution record (the effective run the execution was filed under), present on
// a fresh clone with no handoff; still stripped from map and gaps.
func TestENH240_ManualRunFromExecutionRecord(t *testing.T) {
	root := t.TempDir()
	const tc, runName = "tc-22222222", "rel-9"
	seedManualSpec(t, root, tc)
	seedManualResultFile(t, root, tc, "pass")
	writeManualExecRecord(t, root, "task-m1", tc, "pass", "2026-08-25T09:42:00Z", runName)
	// No .gtms/results handoff at all (fresh clone); the committed record carries the run.

	status, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	assert.Contains(t, readerJSON(t, status), `"run":"`+runName+`"`,
		"manual run must come from the committed execution record (fresh clone, AC10)")

	detail, err := PipelineDetail(root, tc, "", false)
	require.NoError(t, err)
	assert.Equal(t, runName, detail.Run, "EXECUTE-line run from the execution record (AC10a)")

	mapReport, err := Map(root, nil, "", false)
	require.NoError(t, err)
	assert.False(t, strings.Contains(readerJSON(t, mapReport), `"run":`), "map JSON must not carry run (AC10b)")
	gapReport, err := Gaps(root, nil, "", false)
	require.NoError(t, err)
	assert.NotContains(t, readerJSON(t, gapReport), runName)
}

// ENH-240 Owner Decision 3 row 4 (RESTORED regression): a result file with NO run executed
// with --run b is recorded under b (the execution record carries b) while the file stays
// unnamed -- status --json and the EXECUTE line must show b.
func TestENH240_ManualUnnamedFileExecutedUnderRunB(t *testing.T) {
	root := t.TempDir()
	const tc = "tc-22222222"
	seedManualSpec(t, root, tc)
	seedManualResultFile(t, root, tc, "pass") // file has NO run line
	writeManualExecRecord(t, root, "task-m1", tc, "pass", "2026-08-25T09:42:00Z", "b")

	status, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	assert.Contains(t, readerJSON(t, status), `"run":"b"`,
		"an unnamed file executed under --run b must report b (Decision 3 row 4)")

	detail, err := PipelineDetail(root, tc, "", false)
	require.NoError(t, err)
	assert.Equal(t, "b", detail.Run)
}

// ENH-240 (Claude cycle-3 Medium): a primed-but-not-executed manual file (result empty, no
// execution record) shows NO run key in status --json.
func TestENH240_ManualPrimedNotExecutedHasNoRun(t *testing.T) {
	root := t.TempDir()
	const tc = "tc-22222222"
	seedManualSpec(t, root, tc)
	seedManualResultFile(t, root, tc, "") // primed, not executed; no execution record

	status, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	assert.False(t, strings.Contains(readerJSON(t, status), `"run":`),
		"a primed-but-not-executed manual file must show no run key")
}

// ENH-240 (cycle-3 refix): the committed execution record's run is shown regardless of any
// stale .gtms/results handoff run.
func TestENH240_ManualRunIgnoresStaleHandoff(t *testing.T) {
	root := t.TempDir()
	const tc, newRun, staleRun, taskID = "tc-22222222", "rel-new", "rel-old", "task-m1"
	seedManualSpec(t, root, tc)
	seedManualResultFile(t, root, tc, "pass")
	writeManualExecRecord(t, root, taskID, tc, "pass", "2026-08-25T09:42:00Z", newRun)

	resultsDir := filepath.Join(root, ".gtms", "results")
	require.NoError(t, os.MkdirAll(resultsDir, 0o755))
	handoff := "task: " + taskID + "\ncommand: execute\ntarget: " + tc +
		"\nadapter: manual-execute\nmode: sync\ncreated: \"2026-08-25T09:40:00Z\"\n" +
		"status: complete\nresult: pass\nframework: manual\n" +
		"artefact: gtms/manual/records/" + tc + "--manual.result.yaml\n" +
		"run: \"" + staleRun + "\"\ncompleted: \"2026-08-25T09:42:00Z\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(resultsDir, taskID+".handoff.yaml"), []byte(handoff), 0o644))

	status, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	js := readerJSON(t, status)
	assert.Contains(t, js, `"run":"`+newRun+`"`, "the execution record's run must be shown")
	assert.NotContains(t, js, staleRun, "the stale handoff run must not be shown")
}

// ENH-240 (cycle-3 refix / Codex+Claude): a hand-edited committed execution record whose
// run breaks the Decision 2 name rule (uppercase, spaces, ANSI/OSC escapes) is NOT printed
// verbatim -- it is treated as no run, while the record's result and timestamp still show.
func TestENH240_ManualRunRejectsInvalidExecutionRecordRun(t *testing.T) {
	cases := map[string]string{
		"uppercase":   `run: "BAD"`,
		"ansi-escape": `run: "` + `\u001b[31mred\u001b[0m` + `"`,
		"has-space":   `run: "has space"`,
	}
	for name, rawRunLine := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			const tc = "tc-22222222"
			seedManualSpec(t, root, tc)
			seedManualResultFile(t, root, tc, "pass")
			body := "schema_version: \"0.1\"\ntask_id: task-m1\nframework: manual\nadapter: manual-execute\n" +
				rawRunLine + "\ncompleted_at: 2026-08-25T09:42:00Z\nresults:\n  - tc_id: " + tc + "\n    outcome: pass\n"
			require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "execution"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", "execution", "task-m1--"+tc+".results.yaml"), []byte(body), 0o644))

			status, err := PipelineStatus(root, nil, "", false)
			require.NoError(t, err)
			js := readerJSON(t, status)
			assert.False(t, strings.Contains(js, `"run":`), "an invalid execution-record run must not be shown; got %s", js)
			assert.Contains(t, js, "pass", "the result is still shown")

			detail, err := PipelineDetail(root, tc, "", false)
			require.NoError(t, err)
			assert.Empty(t, detail.Run, "no run on the EXECUTE carrier for an invalid record run")
			assert.Equal(t, "pass", detail.LastResult, "the result is still shown")
			assert.NotEmpty(t, detail.LastRunAt, "the committed timestamp is still shown")
		})
	}
}

func TestENH240_ManualRunOnWiredFrameworkManualView(t *testing.T) {
	root := t.TempDir()
	const tc, runName = "tc-22222222", "rel-9"
	seedManualSpec(t, root, tc)
	// Wire the TC under bats AND record a manual result + committed manual execution record.
	artefact := "test/acceptance/" + tc + ".bats"
	artAbs := filepath.Join(root, filepath.FromSlash(artefact))
	require.NoError(t, os.MkdirAll(filepath.Dir(artAbs), 0o755))
	require.NoError(t, os.WriteFile(artAbs, []byte("# probe\n"), 0o644))
	seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "bats", Artefact: artefact})
	seedManualResultFile(t, root, tc, "pass")
	writeManualExecRecord(t, root, "task-m1", tc, "pass", "2026-08-25T09:42:00Z", runName)

	// --framework manual selects the manual row (BUG-127 override).
	detail, err := PipelineDetail(root, tc, "manual", true)
	require.NoError(t, err)
	assert.Equal(t, runName, detail.Run,
		"the wired+--framework manual override must set run from the execution record")
}
