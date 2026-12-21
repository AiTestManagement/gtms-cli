package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitRun runs a git command in dir and fails the test on error.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v failed: %s", args, string(out))
}

func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

func TestStatusPaths_ModifiedStagedDeletedUntracked(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t) // has README.md committed
	ctx := context.Background()

	// tracked file to delete and one to modify
	writeFile(t, dir, "keep.txt", "k\n")
	writeFile(t, dir, "mod.txt", "m\n")
	writeFile(t, dir, "del.txt", "d\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-m", "base")

	// modified (unstaged)
	writeFile(t, dir, "mod.txt", "m changed\n")
	// staged new file
	writeFile(t, dir, "staged.txt", "s\n")
	gitRun(t, dir, "add", "staged.txt")
	// deleted tracked file
	require.NoError(t, os.Remove(filepath.Join(dir, "del.txt")))
	// untracked
	writeFile(t, dir, "untracked.txt", "u\n")

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	assert.Contains(t, paths, "mod.txt")
	assert.Contains(t, paths, "staged.txt")
	assert.Contains(t, paths, "del.txt")
	assert.Contains(t, paths, "untracked.txt")
}

func TestStatusPaths_NewFileInNewFolderListedIndividually(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t)
	ctx := context.Background()

	writeFile(t, dir, "newdir/sub/deep.txt", "x\n")

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	// -uall lists the file, not the folded parent folder.
	assert.Contains(t, paths, "newdir/sub/deep.txt")
	assert.NotContains(t, paths, "newdir/")
}

func TestStatusPaths_UntrackedShownDespiteShowUntrackedFilesNo(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t)
	ctx := context.Background()
	gitRun(t, dir, "config", "status.showUntrackedFiles", "no")

	writeFile(t, dir, "untracked.txt", "u\n")

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	assert.Contains(t, paths, "untracked.txt",
		"-uall must override status.showUntrackedFiles=no")
}

func TestStatusPaths_RenameReturnsBothSides(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t)
	ctx := context.Background()

	writeFile(t, dir, "old.txt", "contents that are long enough to detect a rename\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-m", "base")
	gitRun(t, dir, "mv", "old.txt", "new.txt")

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	assert.Contains(t, paths, "new.txt")
	assert.Contains(t, paths, "old.txt")
}

func TestStatusPaths_CleanTreeEmpty(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t)
	ctx := context.Background()

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	assert.Empty(t, paths)
}

func TestStatusPaths_PathWithSpaceNotQuoted(t *testing.T) {
	skipIfShort(t)
	dir := initTempRepo(t)
	ctx := context.Background()

	writeFile(t, dir, "a dir [x]/file.txt", "x\n")

	paths, err := StatusPaths(ctx, dir)
	require.NoError(t, err)
	// -z emits literal bytes: no surrounding quotes, no backslash escaping.
	assert.Contains(t, paths, "a dir [x]/file.txt")
}
