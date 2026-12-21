package reader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-335 CODEX-002: by-run framework inference uses the CURRENT wiring (plus manual),
// the same set status --run shows -- not every framework in the run overlay. A
// framework whose wiring was removed but which still has a historical result under the
// run must not cause a false ambiguity.
func TestREV335_RunFrameworkInferenceUsesCurrentWiringOnly(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeSpecInFolder(t, root, "nightly", "tc-11111111")
	// Current wiring: only `actual`.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual", Result: "fail"})

	// The run overlay carries a result for `actual` AND for `bats` -- a framework
	// whose wiring was removed, leaving only a historical execution record.
	rr := &RunRead{found: true, overlay: map[string]overlayHit{
		overlayKey("tc-11111111", "actual"): {RunView: true, Run: "n25", RawResult: "fail", Task: "task-a"},
		overlayKey("tc-11111111", "bats"):   {RunView: true, Run: "n25", RawResult: "pass", Task: "task-f"},
	}}

	fw, err := resolveTriageFrameworkForRun(root, rr, "tc-11111111", "", "n25")
	require.NoError(t, err, "a removed framework's historical run result must not cause ambiguity")
	assert.Equal(t, "actual", fw)
}
