package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-333 CLAUDE-002: root `gtms status --show-triage` must still RENDER when one
// .gtms/results handoff is refused -- the refusal is reported through diagnostics
// and sets exit 1, but it must not make the whole summary fail outright (the
// pre-ENH-257 behaviour). folderTriagedCountsFromSpecs previously propagated the
// refusal as an IncompleteReadError; now it uses the partial overlay.
func TestREV333_FolderSummaryShowTriage_ToleratesRefusedHandoff(t *testing.T) {
	// singleTCRefusalProject seeds a spec and a handoff; a second hard link makes
	// the handoff a refusal (portable, no privilege).
	root, handoff := singleTCRefusalProject(t)
	require.NoError(t, os.Link(handoff, filepath.Join(t.TempDir(), "other-link.yaml")))

	entries, diags, err := PipelineFolderSummaryWithDiagnostics(root, "", true)
	require.NoError(t, err, "root status --show-triage must render despite a refused handoff")
	require.NotNil(t, entries, "the summary must still be returned")
	assert.True(t, diags.Affected(), "the refusal must still be reported through diagnostics")
}
