package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// ENH-274 fix round (CLAUDE-001 + CODEX-001): the async invalid-contract error exit in
// checkAsyncStatus returns before RestoreAsyncTier2Identity, so it must own executed_by itself.
// With a launch name the error handoff ends with it; with none, a status-script-written
// executed_by in ANY form (a name, "", or null) is removed.

// seedAsyncExecuteTaskENH274 writes an async execute task + in-progress handoff carrying the
// launch name GTMS worked out (executedBy; empty => none). Framework is a neutral "shell".
func seedAsyncExecuteTaskENH274(t *testing.T, root, id, target, executedBy string) {
	t.Helper()
	tf := &task.TaskFile{
		ID: id, Type: "execute", Target: target, Adapter: "asyncfx",
		Status: "in-progress", Framework: "shell", Created: "2026-11-30T00:00:00Z",
		ExecutedBy: executedBy,
	}
	_, err := task.Create(root, tf, "")
	require.NoError(t, err)
	_, err = result.Create(root, &result.ResultContract{
		Task: id, Command: "execute", Target: target, Adapter: "asyncfx",
		Mode: "async", Status: "in-progress", Framework: "shell", ExecutedBy: executedBy,
	})
	require.NoError(t, err)
}

func TestENH274_AsyncInvalidContract_ExecutedByGTMSOwned(t *testing.T) {
	skipIfShort(t)

	// Each status script truncates the handoff to an INVALID contract (status: complete, no
	// result) carrying a script-written executed_by in one of three forms.
	ebForms := []struct {
		name string
		line string // printf-escaped line written before the status lines
	}{
		{"named", "executed_by: wrong-name\\n"},
		{"empty_string", "executed_by: \"\"\\n"},
		{"null", "executed_by:\\n"},
	}

	for i, eb := range ebForms {
		eb := eb
		script := "#!/bin/sh\n{ printf '" + eb.line + "status: complete\\nsummary: no-result\\n'; } > \"${GTMS_RESULT_FILE}\"\n"

		t.Run(eb.name+"/launch_name_wins", func(t *testing.T) {
			root := t.TempDir()
			id := asyncTaskID(i, "a")
			writeTestFile(t, root, "gtms.config", "project:\n  name: t\n  repo: r\n")
			writeTestFile(t, root, "status.sh", script)
			seedAsyncExecuteTaskENH274(t, root, id, "tc-"+id[len("task-"):], "launch-name")
			cfg := asyncStatusConfig("execute", "status.sh")
			tf := taskByID(t, root, id)
			require.NoError(t, checkAsyncStatus(context.Background(), root, cfg, tf, "execute"))

			rc, err := result.Read(result.ResultPath(root, id))
			require.NoError(t, err)
			assert.Equal(t, "error", rc.Status)
			assert.Equal(t, "launch-name", rc.ExecutedBy,
				"the launch name is put back on the async invalid-contract error handoff")
		})

		t.Run(eb.name+"/no_name_removes_adapter_value", func(t *testing.T) {
			root := t.TempDir()
			id := asyncTaskID(i, "b")
			writeTestFile(t, root, "gtms.config", "project:\n  name: t\n  repo: r\n")
			writeTestFile(t, root, "status.sh", script)
			seedAsyncExecuteTaskENH274(t, root, id, "tc-"+id[len("task-"):], "")
			cfg := asyncStatusConfig("execute", "status.sh")
			tf := taskByID(t, root, id)
			require.NoError(t, checkAsyncStatus(context.Background(), root, cfg, tf, "execute"))

			rc, err := result.Read(result.ResultPath(root, id))
			require.NoError(t, err)
			assert.Equal(t, "error", rc.Status)
			assert.Empty(t, rc.ExecutedBy)
			_, _, present, rawErr := result.RawExecutedBy(result.ResultPath(root, id))
			require.NoError(t, rawErr)
			assert.False(t, present,
				"a status-script-written executed_by (%s) must not survive when no name was worked out", eb.name)
		})
	}
}

// asyncTaskID builds a distinct, grammar-valid task id (task-{8hex}) per matrix cell.
func asyncTaskID(i int, suffix string) string {
	hexDigit := "0123456789abcdef"[i%16]
	// e.g. task-2741aaa0 / task-2741aab0 -- 8 hex chars, unique per (i, suffix).
	last := "0"
	if suffix == "b" {
		last = "1"
	}
	return "task-2741aa" + string(hexDigit) + last
}
