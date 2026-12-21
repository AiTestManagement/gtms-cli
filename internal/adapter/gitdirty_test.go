package adapter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/stretchr/testify/require"
)

// BUG-262: behavioural tests of the one shared git_dirty check,
// gitDirtyOutsideGTMS, on real temporary repositories. These repos do NOT
// gitignore the GTMS folders, so it is the prefix filter -- not a .gitignore
// rule -- that keeps GTMS's own files from making the tree dirty (Decision 2,
// "whether git tracks them or not").

func gdGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, string(out))
}

func gdGitAllowFail(dir string, args ...string) {
	full := append([]string{"-C", dir}, args...)
	_ = exec.Command("git", full...).Run()
}

func gdWrite(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

func gdRemove(t *testing.T, dir, rel string) {
	t.Helper()
	require.NoError(t, os.Remove(filepath.Join(dir, filepath.FromSlash(rel))))
}

func gdInitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gdGit(t, dir, "init")
	gdGit(t, dir, "config", "user.email", "t@t.c")
	gdGit(t, dir, "config", "user.name", "T")
	gdGit(t, dir, "config", "commit.gpgsign", "false")
	return dir
}

// gdBuildProject lays a committed GTMS project under repoDir at projRel (""
// for the repo root), using parent as the data-folder name. It returns the
// absolute project root (where gtms.config lives).
func gdBuildProject(t *testing.T, repoDir, projRel, parent string) string {
	t.Helper()
	j := func(rel string) string { return joinRel(projRel, rel) }
	gdWrite(t, repoDir, "outside.txt", "outside\n")
	gdWrite(t, repoDir, j("gtms.config"), "project:\n  name: x\n")
	gdWrite(t, repoDir, j(parent+"/test/cases/demo/tc-aaa.md"), "spec\n")
	gdWrite(t, repoDir, j(parent+"/scripts/tc.yaml"), "a\n")
	gdWrite(t, repoDir, j(parent+"/adapters/run.sh"), "exit 0\n")
	gdWrite(t, repoDir, j(parent+"/automation/wiring/tc-aaa--fx.wiring.yaml"), "wiring\n")
	gdWrite(t, repoDir, j(parent+"/tasks/complete/task-c.md"), "task\n")
	gdWrite(t, repoDir, j(parent+"/execution/task-c--tc-aaa.results.yaml"), "rec\n")
	gdWrite(t, repoDir, j(parent+"/manual/records/tc-aaa--manual.result.yaml"), "man\n")
	gdWrite(t, repoDir, j(parent+"/triage/tc-aaa--fx.triage.yaml"), "tri\n")
	gdWrite(t, repoDir, j(".gtms/results/keep.yaml"), "k\n")
	gdGit(t, repoDir, "add", "-A")
	gdGit(t, repoDir, "commit", "-m", "base")
	return filepath.Join(repoDir, filepath.FromSlash(projRel))
}

func joinRel(a, b string) string {
	if a == "" {
		return b
	}
	return a + "/" + b
}

func assertDirty(t *testing.T, projectRoot string, want bool, msg string) {
	t.Helper()
	got, err := gitDirtyOutsideGTMS(context.Background(), projectRoot)
	require.NoError(t, err, msg)
	require.Equal(t, want, got, msg)
}

func TestGitDirtyOutsideGTMS_CleanCommittedTree(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", "gtms")
	assertDirty(t, root, false, "fully committed tree is clean")
}

