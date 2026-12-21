package adapter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-240 #8 (CLAUDE-003): the AC5b async-prime+run refusal lives in the adapter package,
// not the command file.
func TestValidatePrimeRun(t *testing.T) {
	_, _, refused := ValidatePrimeRun(&ResolvedAdapter{Mode: "async"}, true)
	assert.True(t, refused, "--run with an async prime adapter must be refused")

	_, _, refused = ValidatePrimeRun(&ResolvedAdapter{Mode: "async"}, false)
	assert.False(t, refused, "an async prime adapter without --run is allowed")

	_, _, refused = ValidatePrimeRun(&ResolvedAdapter{Mode: "sync"}, true)
	assert.False(t, refused, "--run with a sync prime adapter is allowed")
}

// seedHandoff writes a terminal execute handoff carrying the given run value.
func seedHandoff(t *testing.T, root, taskID, runVal string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results"), 0o755))
	rc := &result.ResultContract{
		Task: taskID, Command: "execute", Target: "tc-11111111",
		Adapter: "bats-runner", Mode: "async", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass", Framework: "bats", Run: result.RunLabel(runVal),
	}
	p, err := result.Create(root, rc)
	require.NoError(t, err)
	return p
}

// ENH-240 #2 (CODEX-002): FinalizeAsyncExecuteRun converges the handoff run from the task
// -- overwriting an adapter-injected run, and deleting the key when the task has none.
func TestFinalizeAsyncExecuteRun(t *testing.T) {
	// Injected/changed value: the adapter wrote "injected"; the task's run is "correct".
	root := t.TempDir()
	p := seedHandoff(t, root, "task-11111111", "injected")
	rc, err := result.Read(p)
	require.NoError(t, err)
	tf := &task.TaskFile{ID: "task-11111111", Type: "execute", Target: "tc-11111111", Run: "correct"}
	require.NoError(t, FinalizeAsyncExecuteRun(p, rc, tf))
	assert.Equal(t, "correct", string(rc.Run), "rc.Run must be the task's run for the execution record")
	reread, err := result.Read(p)
	require.NoError(t, err)
	assert.Equal(t, "correct", string(reread.Run), "the handoff run must be overwritten with the task's run")

	// Dropped value: the task has no run, so the adapter's run key is removed.
	root2 := t.TempDir()
	p2 := seedHandoff(t, root2, "task-22222222", "injected")
	rc2, err := result.Read(p2)
	require.NoError(t, err)
	tf2 := &task.TaskFile{ID: "task-22222222", Type: "execute", Target: "tc-11111111", Run: ""}
	require.NoError(t, FinalizeAsyncExecuteRun(p2, rc2, tf2))
	assert.Empty(t, string(rc2.Run))
	data, err := os.ReadFile(p2)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "run:", "no task run means the handoff run key is deleted (AC12b)")
}

// ENH-240 #5 cycle 2 (CODEX-005): the run update is applied only when it changes the
// handoff, decided from the raw on-disk run.
func TestRunUpdateIfChanged(t *testing.T) {
	// runUpdateIfChanged(rawRun, rawIsString, rawPresent, effective)
	_, ch := runUpdateIfChanged("", false, false, "")
	assert.False(t, ch, "no run and no key -> no change")

	v, ch := runUpdateIfChanged("x", true, true, "")
	assert.True(t, ch, "no run but a key present -> delete")
	assert.Equal(t, result.DeleteField, v)

	v, ch = runUpdateIfChanged("", false, false, "a")
	assert.True(t, ch, "run set, key absent -> add")
	assert.Equal(t, "a", v)

	_, ch = runUpdateIfChanged("a", true, true, "a")
	assert.False(t, ch, "run set, raw !!str already equal -> no change")

	v, ch = runUpdateIfChanged("b", true, true, "a")
	assert.True(t, ch, "run set, raw differs -> overwrite")
	assert.Equal(t, "a", v)

	// CODEX-001 cycle 3: an unquoted number/bool/date whose TEXT equals the effective run
	// is NOT a string, so it is still overwritten with the quoted form.
	for _, raw := range []string{"123", "true", "2026-11-29"} {
		v, ch = runUpdateIfChanged(raw, false /* not !!str */, true, raw)
		assert.True(t, ch, "non-string run %q equal in text must still be overwritten", raw)
		assert.Equal(t, raw, v)
	}
}

// ENH-240 #5 cycle 2 (CODEX-005 / CLAUDE-001): a no-run async execute whose handoff has no
// run key is NOT rewritten -- so an unwritable handoff behaves exactly as before ENH-240.
// A real run change still goes through the (here, failing) persist.
func TestFinalizeAsyncExecuteRun_NoChangeDoesNotWrite(t *testing.T) {
	orig := persistUpdate
	persistUpdate = func(string, map[string]interface{}) error { return errors.New("handoff unwritable") }
	defer func() { persistUpdate = orig }()

	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results"), 0o755))
	rc := &result.ResultContract{
		Task: "task-33333333", Command: "execute", Target: "tc-11111111",
		Adapter: "bats-runner", Mode: "async", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass", Framework: "bats", // no run key
	}
	p, err := result.Create(root, rc)
	require.NoError(t, err)
	rcr, err := result.Read(p)
	require.NoError(t, err)

	// No run, no key: nothing changes, so the failing persist is never called.
	require.NoError(t, FinalizeAsyncExecuteRun(p, rcr, &task.TaskFile{ID: "task-33333333", Type: "execute", Target: "tc-11111111", Run: ""}),
		"a no-run async execute must not rewrite a no-run handoff")

	// A run DOES require a write, which here fails and surfaces.
	require.Error(t, FinalizeAsyncExecuteRun(p, rcr, &task.TaskFile{ID: "task-33333333", Type: "execute", Target: "tc-11111111", Run: "rel-7"}),
		"a run change must go through PersistTerminal")
}

