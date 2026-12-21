package scaffold

// REV-300 cycle-2 fixes: nested null/empty command sections rebuilt as blocks
// (CLAUDE-001/CODEX-001), companion OD16 path remap on renamed-folder force
// routes (CODEX-002), and comment-preserving null-section strip (CODEX-003).

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestENH238_CODEX001_NestedNullCommandBuiltAsBlock covers CLAUDE-001/CODEX-001: a
// command whose value is a null/empty scalar (`execute: null`, `~`, or bare
// `execute:`) is rebuilt as a block with the demo adapters nested beneath it, not
// spliced under the scalar (invalid YAML) or punted to the companion.
func TestENH238_CODEX001_NestedNullCommandBuiltAsBlock(t *testing.T) {
	cases := map[string]string{
		"create-null": `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create: null
`,
		"automate-tilde": `project:
  name: "proj"
  repo: "org/proj"

adapters:
  automate: ~
`,
		"execute-null": `project:
  name: "proj"
  repo: "org/proj"

adapters:
  execute: null
`,
		"execute-bare": `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  execute:
`,
	}
	for name, user := range cases {
		user := user
		t.Run(name, func(t *testing.T) {
			plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
			require.NoError(t, err)
			assert.False(t, plan.unsafe, "a nested null command must merge in place, not go to the companion")
			require.True(t, plan.changed)
			require.NotNil(t, plan.mergedText, "the merge must be applied in place")
			m := string(plan.mergedText)
			assert.Contains(t, m, "demo-sh:")
			assert.NotContains(t, m, ": null")
			assert.NotContains(t, m, ": ~")
			_, lerr := loadConfigBytes(plan.mergedText)
			assert.NoError(t, lerr, "the rebuilt config must be valid YAML")
		})
	}
}

// TestENH238_CODEX002_CompanionRemapsRenamedFolderPaths covers CODEX-002: on a --force
// route in a renamed-folder project, when the merge goes to the companion, the
// companion's gtms/ adapter paths are remapped to the active folder, not left stale.
//
// The shape here is an anchored ADAPTERS mapping (`adapters: &a`) -- still a companion
// route under BUG-227 Decision 2 (a block mapping the splice can keep faithfully). The
// anchored-COMMAND-bucket variant (`execute: &anchored`) is now refused by Decision 2,
// so it can no longer carry a companion; see TestBUG227_D2Decision2_RefusedShapes.
func TestENH238_CODEX002_CompanionRemapsRenamedFolderPaths(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters: &a
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
`
	// demoSeed targets the anchored adapters mapping -> unsafe -> companion. forceRoute +
	// a renamed active parent must remap the companion's gtms/ paths to testing/.
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false, forceRoute: true, activeParent: "testing"})
	require.NoError(t, err)
	require.True(t, plan.unsafe, "an anchored adapters mapping -> companion")
	require.NotNil(t, plan.companionText)
	m := string(plan.companionText)
	assert.Contains(t, m, "testing/adapters/manual-create.sh", "companion must carry the remapped create path")
	assert.Contains(t, m, "testing/adapters/bats-runner.sh", "companion must carry the remapped execute path")
	assert.NotContains(t, m, "gtms/adapters/", "no stale gtms/ adapter path may remain in the companion")
	_, lerr := loadConfigBytes(plan.companionText)
	assert.NoError(t, lerr)
}

// TestENH238_CODEX003_NullSectionStripKeepsComment covers CODEX-003: rebuilding a
// null section keeps the key and any inline comment, stripping only the null
// token (OD3) -- for both an adapters section (demo route) and a defaults section
// (generic route).
func TestENH238_CODEX003_NullSectionStripKeepsComment(t *testing.T) {
	t.Run("adapters", func(t *testing.T) {
		user := `project:
  name: "proj"
  repo: "org/proj"

adapters: null  # intentionally empty for now
`
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		require.True(t, plan.changed)
		require.NotNil(t, plan.mergedText)
		m := string(plan.mergedText)
		assert.Contains(t, m, "# intentionally empty for now", "the inline comment on the null section must survive")
		assert.Contains(t, m, "demo-sh:")
		assert.NotContains(t, m, "adapters: null")
		_, lerr := loadConfigBytes(plan.mergedText)
		assert.NoError(t, lerr)
	})

	t.Run("defaults", func(t *testing.T) {
		user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual

defaults: null  # no defaults chosen yet
`
		shipped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual
defaults:
  prime: manual-prime
`
		cat := testCatalogueFrom(t, user) // defaults.prime absent from catalogue -> new
		shippedNode, err := parseConfigNode([]byte(shipped))
		require.NoError(t, err)
		plan, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true})
		require.NoError(t, err)
		require.True(t, plan.changed)
		require.NotNil(t, plan.mergedText)
		m := string(plan.mergedText)
		assert.Contains(t, m, "# no defaults chosen yet", "the inline comment on the null defaults must survive")
		assert.Contains(t, m, "prime: manual-prime")
		assert.NotContains(t, m, "defaults: null")
		_, lerr := loadConfigBytes(plan.mergedText)
		assert.NoError(t, lerr)
	})
}

// sanity: scalarValueEnd handles a null token followed by an inline comment so the
// strip keeps the comment.
func TestENH238_CODEX003_ScalarValueEndNullWithComment(t *testing.T) {
	line := "adapters: null  # keep me"
	start := strings.Index(line, "null")
	end := scalarValueEnd(line, start)
	assert.Equal(t, "null", line[start:end])
	assert.Equal(t, "  # keep me", line[end:], "everything after the null token (incl. the comment) is preserved")
}