// AC6: a change outside GTMS's folders makes the tree dirty.
func TestGitDirtyOutsideGTMS_AC6_ChangesOutsideCount(t *testing.T) {
	skipIfShort(t)
	cases := []struct {
		name   string
		mutate func(t *testing.T, dir string)
	}{
		{"tracked file edited", func(t *testing.T, dir string) {
			gdWrite(t, dir, "outside.txt", "changed\n")
		}},
		{"tracked edit staged", func(t *testing.T, dir string) {
			gdWrite(t, dir, "outside.txt", "changed\n")
			gdGit(t, dir, "add", "outside.txt")
		}},
		{"tracked file deleted", func(t *testing.T, dir string) {
			gdRemove(t, dir, "outside.txt")
		}},
		{"new file outside, not ignored", func(t *testing.T, dir string) {
			gdWrite(t, dir, "brand-new.txt", "n\n")
		}},
		{"another test case spec edited", func(t *testing.T, dir string) {
			gdWrite(t, dir, "gtms/test/cases/demo/tc-aaa.md", "spec edited\n")
		}},
		{"gtms.config edited", func(t *testing.T, dir string) {
			gdWrite(t, dir, "gtms.config", "project:\n  name: y\n")
		}},
		{"adapter script edited", func(t *testing.T, dir string) {
			gdWrite(t, dir, "gtms/adapters/run.sh", "exit 1\n")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := gdInitRepo(t)
			root := gdBuildProject(t, dir, "", "gtms")
			c.mutate(t, dir)
			assertDirty(t, root, true, c.name)
		})
	}
}

// AC6 (merge conflict outside GTMS folders), a Go test per the record.
func TestGitDirtyOutsideGTMS_AC6_MergeConflictOutside(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", "gtms")
	base := strings.TrimSpace(mustOut(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))

	gdGit(t, dir, "checkout", "-b", "feature")
	gdWrite(t, dir, "outside.txt", "feature side\n")
	gdGit(t, dir, "commit", "-am", "feature")
	gdGit(t, dir, "checkout", base)
	gdWrite(t, dir, "outside.txt", "main side\n")
	gdGit(t, dir, "commit", "-am", "main")
	gdGitAllowFail(dir, "merge", "feature") // conflicts, leaves UU outside.txt

	assertDirty(t, root, true, "merge conflict on a file outside GTMS folders")
}

func mustOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	out, err := exec.Command("git", full...).Output()
	require.NoError(t, err)
	return string(out)
}

// AC6a: changes confined to the five GTMS folders never count, tracked or new.
func TestGitDirtyOutsideGTMS_AC6a_ChangesInsideGTMSDoNotCount(t *testing.T) {
	skipIfShort(t)
	folders := []struct {
		name        string
		trackedEdit string
		newFile     string
	}{
		{".gtms", ".gtms/results/keep.yaml", ".gtms/results/fresh.yaml"},
		{"tasks", "gtms/tasks/complete/task-c.md", "gtms/tasks/pending/task-new.md"},
		{"execution", "gtms/execution/task-c--tc-aaa.results.yaml", "gtms/execution/task-new--tc.results.yaml"},
		{"manual records", "gtms/manual/records/tc-aaa--manual.result.yaml", "gtms/manual/records/tc-new--manual.result.yaml"},
		{"triage", "gtms/triage/tc-aaa--fx.triage.yaml", "gtms/triage/tc-new--fx.triage.yaml"},
	}
	for _, f := range folders {
		t.Run(f.name, func(t *testing.T) {
			dir := gdInitRepo(t)
			root := gdBuildProject(t, dir, "", "gtms")
			gdWrite(t, dir, f.trackedEdit, "edited\n")
			gdWrite(t, dir, f.newFile, "new\n")
			assertDirty(t, root, false, f.name)
		})
	}
}

// AC7: a link record counts. Uncommitted -> true; committed -> false.
func TestGitDirtyOutsideGTMS_AC7_LinkRecordCounts(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", "gtms")

	gdWrite(t, dir, "gtms/automation/wiring/tc-bbb--fx.wiring.yaml", "new wiring\n")
	assertDirty(t, root, true, "uncommitted link record")

	gdGit(t, dir, "add", "-A")
	gdGit(t, dir, "commit", "-m", "wiring")
	assertDirty(t, root, false, "committed link record")

	gdWrite(t, dir, "gtms/automation/wiring/tc-aaa--fx.wiring.yaml", "edited wiring\n")
	assertDirty(t, root, true, "edited committed link record")
}

