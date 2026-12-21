package cli

import (
	"context"
	"testing"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-316 CODEX-001: an invalid ASYNC execute contract must not keep the adapter's completed
// or executed_at. GTMS records the error with its own recorded time and no supplied time, so
// an adapter cannot submit a far-future completed (or an old executed_at) and dominate
// latest-result selection.
func TestENH254_REV316_AsyncInvalidContract_DropsAdapterTimes(t *testing.T) {
	skipIfShort(t)
	// status: complete with no result is invalid at the async read boundary; it also carries a
	// far-future completed and an old executed_at the adapter must not be able to keep.
	const replaceInvalid = "#!/bin/sh\n" +
		"{ printf 'status: complete\\nsummary: no-result\\n'; " +
		"printf 'completed: \"2999-01-01T00:00:00Z\"\\n'; " +
		"printf 'executed_at: \"2020-01-01T00:00:00Z\"\\n'; } > \"${GTMS_RESULT_FILE}\"\n"

	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: t\n  repo: r\n")
	writeTestFile(t, root, "status.sh", replaceInvalid)
	seedAsyncExecuteTask(t, root, "task-cccccccc", "tc-cccccccc")

	cfg := asyncStatusConfig("execute", "status.sh")
	tf := taskByID(t, root, "task-cccccccc")
	require.NoError(t, checkAsyncStatus(context.Background(), root, cfg, tf, "execute"))

	rc, err := result.Read(result.ResultPath(root, "task-cccccccc"))
	require.NoError(t, err)
	assert.Equal(t, "error", rc.Status)
	assert.Empty(t, string(rc.ExecutedAt), "a GTMS-recorded async error has no executed_at")
	assert.NotEqual(t, "2999-01-01T00:00:00Z", rc.Completed, "completed is GTMS's recent time, not the adapter's future value")
	recent, perr := time.Parse(time.RFC3339, rc.Completed)
	require.NoError(t, perr)
	assert.WithinDuration(t, time.Now(), recent, 5*time.Minute)
}
