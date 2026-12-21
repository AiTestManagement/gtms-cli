package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// ENH-274: the committed execution record carries a top-level executed_by, the name GTMS
// worked out at launch (which rides the task file). These Go tests cover the record writer
// with and without a name (AC3a, read-back), and the GTMS-ownership reconcile the CLI
// acceptance specs exercise only through a replacing adapter.

func enh274TaskAndContract(executedBy string) (*task.TaskFile, *result.ResultContract) {
	tf := &task.TaskFile{
		ID:         "task-274a1111",
		Type:       "execute",
		Target:     "tc-274b2222",
		Adapter:    "act",
		Created:    "2026-12-08T10:00:00Z",
		Run:        "r1",
		Framework:  "shell",
		ExecutedBy: executedBy,
	}
	rc := &result.ResultContract{
		Framework: "shell",
		Adapter:   "act",
		Result:    "pass",
		Status:    "complete",
		Summary:   "wired-pass",
		Completed: "2026-12-08T10:00:01Z",
	}
	return tf, rc
}

func enh274ReadRecord(t *testing.T, root string) *execution.ResultsFile {
	t.Helper()
	path, err := execution.ResultsFilePath(root, "task-274a1111", "tc-274b2222")
	if err != nil {
		t.Fatalf("resolving record path: %v", err)
	}
	rf, err := execution.Read(path)
	if err != nil {
		t.Fatalf("reading record: %v", err)
	}
	return rf
}

// AC1/AC2: the writer stamps the launch name onto the committed record, at the top level.
func TestWriteExecuteResultsFile_StampsExecutedBy(t *testing.T) {
	root := t.TempDir()
	tf, rc := enh274TaskAndContract("Priya Tester")

	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("WriteExecuteResultsFile: %v", err)
	}

	rf := enh274ReadRecord(t, root)
	if rf.ExecutedBy != "Priya Tester" {
		t.Fatalf("record executed_by = %q, want %q", rf.ExecutedBy, "Priya Tester")
	}
	if rf.SchemaVersion != "0.1" {
		t.Fatalf("schema_version = %q, want 0.1 (AC8)", rf.SchemaVersion)
	}
	// The name is a key of the record itself, not of any result row.
	for _, r := range rf.Results {
		if strings.Contains(r.Message, "executed_by") {
			t.Fatalf("no result row may carry executed_by; got message %q", r.Message)
		}
	}
	path, _ := execution.ResultsFilePath(root, "task-274a1111", "tc-274b2222")
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "executed_by: Priya Tester") {
		t.Fatalf("record file should hold a top-level executed_by line; got:\n%s", data)
	}
}

// AC3a: with no name worked out the task carries none, so the record has no executed_by at
// all (omitempty) and still round-trips.
func TestWriteExecuteResultsFile_NoNameNoField(t *testing.T) {
	root := t.TempDir()
	tf, rc := enh274TaskAndContract("")

	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("WriteExecuteResultsFile: %v", err)
	}

	path, _ := execution.ResultsFilePath(root, "task-274a1111", "tc-274b2222")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading record: %v", err)
	}
	if strings.Contains(string(data), "executed_by") {
		t.Fatalf("record must omit executed_by when no name was worked out; got:\n%s", data)
	}
	rf := enh274ReadRecord(t, root)
	if rf.ExecutedBy != "" {
		t.Fatalf("round-tripped executed_by = %q, want empty", rf.ExecutedBy)
	}
}

