package scaffold

// ENH-238 decision 25: with today's shipped presets every preset key has shipped
// in an earlier release, so no key counts as new under OD6 and a normal build
// cannot show a new key being added or the invalid-merge fallback. These Go tests
// pass in a TEST shipped config and a TEST OD6 catalogue directly, so AC5, the
// new-key half of AC9, the new-key half of AC14 and AC19 are exercised without a
// test-only product build, flag or hook.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testCatalogueFrom builds an OD6/OD7 catalogue from a set of "earlier shipped"
// preset configs supplied as text, so a test controls exactly which keys count
// as already-shipped.
func testCatalogueFrom(t *testing.T, configs ...string) *presetCatalogue {
	t.Helper()
	files := map[string][]byte{}
	for i, c := range configs {
		files[string(rune('a'+i))] = []byte(c)
	}
	cat, err := buildPresetCatalogue(files)
	require.NoError(t, err)
	return cat
}

// TestENH238_AC5_NewAdapterAdded covers AC5 (OD5/OD6): an adapter present in the
// shipped preset, absent from every catalogued preset and absent from the user's
// file, is added whole and listed by key path.
func TestENH238_AC5_NewAdapterAdded(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
defaults:
  execute: bats-runner
`
	shipped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
    new-runner:
      mode: sync
      script: gtms/adapters/new-runner.sh
defaults:
  execute: bats-runner
`
	cat := testCatalogueFrom(t, user) // user == an earlier shipped preset; new-runner is NOT in it
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)

	plan, err := planConfigMerge([]byte(user), mergeFlags{
		shippedNode: shippedNode,
		catalogue:   cat,
		forceRoute:  true,
	})
	require.NoError(t, err)
	assert.True(t, plan.changed)
	assert.Contains(t, plan.addedKeyPaths, "adapters.execute.new-runner")
	assert.Contains(t, string(plan.mergedText), "new-runner:")
	assert.Contains(t, string(plan.mergedText), "gtms/adapters/new-runner.sh")
	// Existing bytes preserved: the bats-runner block is unchanged.
	assert.Contains(t, string(plan.mergedText), "    bats-runner:")
	// The merged config still validates.
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr)
}

// TestENH238_AC9_NewDefaultsKeyAdded covers the new-key half of AC9 (OD5/OD6): a
// defaults key new per the catalogue is added; an existing defaults key keeps the
// user's value.
func TestENH238_AC9_NewDefaultsKeyAdded(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual
defaults:
  create: manual-create
`
	shipped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual
defaults:
  create: manual-create
  prime: manual-prime
`
	cat := testCatalogueFrom(t, user) // defaults.prime is NOT catalogued
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)

	plan, err := planConfigMerge([]byte(user), mergeFlags{
		shippedNode: shippedNode,
		catalogue:   cat,
		forceRoute:  true,
	})
	require.NoError(t, err)
	assert.Contains(t, plan.addedKeyPaths, "defaults.prime")
	assert.Contains(t, string(plan.mergedText), "prime: manual-prime")
	// The existing defaults.create value is untouched.
	assert.Contains(t, string(plan.mergedText), "create: manual-create")
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr)
}

// TestENH238_AC14_NewKeyCarriesRenamedFolderPath covers the new-key half of AC14
// (OD16): in a renamed-folder project, an added adapter's path carries the active
// folder.
func TestENH238_AC14_NewKeyCarriesRenamedFolderPath(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: testing/adapters/manual-create.sh
`
	shippedText := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
    new-create:
      mode: sync
      script: gtms/adapters/new-create.sh
`
	remapped, err := remapConfigTextForParent(shippedText, "testing")
	require.NoError(t, err)
	shippedNode, err := parseConfigNode([]byte(remapped))
	require.NoError(t, err)
	cat := testCatalogueFrom(t, user)

	plan, err := planConfigMerge([]byte(user), mergeFlags{
		shippedNode:  shippedNode,
		catalogue:    cat,
		activeParent: "testing",
		forceRoute:   true,
	})
	require.NoError(t, err)
	assert.Contains(t, plan.addedKeyPaths, "adapters.create.new-create")
	assert.Contains(t, string(plan.mergedText), "testing/adapters/new-create.sh")
	assert.NotContains(t, string(plan.mergedText), "gtms/adapters/new-create.sh")
}

// TestENH238_AC19_InvalidMergeGoesToCompanion covers AC19 (OD1/OD9): when the
// merged text would fail validation (the user deleted an adapter an earlier
// preset shipped, and the shipped preset adds a defaults key naming that deleted
// adapter), the live gtms.config is byte-identical afterwards, gtms.config.gtms-new
// holds the merged text, no backup is written, and a warning names the companion.
func TestENH238_AC19_InvalidMergeGoesToCompanion(t *testing.T) {
	skipIfShort(t)
	// The user kept defaults.execute but deleted the runner adapter it would need;
	// the shipped preset adds defaults.prime naming an adapter the user does not
	// have, so the merged text fails validation.
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
defaults:
  create: manual-create
`
	shipped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
defaults:
  create: manual-create
  prime: ghost-prime
`
	cat := testCatalogueFrom(t, user) // defaults.prime is new -> will be added
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)

	plan, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true})
	require.NoError(t, err)
	require.True(t, plan.invalidMerged, "a merge that references an absent adapter must be flagged invalid")
	require.NotNil(t, plan.companionText)

	// Apply it on disk and assert the OD9 fallback outcome.
	dir := t.TempDir()
	configPath := filepath.Join(dir, "gtms.config")
	require.NoError(t, os.WriteFile(configPath, []byte(user), 0o644))

	result := &Result{}
	require.NoError(t, applyMergePlan(dir, plan, true, false, result))

	// Live file byte-identical.
	after, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, user, string(after), "live gtms.config must be unchanged on an invalid merge")
	// Companion holds the merged text.
	assert.Equal(t, "gtms.config.gtms-new", result.ConfigCompanion)
	companion, err := os.ReadFile(filepath.Join(dir, "gtms.config.gtms-new"))
	require.NoError(t, err)
	assert.Contains(t, string(companion), "prime: ghost-prime")
	// No backup.
	baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
	assert.Empty(t, baks, "no backup may be written when the merge is invalid")
	// A warning names the companion.
	assert.Contains(t, strings.Join(result.Warnings, "\n"), "gtms.config.gtms-new")
}
