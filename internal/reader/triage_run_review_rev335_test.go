package reader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/triage"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// REV-335 CODEX-003: project-scope status --run --show-triage must render the same
// partial rows (and the diagnostic) as without triage when an UNRELATED spec is
// ambiguous -- the triage count is computed from the summary's own snapshot, not a
// second one that turns identity diagnostics into a hard error.
func TestREV335_RunFolderSummaryTriagePartialOnAmbiguousSpec(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	// A valid, wired test case with a run note for n25.
	writeSpecInFolder(t, root, "nightly", "tc-11111111")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual", Result: "fail"})
	_, werr := triage.Write(root, &triage.Record{
		Version: triage.SchemaVersion, TestCaseID: "tc-11111111", Framework: "actual", Run: "n25",
		Status: triage.StatusActive, Value: "environment", ClassifiedAt: "2026-12-02T10:00:00Z",
		Snapshot: triage.Snapshot{Task: "t", Result: "fail"},
	})
	require.NoError(t, werr)
	// An UNRELATED ambiguous spec: the same ID declared in two folders.
	writeSpecInFolder(t, root, "a", "tc-22222222")
	writeSpecInFolder(t, root, "b", "tc-22222222")

	rr := &RunRead{found: true, overlay: map[string]overlayHit{
		overlayKey("tc-11111111", "actual"): {RunView: true, Run: "n25", RawResult: "fail"},
	}}

	entries, diags, err := PipelineFolderSummaryForRun(root, "", rr, true)
	require.NoError(t, err, "an unrelated ambiguous spec must not fail the whole summary")
	assert.True(t, diags.Affected(), "the ambiguous spec must still be reported")
	require.NotEmpty(t, entries, "partial rows must still render")

	var nightly *FolderSummaryEntry
	for i := range entries {
		if entries[i].Folder == "nightly" {
			nightly = &entries[i]
		}
	}
	require.NotNil(t, nightly, "the valid folder must be present")
	require.NotNil(t, nightly.Triaged)
	assert.Equal(t, 1, *nightly.Triaged, "the run note for n25 must count as triaged")
}

// REV-335 CODEX-004: the by-run folder TRIAGED count considers only currently-wired
// frameworks (plus manual). A note plus a historical result for a REMOVED framework
// must not count, because the by-run view shows no such framework.
func TestREV335_RunFolderTriagedCurrentFrameworkOnly(t *testing.T) {
	notes := map[string][]*triage.Record{
		"bats": {{Run: "n25", Status: triage.StatusActive}},
	}
	overlay := map[string]overlayHit{
		overlayKey("tc-1", "bats"): {Run: "n25", RawResult: "pass"},
	}
	// bats is NOT currently wired -> not counted.
	assert.False(t,
		runFolderTriaged(notes, "", overlay, "tc-1", []*wiring.WiringRecord{{Framework: "actual"}}),
		"a removed framework's note plus historical result must not count")
	// bats IS currently wired -> counted.
	assert.True(t,
		runFolderTriaged(notes, "", overlay, "tc-1", []*wiring.WiringRecord{{Framework: "bats"}}),
		"a current framework with a matching note counts")
}
