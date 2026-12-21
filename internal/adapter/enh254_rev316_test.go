package adapter

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-316 fix-round coverage.

// rev316HandoffTask returns the task id of the single handoff under .gtms/results/.
func rev316HandoffTask(t *testing.T, root string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, ".gtms", "results", "*.handoff.yaml"))
	require.NoError(t, err)
	require.Len(t, matches, 1)
	return strings.TrimSuffix(filepath.Base(matches[0]), ".handoff.yaml")
}

// CLAUDE-001: an UNQUOTED full RFC3339 executed_at (yaml.v3 tags it !!timestamp) from an
// adapter is accepted and normalised; an unquoted bare DATE is still rejected.
func TestENH254_REV316_UnquotedExecutedAtAccepted(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	// Unquoted full timestamp -> accepted, normalised to whole-second UTC Z.
	root := t.TempDir()
	p := writeRawHandoff(t, root, "task-unq11111",
		"task: task-unq11111\ncommand: execute\ntarget: tc-11111111\nadapter: fx\nmode: sync\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\nframework: fx\nexecuted_at: 2026-11-26T17:07:00Z\n")
	got, err := resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.NoError(t, err, "an unquoted full RFC3339 executed_at must be accepted")
	assert.Equal(t, "2026-11-26T17:07:00Z", got)

	// Unquoted bare date -> still a bad value.
	root = t.TempDir()
	p = writeRawHandoff(t, root, "task-unq22222",
		"task: task-unq22222\ncommand: execute\ntarget: tc-11111111\nadapter: fx\nmode: sync\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\nframework: fx\nexecuted_at: 2026-11-26\n")
	_, err = resolveExecuteExecutedAt(p, &task.TaskFile{}, now)
	require.Error(t, err, "an unquoted bare date must still be rejected")

	// The reader-side tolerant decode keeps the unquoted timestamp too.
	rc, rErr := result.Read(writeRawHandoff(t, t.TempDir(), "task-unq33333",
		"task: task-unq33333\ncommand: execute\ntarget: tc-11111111\nadapter: fx\nmode: sync\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\nframework: fx\nexecuted_at: 2026-11-26T17:07:00Z\n"))
	require.NoError(t, rErr)
	assert.Equal(t, "2026-11-26T17:07:00Z", string(rc.ExecutedAt), "ExecutedAtLabel keeps an unquoted !!timestamp")
}

// CLAUDE-003: applyExecutedAtUpdate owns the key -- writes the flag when set, otherwise
// deletes any executed_at the adapter wrote to its handoff.
func TestENH254_REV316_ApplyExecutedAtUpdate(t *testing.T) {
	// Flag set -> write it.
	root := t.TempDir()
	p := seedExecuteHandoff(t, root, "task-flag1111", map[string]interface{}{"executed_at": "2020-01-01T00:00:00Z"})
	updates := map[string]interface{}{}
	applyExecutedAtUpdate(updates, p, "2026-11-26T17:07:00Z")
	assert.Equal(t, "2026-11-26T17:07:00Z", updates["executed_at"], "the flag value is written")

	// No flag, adapter wrote executed_at -> delete it.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-del11111", map[string]interface{}{"executed_at": "2020-01-01T00:00:00Z"})
	updates = map[string]interface{}{}
	applyExecutedAtUpdate(updates, p, "")
	assert.Equal(t, result.DeleteField, updates["executed_at"], "an adapter-written executed_at is deleted when no flag is given")

	// No flag, no adapter executed_at -> no key touched.
	root = t.TempDir()
	p = seedExecuteHandoff(t, root, "task-none1111", nil)
	updates = map[string]interface{}{}
	applyExecutedAtUpdate(updates, p, "")
	_, present := updates["executed_at"]
	assert.False(t, present, "nothing to write or delete")
}

