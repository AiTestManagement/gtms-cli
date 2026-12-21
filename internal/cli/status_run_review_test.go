package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/output"
)

// TestStatus_EmptyRunRefused covers CODEX-004: an empty --run value (`--run ""`
// or `--run=`) is routed through the --run path (via Changed("run")) and refused
// as an invalid run name, instead of silently falling through to the normal
// status view. Nothing is printed on stdout.
func TestStatus_EmptyRunRefused(t *testing.T) {
	root := t.TempDir()
	writeCliSpec(t, root, "checkout", "tc-11111111")
	restore := withGapsGlobals(t, root, &config.Config{})
	defer restore()

	cmd := newStatusCmd()
	// Flags().Set marks the flag Changed, which is exactly the state `--run=`
	// produces on the command line.
	require.NoError(t, cmd.Flags().Set("run", ""))

	var err error
	out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{}) })

	require.Error(t, err, "an empty --run must be refused")
	assert.True(t, output.IsDisplayed(err), "refusal should be a displayed error")
	assert.NotContains(t, out, "checkout", "nothing on stdout when --run is refused")
	assert.NotContains(t, out, "tc-11111111", "nothing on stdout when --run is refused")
}

// TestStatus_EmptyRunWithTriageStillRefused covers the CODEX-004 note that the
// triage-with-run refusal path is reachable: --run with --show-triage is refused
// (the empty name is caught first; either way nothing runs and nothing prints).
func TestStatus_EmptyRunWithTriageStillRefused(t *testing.T) {
	root := t.TempDir()
	writeCliSpec(t, root, "checkout", "tc-11111111")
	restore := withGapsGlobals(t, root, &config.Config{})
	defer restore()

	cmd := newStatusCmd()
	require.NoError(t, cmd.Flags().Set("run", ""))
	require.NoError(t, cmd.Flags().Set("show-triage", "true"))

	var err error
	out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{}) })

	require.Error(t, err)
	assert.True(t, output.IsDisplayed(err))
	assert.NotContains(t, out, "tc-11111111")
}

// TestStatus_RunManualOnlyPrimedShowsNotRun covers CLAUDE-001 / CODEX-002 (cycle
// 2): a primed/recorded manual-only test case with no record under the run shows
// "not run" (not an em-dash) in the default overview AND the detail view, for a
// run that exists elsewhere in the project.
func TestStatus_RunManualOnlyPrimedShowsNotRun(t *testing.T) {
	root := t.TempDir()
	writeCliSpec(t, root, "manualfolder", "tc-44444444")
	writeCliSpec(t, root, "other", "tc-11111111")
	// A recorded manual result file for the manual-only test case.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-44444444", Framework: "manual", Result: "pass"})
	// An execution record under run "a" for a DIFFERENT test case, so run "a"
	// exists in the project (but not for tc-44444444).
	writeTestFile(t, root, "gtms/execution/task-aaaa0001--tc-11111111.results.yaml",
		"schema_version: \"0.1\"\ntask_id: task-aaaa0001\nframework: actual\nadapter: act\nrun: a\n"+
			"started_at: \"2026-12-01T10:00:00Z\"\ncompleted_at: \"2026-12-01T10:00:00Z\"\n"+
			"results:\n    - tc_id: tc-11111111\n      outcome: pass\n      message: a-pass\n      adapter: act\n")
	restore := withGapsGlobals(t, root, &config.Config{})
	defer restore()

	// Default overview (no --framework) of the manual folder under run a.
	cmd := newStatusCmd()
	require.NoError(t, cmd.Flags().Set("run", "a"))
	var err error
	out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"manualfolder"}) })
	require.NoError(t, err)
	assert.Contains(t, out, "tc-44444444")
	assert.Contains(t, out, "not run", "a primed manual-only TC with no result under the run shows 'not run'")

	// Detail view of the manual-only test case under run a.
	cmd2 := newStatusCmd()
	require.NoError(t, cmd2.Flags().Set("run", "a"))
	out2 := captureStdout(t, func() { err = cmd2.RunE(cmd2, []string{"tc-44444444"}) })
	require.NoError(t, err)
	assert.Contains(t, out2, "not run", "the detail EXECUTE line shows 'not run'")
}

