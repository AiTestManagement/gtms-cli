package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-251: FolderSubfolders is the look below a folder that gtms status prints as a
// FOLDER table and gtms gaps / gtms map print as one line. These tests exercise the
// reader side: the grouping by direct subfolder, the counting through every level, the
// agreement with the project summary, the empty-subfolder exclusion, the BelowDamaged
// signal, and the AC18 read discipline (no gtms/execution read).

func subScope(root, rel string) *ScopeInfo {
	return &ScopeInfo{
		ScanDir:   filepath.Join(root, filepath.FromSlash("gtms/test/cases/"+rel)),
		RelPath:   "gtms/test/cases/" + rel + "/",
		Recursive: false,
	}
}

func TestFolderSubfolders_GroupsByDirectSubfolder(t *testing.T) {
	root := setupSubfolderFixture(t)
	// login holds tc-login1, tc-login2 (own) and oauth/tc-oauth1 (one level below).
	sv, err := FolderSubfolders(root, subScope(root, "login"), "", false)
	require.NoError(t, err)

	require.Len(t, sv.Entries, 1, "only the oauth subfolder counts; the folder's own test cases are not rows")
	assert.Equal(t, "oauth", sv.Entries[0].Folder)
	assert.Equal(t, 1, sv.Entries[0].Created)
	assert.Equal(t, []string{"oauth"}, sv.Names)
	assert.Equal(t, 1, sv.TotalBelow)
	assert.False(t, sv.BelowDamaged)
	assert.True(t, sv.HasSubfolders())
}

func TestFolderSubfolders_AgreesWithProjectSummary(t *testing.T) {
	root := setupSubfolderFixture(t)
	// The project summary counts the whole "login" top-level folder through every
	// level: tc-login1, tc-login2 and oauth/tc-oauth1 = 3.
	summary, err := PipelineFolderSummary(root, "")
	require.NoError(t, err)
	var loginCreated int
	for _, e := range summary {
		if e.Folder == "login" {
			loginCreated = e.Created
		}
	}
	require.Equal(t, 3, loginCreated)

	// The folder view of login counts its own test cases (2) plus the subfolder rollup
	// (oauth = 1): the two add up to the project-summary row (Decision 1 / AC1).
	sv, err := FolderSubfolders(root, subScope(root, "login"), "", false)
	require.NoError(t, err)
	own, err := PipelineStatus(root, subScope(root, "login"), "", false)
	require.NoError(t, err)
	assert.Equal(t, loginCreated, len(own)+sv.TotalBelow)
}

func TestFolderSubfolders_EmptyAndMissingFolders(t *testing.T) {
	root := setupSubfolderFixture(t)
	mkdirAll(t, root, filepath.Join("gtms/test/cases", "empty"))

	// An on-disk folder with nothing below it has no counting subfolder.
	sv, err := FolderSubfolders(root, subScope(root, "empty"), "", false)
	require.NoError(t, err)
	assert.False(t, sv.HasSubfolders())
	assert.False(t, sv.BelowDamaged)
	assert.Equal(t, 0, sv.TotalBelow)

	// A folder that does not exist is an empty, undamaged view (Decision 13).
	sv, err = FolderSubfolders(root, subScope(root, "nosuch"), "", false)
	require.NoError(t, err)
	assert.False(t, sv.HasSubfolders())
	assert.False(t, sv.BelowDamaged)
}

