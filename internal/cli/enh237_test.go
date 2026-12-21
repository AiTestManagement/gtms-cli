package cli

// ENH-237 fix-cycle-1 CLI coverage.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/scaffold"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CLAUDE-001: plain `gtms init` (no --force) in an existing project must never exit
// non-zero, even when gtms.config is broken (OD5). It reports the problem and changes
// nothing.
func TestENH237_PlainInitBrokenConfigExitsZero(t *testing.T) {
	skipIfShort(t)
	root := initGitRepo(t)
	// Parses but fails validation (project.repo required): a resolution error.
	broken := "project:\n  name: \"p\"\n"
	cfgPath := filepath.Join(root, "gtms.config")
	require.NoError(t, os.WriteFile(cfgPath, []byte(broken), 0o644))
	before, err := os.ReadFile(cfgPath)
	require.NoError(t, err)

	origDir, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { os.Chdir(origDir) })
	require.NoError(t, os.Chdir(root))

	cmd := newInitCmd()
	cmd.SetArgs([]string{})
	runErr := cmd.Execute()
	assert.NoError(t, runErr, "plain init must not exit non-zero on a broken config (OD5)")

	after, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "plain init must change nothing")
}

// CODEX-002: the --force --demo output renders the Preset line and the OD12 source line
// (detected -> recorded in place, or proposed on the companion route).
func TestENH237_DemoOutputShowsPresetSource(t *testing.T) {
	t.Run("detected-in-place", func(t *testing.T) {
		out := captureStdout(t, func() {
			formatDemoOutput(t.TempDir(), "proj", "org/proj", false,
				"bats", scaffold.PresetSourceDetected, "bats-runner adapter",
				nil, &scaffold.DemoSeedResult{}, false)
		})
		assert.Contains(t, out, "Preset: bats")
		assert.Contains(t, strings.ToLower(out), "detected")
		assert.Contains(t, out, "now recorded as project.preset")
	})

	t.Run("detected-companion-says-proposed-not-recorded", func(t *testing.T) {
		out := captureStdout(t, func() {
			formatDemoOutput(t.TempDir(), "proj", "org/proj", false,
				"manual", scaffold.PresetSourceDetected, "no runner adapter (manual)",
				nil, &scaffold.DemoSeedResult{ConfigCompanion: "gtms.config.gtms-new"}, false)
		})
		assert.Contains(t, out, "Preset: manual")
		assert.Contains(t, strings.ToLower(out), "detected")
		assert.Contains(t, out, "proposed in gtms.config.gtms-new")
		assert.NotContains(t, strings.ToLower(out), "now recorded")
	})

	t.Run("fresh-passed-preset-prints-no-source-line", func(t *testing.T) {
		out := captureStdout(t, func() {
			formatDemoOutput(t.TempDir(), "proj", "org/proj", true,
				"manual", scaffold.PresetSourcePassed, "",
				&scaffold.Result{}, &scaffold.DemoSeedResult{ConfigCreatedFresh: true}, false)
		})
		assert.NotContains(t, out, "Preset: manual", "a fresh --demo (passed preset) prints no Preset line")
	})
}
