package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// writeLostLineResultFile writes a valid manual result file with NO run: line for target.
func writeLostLineResultFile(t *testing.T, root, target string) {
	t.Helper()
	p := manualResultFilePath(root, target)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	body := "test_case_id: " + target + "\ntest_case_hash: 0123456789abcdef\nframework: manual\nresult: pass\n"
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
}

// writeCompletedPrimeUnder writes a completed prime task for target under run.
func writeCompletedPrimeUnder(t *testing.T, root, id, target, run string) {
	t.Helper()
	_, err := task.Create(root, &task.TaskFile{
		ID: id, Type: "prime", Target: target, Adapter: "agent-prime",
		Status: "complete", Created: "2026-12-01T10:00:00Z", Branch: "main",
		Framework: "manual", Run: run,
	}, "prime fixture")
	require.NoError(t, err)
}

// TestBUG249_Case6_LostLineHint (CLAUDE-001): when the result file lost its run: line, the
// latest completed prime was under "x", and --run "y" is given, the single-execute refusal
// keeps the pinned mismatch message but gives the lost-line hint (pass --run x, or
// --reassign-run for y), NOT the intact-file hint that points at the file's run: line.
func TestBUG249_Case6_LostLineHint(t *testing.T) {
	root := t.TempDir()
	const target = "tc-11111111"
	writeLostLineResultFile(t, root, target)
	writeCompletedPrimeUnder(t, root, "task-aaaa0001", target, "x")

	out := captureStderr(t, func() {
		_, err := resolveSingleExecuteRun(root, target, true /*isManual*/, true /*runSet*/, false /*reassign*/, "y")
		require.Error(t, err)
	})

	// The message line is unchanged (a spec pins it).
	assert.Contains(t, out, `tc-11111111 was primed for run "x", but --run "y" was given.`)
	// The hint is the lost-line form (owner wording).
	assert.Contains(t, out, `Pass --run x to record it under "x", or re-run with --reassign-run to record it under "y".`)
	// It must NOT give the intact-file hint that points at a run: line the file no longer has.
	assert.NotContains(t, out, "change the run: line in")
	assert.NotContains(t, out, "Leave --run off")
}
