package scaffold

// REV-301: three shapes are classified UNSAFE (decision 23 widening), routing the
// run to the gtms.config.gtms-new companion with a reason, live file untouched --
// a YAML merge key (<<) in a checked/inserted mapping (CODEX-001), a block scalar
// (| or >) at the insertion anchor (CODEX-002), and an alias-valued gtms/ path the
// OD16 repair would rewrite (CODEX-003). The untouched-anchor case (AC39 last
// sentence) must still merge in place.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertUnsafeCompanion plans the merge, asserts it is classified unsafe, applies
// it on disk, and asserts the live file is byte-identical, a companion was
// written, and the companion-reason warning names the companion.
func assertUnsafeCompanion(t *testing.T, user string, flags mergeFlags, reasonSubstr string) {
	t.Helper()
	plan, err := planConfigMerge([]byte(user), flags)
	require.NoError(t, err)
	require.True(t, plan.unsafe, "the shape must be classified unsafe")
	require.Contains(t, plan.unsafeReason, reasonSubstr, "the reason must explain why")
	require.NotNil(t, plan.companionText)

	dir := t.TempDir()
	configPath := filepath.Join(dir, "gtms.config")
	require.NoError(t, os.WriteFile(configPath, []byte(user), 0o644))
	result := &Result{}
	require.NoError(t, applyMergePlan(dir, plan, true, false, result))

	after, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, user, string(after), "the live gtms.config must be byte-identical")
	assert.Equal(t, "gtms.config.gtms-new", result.ConfigCompanion)
	_, statErr := os.Stat(filepath.Join(dir, "gtms.config.gtms-new"))
	assert.NoError(t, statErr, "the companion must be written")
	baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
	assert.Empty(t, baks, "no backup on the companion path")
	joined := ""
	for _, w := range result.Warnings {
		joined += w + "\n"
	}
	assert.Contains(t, joined, "gtms.config.gtms-new", "the output names the companion")
}

// assertMergeRefused plans the merge, asserts it is REFUSED (BUG-227 Decision 2) with a
// message naming the shape and key path, and that no companion or merged text is
// produced. A refusal means the caller writes nothing and the live file is untouched.
func assertMergeRefused(t *testing.T, user string, flags mergeFlags, shapeSubstr, keyPathSubstr string) {
	t.Helper()
	plan, err := planConfigMerge([]byte(user), flags)
	require.Error(t, err, "the shape must be refused, not sent to a companion")
	assert.Contains(t, err.Error(), shapeSubstr, "the error must name the shape")
	assert.Contains(t, err.Error(), keyPathSubstr, "the error must name the key path")
	assert.Contains(t, err.Error(), "left unchanged", "the error must say the live file was left unchanged")
	assert.Nil(t, plan.companionText, "a refused shape produces no companion")
	assert.Nil(t, plan.mergedText, "a refused shape produces no merged text")
}

// TestENH238_REV301_MergeKeyInCheckedMapping: an adapters-level `<<` merge key that
// supplies a command the merge inserts into. REV-301 routed this to a companion;
// BUG-227 Decision 2 now REFUSES it (the spliced command header would override the
// merge-supplied one and silently drop the user's adapters -- REV-302 CLAUDE-002).
func TestENH238_REV301_MergeKeyInCheckedMapping(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"

base_adapters: &ba
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh

adapters:
  <<: *ba
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
`
	assertMergeRefused(t, user, mergeFlags{demoSeed: true, seeded: false}, "merge key (<<)", "adapters")
}

// TestENH238_REV301_BlockScalarAtInsertionPoint covers CODEX-002: a block scalar
// (|) ending the execute bucket means the demo insert anchor lands inside the
// multiline body -> unsafe.
func TestENH238_REV301_BlockScalarAtInsertionPoint(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  execute:
    bats-runner:
      mode: sync
      command: |
        echo one
        echo two
`
	assertUnsafeCompanion(t, user, mergeFlags{demoSeed: true, seeded: false}, "block scalar")
}

// TestENH238_REV301_AliasValuedPathOnRenamedForce: an alias-valued path whose target
// resolves under gtms/ on a renamed-folder --force run. REV-301 routed this to a
// companion; BUG-227 Decision 2 now REFUSES it (the companion could not carry the OD16
// path repair without resolving the alias -- REV-302 CODEX-002).
func TestENH238_REV301_AliasValuedPathOnRenamedForce(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"

runner_path: &rp gtms/adapters/runner.sh

adapters:
  execute:
    bats-runner:
      mode: sync
      script: *rp
`
	assertMergeRefused(t, user, mergeFlags{forceRoute: true, activeParent: "testing"}, "alias-valued path", "adapters.execute.bats-runner.script")
}

// TestENH238_REV301_UntouchedAnchorStillMergesInPlace preserves AC39's last
// sentence (tc-d49027c0 row A3): an anchor/alias on a node the merge does NOT
// insert into and does NOT need to repair (here the `mode` scalars) does not stop
// the in-place merge.
func TestENH238_REV301_UntouchedAnchorStillMergesInPlace(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  execute:
    manual-execute-script:
      mode: &syncmode sync
      script: gtms/adapters/manual-execute-script.sh
      framework: manual
    agent-execute-script:
      mode: *syncmode
      script: gtms/adapters/agent-execute-script.sh
      framework: manual
`
	// --force --demo on a never-seeded project: the mode anchor/alias are not
	// insert targets, not merge keys, not block scalars, and not path values OD16
	// repairs, so the merge is applied in place.
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	assert.False(t, plan.unsafe, "an untouched anchor/alias must NOT stop the in-place merge")
	require.True(t, plan.changed)
	require.NotNil(t, plan.mergedText, "the merge must be applied in place, not sent to the companion")
	m := string(plan.mergedText)
	assert.Contains(t, m, "demo-sh:")
	assert.Contains(t, m, "mode: &syncmode sync", "the anchor line is untouched")
	assert.Contains(t, m, "mode: *syncmode", "the alias line is untouched")
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr)
}
