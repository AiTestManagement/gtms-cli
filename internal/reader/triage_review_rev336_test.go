package reader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/triage"
)

// REV-336 CODEX-002: an EXPLICIT --framework under --run is held to the same
// current-wiring-plus-manual candidate set as inference, so triage --run --framework
// <removed-fw> cannot classify a historical result that status --run --framework would
// hide. A current framework with a result under the run is still accepted.
func TestREV336_ExplicitRemovedFrameworkRefusedUnderRun(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeSpecInFolder(t, root, "nightly", "tc-11111111")
	// Current wiring: only `actual`.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual", Result: "fail"})

	rr := &RunRead{found: true, overlay: map[string]overlayHit{
		overlayKey("tc-11111111", "actual"): {RunView: true, Run: "n25", RawResult: "fail"},
		overlayKey("tc-11111111", "bats"):   {RunView: true, Run: "n25", RawResult: "pass"}, // wiring removed, historical only
	}}

	_, err := resolveTriageFrameworkForRun(root, rr, "tc-11111111", "bats", "n25")
	require.Error(t, err, "an explicit removed framework must be refused under --run")

	fw, err := resolveTriageFrameworkForRun(root, rr, "tc-11111111", "actual", "n25")
	require.NoError(t, err, "an explicit current framework with a run result is accepted")
	assert.Equal(t, "actual", fw)
}

// REV-336 CODEX-003: on a plain-status miss (no result, as on a fresh clone or after a
// reset) a LONE NAMED-RUN note must not be shown or counted -- a named-run note appears
// only beside its own run's result. A no-run note still counts (AC17 from cycle 3).
func TestREV336_LoneNamedRunNoteNotShownWithoutResult(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	_, werr := triage.Write(root, &triage.Record{
		Version: triage.SchemaVersion, TestCaseID: "tc-11111111", Framework: "actual", Run: "n25",
		Status: triage.StatusActive, Value: "environment", ClassifiedAt: "2026-12-03T10:00:00Z",
		Snapshot: triage.Snapshot{Task: "t", Result: "fail"},
	})
	require.NoError(t, werr)

	byTC, err := activeTriageByTC(root, []string{"tc-11111111"})
	require.NoError(t, err)
	empty := map[string]overlayHit{} // no .gtms/results: no result for the pair

	assert.Nil(t, selectNoteForView(byTC["tc-11111111"]["actual"], empty, "tc-11111111", "actual", false),
		"a lone named-run note must not be selected with no result beside it")
	assert.False(t, tcIsTriaged(byTC["tc-11111111"], "", empty, "tc-11111111", false),
		"a lone named-run note must not count as triaged with no result")

	// AC17 still holds: a NO-RUN note counts after a fresh clone / reset.
	_, werr = triage.Write(root, &triage.Record{
		Version: triage.SchemaVersion, TestCaseID: "tc-22222222", Framework: "actual",
		Status: triage.StatusActive, Value: "environment", ClassifiedAt: "2026-12-03T10:00:00Z",
		Snapshot: triage.Snapshot{Task: "t", Result: "fail"},
	})
	require.NoError(t, werr)
	byTC2, err := activeTriageByTC(root, []string{"tc-22222222"})
	require.NoError(t, err)
	assert.True(t, tcIsTriaged(byTC2["tc-22222222"], "", empty, "tc-22222222", false),
		"a no-run note still counts after a fresh clone or reset (AC17)")
}