func TestFolderSubfolders_BelowDamagedOnDuplicateInSubfolder(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	spec := func(rel, id, name string) {
		writeFile(t, root, filepath.Join("gtms/test/cases", rel, name+".md"),
			"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+id+"\ntitle: "+id+"\nrequirement: R\n---\n")
	}
	// folder dmg: no own test case; subfolder dmg/k holds two files with the same id.
	spec("dmg/k", "tc-dupe0001", "k1")
	spec("dmg/k", "tc-dupe0001", "k2")
	// a good sibling subfolder so there is something countable too.
	spec("dmg/good", "tc-good0001", "g1")

	sv, err := FolderSubfolders(root, subScope(root, "dmg"), "", false)
	require.NoError(t, err)
	assert.True(t, sv.BelowDamaged, "a duplicate id in a subfolder marks the view damaged (Decision 14)")
	// The good subfolder is still counted; the damaged id is left out (AC17).
	require.Len(t, sv.Entries, 1)
	assert.Equal(t, "good", sv.Entries[0].Folder)
	assert.True(t, sv.Diags.Affected())
}

func TestFolderSubfolders_OwnFileDamageIsNotBelow(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	spec := func(rel, id, name string) {
		writeFile(t, root, filepath.Join("gtms/test/cases", rel, name+".md"),
			"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+id+"\ntitle: "+id+"\nrequirement: R\n---\n")
	}
	// folder own: two files directly in it with the same id (own-file damage), no subfolder.
	spec("own", "tc-dupe0002", "a")
	spec("own", "tc-dupe0002", "b")

	sv, err := FolderSubfolders(root, subScope(root, "own"), "", false)
	require.NoError(t, err)
	// The damage is in the folder itself, not below it: BelowDamaged stays false so the
	// folder keeps today's own-file behaviour (Decision 14 "behaves as today").
	assert.False(t, sv.BelowDamaged)
	assert.False(t, sv.HasSubfolders())
}

// TestFolderSubfolders_AC18_ReadsNoExecutionRecords proves the subfolder summary reads
// no gtms/execution record and never lists the directory: it builds no primeRecordIndex.
// The per-test-case view's single listing (guarded by the BUG-253 tests) is therefore
// the only one per command, so the folder view lists gtms/execution at most once (AC18).
func TestFolderSubfolders_AC18_ReadsNoExecutionRecords(t *testing.T) {
	root := setupSubfolderFixture(t)
	cs := installCountingSeams(t)

	_, err := FolderSubfolders(root, subScope(root, "login"), "", false)
	require.NoError(t, err)

	assert.Equal(t, 0, cs.listCalls, "the subfolder summary must not list gtms/execution (AC18)")
	assert.Empty(t, cs.reads, "the subfolder summary must open no execution record (AC18)")
}

// TestFolderSubfoldersForRun_AC18_ReusesRunRead proves the --run subfolder summary is
// worked out from the RunRead it is handed (rr.overlay), reading the execution records
// no second time -- it builds no primeRecordIndex and does not re-scan (Decision 16).
func TestFolderSubfoldersForRun_AC18_ReusesRunRead(t *testing.T) {
	root := setupSubfolderFixture(t)
	cs := installCountingSeams(t)

	rr := &RunRead{runName: "n1", overlay: map[string]overlayHit{}, found: true}
	sv, err := FolderSubfoldersForRun(root, subScope(root, "login"), "", false, rr)
	require.NoError(t, err)

	assert.Equal(t, 0, cs.listCalls, "the --run subfolder summary must not list gtms/execution again (AC18)")
	assert.Empty(t, cs.reads, "the --run subfolder summary must open no execution record (AC18)")
	// With an empty run overlay, oauth still counts (created is wiring/spec-derived).
	require.Len(t, sv.Entries, 1)
	assert.Equal(t, "oauth", sv.Entries[0].Folder)
}

func TestDeriveSubfolderName(t *testing.T) {
	base := filepath.FromSlash("/proj/gtms/test/cases/a")
	cases := []struct{ src, want string }{
		{filepath.FromSlash("/proj/gtms/test/cases/a/x/tc-1.md"), "x"},
		{filepath.FromSlash("/proj/gtms/test/cases/a/y/deep/tc-2.md"), "y"},
		{filepath.FromSlash("/proj/gtms/test/cases/a/tc-own.md"), ""},
		{filepath.FromSlash("/proj/gtms/test/cases/b/tc-sib.md"), ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, deriveSubfolderName(base, c.src), "src=%s", c.src)
	}
}

// bug251Spec writes a minimal test-case spec at the given relative folder.
func bug251Spec(t *testing.T, root, rel, id string) {
	t.Helper()
	writeFile(t, root, filepath.Join("gtms/test/cases", rel, id+".md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+id+"\ntitle: "+id+"\nrequirement: R\n---\n")
}

// TestFolderSubfolders_AgreesWithProjectSummary_ScriptResult pins PEER-001/AC1: with no
// framework filter, a subfolder row counts a script-framework result exactly as the
// project summary counts the same test case as a top-level folder.
func TestFolderSubfolders_AgreesWithProjectSummary_ScriptResult(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251Spec(t, root, "a/x", "tc-aaaa0001")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-aaaa0001", Framework: "bats", Result: "pass"})
	bug251Spec(t, root, "z", "tc-bbbb0001")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-bbbb0001", Framework: "bats", Result: "pass"})

	// "" is the value the CLI passes with no --framework (BUG-082), matching the summary.
	sv, err := FolderSubfolders(root, subScope(root, "a"), "", false)
	require.NoError(t, err)
	require.Len(t, sv.Entries, 1)
	x := sv.Entries[0]
	require.Equal(t, "x", x.Folder)

	summary, err := PipelineFolderSummary(root, "")
	require.NoError(t, err)
	var z FolderSummaryEntry
	for _, e := range summary {
		if e.Folder == "z" {
			z = e
		}
	}
	assert.Equal(t, 1, x.Automated, "the script-framework result must be counted with no filter (PEER-001)")
	assert.Equal(t, 1, x.Executed)
	assert.Equal(t, 1, x.Passing)
	assert.Equal(t, z.Created, x.Created, "subfolder row must match the project summary's row")
	assert.Equal(t, z.Automated, x.Automated)
	assert.Equal(t, z.Executed, x.Executed)
	assert.Equal(t, z.Passing, x.Passing)
}

// TestFolderSubfolders_AliasKeepsSubfolders pins CODEX-001 for an in-tree directory
// symlink: a folder reached through an alias keeps its subfolders.
func TestFolderSubfolders_AliasKeepsSubfolders(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251Spec(t, root, "real/x", "tc-aaaa0002")
	realDir := filepath.Join(root, "gtms/test/cases", "real")
	aliasDir := filepath.Join(root, "gtms/test/cases", "alias")
	if err := os.Symlink(realDir, aliasDir); err != nil {
		t.Skipf("cannot create a directory symlink on this host: %v", err)
	}

	sv, err := FolderSubfolders(root, subScope(root, "alias"), "", false)
	require.NoError(t, err)
	require.Len(t, sv.Entries, 1, "the subfolder reached through the alias must be kept (CODEX-001)")
	assert.Equal(t, "x", sv.Entries[0].Folder)
}

// TestFolderSubfolders_CaseVariantKeepsSubfolders pins CODEX-001 for a case-varied folder
// input on a case-insensitive host; it skips on a case-sensitive one.
func TestFolderSubfolders_CaseVariantKeepsSubfolders(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	bug251Spec(t, root, "feature/sub", "tc-aaaa0003")
	// Detect case-insensitivity: can the lowercase dir be stat'd under an uppercase name?
	if _, err := os.Stat(filepath.Join(root, "gtms/test/cases", "FEATURE")); err != nil {
		t.Skip("case-sensitive filesystem: a case-varied folder names a different directory")
	}

	sv, err := FolderSubfolders(root, subScope(root, "Feature"), "", false)
	require.NoError(t, err)
	require.Len(t, sv.Entries, 1, "a case-varied folder must keep its subfolders on a case-insensitive host (CODEX-001)")
	assert.Equal(t, "sub", sv.Entries[0].Folder)
}

func TestCombineDiagnostics_Dedups(t *testing.T) {
	a := IdentityDiagnostics{ambiguous: []ambiguousDiag{{id: "tc-1", owners: []string{"p/x.md", "p/y.md"}}}}
	a.addPathIssue("p/z.md", "z is unprovable")
	b := IdentityDiagnostics{ambiguous: []ambiguousDiag{
		{id: "tc-1", owners: []string{"p/x.md", "p/y.md"}}, // dup of a's
		{id: "tc-2", owners: []string{"q/a.md", "q/b.md"}}, // new
	}}
	b.addPathIssue("p/z.md", "z is unprovable") // dup of a's
	b.addPathIssue("q/c.md", "c is unprovable") // new

	out := CombineDiagnostics(a, b)
	assert.Len(t, out.ambiguous, 2, "tc-1 deduped by id, tc-2 added")
	assert.Len(t, out.pathIssues, 2, "p/z deduped by path, q/c added")
	assert.True(t, out.Affected())

	// Combining a superset with its subset yields the superset's count, once.
	same := CombineDiagnostics(b, a)
	assert.Len(t, same.ambiguous, 2)
	assert.Len(t, same.pathIssues, 2)

	assert.False(t, CombineDiagnostics(IdentityDiagnostics{}, IdentityDiagnostics{}).Affected(),
		"two clean sets combine to a clean set")
}

func TestFormatSubfolderCount(t *testing.T) {
	assert.Equal(t, "5 test cases in 2 subfolders: x, y", FormatSubfolderCount(5, []string{"x", "y"}))
	assert.Equal(t, "1 test case in 1 subfolder: p", FormatSubfolderCount(1, []string{"p"}))
	assert.Equal(t, "7 test cases in 7 subfolders: alpha, bravo, charlie, delta, echo, and 2 more",
		FormatSubfolderCount(7, []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf"}))
	assert.Equal(t, "5 test cases in 5 subfolders: a, b, c, d, e",
		FormatSubfolderCount(5, []string{"a", "b", "c", "d", "e"}))
}