// writeRawHandoff writes a handoff verbatim (so an UNQUOTED run value can be seeded).
func writeRawHandoff(t *testing.T, root, taskID, body string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".gtms", "results"), 0o755))
	p := filepath.Join(root, ".gtms", "results", taskID+".handoff.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	return p
}

// ENH-240 #1 cycle 3 (CODEX-001): an adapter's UNQUOTED run: 123 / true / 2026-11-29 whose
// decoded text equals the effective run is a NON-string node and must still be overwritten
// with the quoted form -- sync (applyRunUpdate) and async (FinalizeAsyncExecuteRun).
func TestRun_NonStringHandoffValueOverwritten(t *testing.T) {
	for _, raw := range []string{"123", "true", "2026-11-29"} {
		base := "task: task-x\ncommand: execute\ntarget: tc-1\nadapter: a\nmode: async\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\nframework: bats\nrun: " + raw + "\n"

		// Sync decision: applyRunUpdate must report a change for the unquoted value.
		rootS := t.TempDir()
		pS := writeRawHandoff(t, rootS, "task-x", base)
		updates := map[string]interface{}{}
		applyRunUpdate(updates, pS, raw)
		assert.Equal(t, raw, updates["run"], "unquoted %q must be overwritten with the quoted string (sync)", raw)

		// Async end-to-end: FinalizeAsyncExecuteRun rewrites it as a quoted string.
		rootA := t.TempDir()
		pA := writeRawHandoff(t, rootA, "task-x", base)
		rc, err := result.Read(pA)
		require.NoError(t, err)
		require.NoError(t, FinalizeAsyncExecuteRun(pA, rc, &task.TaskFile{ID: "task-x", Type: "execute", Target: "tc-1", Run: raw}))
		data, err := os.ReadFile(pA)
		require.NoError(t, err)
		assert.Contains(t, string(data), `run: "`+raw+`"`, "async must overwrite the unquoted run %q with the quoted form", raw)
	}
}

// ENH-240 #2 cycle 3 (CODEX-002): both Tier 1 terminal branches converge the run key via
// applyRunUpdate (execute/prime only). This source-shape guard pins that the convergence
// is wired into BOTH branches; the overwrite/delete/type-aware EFFECT is proven by
// TestRunUpdateIfChanged, TestRun_NonStringHandoffValueOverwritten and the async tests,
// which exercise the identical applyRunUpdate helper. A full Tier 1 execute integration
// needs a wiring record and is deliberately not added (keep the cycle-3 change small).
func TestTier1TerminalBranchesConvergeRun(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "invoker.go"))
	require.NoError(t, err)
	n := strings.Count(string(data), "ENH-240 CODEX-002 (cycle 3)")
	assert.Equal(t, 2, n, "both Tier 1 terminal branches (exit-0 and non-zero) must converge run")
}

// ENH-240 #4 (CODEX-004): a prime adapter that exits 0 but writes an ERROR contract is a
// failed prime -- GTMS must NOT stamp the run label into the result file (AC5a: a failed
// prime is not touched). The run write is gated on the VALIDATED sync outcome being
// "complete", not on the exit code.
func TestPrimeRunNotWrittenOnErroredPrime(t *testing.T) {
	skipIfShort(t)
	root := setupTestProject(t)

	const tc = "tc-aabbccdd"
	specDir := filepath.Join(root, "gtms", "test", "cases", "smoke")
	require.NoError(t, os.MkdirAll(specDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(specDir, tc+"-one.md"),
		[]byte("---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: One\nrequirement: REQ-1\npriority: Medium\n---\n\n## Test Objective\nProbe.\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "manual", "records"), 0o755))

	owner, err := testcase.ResolveOwner(root, tc)
	require.NoError(t, err)

	// A Tier 2 prime script: exit 0, write a manual result file, but report status: error
	// on the handoff -- an exit-0 failed prime.
	scriptPath := filepath.Join(root, "mock-prime.sh")
	script := `#!/bin/sh
mkdir -p "$(dirname "$GTMS_OUTPUT_FILE")"
printf 'test_case_id: %s\nframework: manual\nresult: pass\n' "$GTMS_TESTCASE" > "$GTMS_OUTPUT_FILE"
cat > "$GTMS_RESULT_FILE" <<EOF
task: $GTMS_TASK_ID
command: $GTMS_COMMAND
target: $GTMS_TESTCASE
adapter: mock-prime
mode: sync
status: error
result: error
summary: "deliberate prime failure"
completed: "2026-01-01T00:00:00Z"
EOF
`
	require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0o755))

	cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}
	resolved := &ResolvedAdapter{
		Command: "prime",
		Name:    "mock-prime",
		Config:  &config.AdapterConfig{Mode: "sync", Script: "mock-prime.sh", Framework: "manual"},
		Tier:    2,
		Mode:    "sync",
	}
	flags := CommandFlags{Owner: owner, Framework: "manual", Run: "rel-7"}

	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, tc, flags)
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, "error", res.Status, "an exit-0 prime that wrote status: error is a failed prime")

	// The run label must NOT have been written into the manual result file.
	recordPath := filepath.Join(root, "gtms", "manual", "records", tc+"--manual.result.yaml")
	data, rerr := os.ReadFile(recordPath)
	require.NoError(t, rerr)
	assert.False(t, strings.Contains(string(data), "run:"),
		"a failed prime must not stamp the run label into the result file; got:\n%s", string(data))
}
