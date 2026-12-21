package adapter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-249 Decision 7: GTMS owns the environment on the execute/prime handoff. ReconcileEnvironment
// replaces an adapter-written value with the launch value, restores a dropped one, and removes an
// adapter-written one when GTMS has none -- deciding removal from the RAW key presence combined
// with the decoded value, so a merge-key-supplied environment is removed too (CODEX-004).
func TestReconcileEnvironment(t *testing.T) {
	t.Run("replaces an adapter-written environment with the launch value", func(t *testing.T) {
		rc := &result.ResultContract{Environment: "wrong"}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "environment: wrong\n"), rc, "staging", updates)
		assert.Equal(t, "staging", rc.Environment)
		assert.Equal(t, "staging", updates["environment"])
	})
	t.Run("restores a dropped environment", func(t *testing.T) {
		rc := &result.ResultContract{Environment: ""}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "status: complete\n"), rc, "staging", updates)
		assert.Equal(t, "staging", rc.Environment)
		assert.Equal(t, "staging", updates["environment"])
	})
	t.Run("removes a non-empty adapter environment when GTMS has none", func(t *testing.T) {
		rc := &result.ResultContract{Environment: "wrong"}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "environment: wrong\n"), rc, "", updates)
		assert.Equal(t, "", rc.Environment)
		assert.Equal(t, result.DeleteField, updates["environment"])
	})
	t.Run("removes a present-but-empty adapter environment when GTMS has none", func(t *testing.T) {
		rc := &result.ResultContract{Environment: ""}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "environment: \"\"\n"), rc, "", updates)
		assert.Equal(t, result.DeleteField, updates["environment"], "a present-but-empty environment must be removed")
	})
	t.Run("writes nothing when already correct", func(t *testing.T) {
		rc := &result.ResultContract{Environment: "staging"}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "environment: staging\n"), rc, "staging", updates)
		_, ok := updates["environment"]
		assert.False(t, ok, "no update expected when the environment already matches")
	})
	t.Run("writes nothing when the key is absent and GTMS has none", func(t *testing.T) {
		rc := &result.ResultContract{Environment: ""}
		updates := map[string]interface{}{}
		ReconcileEnvironment(writeHandoffFixture(t, "status: complete\n"), rc, "", updates)
		_, ok := updates["environment"]
		assert.False(t, ok, "no write when the key was never on the handoff")
	})
}

// mergeKeyEnvHandoff builds a valid execute handoff that supplies environment only through a YAML
// merge key (`<<: *id`), so the literal top-level scan in RawEnvironment does not see it but the
// decode does.
func mergeKeyEnvHandoff(t *testing.T, envAnchorValue string) string {
	t.Helper()
	body := "_id: &id\n  environment:" + envAnchorValue + "\n" +
		"task: task-2490aaaa\ncommand: execute\ntarget: tc-2490aaaa\nadapter: act\nmode: sync\n" +
		"status: complete\nresult: pass\nsummary: s\ncreated: \"2026-12-13T00:00:00Z\"\n" +
		"<<: *id\n"
	p := filepath.Join(t.TempDir(), "handoff.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0644))
	return p
}

// TestReconcileEnvironment_MergeKey covers CODEX-004: an environment supplied through a YAML merge
// key is seen by the decode but not by the literal raw scan, so removal must combine both.
func TestReconcileEnvironment_MergeKey(t *testing.T) {
	path := mergeKeyEnvHandoff(t, " merged-env")
	rc, err := result.Read(path)
	require.NoError(t, err)
	require.Equal(t, "merged-env", rc.Environment, "the merge key feeds the decoded contract")
	_, _, rawPresent, rawErr := result.RawEnvironment(path)
	require.NoError(t, rawErr)
	require.False(t, rawPresent, "the literal scan does not see a merge-supplied key -- why evidence must be combined")

	updates := map[string]interface{}{}
	ReconcileEnvironment(path, rc, "", updates)
	assert.Equal(t, result.DeleteField, updates["environment"], "a merged environment must be marked for deletion")

	require.NoError(t, result.Update(path, updates))
	after, err := result.Read(path)
	require.NoError(t, err)
	assert.Empty(t, after.Environment, "no environment survives on disk after the rewrite")
}