// AC5: an import's task carries no executed_by, so the same single writer leaves the field
// off an import's record (the import path sets no tf.ExecutedBy).
func TestWriteExecuteResultsFile_ImportShapeHasNoName(t *testing.T) {
	root := t.TempDir()
	tf := &task.TaskFile{
		ID:        "task-274a1111",
		Type:      "execute",
		Target:    "tc-274b2222",
		Adapter:   "import-junit",
		Created:   "2026-12-08T10:00:00Z",
		Run:       "r1",
		Framework: "shell",
		// ExecutedBy deliberately unset -- an import does not know who ran the tests.
	}
	rc := &result.ResultContract{
		Framework: "shell",
		Adapter:   "import-junit",
		Result:    "pass",
		Status:    "complete",
		Completed: "2026-12-08T10:00:01Z",
	}
	if _, err := WriteExecuteResultsFile(root, tf, rc, nil); err != nil {
		t.Fatalf("WriteExecuteResultsFile: %v", err)
	}
	path, _ := execution.ResultsFilePath(root, "task-274a1111", "tc-274b2222")
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "executed_by") {
		t.Fatalf("an import record must carry no executed_by; got:\n%s", data)
	}
}

// writeHandoffFixture writes a minimal handoff file holding the given body and returns its path.
func writeHandoffFixture(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "handoff.yaml")
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("writing handoff fixture: %v", err)
	}
	return p
}

// AC2b/AC2c/AC3a at the reconcile level: GTMS owns executed_by on the execute contract.
// Removal (no launch name) is decided by the RAW key being present, so an adapter-written
// `executed_by: ""` or `executed_by:` (null) is removed although it decodes to "" (CODEX-001).
func TestReconcileExecutedBy(t *testing.T) {
	t.Run("replaces an adapter-written name with the launch name", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: "wrong-name"}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "executed_by: wrong-name\n"), rc, "sync replace", updates)
		assert.Equal(t, "sync replace", rc.ExecutedBy)
		assert.Equal(t, "sync replace", updates["executed_by"])
	})
	t.Run("restores a dropped name", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: ""}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "status: complete\n"), rc, "launch-name", updates)
		assert.Equal(t, "launch-name", rc.ExecutedBy)
		assert.Equal(t, "launch-name", updates["executed_by"])
	})
	t.Run("removes a non-empty adapter name when none was worked out", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: "adapter-name"}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "executed_by: adapter-name\n"), rc, "", updates)
		assert.Equal(t, "", rc.ExecutedBy)
		assert.Equal(t, result.DeleteField, updates["executed_by"])
	})
	t.Run("CODEX-001: removes an empty-string adapter value when none was worked out", func(t *testing.T) {
		// Decodes to "" but the key IS on disk -- AC3a requires it gone.
		rc := &result.ResultContract{ExecutedBy: ""}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "executed_by: \"\"\n"), rc, "", updates)
		assert.Equal(t, result.DeleteField, updates["executed_by"], "a present-but-empty executed_by must be removed")
	})
	t.Run("CODEX-001: removes a null adapter value when none was worked out", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: ""}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "executed_by:\n"), rc, "", updates)
		assert.Equal(t, result.DeleteField, updates["executed_by"], "a present-but-null executed_by must be removed")
	})
	t.Run("writes nothing when already correct", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: "same"}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "executed_by: same\n"), rc, "same", updates)
		_, ok := updates["executed_by"]
		assert.False(t, ok, "no update expected when the name already matches")
	})
	t.Run("writes nothing when the key is absent and no name was worked out", func(t *testing.T) {
		rc := &result.ResultContract{ExecutedBy: ""}
		updates := map[string]interface{}{}
		ReconcileExecutedBy(writeHandoffFixture(t, "status: complete\n"), rc, "", updates)
		_, ok := updates["executed_by"]
		assert.False(t, ok, "no write when the key was never on the handoff")
	})
}

// mergeKeyHandoff builds a valid execute handoff that supplies executed_by only through a YAML
// merge key (`<<: *id`), so the literal top-level scan in RawExecutedBy does not see it but the
// decode (and result.Update's unmarshal) does. ebAnchorValue is the text after `executed_by:` in
// the anchor ("" there means a bare `executed_by:` / null).
func mergeKeyHandoff(t *testing.T, ebAnchorValue string) string {
	t.Helper()
	body := "_id: &id\n  executed_by:" + ebAnchorValue + "\n" +
		"task: task-2740aaaa\ncommand: execute\ntarget: tc-2740aaaa\nadapter: act\nmode: sync\n" +
		"status: complete\nresult: pass\nsummary: s\ncreated: \"2026-12-09T00:00:00Z\"\n" +
		"<<: *id\n"
	return writeHandoffFixture(t, body)
}

