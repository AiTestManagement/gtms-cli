package adapter

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-254: the execute exit-path invariants that the test-case specs delegate to Go --
// `completed` is always GTMS's recorded time, and `executed_at` is kept only from a contract
// GTMS could use. resolveExecuteExecutedAt is the shared resolver for the synchronous and
// asynchronous paths, so exercising it plus FinalizeAsyncExecuteTimes covers both.

func seedExecuteHandoff(t *testing.T, root, taskID string, extra map[string]interface{}) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results"), 0o755))
	rc := &result.ResultContract{
		Task: taskID, Command: "execute", Target: "tc-11111111",
		Adapter: "fx-keep", Mode: "sync", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass", Framework: "fx",
		Completed: "2001-01-01T00:00:00Z", // an adapter-written past time, to be replaced
	}
	if v, ok := extra["executed_at"].(string); ok {
		rc.ExecutedAt = result.ExecutedAtLabel(v)
	}
	p, err := result.Create(root, rc)
	require.NoError(t, err)
	return p
}

func TestResolveExecuteExecutedAt(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	// 1. A valid adapter executed_at within allowance wins over the flag.
	root := t.TempDir()
	p := seedExecuteHandoff(t, root, "task-aaaaaaaa", map[string]interface{}{"executed_at": "2026-11-26T17:07:00Z"})
	got, err := resolveExecuteExecutedAt(p, &task.TaskFile{ExecutedAt: "2020-01-01T00:00:00Z"}, now)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-26T17:07:00Z", got, "adapter value wins over the flag")

	// 2. No adapter executed_at -> the flag is used.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-bbbbbbbb", nil)
	got, err = resolveExecuteExecutedAt(p, &task.TaskFile{ExecutedAt: "2026-11-24T17:07:00Z"}, now)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-24T17:07:00Z", got, "flag fills in where the adapter wrote none")

	// 3. Neither -> empty.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-cccccccc", nil)
	got, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.NoError(t, err)
	assert.Empty(t, got, "no supplied time -> no executed_at")

	// 4. Adapter wrote a non-time string -> error naming the field.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-dddddddd", map[string]interface{}{"executed_at": "yesterday"})
	_, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "executed_at")

	// 5. Adapter executed_at more than 5 minutes ahead of now -> error.
	root = t.TempDir()
	ahead := now.Add(6 * time.Minute).Format(time.RFC3339)
	p = seedExecuteHandoff(t, root, "task-eeeeeeee", map[string]interface{}{"executed_at": ahead})
	_, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.Error(t, err)

	// 6. Adapter executed_at exactly 4 minutes ahead -> accepted (clock allowance).
	root = t.TempDir()
	okAhead := now.Add(4 * time.Minute).Format(time.RFC3339)
	p = seedExecuteHandoff(t, root, "task-ffffffff", map[string]interface{}{"executed_at": okAhead})
	got, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.NoError(t, err)
	assert.Equal(t, okAhead, got)

	// 7. A non-string adapter value (number) is a bad value.
	root = t.TempDir()
	p = writeRawHandoff(t, root, "task-gggggggg",
		"task: task-gggggggg\ncommand: execute\ntarget: tc-11111111\nadapter: fx\nmode: sync\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\nframework: fx\nexecuted_at: 12345\n")
	_, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.Error(t, err, "a non-string executed_at is a bad value")
}

func TestFinalizeAsyncExecuteTimes(t *testing.T) {
	now := "2026-11-30T12:00:00Z"

	// Valid adapter executed_at kept; completed replaced with GTMS's now.
	root := t.TempDir()
	p := seedExecuteHandoff(t, root, "task-11112222", map[string]interface{}{"executed_at": "2026-11-24T17:07:00Z"})
	rc, err := result.Read(p)
	require.NoError(t, err)
	require.NoError(t, FinalizeAsyncExecuteTimes(p, rc, &task.TaskFile{ID: "task-11112222", Type: "execute", ExecutedAt: "2020-01-01T00:00:00Z"}, now))
	reread, err := result.Read(p)
	require.NoError(t, err)
	assert.Equal(t, now, reread.Completed, "completed must be GTMS's time, not the adapter's 2001 value")
	assert.Equal(t, "2026-11-24T17:07:00Z", string(reread.ExecutedAt), "the adapter's executed_at wins over the flag")

	// Flag used when the adapter wrote none.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-33334444", nil)
	rc, err = result.Read(p)
	require.NoError(t, err)
	require.NoError(t, FinalizeAsyncExecuteTimes(p, rc, &task.TaskFile{ID: "task-33334444", Type: "execute", ExecutedAt: "2026-11-20T17:07:00Z"}, now))
	reread, err = result.Read(p)
	require.NoError(t, err)
	assert.Equal(t, now, reread.Completed)
	assert.Equal(t, "2026-11-20T17:07:00Z", string(reread.ExecutedAt))

	// A bad adapter executed_at -> status:error, no executed_at, summary names the field.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-55556666", map[string]interface{}{"executed_at": "yesterday"})
	rc, err = result.Read(p)
	require.NoError(t, err)
	require.NoError(t, FinalizeAsyncExecuteTimes(p, rc, &task.TaskFile{ID: "task-55556666", Type: "execute"}, now))
	reread, err = result.Read(p)
	require.NoError(t, err)
	assert.Equal(t, "error", reread.Status, "a bad executed_at makes the result an error")
	assert.Empty(t, string(reread.ExecutedAt), "no bad executed_at is stored")
	assert.Equal(t, now, reread.Completed, "completed is still GTMS's time")
	assert.Contains(t, reread.Summary, "executed_at", "the summary names the field")
}
