package adapter

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// BUG-233: a synchronous Tier 2 execute adapter that replaced the result contract
// with only status/result/summary (or status: error + summary) leaves a valid
// terminal contract missing GTMS's five owned identity fields. GTMS must put its own
// values back -- command: execute, the task's id, the resolved adapter's name, its
// mode and the task's created time -- on the handoff and on the pipeline records, so
// IsTerminalExecuteContract sees the run and the execution record names the adapter.

// runReplacingExecute runs an execute adapter whose script overwrites the handoff
// with exactly body (a POSIX-sh heredoc into $GTMS_RESULT_FILE) and exits 0. It
// returns the InvokeResult and the handoff read back from disk.
func runReplacingExecute(t *testing.T, root string, cfg *config.Config, adapterName, body string) (*InvokeResult, *result.ResultContract) {
	t.Helper()
	scriptPath := writeTier2Script(t, root, adapterName+".sh", body+"\nexit 0\n")
	resolved := &ResolvedAdapter{
		Command: "execute",
		Name:    adapterName,
		Config:  &config.AdapterConfig{Mode: "sync", Script: scriptPath, Framework: "playwright"},
		Tier:    2,
		Mode:    "sync",
	}
	flags := CommandFlags{ArtefactFile: "gtms/automation/specs/tc-acid-checkout.spec.ts", Framework: "playwright"}
	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-acid", withOwner(t, root, "tc-acid", flags))
	require.NoError(t, err)
	require.NotNil(t, res)
	rc, rcErr := result.Read(result.ResultPath(root, res.TaskID))
	require.NoError(t, rcErr)
	return res, rc
}

// readExecutionAdapter returns the `adapter:` value of the single execution record
// under gtms/execution/, or "" and false when none was written.
func readExecutionAdapter(t *testing.T, root string) (string, bool) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "gtms", "execution", "*.results.yaml"))
	require.NoError(t, err)
	if len(matches) == 0 {
		return "", false
	}
	require.Len(t, matches, 1, "expected exactly one execution record")
	data, err := os.ReadFile(matches[0])
	require.NoError(t, err)
	// The top-level `adapter:` field (execution.ResultsFile.Adapter). Reading the
	// contract back as a map keeps this robust to field ordering.
	var rf struct {
		Adapter string `yaml:"adapter"`
		Results []struct {
			Adapter string `yaml:"adapter"`
		} `yaml:"results"`
	}
	require.NoError(t, yaml.Unmarshal(data, &rf))
	// Both AC4 adapter fields must agree.
	if len(rf.Results) == 1 {
		assert.Equal(t, rf.Adapter, rf.Results[0].Adapter, "both execution-record adapter fields must match")
	}
	return rf.Adapter, true
}

// TestBUG233_ReplacedContract_SyncExecute_KeepsIdentity covers AC1, AC2, AC3 and AC4
// for the synchronous Tier 2 execute path: every valid-terminal outcome, with the
// adapter leaving the five fields out and with it writing wrong values.
func TestBUG233_ReplacedContract_SyncExecute_KeepsIdentity(t *testing.T) {
	skipIfShort(t)

	// outcome lines the replacing adapter writes (valid terminal contracts).
	outcomes := []struct {
		name    string
		lines   string // status/result/summary lines
		isError bool   // status: error expected on the handoff
	}{
		{"pass", "printf 'status: complete\\nresult: pass\\nsummary: ok\\n'", false},
		{"fail", "printf 'status: complete\\nresult: fail\\nsummary: x\\n'", false},
		{"skip", "printf 'status: complete\\nresult: skip\\nsummary: s\\n'", false},
		{"result_error", "printf 'status: complete\\nresult: error\\nsummary: e\\n'", false},
		{"status_error", "printf 'status: error\\nsummary: boom\\n'", true},
	}

	// prelude: how the adapter (mis)handles the five identity fields.
	//   "missing" -> writes only the outcome lines (the simplest adapter).
	//   "wrong"   -> writes a wrong value for each of the five first.
	preludes := map[string]string{
		"missing": "",
		"wrong": "printf 'command: automate\\ntask: task-00000000\\n" +
			"adapter: someone-else\\nmode: async\\ncreated: 1999-01-01T00:00:00Z\\n'; ",
	}

	for _, oc := range outcomes {
		for pname, prelude := range preludes {
			oc, pname, prelude := oc, pname, prelude
			t.Run(oc.name+"_"+pname, func(t *testing.T) {
				root, cfg := setupExecuteTestProject(t)
				// The replacing adapter: truncate with `>`, writing the prelude (if any)
				// and the outcome lines, and nothing else.
				body := "{ " + prelude + oc.lines + "; } > \"${GTMS_RESULT_FILE}\""
				res, rc := runReplacingExecute(t, root, cfg, "replacing-tier2", body)

				// AC1/AC2: GTMS's five owned values are on the handoff, replacing a
				// missing field or a wrong one.
				assert.Equal(t, "execute", rc.Command, "command must be GTMS's execute")
				assert.Equal(t, res.TaskID, rc.Task, "task must be the real task id")
				assert.Equal(t, "replacing-tier2", rc.Adapter, "adapter must be the resolved name")
				assert.Equal(t, "sync", rc.Mode, "mode must be the resolved mode")
				assert.NotEmpty(t, rc.Created, "created must be set")
				assert.NotEqual(t, "1999-01-01T00:00:00Z", rc.Created, "created must be GTMS's, not the adapter's")

				// AC3: the run is a terminal execute contract, so status/map/gaps see it.
				assert.True(t, result.IsTerminalExecuteContract(rc), "must read as a terminal execute contract")
				assert.True(t, result.TargetIsTestCaseScoped(rc), "gtms delete must attribute it (AC6)")
				assert.Equal(t, "tc-acid", rc.Target, "target must be the test case id")

				if oc.isError {
					assert.Equal(t, "error", rc.Status)
				} else {
					assert.Equal(t, "complete", rc.Status)
				}

				// AC4: for a complete run the execution record names the resolved adapter
				// in both adapter fields. (status: error writes an execution record too on
				// the sync path, with the adapter named; assert whenever one exists.)
				if execAdapter, ok := readExecutionAdapter(t, root); ok {
					assert.Equal(t, "replacing-tier2", execAdapter, "execution record must name the resolved adapter, never \"\"")
				}
			})
		}
	}
}