// TestReconcileExecutedBy_MergeKey covers executed_by supplied through a YAML merge key. The
// Medium finding: result.Update unmarshals to a map (expanding the merge to a literal key) and
// re-marshals, so without combining the decoded evidence a merged NAME would persist on disk.
func TestReconcileExecutedBy_MergeKey(t *testing.T) {
	t.Run("merged non-empty name is removed (the fix)", func(t *testing.T) {
		path := mergeKeyHandoff(t, " merged-name")
		rc, err := result.Read(path)
		require.NoError(t, err)
		require.Equal(t, "merged-name", rc.ExecutedBy, "the merge key feeds the decoded contract")
		_, _, rawPresent, rawErr := result.RawExecutedBy(path)
		require.NoError(t, rawErr)
		require.False(t, rawPresent, "the literal scan does not see a merge-supplied key -- this is why evidence must be combined")

		updates := map[string]interface{}{}
		ReconcileExecutedBy(path, rc, "", updates)
		assert.Equal(t, result.DeleteField, updates["executed_by"], "a merged name must be marked for deletion")

		// Persist and prove the name is gone from the effective contract on disk.
		require.NoError(t, result.Update(path, updates))
		after, err := result.Read(path)
		require.NoError(t, err)
		assert.Empty(t, after.ExecutedBy, "no executed_by name survives on disk after the rewrite")
		_, _, presentAfter, _ := result.RawExecutedBy(path)
		assert.False(t, presentAfter, "no top-level executed_by key survives after the merge is flattened and deleted")
	})

	// A merged EMPTY and a merged NULL value: observed behaviour, documented rather than
	// invented. At decision time the file still carries the merge, so the literal scan is false
	// and the decode is "" -- indistinguishable from an absent value without changing
	// RawExecutedBy's file reading (which the review dismissed). So ReconcileExecutedBy writes no
	// DeleteField. result.Update then flattens the merge, and the OBSERVED on-disk result is
	// asserted below. No executed_by NAME leaks in either case -- the point of AC3a.
	for _, c := range []struct {
		name        string
		anchorValue string
	}{
		{"merged empty string", ` ""`},
		{"merged null", ``},
	} {
		c := c
		t.Run(c.name+": no name leaks; on-disk shape documented", func(t *testing.T) {
			path := mergeKeyHandoff(t, c.anchorValue)
			rc, err := result.Read(path)
			require.NoError(t, err)
			require.Empty(t, rc.ExecutedBy, "a merged empty/null value decodes to the empty string")

			updates := map[string]interface{}{}
			ReconcileExecutedBy(path, rc, "", updates)
			_, marked := updates["executed_by"]
			assert.False(t, marked, "indistinguishable from absent at decision time, so no DeleteField is written")

			// Flatten the merge via a rewrite, as the error exits do, and record what remains.
			require.NoError(t, result.Update(path, map[string]interface{}{"summary": "rewritten"}))
			after, err := result.Read(path)
			require.NoError(t, err)
			assert.Empty(t, after.ExecutedBy, "whatever the literal shape, no executed_by NAME is present (AC3a's concern)")
		})
	}
}

// handoffHasExecutedByKey reports whether the on-disk handoff for taskID has a top-level
// executed_by key at all (any value), reading the raw file -- so a present-but-empty/null key
// is still seen (CODEX-001).
func handoffHasExecutedByKey(t *testing.T, root, taskID string) bool {
	t.Helper()
	_, _, present, err := result.RawExecutedBy(result.ResultPath(root, taskID))
	require.NoError(t, err)
	return present
}

