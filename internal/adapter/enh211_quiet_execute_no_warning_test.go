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

// ENH-211: gtms execute never adds the "Adapter produced no output." warning for a quiet
// adapter, at either of the two sites in handleSyncResult:
//   - site 1: the Tier 2 finished-result-file branch (predicate: streamed files only)
//   - site 2: the exit-code branch (predicate: the artefact count incl. output-dir scan)
// create/automate/prime are unchanged (Decision 3), which the controls below pin.

const enh211NoOutputWarning = "Adapter produced no output."

// hasWarning reports whether warnings contains an exact match for want.
func enh211HasWarning(warnings []string, want string) bool {
	for _, w := range warnings {
		if w == want {
			return true
		}
	}
	return false
}

// TestENH211_QuietScriptExecute_NoOutputWarning covers AC1 at the Go layer: a Tier 2 execute
// adapter that reports a passing terminal result in its result file and prints nothing gets a
// plain pass with no "Adapter produced no output." warning (site 1). It would fail if the
// execute guard were removed from the finished-result-file branch.
func TestENH211_QuietScriptExecute_NoOutputWarning(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)

	// Quiet pass: write a valid terminal contract to $GTMS_RESULT_FILE and print nothing.
	body := `{ printf 'status: complete\nresult: pass\nsummary: reported by script\n'; } > "${GTMS_RESULT_FILE}"`
	res, rc := runReplacingExecute(t, root, cfg, "quiet-script", body)

	assert.Equal(t, "complete", res.Status)
	assert.Equal(t, "pass", res.Result)
	assert.False(t, enh211HasWarning(res.Warnings, enh211NoOutputWarning),
		"execute must not add the no-output warning for a quiet script adapter, got: %v", res.Warnings)
	assert.Equal(t, "complete", rc.Status)
	assert.Equal(t, "pass", rc.Result)
}

// TestENH211_QuietCommandExecute_NoOutputWarning covers AC2 at the Go layer: a Tier 1 execute
// command adapter that exits 0 and prints nothing gets a plain pass with no no-output warning
// (site 2, the exit-code branch). It would fail if the execute guard were removed there.
func TestENH211_QuietCommandExecute_NoOutputWarning(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)

	resolved := &ResolvedAdapter{
		Command: "execute",
		Name:    "quiet-command",
		Config:  &config.AdapterConfig{Mode: "sync", Command: "true", Framework: "playwright"},
		Tier:    1,
		Mode:    "sync",
	}
	flags := CommandFlags{ArtefactFile: "gtms/automation/specs/tc-acid-checkout.spec.ts", Framework: "playwright"}
	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-acid", withOwner(t, root, "tc-acid", flags))
	require.NoError(t, err)
	require.NotNil(t, res)

	assert.Equal(t, "complete", res.Status)
	assert.Equal(t, "pass", res.Result)
	assert.False(t, enh211HasWarning(res.Warnings, enh211NoOutputWarning),
		"execute must not add the no-output warning for a quiet command adapter, got: %v", res.Warnings)
}

// TestENH211_QuietCreateStillWarns is the Decision-3 control for the exit-code branch: a quiet
// create adapter (exit 0, no output) still draws the no-output warning. If this regressed, the
// execute guard would have been written too broadly. (TestBUG006_S2_SyncEmptyStdoutWarns is the
// pre-existing create control; this keeps the contrast in one file next to the execute tests.)
func TestENH211_QuietCreateStillWarns(t *testing.T) {
	skipIfShort(t)
	root := setupTestProject(t)
	cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}

	resolved := &ResolvedAdapter{
		Command: "create",
		Name:    "quiet-create",
		Config:  &config.AdapterConfig{Mode: "sync", Command: "true"},
		Tier:    1,
		Mode:    "sync",
	}
	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "REQ-ENH211", CommandFlags{})
	require.NoError(t, err)
	assert.True(t, enh211HasWarning(res.Warnings, enh211NoOutputWarning),
		"create must still draw the no-output warning (Decision 3), got: %v", res.Warnings)
}