// AC8: a new file in a new folder counts; still counts under showUntrackedFiles=no.
func TestGitDirtyOutsideGTMS_AC8_NewFolderAndShowUntrackedNo(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", "gtms")
	gdWrite(t, dir, "newtop/newsub/file.txt", "x\n")
	assertDirty(t, root, true, "new file in new folder")

	gdGit(t, dir, "config", "status.showUntrackedFiles", "no")
	assertDirty(t, root, true, "new file still seen under showUntrackedFiles=no")
}

// AC9: an ignored new file does not count; a tracked-and-ignored file counts when edited.
func TestGitDirtyOutsideGTMS_AC9_IgnoreRules(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	// Track a .log file, then ignore *.log, then commit the ignore rule.
	gdWrite(t, dir, "tracked.log", "t\n")
	root := gdBuildProject(t, dir, "", "gtms") // commits everything including tracked.log
	gdWrite(t, dir, ".gitignore", "*.log\n")
	gdGit(t, dir, "add", ".gitignore")
	gdGit(t, dir, "commit", "-m", "ignore logs")

	gdWrite(t, dir, "fresh.log", "ignored new file\n")
	assertDirty(t, root, false, "an ignored new file does not count")

	gdWrite(t, dir, "tracked.log", "edited\n")
	assertDirty(t, root, true, "a tracked file also named in .gitignore counts when edited")
}

// AC10: a renamed data folder, including a name with a space and a square
// bracket; a sibling whose name merely starts with the same letters counts.
func TestGitDirtyOutsideGTMS_AC10_RenamedDataFolder(t *testing.T) {
	skipIfShort(t)
	parent := "data space [x]"
	defer layout.InitFromParent("gtms")
	layout.InitFromParent(parent)

	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", parent)

	assertDirty(t, root, false, "AC1-equivalent: committed tree clean under renamed folder")

	// A new task file under the renamed folder does not count (AC2-equivalent).
	gdWrite(t, dir, parent+"/tasks/pending/task-x.md", "t\n")
	assertDirty(t, root, false, "renamed folder's own task file does not count")

	// A change outside still counts (AC6-equivalent).
	gdWrite(t, dir, "outside.txt", "changed\n")
	assertDirty(t, root, true, "outside change counts under renamed folder")

	// A sibling folder whose name starts with the same letters is NOT left out.
	dir2 := gdInitRepo(t)
	root2 := gdBuildProject(t, dir2, "", parent)
	gdWrite(t, dir2, parent+"extra/tasks/task-y.md", "s\n")
	assertDirty(t, root2, true, "sibling folder starting with the same letters counts")
}

// AC11: a project in a subfolder of a repository.
func TestGitDirtyOutsideGTMS_AC11_ProjectInSubfolder(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	gdWrite(t, dir, "repo-other.txt", "o\n") // a repo file outside the project
	root := gdBuildProject(t, dir, "proj", "gtms")

	// The project's own new task/execution files do not count.
	gdWrite(t, dir, "proj/gtms/tasks/pending/task-x.md", "t\n")
	gdWrite(t, dir, "proj/gtms/execution/task-x--tc.results.yaml", "r\n")
	assertDirty(t, root, false, "subfolder project's own files do not count")

	// A change elsewhere in the repository counts.
	gdWrite(t, dir, "repo-other.txt", "changed\n")
	assertDirty(t, root, true, "a change elsewhere in the repo counts")
}