// TestBUG233_InvalidReplacedContract_SyncExecute_ErrorCarriesIdentity covers AC2a:
// an invalid replaced contract (status: complete with no result) is recorded as
// status: error, and that error handoff carries GTMS's five values, the TC id in
// target and the task's framework.
func TestBUG233_InvalidReplacedContract_SyncExecute_ErrorCarriesIdentity(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)
	// status: complete with no result fails result.Validate -> invalid-contract recovery.
	body := "{ printf 'status: complete\\nsummary: no-result\\n'; } > \"${GTMS_RESULT_FILE}\""
	_, rc := runReplacingExecute(t, root, cfg, "invalid-tier2", body)

	assert.Equal(t, "error", rc.Status, "an invalid contract is recorded as error")
	assert.Empty(t, rc.Result, "error carries no result")
	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, "invalid-tier2", rc.Adapter)
	assert.Equal(t, "sync", rc.Mode)
	assert.NotEmpty(t, rc.Task)
	assert.NotEmpty(t, rc.Created)
	assert.Equal(t, "tc-acid", rc.Target, "AC2a: the error handoff carries the TC id")
	assert.Equal(t, "playwright", rc.Framework, "AC2a: the error handoff carries the task framework")
	assert.True(t, result.IsTerminalExecuteContract(rc))
	assert.True(t, result.TargetIsTestCaseScoped(rc))
}

// TestBUG233_FullContract_SyncExecute_Unchanged covers AC12: an adapter that writes a
// full, correct contract (keeping the GTMS lines) produces the expected handoff with
// no identity change -- the != guards make the restore a no-op.
func TestBUG233_FullContract_SyncExecute_Unchanged(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)
	body := "{ " +
		"printf 'task: %s\\n' \"${GTMS_TASK_ID}\"; " +
		"printf 'command: %s\\n' \"${GTMS_COMMAND}\"; " +
		"printf 'target: %s\\n' \"${GTMS_TESTCASE}\"; " +
		"printf 'adapter: full-tier2\\nmode: sync\\n'; " +
		"printf 'status: complete\\nresult: pass\\nsummary: ok\\n'; " +
		"} > \"${GTMS_RESULT_FILE}\""
	res, rc := runReplacingExecute(t, root, cfg, "full-tier2", body)

	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, res.TaskID, rc.Task)
	assert.Equal(t, "full-tier2", rc.Adapter)
	assert.Equal(t, "sync", rc.Mode)
	assert.Equal(t, "pass", rc.Result)
	assert.True(t, result.IsTerminalExecuteContract(rc))
	if execAdapter, ok := readExecutionAdapter(t, root); ok {
		assert.Equal(t, "full-tier2", execAdapter)
	}
}

// TestBUG233_RestoreAsyncTier2Identity is the unit of the async helper (AC8/AC9a): a
// replaced async handoff missing or carrying wrong identity is restored from the task,
// including target and framework, and mutates rc for the records written next.
func TestBUG233_RestoreAsyncTier2Identity(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results"), 0o755))

	// A handoff the async status script replaced with only the outcome plus WRONG
	// identity: another command, task, adapter, mode, target and framework.
	rc := &result.ResultContract{
		Task: "task-99999999", Command: "automate", Target: "tc-wrong",
		Adapter: "someone-else", Mode: "async", Framework: "fx",
		Status: "complete", Result: "fail", Summary: "x",
	}
	p, err := result.Create(root, rc)
	require.NoError(t, err)

	tf := &task.TaskFile{
		ID: "task-11111111", Type: "execute", Target: "tc-acid",
		Adapter: "bats-reader", Framework: "bats", Created: "2026-11-30T00:00:00Z",
	}
	require.NoError(t, RestoreAsyncTier2Identity(p, rc, tf, "execute", tf.Adapter, "async"))

	// rc mutated for the execution/wiring record the caller writes next.
	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, "task-11111111", rc.Task)
	assert.Equal(t, "bats-reader", rc.Adapter)
	assert.Equal(t, "async", rc.Mode)
	assert.Equal(t, "2026-11-30T00:00:00Z", rc.Created)
	assert.Equal(t, "tc-acid", rc.Target)
	assert.Equal(t, "bats", rc.Framework)

	// ... and persisted to the handoff.
	reread, err := result.Read(p)
	require.NoError(t, err)
	assert.Equal(t, "execute", reread.Command)
	assert.Equal(t, "task-11111111", reread.Task)
	assert.Equal(t, "bats-reader", reread.Adapter)
	assert.Equal(t, "async", reread.Mode)
	assert.Equal(t, "tc-acid", reread.Target)
	assert.Equal(t, "bats", reread.Framework)
	assert.True(t, result.IsTerminalExecuteContract(reread))
	assert.Equal(t, "fail", reread.Result, "the adapter's outcome is kept")

	// AC12: a handoff that already carries the right identity is not rewritten.
	before, err := os.ReadFile(p)
	require.NoError(t, err)
	require.NoError(t, RestoreAsyncTier2Identity(p, reread, tf, "execute", tf.Adapter, "async"))
	after, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "no change means no write")
}
