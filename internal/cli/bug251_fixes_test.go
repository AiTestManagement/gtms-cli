package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/reader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-251 fix round 1 (REV-375): regression tests for PEER-001, CLAUDE-001 and
// CLAUDE-002 at the CLI boundary.

func bug251CLISpec(t *testing.T, root, rel, id string) {
	t.Helper()
	writeTestFile(t, root, filepath.Join("gtms/test/cases", rel, id+".md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+id+"\ntitle: "+id+"\nrequirement: R\n---\n")
}

func folderScope(root, rel string) *reader.ScopeInfo {
	return &reader.ScopeInfo{
		ScanDir:   filepath.Join(root, filepath.FromSlash("gtms/test/cases/"+rel)),
		RelPath:   "gtms/test/cases/" + rel + "/",
		Recursive: false,
	}
}

// TestStatusFolderView_SubfolderTableIgnoresConfigDefaultFramework pins PEER-001: the
// status subfolder table must count as the project summary does -- with the --framework
// FLAG value (empty unless passed; BUG-082), not a config default. Here the config
// default is a non-matching framework and no flag is given, so the bats result must
// still be counted in the subfolder row.
func TestStatusFolderView_SubfolderTableIgnoresConfigDefaultFramework(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251CLISpec(t, root, "a/x", "tc-aaaa1001")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-aaaa1001", Framework: "bats", Result: "pass"})

	var buf bytes.Buffer
	// defaultFramework="playwright" models a config default; strictFramework=false means
	// no --framework flag. The CLI must pass "" (the flag value), so the bats result counts.
	err := runStatusOverview(&buf, root, folderScope(root, "a"), false, "playwright", false, false, "", nil, false)
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "FOLDER")
	// Find the row for subfolder x and assert AUTOMATE/EXECUTE are not 0/1.
	var xRow string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "x ") || strings.TrimSpace(line) == "x" {
			xRow = line
		}
	}
	require.NotEmpty(t, xRow, "expected a subfolder row for x in:\n%s", out)
	assert.NotContains(t, xRow, "0/1", "the bats result must be counted, so x must not read 0/1 (PEER-001)\nrow: %s", xRow)
}

// TestGapsFolderView_DamagedOwnFileNotCalledEmpty pins CLAUDE-001: when the folder's own
// spec files are damaged and countable subfolders exist, gaps must not print the false
// "No test cases directly in this folder." and must exit non-zero.
func TestGapsFolderView_DamagedOwnFileNotCalledEmpty(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	// Two own files directly in W with the SAME id -> ambiguous (own-file damage).
	bug251CLISpec(t, root, "W", "tc-dupe1001")
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "W", "tc-dupe1001-copy.md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: tc-dupe1001\ntitle: copy\nrequirement: R\n---\n")
	// A countable subfolder.
	bug251CLISpec(t, root, "W/s", "tc-good1001")

	var buf bytes.Buffer
	err := runGaps(&buf, root, folderScope(root, "W"), false, "", false)
	require.Error(t, err, "a damaged own file must make the command exit non-zero")
	out := buf.String()
	assert.NotContains(t, out, "No test cases directly in this folder.",
		"a folder with damaged own files is not empty; the false absence claim must not print (CLAUDE-001)\n%s", out)
	assert.Contains(t, out, "1 test case in 1 subfolder: s", "the countable subfolder must still be named\n%s", out)
}

// TestMapFolderView_DamagedOwnFileNotCalledEmpty pins CLAUDE-001 for map.
func TestMapFolderView_DamagedOwnFileNotCalledEmpty(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251CLISpec(t, root, "W", "tc-dupe2001")
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "W", "tc-dupe2001-copy.md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: tc-dupe2001\ntitle: copy\nrequirement: R\n---\n")
	bug251CLISpec(t, root, "W/s", "tc-good2001")

	var buf bytes.Buffer
	err := runMap(&buf, root, folderScope(root, "W"), false, false, "", false)
	require.Error(t, err)
	out := buf.String()
	assert.NotContains(t, out, "No test cases directly in this folder.", "CLAUDE-001\n%s", out)
	assert.Contains(t, out, "1 test case in 1 subfolder: s", out)
}

// TestFolderView_MalformedTaskWarnedOnceOrNever pins CLAUDE-002: a malformed task file is
// warned about exactly once on the status and map folder views (the own-table read already
// surfaced it), and not at all on gaps (which never scans tasks).
func TestFolderView_MalformedTaskWarnedOnceOrNever(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251CLISpec(t, root, "P/s", "tc-good3001")
	// A task file that fails frontmatter parsing.
	writeTestFile(t, root, filepath.Join("gtms/tasks", "pending", "task-bad.md"), "---\nid: [\n---\n")

	count := func(s string) int { return strings.Count(s, "warning: skipping") }

	statusErr := captureStderr(t, func() {
		var buf bytes.Buffer
		_ = runStatusOverview(&buf, root, folderScope(root, "P"), false, "", false, false, "", nil, false)
	})
	assert.Equal(t, 1, count(statusErr), "status folder view must warn about the malformed task exactly once (CLAUDE-002)\n%s", statusErr)

	mapErr := captureStderr(t, func() {
		var buf bytes.Buffer
		_ = runMap(&buf, root, folderScope(root, "P"), false, false, "", false)
	})
	assert.Equal(t, 1, count(mapErr), "map folder view must warn exactly once (CLAUDE-002)\n%s", mapErr)

	gapsErr := captureStderr(t, func() {
		var buf bytes.Buffer
		_ = runGaps(&buf, root, folderScope(root, "P"), false, "", false)
	})
	assert.Equal(t, 0, count(gapsErr), "gaps folder view must not warn about a task (it never scans tasks) (CLAUDE-002)\n%s", gapsErr)
}
