// Package shipguard holds a published repository-contract guard (ENH-266 Decision 3):
// nothing GTMS ships may name the forbidden testing method. GTMS is a generic test-management
// tool; a team may name its own framework anything, but the product itself must not label
// or build a feature for that method.
//
// This guard lives under internal/ ON PURPOSE: publish.yml copies internal/ wholesale into
// the public repository, so this test runs there too and holds the rule in the published
// tree (AC3/AC4). It reads ONLY the paths CLAUDE.md permits a published test to read:
// cmd/, internal/, go.mod, go.sum, USER-GUIDE.md, the two reference guides, and
// reference/adapter-architectures/. It finds the module root by walking up to go.mod.
//
// The banned word is assembled from pieces at run time, so this source file does not itself
// carry the literal (AC7) and this guard does not flag itself when it scans internal/.
package shipguard

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bannedWord returns the eight-letter method word, built from two pieces so the literal
// never appears contiguously in this source.
func bannedWord() string { return "fore" + "cast" }

// publishedTopLevelPaths are the root-relative paths this guard reads. Every one must exist
// (a missing path is a failure, not a silent pass), and all of them are published by
// publish.yml, so the guard reads nothing a staged public tree lacks (AC4).
var publishedTopLevelPaths = []string{
	"cmd",
	"internal",
	"go.mod",
	"go.sum",
	"USER-GUIDE.md",
	filepath.Join("reference", "adapter-guide.md"),
	filepath.Join("reference", "ai-coding-assistant-guide.md"),
	filepath.Join("reference", "adapter-architectures"),
}

type finding struct {
	Rel  string // root-relative path, slash-form
	Line int    // 1-based line of a content hit; 0 for a name hit
	Kind string // "name" or "content"
}

func (f finding) String() string {
	switch f.Kind {
	case "name":
		return fmt.Sprintf("%s (path name)", f.Rel)
	case "symlink":
		return fmt.Sprintf("%s (symlink target)", f.Rel)
	default:
		return fmt.Sprintf("%s:%d (content)", f.Rel, f.Line)
	}
}

// moduleRoot walks up from the working directory to the directory holding go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "could not locate go.mod above internal/shipguard")
		dir = parent
	}
}

// scanPaths searches each given root-relative path (files and whole directory trees) for the
// banned word, case-insensitive, in both the relative path (names and folders) and the file
// bytes (text or not). It returns every finding. A path that does not exist is an error, so a
// caller can fail rather than pass vacuously. The only thing left out is a .git directory.
func scanPaths(root string, rels []string) ([]finding, error) {
	word := bannedWord()
	var findings []finding
	for _, rel := range rels {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("expected published path missing: %s: %w", rel, err)
		}
		walkErr := filepath.WalkDir(abs, func(p string, d os.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			relFromRoot, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return rerr
			}
			slashRel := filepath.ToSlash(relFromRoot)
			// Name check: the relative path (every folder and the base name).
			if strings.Contains(strings.ToLower(slashRel), word) {
				findings = append(findings, finding{Rel: slashRel, Kind: "name"})
			}
			if d.IsDir() {
				return nil
			}
			// Content check on the bytes Git would publish (CODEX-002): a symlink is checked
			// by its link text, never followed; a regular file by its bytes, text or not; any
			// other special file is rejected as a search that could not be completed.
			switch typ := d.Type(); {
			case typ&fs.ModeSymlink != 0:
				link, lerr := os.Readlink(p)
				if lerr != nil {
					return fmt.Errorf("reading link %s: %w", slashRel, lerr)
				}
				if strings.Contains(strings.ToLower(link), word) {
					findings = append(findings, finding{Rel: slashRel, Kind: "symlink"})
				}
			case typ.IsRegular():
				data, readErr := os.ReadFile(p)
				if readErr != nil {
					return fmt.Errorf("reading %s: %w", slashRel, readErr)
				}
				for i, line := range strings.Split(string(data), "\n") {
					if strings.Contains(strings.ToLower(line), word) {
						findings = append(findings, finding{Rel: slashRel, Line: i + 1, Kind: "content"})
					}
				}
			default:
				return fmt.Errorf("rejecting non-regular, non-symlink file %s (type %v)", slashRel, typ)
			}
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("scanning %s: %w", rel, walkErr)
		}
		_ = info
	}
	return findings, nil
}