// CODEX-002: the synchronous invalid-contract recovery owns completed and drops executed_at,
// so a GTMS-recorded error carries no supplied time.
func TestENH254_REV316_SyncInvalidContractDropsAdapterTimes(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)
	// status: complete with no result is invalid; it also carries an old executed_at and a
	// far-future completed the adapter should not be able to keep.
	body := `{
  printf 'task: %s\n'    "${GTMS_TASK_ID}"
  printf 'command: %s\n' "${GTMS_COMMAND}"
  printf 'target: %s\n'  "${GTMS_TESTCASE}"
  printf 'adapter: terminal-tier2\n'
  printf 'mode: sync\n'
  printf 'status: complete\n'
  printf 'summary: "no result"\n'
  printf 'completed: "2999-01-01T00:00:00Z"\n'
  printf 'executed_at: "2020-01-01T00:00:00Z"\n'
} > "${GTMS_RESULT_FILE}"
exit 0
`
	scriptPath := writeTier2Script(t, root, "invalid.sh", body)
	resolved := &ResolvedAdapter{Command: "execute", Name: "terminal-tier2",
		Config: &config.AdapterConfig{Mode: "sync", Script: scriptPath, Framework: "playwright"}, Tier: 2, Mode: "sync"}
	flags := CommandFlags{ArtefactFile: "gtms/automation/specs/tc-acid-checkout.spec.ts", Framework: "playwright"}
	_, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-acid", withOwner(t, root, "tc-acid", flags))
	require.NoError(t, err)

	rc, rcErr := result.Read(result.ResultPath(root, rev316HandoffTask(t, root)))
	require.NoError(t, rcErr)
	assert.Equal(t, "error", rc.Status)
	assert.Empty(t, string(rc.ExecutedAt), "a GTMS-recorded error has no executed_at")
	assert.NotEqual(t, "2999-01-01T00:00:00Z", rc.Completed, "completed is GTMS's recent time, not the adapter's future value")
	recent, perr := time.Parse(time.RFC3339, rc.Completed)
	require.NoError(t, perr)
	assert.WithinDuration(t, time.Now(), recent, 5*time.Minute)
}

// CLAUDE-002: the non-terminal error conversion owns completed and drops executed_at.
func TestENH254_REV316_NonTerminalErrorDropsAdapterTimes(t *testing.T) {
	skipIfShort(t)
	root, cfg := setupExecuteTestProject(t)
	// A pending (non-terminal) contract on exit 0 is recorded by GTMS as an error; it carries
	// an old executed_at that must not survive onto the error.
	body := `{
  printf 'task: %s\n'    "${GTMS_TASK_ID}"
  printf 'command: %s\n' "${GTMS_COMMAND}"
  printf 'target: %s\n'  "${GTMS_TESTCASE}"
  printf 'adapter: terminal-tier2\n'
  printf 'mode: sync\n'
  printf 'status: pending\n'
  printf 'executed_at: "2020-01-01T00:00:00Z"\n'
} > "${GTMS_RESULT_FILE}"
exit 0
`
	scriptPath := writeTier2Script(t, root, "pending.sh", body)
	resolved := &ResolvedAdapter{Command: "execute", Name: "terminal-tier2",
		Config: &config.AdapterConfig{Mode: "sync", Script: scriptPath, Framework: "playwright"}, Tier: 2, Mode: "sync"}
	flags := CommandFlags{ArtefactFile: "gtms/automation/specs/tc-acid-checkout.spec.ts", Framework: "playwright"}
	_, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-acid", withOwner(t, root, "tc-acid", flags))
	require.NoError(t, err)

	rc, rcErr := result.Read(result.ResultPath(root, rev316HandoffTask(t, root)))
	require.NoError(t, rcErr)
	assert.Equal(t, "error", rc.Status)
	assert.Empty(t, string(rc.ExecutedAt), "a non-terminal error carries no executed_at")
	recent, perr := time.Parse(time.RFC3339, rc.Completed)
	require.NoError(t, perr)
	assert.WithinDuration(t, time.Now(), recent, 5*time.Minute)
}
