package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-333 CODEX-003: --show and --resolve must validate the --run name against the
// ENH-240 grammar whenever the flag is set, not just that it is non-blank. An
// invalid name is refused before dispatch, so no note is selected or rewritten.
func TestREV333_ShowResolveRejectInvalidRunName(t *testing.T) {
	root := t.TempDir()
	seedTC99999999(t, root)
	withTriageProjectRoot(t, root)

	for _, op := range []string{"--show", "--resolve"} {
		for _, bad := range []string{"Bad Name", "UPPER", strings.Repeat("a", 65), "-leading"} {
			_, err := runTriage("tc-99999999", op, "--run", bad)
			require.Error(t, err, "%s --run %q must be refused", op, bad)
			assert.Contains(t, err.Error(), "run name",
				"%s --run %q refusal should state the run-name rule; got %v", op, bad, err)
		}
	}

	// A valid run name is NOT rejected by this gate (it reaches selection, which then
	// reports no such note -- a different, expected error).
	_, err := runTriage("tc-99999999", "--show", "--run", "e2e-2026-11-25")
	if err != nil {
		assert.NotContains(t, err.Error(), "run name must be",
			"a valid --run name must pass the grammar gate")
	}
}
