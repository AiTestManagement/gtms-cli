package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestENH275_RefuseAgentBeforeMigration (CODEX-001): a legacy gtms/cases/ project would be
// migrated to gtms/test/ by the root persistent pre-run. `--framework agent` on a write
// command must be refused BEFORE that migration, so nothing on disk changes. The refusal
// uses the parsed flags in PersistentPreRunE, ahead of the migration section.
func TestENH275_RefuseAgentBeforeMigration(t *testing.T) {
	root := t.TempDir()
	// Minimal legacy v0.2.0-shape project: gtms.config, the .gtms-root sentinel under gtms/,
	// a non-empty gtms/cases/ tree, and NO gtms/test/cases/ -- so NeedsLegacyMigration is true.
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms.config"),
		[]byte("project:\n  name: legacy\n  repo: org/legacy\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "cases"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", ".gtms-root"), []byte(""), 0o644))
	legacyFile := filepath.Join(root, "gtms", "cases", "keep.md")
	require.NoError(t, os.WriteFile(legacyFile, []byte("legacy content\n"), 0o644))

	before, err := os.ReadFile(legacyFile)
	require.NoError(t, err)

	origDir, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { os.Chdir(origDir); rootCmd.SetArgs(nil) })
	require.NoError(t, os.Chdir(root))

	rootCmd.SetArgs([]string{"automate", "tc-11111111", "--framework", "agent"})
	runErr := Execute()

	assert.Error(t, runErr, "--framework agent must be refused")

	// The migration must NOT have run: the legacy tree is untouched and no new layout appeared.
	assert.DirExists(t, filepath.Join(root, "gtms", "cases"), "gtms/cases/ must not be migrated away")
	after, rerr := os.ReadFile(legacyFile)
	require.NoError(t, rerr)
	assert.Equal(t, string(before), string(after), "the legacy file must be unchanged")
	assert.NoDirExists(t, filepath.Join(root, "gtms", "test", "cases"),
		"the refusal must pre-empt the gtms/test/ migration")
}
