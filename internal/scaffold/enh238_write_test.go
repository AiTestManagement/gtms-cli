package scaffold

// ENH-238 decision 30: a write or rename of gtms.config that fails after the
// backup or temp file exists cannot be caused reliably from the command line, so
// AC38 and the failed-write part of AC21 are verified here with the atomic-write
// seams. AC40 (perm bits preserved) is also checked here on POSIX.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSymlinkInfo is an os.FileInfo that reports a symbolic-link mode, used via
// the gitignoreLstat seam to simulate an unsafe .gitignore without a real symlink
// (so the AC26/OD12 warning path is covered cross-platform).
type fakeSymlinkInfo struct{}

func (fakeSymlinkInfo) Name() string       { return ".gitignore" }
func (fakeSymlinkInfo) Size() int64        { return 0 }
func (fakeSymlinkInfo) Mode() os.FileMode  { return os.ModeSymlink | 0o777 }
func (fakeSymlinkInfo) ModTime() time.Time { return time.Time{} }
func (fakeSymlinkInfo) IsDir() bool        { return false }
func (fakeSymlinkInfo) Sys() any           { return nil }

// writeThroughMerge sets up a valid config whose merge changes it (a new adapter
// via a test shipped node + catalogue), returning a plan guaranteed to write.
func writeThroughPlan(t *testing.T, dir string) mergePlan {
	t.Helper()
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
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
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(user), 0o644))
	cat := testCatalogueFrom(t, user)
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)
	plan, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true})
	require.NoError(t, err)
	require.True(t, plan.changed)
	require.NotNil(t, plan.mergedText)
	return plan
}

// TestENH238_AC38_FailedRenameRemovesBackup covers AC38 / AC21 (decision 30): when
// the rename of the new gtms.config fails after the backup exists, the new backup
// is removed and the live gtms.config is unchanged, with no temp file left behind.
func TestENH238_AC38_FailedRenameRemovesBackup(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	plan := writeThroughPlan(t, dir)
	before, err := os.ReadFile(filepath.Join(dir, "gtms.config"))
	require.NoError(t, err)

	// Inject a rename failure.
	origRename := configRename
	configRename = func(oldpath, newpath string) error { return errors.New("injected rename failure") }
	defer func() { configRename = origRename }()

	result := &Result{}
	err = applyMergePlan(dir, plan, true, false, result)
	require.Error(t, err, "a failed rename must surface an error")

	// Live config unchanged.
	after, rerr := os.ReadFile(filepath.Join(dir, "gtms.config"))
	require.NoError(t, rerr)
	assert.Equal(t, string(before), string(after), "the live gtms.config must be unchanged")
	// The new backup was removed (decision 22).
	baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
	assert.Empty(t, baks, "the new backup must be removed after a failed rename")
	// No temp file left behind.
	tmps, _ := filepath.Glob(filepath.Join(dir, ".gtms-config-*"))
	assert.Empty(t, tmps, "no temporary file may be left behind")
}

// TestENH238_AC38_FailedBackupRemovalNamesBackup covers the decision-22 tail: when
// removing the new backup ALSO fails, the error names the backup.
func TestENH238_AC38_FailedBackupRemovalNamesBackup(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	plan := writeThroughPlan(t, dir)

	origRename := configRename
	origRemove := configRemove
	configRename = func(oldpath, newpath string) error { return errors.New("injected rename failure") }
	configRemove = func(path string) error { return errors.New("injected remove failure") }
	defer func() { configRename = origRename; configRemove = origRemove }()

	result := &Result{}
	err := applyMergePlan(dir, plan, true, false, result)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gtms.config.bak", "the error must name the backup that could not be removed")
}

// TestENH238_AC38_FailedTempWriteNoChange covers the failed-temp-write arm: the
// write fails before the rename, so gtms.config is unchanged and no temp remains.
// A backup may exist from before the write attempt; it is removed on the failure.
func TestENH238_AC38_FailedTempWriteNoChange(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	plan := writeThroughPlan(t, dir)
	before, err := os.ReadFile(filepath.Join(dir, "gtms.config"))
	require.NoError(t, err)

	origTemp := configTempWrite
	configTempWrite = func(d string, content []byte, perm os.FileMode) (string, error) {
		return "", errors.New("injected temp-write failure")
	}
	defer func() { configTempWrite = origTemp }()

	result := &Result{}
	err = applyMergePlan(dir, plan, true, false, result)
	require.Error(t, err)
	after, rerr := os.ReadFile(filepath.Join(dir, "gtms.config"))
	require.NoError(t, rerr)
	assert.Equal(t, string(before), string(after))
	baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
	assert.Empty(t, baks, "the new backup must be removed after a failed temp write")
	tmps, _ := filepath.Glob(filepath.Join(dir, ".gtms-config-*"))
	assert.Empty(t, tmps)
}

