//go:build !windows

package shipguard

// REV-401 CODEX-002 for the internal/ ship guard, on a POSIX filesystem: a symlink is checked by
// its link text and never followed, and a non-regular, non-symlink file is rejected. Windows
// cannot create these, so the cases run on the POSIX CI runner and the Linux Go gate.

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedShipTree writes a clean tree carrying every path scanPaths requires, so a case can add a
// symlink or special file under internal/ without tripping the missing-path error.
func seedShipTree(t *testing.T, root string) {
	t.Helper()
	writeFile(t, root, "cmd/gtms/main.go", "package main\n")
	writeFile(t, root, "internal/x/x.go", "package x\n")
	writeFile(t, root, "go.mod", "module example.test\n")
	writeFile(t, root, "go.sum", "\n")
	writeFile(t, root, "USER-GUIDE.md", "clean\n")
	writeFile(t, root, "reference/adapter-guide.md", "clean\n")
	writeFile(t, root, "reference/ai-coding-assistant-guide.md", "clean\n")
	writeFile(t, root, "reference/adapter-architectures/keep.md", "clean\n")
}

func TestShipGuard_Symlink_And_Special_Unix(t *testing.T) {
	word := bannedWord()

	t.Run("symlink whose link text has the word is a finding", func(t *testing.T) {
		root := t.TempDir()
		seedShipTree(t, root)
		require.NoError(t, os.Symlink(word+"-target", filepath.Join(root, "internal", "ln")))
		findings, err := scanPaths(root, publishedTopLevelPaths)
		require.NoError(t, err)
		var found bool
		for _, f := range findings {
			if f.Kind == "symlink" && f.Rel == "internal/ln" {
				found = true
			}
		}
		assert.True(t, found, "a symlink whose link text carries the word must be a finding: %v", findings)
	})

	t.Run("symlink is not followed to its target", func(t *testing.T) {
		root := t.TempDir()
		seedShipTree(t, root)
		outside := t.TempDir()
		target := filepath.Join(outside, "clean.txt")
		require.NoError(t, os.WriteFile(target, []byte("a "+word+" line\n"), 0o644))
		require.NotContains(t, target, word, "the temp target path must not itself carry the word")
		require.NoError(t, os.Symlink(target, filepath.Join(root, "internal", "ln")))
		findings, err := scanPaths(root, publishedTopLevelPaths)
		require.NoError(t, err)
		assert.Empty(t, findings, "a symlink must not be followed to its target: %v", findings)
	})

	t.Run("a special file is rejected", func(t *testing.T) {
		root := t.TempDir()
		seedShipTree(t, root)
		require.NoError(t, syscall.Mkfifo(filepath.Join(root, "internal", "pipe"), 0o644))
		_, err := scanPaths(root, publishedTopLevelPaths)
		require.Error(t, err, "a non-regular, non-symlink file must be rejected")
		assert.Contains(t, err.Error(), "internal/pipe")
	})
}
