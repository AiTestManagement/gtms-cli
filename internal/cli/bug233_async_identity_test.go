package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// BUG-233 AC8 / AC9a: an asynchronous Tier 2 execute completed through `gtms execute
// status` whose status script replaced the contract with only status/result/summary
// must end with the handoff carrying GTMS's five owned identity fields plus the TC id in
// target and the task's framework, and -- for a completed run -- the execution record
// naming the resolved adapter.

// seedAsyncExecuteTask writes an execute task and its pre-invocation in-progress handoff,
// carrying the GTMS-owned identity the status script is about to drop.
func seedAsyncExecuteTask(t *testing.T, root, id, target string) {
	t.Helper()
	tf := &task.TaskFile{
		ID: id, Type: "execute", Target: target, Adapter: "asyncfx",
		Status: "in-progress", Framework: "bats", Created: "2026-11-30T00:00:00Z",
	}
	_, err := task.Create(root, tf, "")
	require.NoError(t, err)
	_, err = result.Create(root, &result.ResultContract{
		Task: id, Command: "execute", Target: target, Adapter: "asyncfx",
		Mode: "async", Status: "in-progress", Framework: "bats",
	})
	require.NoError(t, err)
}

// taskByID loads a task from whichever status directory now holds it.
func taskByID(t *testing.T, root, id string) *task.TaskFile {
	t.Helper()
	for _, st := range []string{"in-progress", "complete", "error"} {
		tasks, err := task.List(root, st)
		require.NoError(t, err)
		for _, tf := range tasks {
			if tf.ID == id {
				return tf
			}
		}
	}
	t.Fatalf("task %s not found in any status dir", id)
	return nil
}

func readExecutionRecordAdapter(t *testing.T, root string) (string, bool) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "gtms", "execution", "*.results.yaml"))
	require.NoError(t, err)
	if len(matches) == 0 {
		return "", false
	}
	require.Len(t, matches, 1)
	data, err := os.ReadFile(matches[0])
	require.NoError(t, err)
	var rf struct {
		Adapter   string `yaml:"adapter"`
		Framework string `yaml:"framework"`
		Results   []struct {
			Adapter string `yaml:"adapter"`
		} `yaml:"results"`
	}
	require.NoError(t, yaml.Unmarshal(data, &rf))
	assert.Equal(t, "bats", rf.Framework, "AC8: the execution record framework is the task framework")
	if len(rf.Results) == 1 {
		assert.Equal(t, rf.Adapter, rf.Results[0].Adapter)
	}
	return rf.Adapter, true
}

func TestBUG233_AsyncExecute_ReplacedContract_KeepsIdentity(t *testing.T) {
	skipIfShort(t)

	// The status script truncates the handoff to only the outcome plus WRONG identity,
	// the way a hand-written `printf > $GTMS_RESULT_FILE` adapter does.
	const replacePass = "#!/bin/sh\n" +
		"{ printf 'command: automate\\ntask: task-00000000\\nadapter: someone-else\\n'; " +
		"printf 'mode: sync\\ntarget: tc-wrong\\nframework: fx\\n'; " +
		"printf 'status: complete\\nresult: fail\\nsummary: x\\n'; } > \"${GTMS_RESULT_FILE}\"\n"

	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: t\n  repo: r\n")
	writeTestFile(t, root, "status.sh", replacePass)
	seedAsyncExecuteTask(t, root, "task-aaaaaaaa", "tc-aaaaaaaa")

	cfg := asyncStatusConfig("execute", "status.sh")
	tf := taskByID(t, root, "task-aaaaaaaa")
	require.NoError(t, checkAsyncStatus(context.Background(), root, cfg, tf, "execute"))

	rc, err := result.Read(result.ResultPath(root, "task-aaaaaaaa"))
	require.NoError(t, err)
	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, "task-aaaaaaaa", rc.Task)
	assert.Equal(t, "asyncfx", rc.Adapter)
	assert.Equal(t, "async", rc.Mode)
	assert.NotEmpty(t, rc.Created)
	assert.Equal(t, "tc-aaaaaaaa", rc.Target, "AC8: target restored even when the script wrote another")
	assert.Equal(t, "bats", rc.Framework, "AC8: framework restored even when the script wrote another")
	assert.Equal(t, "fail", rc.Result, "the adapter's outcome is kept")
	assert.True(t, result.IsTerminalExecuteContract(rc))

	execAdapter, ok := readExecutionRecordAdapter(t, root)
	require.True(t, ok, "a completed async execute writes an execution record")
	assert.Equal(t, "asyncfx", execAdapter, "AC4: the execution record names the resolved adapter")
}

func TestBUG233_AsyncExecute_InvalidContract_ErrorCarriesIdentity(t *testing.T) {
	skipIfShort(t)
	// status: complete with no result fails validation on the async read boundary.
	const replaceInvalid = "#!/bin/sh\n" +
		"{ printf 'status: complete\\nsummary: no-result\\n'; } > \"${GTMS_RESULT_FILE}\"\n"

	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: t\n  repo: r\n")
	writeTestFile(t, root, "status.sh", replaceInvalid)
	seedAsyncExecuteTask(t, root, "task-bbbbbbbb", "tc-bbbbbbbb")

	cfg := asyncStatusConfig("execute", "status.sh")
	tf := taskByID(t, root, "task-bbbbbbbb")
	require.NoError(t, checkAsyncStatus(context.Background(), root, cfg, tf, "execute"))

	rc, err := result.Read(result.ResultPath(root, "task-bbbbbbbb"))
	require.NoError(t, err)
	assert.Equal(t, "error", rc.Status)
	assert.Empty(t, rc.Result)
	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, "task-bbbbbbbb", rc.Task)
	assert.Equal(t, "asyncfx", rc.Adapter)
	assert.Equal(t, "async", rc.Mode)
	assert.Equal(t, "tc-bbbbbbbb", rc.Target)
	assert.Equal(t, "bats", rc.Framework)
	assert.True(t, result.IsTerminalExecuteContract(rc))
	assert.True(t, result.TargetIsTestCaseScoped(rc), "gtms delete must attribute it")

	// AC8: the async error path writes no execution record; that does not change.
	_, ok := readExecutionRecordAdapter(t, root)
	assert.False(t, ok, "no execution record on the async error path")
}