// TestENH238_AC26_UnsafeGitignoreWarnsOnDemoBackup covers AC26/OD12: on the
// non-force `gtms init --demo` merge route, when a backup is written and
// .gitignore is a symlink/special file, the backup path emits exactly one warning
// naming .gitignore and /gtms.config.bak*; on the --force routes (where the
// general ensureGitignore already warned) it stays silent, so the warning fires
// exactly once across routes. The symlink is simulated via the gitignoreLstat
// seam so the test runs on every platform.
func TestENH238_AC26_UnsafeGitignoreWarnsOnDemoBackup(t *testing.T) {
	skipIfShort(t)
	base := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
`
	writeBase := func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(base), 0o644))
	}
	demoPlan := func() mergePlan {
		p, err := planConfigMerge([]byte(base), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		require.True(t, p.changed, "the demo merge must change the config so a backup is written")
		return p
	}

	// Simulate a symlinked .gitignore for both sub-cases.
	orig := gitignoreLstat
	gitignoreLstat = func(string) (os.FileInfo, error) { return fakeSymlinkInfo{}, nil }
	defer func() { gitignoreLstat = orig }()

	// Non-force --demo route (warnUnsafeGitignore=true): the warning is surfaced.
	dirWarn := t.TempDir()
	writeBase(dirWarn)
	rWarn := &Result{}
	require.NoError(t, applyMergePlan(dirWarn, demoPlan(), true, true, rWarn))
	joined := strings.Join(rWarn.Warnings, "\n")
	assert.Contains(t, joined, "skipped updating .gitignore", "the unsafe-.gitignore warning must be surfaced")
	assert.Contains(t, joined, ".gitignore")
	assert.Contains(t, joined, configBakIgnorePattern, "the warning must name the /gtms.config.bak* entry")
	assert.Equal(t, 1, strings.Count(joined, "skipped updating .gitignore"), "exactly one such warning")
	// The symlinked .gitignore was never written through (no real file created).
	_, statErr := os.Lstat(filepath.Join(dirWarn, ".gitignore"))
	assert.True(t, os.IsNotExist(statErr), "the backup path must not create or write .gitignore")

	// --force route (warnUnsafeGitignore=false): the backup path stays silent
	// because the general ensureGitignore step already warned once.
	dirSilent := t.TempDir()
	writeBase(dirSilent)
	rSilent := &Result{}
	require.NoError(t, applyMergePlan(dirSilent, demoPlan(), true, false, rSilent))
	assert.NotContains(t, strings.Join(rSilent.Warnings, "\n"), "skipped updating .gitignore",
		"the backup path must not double-warn on a --force route")
}

// TestENH238_AC40_PermBitsPreserved covers AC40 (decision 24): on Linux/macOS a
// 0600 or 0640 gtms.config keeps its permission bits after an atomic rewrite.
func TestENH238_AC40_PermBitsPreserved(t *testing.T) {
	skipIfShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits (Windows mode is advisory)")
	}
	for _, mode := range []os.FileMode{0o600, 0o640} {
		mode := mode
		dir := t.TempDir()
		configPath := filepath.Join(dir, "gtms.config")
		require.NoError(t, os.WriteFile(configPath, []byte("project:\n  name: x\n  repo: org/x\n"), mode))
		require.NoError(t, os.Chmod(configPath, mode))

		require.NoError(t, writeConfigAtomic(dir, []byte("project:\n  name: y\n  repo: org/y\n"), liveConfigPerm(dir)))

		info, err := os.Stat(configPath)
		require.NoError(t, err)
		assert.Equal(t, mode, info.Mode().Perm(), "permission bits must be preserved across the atomic rewrite")
	}
}