// TestShipGuard_PublishedTreeHasNoBannedWord is the live guard: no published path name or file
// byte names the method, any case (AC3). A missing expected path fails the test (AC7).
func TestShipGuard_PublishedTreeHasNoBannedWord(t *testing.T) {
	root := moduleRoot(t)
	// Non-vacuous: every expected top-level path must exist.
	for _, rel := range publishedTopLevelPaths {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		require.NoErrorf(t, err, "expected published path must exist: %s", rel)
	}
	findings, err := scanPaths(root, publishedTopLevelPaths)
	require.NoError(t, err)
	if len(findings) > 0 {
		var lines []string
		for _, f := range findings {
			lines = append(lines, "    "+f.String())
		}
		assert.Failf(t, "the published tree names the forbidden method (ENH-266)",
			"the following published paths carry the banned word; rename the fixture or reword:\n%s",
			strings.Join(lines, "\n"))
	}
}

// TestShipGuard_DetectsSeededWord proves, on temporary folders, that the scan catches the word
// in a Go source file, a Go test file, a guide, a file name and a folder name, and reports the
// file:line for content and the path for a name (AC3). The seeded word is built from pieces so
// this test source carries no literal.
func TestShipGuard_DetectsSeededWord(t *testing.T) {
	word := bannedWord()
	root := t.TempDir()

	// A Go source file whose content carries the word (mixed case).
	writeFile(t, root, "internal/x/x.go", "package x\n// a "+strings.ToUpper(word)+" note\n")
	// A Go test file whose content carries the word.
	writeFile(t, root, "internal/x/x_test.go", "package x\nvar s = \""+word+"\"\n")
	// A guide whose content carries the word.
	writeFile(t, root, "reference/adapter-guide.md", "intro\na "+word+" line\n")
	// A file whose NAME carries the word (clean content).
	writeFile(t, root, "internal/y/"+word+"-note.txt", "clean content\n")
	// A folder whose NAME carries the word.
	writeFile(t, root, "internal/a-"+word+"-folder/keep.txt", "clean content\n")
	// A go.mod so the set of rels is complete and present.
	writeFile(t, root, "go.mod", "module example.test\n\ngo 1.26\n")
	writeFile(t, root, "go.sum", "\n")
	writeFile(t, root, "USER-GUIDE.md", "clean\n")
	writeFile(t, root, "reference/ai-coding-assistant-guide.md", "clean\n")
	writeFile(t, root, "reference/adapter-architectures/keep.md", "clean\n")
	writeFile(t, root, "cmd/gtms/main.go", "package main\n")

	findings, err := scanPaths(root, publishedTopLevelPaths)
	require.NoError(t, err)

	// Collect the rels of each kind.
	names := map[string]bool{}
	contents := map[string]int{}
	for _, f := range findings {
		if f.Kind == "name" {
			names[f.Rel] = true
		} else {
			contents[f.Rel] = f.Line
		}
	}

	assert.Contains(t, contents, "internal/x/x.go", "content hit must name the Go source file")
	assert.Equal(t, 2, contents["internal/x/x.go"], "content hit must name the line")
	assert.Contains(t, contents, "internal/x/x_test.go", "content hit must name the Go test file")
	assert.Contains(t, contents, "reference/adapter-guide.md", "content hit must name the guide")
	assert.True(t, names["internal/y/"+word+"-note.txt"], "name hit must name the file")
	assert.True(t, names["internal/a-"+word+"-folder"] ||
		names["internal/a-"+word+"-folder/keep.txt"], "name hit must name the folder path")
}

// TestShipGuard_MissingPathIsError proves a missing expected path is a hard error, not a silent
// pass (AC7).
func TestShipGuard_MissingPathIsError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.test\n")
	_, err := scanPaths(root, []string{"internal"})
	require.Error(t, err, "a missing expected path must be an error")
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(abs), 0o755))
	require.NoError(t, os.WriteFile(abs, []byte(content), 0o644))
}