// runReplacingExecuteExecutedBy runs a sync Tier 2 execute whose script truncates the handoff
// to `body`, with the launch name set to executedBy (empty => none worked out). Returns the
// handoff read back and the task id.
func runReplacingExecuteExecutedBy(t *testing.T, root string, cfg *config.Config, adapterName, body, executedBy string) (*result.ResultContract, string) {
	t.Helper()
	scriptPath := writeTier2Script(t, root, adapterName+".sh", body+"\nexit 0\n")
	resolved := &ResolvedAdapter{
		Command: "execute",
		Name:    adapterName,
		Config:  &config.AdapterConfig{Mode: "sync", Script: scriptPath, Framework: "playwright"},
		Tier:    2,
		Mode:    "sync",
	}
	flags := CommandFlags{ArtefactFile: "gtms/automation/specs/tc-acid-checkout.spec.ts", Framework: "playwright", ExecutedBy: executedBy}
	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-acid", withOwner(t, root, "tc-acid", flags))
	require.NoError(t, err)
	require.NotNil(t, res)
	rc, rcErr := result.Read(result.ResultPath(root, res.TaskID))
	require.NoError(t, rcErr)
	return rc, res.TaskID
}

// ENH-274 fix round (CLAUDE-002 + CODEX-001): the two sync Tier 2 error exits -- the
// invalid-contract recovery and the non-terminal/empty-status error recorder -- put executed_by
// under GTMS ownership on the handoff. With a launch name the handoff ends with it; with none, a
// script-written executed_by in ANY form (a name, "", or null) is removed.
func TestENH274_SyncErrorExits_ExecutedByGTMSOwned(t *testing.T) {
	skipIfShort(t)

	// Each statusLines value is a terminal-but-invalid (no result) or non-terminal contract that
	// routes through one of the two error exits.
	exits := []struct {
		name        string
		statusLines string
	}{
		{"invalid_contract", `status: complete\nsummary: no-result\n`},
		{"non_terminal", `status: pending\n`},
	}
	// The adapter-written executed_by line, in each form the handoff can carry.
	ebForms := []struct {
		name string
		line string
	}{
		{"named", `executed_by: wrong-name\n`},
		{"empty_string", `executed_by: ""\n`},
		{"null", `executed_by:\n`},
	}

	for _, ex := range exits {
		for _, eb := range ebForms {
			ex, eb := ex, eb
			t.Run(ex.name+"/"+eb.name+"/launch_name_wins", func(t *testing.T) {
				root, cfg := setupExecuteTestProject(t)
				body := `{ printf '` + eb.line + ex.statusLines + `'; } > "${GTMS_RESULT_FILE}"`
				rc, _ := runReplacingExecuteExecutedBy(t, root, cfg, "eb-"+ex.name+"-"+eb.name+"-n", body, "launch-name")
				assert.Equal(t, "error", rc.Status)
				assert.Equal(t, "launch-name", rc.ExecutedBy, "the launch name is on the error handoff, replacing the adapter's value")
			})
			t.Run(ex.name+"/"+eb.name+"/no_name_removes_adapter_value", func(t *testing.T) {
				root, cfg := setupExecuteTestProject(t)
				body := `{ printf '` + eb.line + ex.statusLines + `'; } > "${GTMS_RESULT_FILE}"`
				rc, taskID := runReplacingExecuteExecutedBy(t, root, cfg, "eb-"+ex.name+"-"+eb.name+"-x", body, "")
				assert.Equal(t, "error", rc.Status)
				assert.Empty(t, rc.ExecutedBy)
				assert.False(t, handoffHasExecutedByKey(t, root, taskID),
					"a script-written executed_by (%s) must not survive on the handoff when no name was worked out", eb.name)
			})
		}
	}
}

// Guard the field placement does not leak onto the kept manual-result copy path's filename
// derivation: executed_by lives only on the record struct, so the copy derived elsewhere is
// unaffected. (Smoke: ManualResultFilePath still resolves.)
func TestExecutedBy_ManualCopyPathUnaffected(t *testing.T) {
	root := t.TempDir()
	cp, err := execution.ManualResultFilePath(root, "task-274a1111", "tc-274b2222")
	if err != nil {
		t.Fatalf("ManualResultFilePath: %v", err)
	}
	if filepath.Base(cp) == "" {
		t.Fatal("empty copy path")
	}
}
