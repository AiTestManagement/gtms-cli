package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-334 CLAUDE-001 / CODEX-003: `gtms gaps` must count a failing test with an
// active note for its run as triaged even when an UNRELATED .gtms/results handoff is
// refused. The old code turned any refusal into an empty triage overlay, so one
// refused handoff made every failing test read as untriaged. The refusal is still
// reported through diagnostics (exit 1); the partial overlay keeps the counts right.
func TestREV334_GapsTriagedToleratesRefusedHandoff(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeSpecInFolder(t, root, "checkout", "tc-11111111")
	// A currently-failing test with a no-run result and a matching no-run note.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats", Result: "fail"})
	putTriageRecord(t, root, "tc-11111111", "bats", "environment", "fail", "")

	// An UNRELATED refused handoff (a second hard link makes it a refusal; portable).
	results := filepath.Join(root, ".gtms", "results")
	require.NoError(t, os.MkdirAll(results, 0o755))
	ref := filepath.Join(results, "task-99999999.handoff.yaml")
	require.NoError(t, os.WriteFile(ref, []byte("task: task-99999999\nstatus: complete\nresult: pass\n"), 0o644))
	require.NoError(t, os.Link(ref, filepath.Join(t.TempDir(), "other-link.yaml")))

	report, diags, err := GapsWithDiagnostics(root, nil, "", false)
	require.NoError(t, err, "gaps must not fail outright on an unrelated refused handoff")
	assert.True(t, diags.Affected(), "the refusal must still be reported through diagnostics")
	require.Contains(t, gapIDs(report.CurrentlyFailing), "tc-11111111", "the test must be currently failing")
	assert.Equal(t, 1, report.CurrentlyFailingTriaged,
		"a failing test with a note for its run must count as triaged despite the refusal")
	assert.Equal(t, 0, report.CurrentlyFailingUntriaged)
}

func gapIDs(entries []GapEntry) []string {
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	return ids
}