// TestENH211_QuietAutomateStillWarns is the Decision-3 control for automate on the exit-code
// branch: a quiet automate adapter (exit 0, no file) still draws the no-output warning.
func TestENH211_QuietAutomateStillWarns(t *testing.T) {
	skipIfShort(t)
	root := setupTestProject(t)
	cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}

	resolved := &ResolvedAdapter{
		Command: "automate",
		Name:    "quiet-automate",
		Config:  &config.AdapterConfig{Mode: "sync", Command: "true", Framework: "playwright"},
		Tier:    1,
		Mode:    "sync",
	}
	res, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-enh211a",
		withOwner(t, root, "tc-enh211a", CommandFlags{Framework: "playwright"}))
	require.NoError(t, err)
	assert.True(t, enh211HasWarning(res.Warnings, enh211NoOutputWarning),
		"automate must still draw the no-output warning (Decision 3), got: %v", res.Warnings)
}

// TestENH211_QuietExecute_NothingRecordedChanges covers AC8: the warning is printed only,
// never stored. A quiet script execute pass records the same handoff, execution record and
// task placement as any recorded pass, and the no-output warning text appears in none of them.
func TestENH211_QuietExecute_NothingRecordedChanges(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)

	body := `{ printf 'status: complete\nresult: pass\nsummary: reported by script\n'; } > "${GTMS_RESULT_FILE}"`
	res, rc := runReplacingExecute(t, root, cfg, "quiet-script", body)

	// Handoff: the recorded pass, with GTMS's identity, and NO warning text stored.
	assert.Equal(t, "execute", rc.Command)
	assert.Equal(t, "complete", rc.Status)
	assert.Equal(t, "pass", rc.Result)
	assert.Equal(t, "quiet-script", rc.Adapter)
	assert.Equal(t, "reported by script", rc.Summary)

	handoffBytes, err := os.ReadFile(result.ResultPath(root, res.TaskID))
	require.NoError(t, err)
	assert.NotContains(t, string(handoffBytes), "Adapter produced no output",
		"the no-output warning must never be stored on the handoff")

	// Task placement: the task completed.
	completed, err := task.List(root, "complete")
	require.NoError(t, err)
	found := false
	for _, tfl := range completed {
		if tfl.Target == "tc-acid" {
			found = true
		}
	}
	assert.True(t, found, "a quiet execute pass must land in gtms/tasks/complete/")
	taskFiles, err := filepath.Glob(filepath.Join(root, "gtms", "tasks", "complete", "*.md"))
	require.NoError(t, err)
	require.NotEmpty(t, taskFiles, "expected the completed task file on disk")
	for _, tf := range taskFiles {
		tfBytes, err := os.ReadFile(tf)
		require.NoError(t, err)
		assert.NotContains(t, string(tfBytes), "Adapter produced no output",
			"the no-output warning must never be stored on the task file")
	}
	errored, err := task.List(root, "error")
	require.NoError(t, err)
	for _, tfl := range errored {
		assert.NotEqual(t, "tc-acid", tfl.Target, "a quiet execute pass must not be routed to error/")
	}

	// Execution record: one row, outcome pass, and NO warning text stored.
	matches, err := filepath.Glob(filepath.Join(root, "gtms", "execution", "*.results.yaml"))
	require.NoError(t, err)
	require.Len(t, matches, 1, "expected exactly one execution record")
	recBytes, err := os.ReadFile(matches[0])
	require.NoError(t, err)
	assert.NotContains(t, string(recBytes), "Adapter produced no output",
		"the no-output warning must never be stored on the execution record")
	var rf struct {
		Results []struct {
			Outcome string `yaml:"outcome"`
		} `yaml:"results"`
	}
	require.NoError(t, yaml.Unmarshal(recBytes, &rf))
	require.Len(t, rf.Results, 1, "execution record should carry one result row")
	assert.Equal(t, "pass", rf.Results[0].Outcome)

	// Sanity: the result surfaced to the CLI is a clean pass with no no-output warning.
	assert.False(t, enh211HasWarning(res.Warnings, enh211NoOutputWarning))
}