// writeRunExecRecord writes a valid committed execution record under gtms/execution/.
func writeRunExecRecord(t *testing.T, root, taskID, tc, framework, adapter, run, completed, outcome, message string) {
	t.Helper()
	writeTestFile(t, root, filepath.Join("gtms/execution", taskID+"--"+tc+".results.yaml"),
		"schema_version: \"0.1\"\ntask_id: "+taskID+"\nframework: "+framework+"\nadapter: "+adapter+"\nrun: "+run+"\n"+
			"started_at: \""+completed+"\"\ncompleted_at: \""+completed+"\"\n"+
			"results:\n    - tc_id: "+tc+"\n      outcome: "+outcome+"\n      message: "+message+"\n      adapter: "+adapter+"\n")
}

// TestStatus_RunDetail_WiredDriftRunnerAutomation covers CODEX-002 (cycle 3): the
// --run detail view shows the wired drift warning, the Automation path and the
// Runner adapter (current-state and allowed-provenance fields), which Owner
// Decision 7 keeps under --run.
func TestStatus_RunDetail_WiredDriftRunnerAutomation(t *testing.T) {
	root := t.TempDir()
	writeCliSpec(t, root, "f", "tc-11111111")
	// Wiring (current hashes) + artefact file, no handoff.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual", Adapter: "actual-runner",
		Artefact: "test/acceptance/tc-11111111.bats"})
	// Make the spec drift so the wiring's testcase-hash no longer matches.
	specPath := filepath.Join(root, "gtms", "test", "cases", "f", "tc-11111111.md")
	orig, rerr := os.ReadFile(specPath)
	require.NoError(t, rerr)
	require.NoError(t, os.WriteFile(specPath, append(orig, []byte("\nextra line to drift the spec hash\n")...), 0o644))
	// A run result for the wired framework.
	writeRunExecRecord(t, root, "task-aaaa0001", "tc-11111111", "actual", "actual-runner", "a", "2026-12-01T10:00:00Z", "pass", "a-pass")
	restore := withGapsGlobals(t, root, &config.Config{})
	defer restore()

	cmd := newStatusCmd()
	require.NoError(t, cmd.Flags().Set("run", "a"))
	var err error
	out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"tc-11111111"}) })
	require.NoError(t, err)
	assert.Contains(t, out, "test case spec changed", "the wired drift warning should show under --run")
	assert.Contains(t, out, "Automation: test/acceptance/tc-11111111.bats", "the Automation path should show under --run")
	assert.Contains(t, out, "Runner: actual-runner", "the Runner adapter should show under --run")
}

// TestStatus_RunManualDriftShows covers CODEX-002 (cycle 3): the manual [drift]
// marker shows in the --run overview and the "Drift detected" line in the --run
// detail view, for a manual-only test case whose result file records drift.
func TestStatus_RunManualDriftShows(t *testing.T) {
	root := t.TempDir()
	writeCliSpec(t, root, "mf", "tc-44444444")
	// Manual result file with drift recorded.
	writeTestFile(t, root, "gtms/manual/records/tc-44444444--manual.result.yaml",
		"test_case_id: tc-44444444\nframework: manual\nresult: pass\n"+
			"drift-detected: true\ndrift-detected-at: \"2026-12-01T09:00:00Z\"\n")
	// A manual run record under run a so the row carries a result too.
	writeRunExecRecord(t, root, "task-bbbb0001", "tc-44444444", "manual", "manual-execute", "a", "2026-12-01T10:00:00Z", "pass", "a-pass")
	restore := withGapsGlobals(t, root, &config.Config{})
	defer restore()

	// Overview: [drift] marker.
	cmd := newStatusCmd()
	require.NoError(t, cmd.Flags().Set("run", "a"))
	var err error
	out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"mf"}) })
	require.NoError(t, err)
	assert.Contains(t, out, "[drift]", "the overview should show the manual [drift] marker under --run")

	// Detail: Drift detected line.
	cmd2 := newStatusCmd()
	require.NoError(t, cmd2.Flags().Set("run", "a"))
	out2 := captureStdout(t, func() { err = cmd2.RunE(cmd2, []string{"tc-44444444"}) })
	require.NoError(t, err)
	assert.Contains(t, out2, "Drift detected:", "the detail view should show the manual drift line under --run")
}