// A rename counts unless BOTH paths are inside the GTMS folders.
func TestGitDirtyOutsideGTMS_RenamesAcrossTheBoundary(t *testing.T) {
	skipIfShort(t)

	t.Run("outside -> inside tasks", func(t *testing.T) {
		dir := gdInitRepo(t)
		root := gdBuildProject(t, dir, "", "gtms")
		gdGit(t, dir, "mv", "outside.txt", "gtms/tasks/outside.txt")
		assertDirty(t, root, true, "moving a tracked file into tasks counts (it left the outside tree)")
	})

	t.Run("inside tasks -> outside", func(t *testing.T) {
		dir := gdInitRepo(t)
		root := gdBuildProject(t, dir, "", "gtms")
		gdGit(t, dir, "mv", "gtms/tasks/complete/task-c.md", "promoted.md")
		assertDirty(t, root, true, "moving a GTMS file outside counts")
	})

	t.Run("inside tasks -> inside execution", func(t *testing.T) {
		dir := gdInitRepo(t)
		root := gdBuildProject(t, dir, "", "gtms")
		gdGit(t, dir, "mv", "gtms/tasks/complete/task-c.md", "gtms/execution/task-c.md")
		assertDirty(t, root, false, "a rename wholly within GTMS folders does not count")
	})
}

// Two results in one folder run: several new GTMS files at once stay clean.
func TestGitDirtyOutsideGTMS_TwoResultsInOneFolderRun(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	root := gdBuildProject(t, dir, "", "gtms")
	gdWrite(t, dir, "gtms/tasks/complete/task-1.md", "t1\n")
	gdWrite(t, dir, "gtms/execution/task-1--tc1.results.yaml", "r1\n")
	gdWrite(t, dir, "gtms/tasks/complete/task-2.md", "t2\n")
	gdWrite(t, dir, "gtms/execution/task-2--tc2.results.yaml", "r2\n")
	assertDirty(t, root, false, "two execution records and task files from one folder run")
}

// BUG-262 CLAUDE-001 / CODEX-002: a project in a repository subfolder whose
// name begins with a space. ShowPrefix must preserve the leading space, or the
// rebased GTMS folders never match git's status paths and the project's own
// files read dirty again.
func TestGitDirtyOutsideGTMS_SubfolderWithLeadingSpace(t *testing.T) {
	skipIfShort(t)
	dir := gdInitRepo(t)
	gdWrite(t, dir, "repo-other.txt", "o\n")
	root := gdBuildProject(t, dir, " qa", "gtms") // project root is "<repo>/ qa"

	// The project's own new task/execution files do not count.
	gdWrite(t, dir, " qa/gtms/tasks/pending/task-x.md", "t\n")
	gdWrite(t, dir, " qa/gtms/execution/task-x--tc.results.yaml", "r\n")
	assertDirty(t, root, false, "leading-space subfolder project's own files do not count")

	// A change elsewhere in the repository counts.
	gdWrite(t, dir, "repo-other.txt", "changed\n")
	assertDirty(t, root, true, "a change elsewhere in the repo counts")
}

// BUG-262 CODEX-001: when the repository-prefix lookup cannot be made, the
// check surfaces the error instead of falling back to the repository root, and
// every caller leaves git_dirty unwritten (Decision 8).
func TestGitDirtyOutsideGTMS_PrefixLookupFailureLeavesUnwritten(t *testing.T) {
	skipIfShort(t)
	// A directory outside any git repository: ShowPrefix (and StatusPaths)
	// cannot answer. GIT_CEILING_DIRECTORIES stops git walking up to a repo
	// that may contain the temp root.
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))

	// The prefix lookup fails and gtmsIgnoredPrefixes surfaces that error
	// rather than returning root-level prefixes.
	_, perr := gtmsIgnoredPrefixes(context.Background(), dir)
	require.Error(t, perr, "the prefix lookup must fail outside a repository")

	// gitDirtyOutsideGTMS propagates the error -- it never returns a silent false.
	dirty, err := gitDirtyOutsideGTMS(context.Background(), dir)
	require.Error(t, err)
	require.False(t, dirty)

	// stampGitContext (the launch-time caller) leaves GitDirty unwritten (nil),
	// so the record carries neither true nor false.
	rc := &result.ResultContract{}
	stampGitContext(context.Background(), dir, rc)
	require.Nil(t, rc.GitDirty, "git_dirty must be unwritten when the check could not be made")
}
