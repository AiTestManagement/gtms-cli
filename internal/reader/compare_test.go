package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-256 Go unit tests for gtms compare: the pairing matrix, framework
// determination, the comparable-results filter, and the run / target refusals.

// --- fixtures -------------------------------------------------------------

func compareSeedSpec(t *testing.T, root, folder, tc, title string) {
	t.Helper()
	dir := filepath.Join(root, "gtms", "test", "cases", filepath.FromSlash(folder))
	require.NoError(t, os.MkdirAll(dir, 0o755))
	body := "---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\n" +
		"test_case_id: " + tc + "\ntitle: \"" + title + "\"\n---\n\n## Test Objective\n" + title + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, tc+"-case.md"), []byte(body), 0o644))
}

// compareSeedExec writes a committed execution record for (tc, framework) under run,
// carrying one result row with the given outcome. taskID must be unique per record.
func compareSeedExec(t *testing.T, root, taskID, tc, framework, outcome, run string) {
	t.Helper()
	body := "schema_version: \"0.1\"\n" +
		"task_id: " + taskID + "\n" +
		"framework: " + framework + "\n" +
		"adapter: " + framework + "-runner\n" +
		"run: \"" + run + "\"\n" +
		"started_at: \"2026-12-01T10:00:00Z\"\n" +
		"completed_at: \"2026-12-01T10:00:00Z\"\n" +
		"results:\n" +
		"  - tc_id: " + tc + "\n" +
		"    outcome: " + outcome + "\n" +
		"    message: seed\n" +
		"    adapter: " + framework + "-runner\n"
	dir := filepath.Join(root, "gtms", "execution")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, taskID+"--"+tc+".results.yaml"), []byte(body), 0o644))
}

// compareWriteRaw writes a raw spec file verbatim (used for a malformed/undecodable
// spec, where the frontmatter cannot be parsed).
func compareWriteRaw(t *testing.T, root, relPath, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(abs), 0o755))
	require.NoError(t, os.WriteFile(abs, []byte(content), 0o644))
}

// --- classifyPair matrix (pure) ------------------------------------------

func TestENH256_ClassifyPairMatrix(t *testing.T) {
	values := []string{"pass", "fail", "skipped", "error"}
	for _, a := range values {
		for _, b := range values {
			got := classifyPair(a, true, b, true)
			if a == b {
				assert.Equal(t, CompareSame, got, "equal values %q/%q must be same", a, b)
			} else {
				assert.Equal(t, CompareDiffer, got, "different values %q/%q must be differ", a, b)
			}
		}
	}
	assert.Equal(t, CompareOnlyInA, classifyPair("pass", true, "", false))
	assert.Equal(t, CompareOnlyInB, classifyPair("", false, "fail", true))
	assert.Equal(t, CompareInNeither, classifyPair("", false, "", false))
}

// --- two runs, one framework (AC1, AC5, AC16) ----------------------------

func TestENH256_TwoRunsOneFramework(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []string{"tc-11111111", "tc-22222222", "tc-33333333", "tc-55555555", "tc-66666666"} {
		compareSeedSpec(t, root, "nightly", tc, tc)
		seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "actual"})
	}
	// n1
	compareSeedExec(t, root, "task-a1", "tc-11111111", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-a2", "tc-22222222", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-a3", "tc-33333333", "actual", "fail", "n1")
	compareSeedExec(t, root, "task-a5", "tc-55555555", "actual", "pass", "n1")
	// n2
	compareSeedExec(t, root, "task-b1", "tc-11111111", "actual", "pass", "n2")
	compareSeedExec(t, root, "task-b2", "tc-22222222", "actual", "fail", "n2")
	compareSeedExec(t, root, "task-b3", "tc-33333333", "actual", "pass", "n2")
	compareSeedExec(t, root, "task-b6", "tc-66666666", "actual", "pass", "n2")

	comp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2"})
	require.NoError(t, err)
	assert.Equal(t, "actual", comp.A.Framework)
	assert.Equal(t, "actual", comp.B.Framework)
	assert.Equal(t, CompareCounts{Compared: 5, Same: 1, Differ: 2, OnlyInA: 1, OnlyInB: 1}, comp.Counts)
	// Default: only the non-same rows, ID order.
	require.Len(t, comp.Pairs, 4)
	assert.Equal(t, "tc-22222222", comp.Pairs[0].TestCaseID)
	assert.Equal(t, CompareDiffer, comp.Pairs[0].Compare)
	assert.Equal(t, "tc-55555555", comp.Pairs[2].TestCaseID)
	assert.Equal(t, CompareOnlyInA, comp.Pairs[2].Compare)
	assert.Equal(t, "", comp.Pairs[2].ResultB)
	assert.Equal(t, "tc-66666666", comp.Pairs[3].TestCaseID)
	assert.Equal(t, CompareOnlyInB, comp.Pairs[3].Compare)

	// Swap symmetry (AC1 note): sides swap, counts mirror.
	swapped, err := BuildComparison(root, CompareOptions{RunA: "n2", RunB: "n1"})
	require.NoError(t, err)
	assert.Equal(t, CompareCounts{Compared: 5, Same: 1, Differ: 2, OnlyInA: 1, OnlyInB: 1}, swapped.Counts)
}

// --- --all shows same and in neither (AC11, AC14) ------------------------

func TestENH256_AllShowsSameAndInNeither(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []string{"tc-11111111", "tc-22222222", "tc-33333333", "tc-44444444"} {
		compareSeedSpec(t, root, "nightly", tc, tc)
		seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "actual"})
	}
	compareSeedExec(t, root, "task-a1", "tc-11111111", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-a2", "tc-22222222", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-a3", "tc-33333333", "actual", "fail", "n1")
	compareSeedExec(t, root, "task-b1", "tc-11111111", "actual", "pass", "n2")
	compareSeedExec(t, root, "task-b2", "tc-22222222", "actual", "fail", "n2")

	base, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2"})
	require.NoError(t, err)
	assert.Equal(t, 1, base.Counts.OnlyInA)
	assert.Len(t, base.Pairs, 2) // differ + only in A; tc-44444444 (in neither) excluded

	all, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", All: true})
	require.NoError(t, err)
	// Same five counts, plus in neither.
	assert.Equal(t, base.Counts.Compared, all.Counts.Compared)
	assert.Equal(t, base.Counts.Same, all.Counts.Same)
	assert.Equal(t, 1, all.Counts.InNeither)
	require.Len(t, all.Pairs, 4) // every in-scope TC
	assert.Equal(t, "tc-11111111", all.Pairs[0].TestCaseID)
	assert.Equal(t, CompareSame, all.Pairs[0].Compare)
	assert.Equal(t, "tc-44444444", all.Pairs[3].TestCaseID)
	assert.Equal(t, CompareInNeither, all.Pairs[3].Compare)
}

// --- framework worked out / refused (AC3, AC3a) --------------------------

func TestENH256_FrameworkWorkedOutAndRefused(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	compareSeedSpec(t, root, "nightly", "tc-22222222", "two")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "actual"})

	// run one: actual only. run mix: actual + bats (ambiguous).
	compareSeedExec(t, root, "task-o1", "tc-11111111", "actual", "pass", "one")
	compareSeedExec(t, root, "task-o2", "tc-22222222", "actual", "pass", "one")
	compareSeedExec(t, root, "task-m1", "tc-11111111", "actual", "pass", "mix")
	compareSeedExec(t, root, "task-m2", "tc-11111111", "bats", "pass", "mix")

	// one worked out as actual against mix (framework-b given).
	comp, err := BuildComparison(root, CompareOptions{RunA: "one", RunB: "mix", FrameworkB: "actual"})
	require.NoError(t, err)
	assert.Equal(t, "actual", comp.A.Framework)

	// mix ambiguous on side A: refused, names side A and lists frameworks.
	_, err = BuildComparison(root, CompareOptions{RunA: "mix", RunB: "one"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "side A")
	assert.Contains(t, err.Error(), "actual")
	assert.Contains(t, err.Error(), "bats")

	// mix ambiguous on side B too.
	_, err = BuildComparison(root, CompareOptions{RunA: "one", RunB: "mix"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "side B")

	// Invalid framework name (AC3a).
	_, err = BuildComparison(root, CompareOptions{RunA: "one", RunB: "mix", FrameworkA: "Bad FW", FrameworkB: "actual"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Bad FW")

	// Valid framework the run has no comparable result under (AC3a).
	_, err = BuildComparison(root, CompareOptions{RunA: "one", RunB: "mix", FrameworkA: "bats", FrameworkB: "actual"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "side A")
	assert.Contains(t, err.Error(), "bats")
}

// --- unwired framework and deleted TC excluded (AC12) + zero-results -----

func TestENH256_UnwiredFrameworkExcluded(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	compareSeedSpec(t, root, "nightly", "tc-22222222", "two")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "actual"})

	// run old: actual (tc-22222222) + legacy (tc-11111111), but tc-11111111 is NOT
	// wired to legacy -> legacy is not a comparable framework.
	compareSeedExec(t, root, "task-o2", "tc-22222222", "actual", "pass", "old")
	compareSeedExec(t, root, "task-ol", "tc-11111111", "legacy", "pass", "old")
	compareSeedExec(t, root, "task-n2", "tc-22222222", "actual", "fail", "one")
	compareSeedExec(t, root, "task-n1", "tc-11111111", "actual", "pass", "one")

	comp, err := BuildComparison(root, CompareOptions{RunA: "old", RunB: "one"})
	require.NoError(t, err)
	assert.Equal(t, "actual", comp.A.Framework, "legacy must not make the run ambiguous")

	// run gone: only legacy (unwired) -> no comparable results -> refused.
	compareSeedExec(t, root, "task-g1", "tc-11111111", "legacy", "pass", "gone")
	_, err = BuildComparison(root, CompareOptions{RunA: "gone", RunB: "one"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no results that can be compared")
}

// --- same set refused / same run two frameworks accepted (AC4) -----------

func TestENH256_SameSetRefused(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats"})
	compareSeedExec(t, root, "task-n1", "tc-11111111", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-pa", "tc-11111111", "actual", "pass", "pr")
	compareSeedExec(t, root, "task-pf", "tc-11111111", "bats", "fail", "pr")

	_, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing to compare")

	// Same run, two different frameworks: accepted.
	comp, err := BuildComparison(root, CompareOptions{RunA: "pr", RunB: "pr", FrameworkA: "actual", FrameworkB: "bats"})
	require.NoError(t, err)
	require.Len(t, comp.Pairs, 1)
	assert.Equal(t, CompareDiffer, comp.Pairs[0].Compare)
}

// --- run name refusals (AC6) ---------------------------------------------

func TestENH256_RunNameRefusals(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	compareSeedExec(t, root, "task-n1", "tc-11111111", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-n2", "tc-11111111", "actual", "fail", "n2")

	_, err := BuildComparison(root, CompareOptions{RunA: "Bad Name", RunB: "n2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Bad Name")

	_, err = BuildComparison(root, CompareOptions{RunA: "nigth-1", RunB: "n2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nigth-1")

	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "nigth-1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nigth-1")
}

// --- target limits and refusals (AC13) -----------------------------------

func TestENH256_TargetScope(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "auth", "tc-11111111", "login")
	compareSeedSpec(t, root, "auth", "tc-22222222", "reset")
	compareSeedSpec(t, root, "auth/admin", "tc-33333333", "admin")
	compareSeedSpec(t, root, "reports", "tc-44444444", "export")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "test", "cases", "empty"), 0o755))
	for _, tc := range []string{"tc-11111111", "tc-22222222", "tc-33333333", "tc-44444444"} {
		seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "actual"})
		compareSeedExec(t, root, "task-a-"+tc[3:], tc, "actual", "pass", "n1")
	}
	compareSeedExec(t, root, "task-b-1", "tc-11111111", "actual", "fail", "n2")
	compareSeedExec(t, root, "task-b-2", "tc-22222222", "actual", "pass", "n2")
	compareSeedExec(t, root, "task-b-3", "tc-33333333", "actual", "fail", "n2")
	compareSeedExec(t, root, "task-b-4", "tc-44444444", "actual", "fail", "n2")

	whole, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2"})
	require.NoError(t, err)
	assert.Equal(t, 4, whole.Counts.Compared)

	// auth: includes auth/admin, excludes reports.
	authCmp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "auth"})
	require.NoError(t, err)
	assert.Equal(t, 3, authCmp.Counts.Compared)

	admin, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "auth/admin"})
	require.NoError(t, err)
	assert.Equal(t, 1, admin.Counts.Compared)

	tcScope, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "tc-22222222"})
	require.NoError(t, err)
	assert.Equal(t, 1, tcScope.Counts.Compared)
	assert.Equal(t, 1, tcScope.Counts.Same)

	empty, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "empty"})
	require.NoError(t, err)
	assert.Equal(t, 0, empty.Counts.Compared)

	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "nosuch"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nosuch")

	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "tc-99999999"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tc-99999999")
}

// --- qualified target + identity (REV cycle-1: CODEX-001, CLAUDE-001) -----

func TestENH256_QualifiedTargetAndIdentity(t *testing.T) {
	root := t.TempDir()
	// Target spec, unique, under auth/.
	compareSeedSpec(t, root, "auth", "tc-11111111", "login")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	compareSeedExec(t, root, "task-a1", "tc-11111111", "actual", "pass", "n1")
	compareSeedExec(t, root, "task-b1", "tc-11111111", "actual", "fail", "n2")
	// An identity problem OUTSIDE the target: tc-22222222 duplicated across folders.
	compareSeedSpec(t, root, "auth", "tc-22222222", "dup here")
	compareSeedSpec(t, root, "reports", "tc-22222222", "dup there")

	// A correct folder-qualified target compares that one test case.
	ok, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "auth/tc-11111111"})
	require.NoError(t, err)
	assert.Equal(t, 1, ok.Counts.Compared)
	require.Len(t, ok.Pairs, 1)
	assert.Equal(t, "tc-11111111", ok.Pairs[0].TestCaseID)
	assert.Equal(t, CompareDiffer, ok.Pairs[0].Compare)

	// A wrong-folder qualified target is refused, not silently compared (CODEX-001).
	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "reports/tc-11111111"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	assert.Contains(t, err.Error(), "reports/tc-11111111")

	// A qualifier naming a folder that does not exist is refused.
	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "nosuch/tc-11111111"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")

	// A duplicated target ID gives the ambiguity message, not a flat "not found"
	// (CLAUDE-001).
	_, err = BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "tc-22222222"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ambiguous")

	// A broken/duplicated spec OUTSIDE the target must not refuse a single-TC
	// compare: tc-11111111 still compares although tc-22222222 is ambiguous
	// project-wide (CLAUDE-001 diags reset).
	stillOK, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", Target: "tc-11111111"})
	require.NoError(t, err)
	assert.Equal(t, 1, stillOK.Counts.Compared)
}

// --- target identity preempts framework inference (REV-339 CODEX-001) -----

// When the targeted test case is the ONLY one with results and its identity is
// ambiguous or undecodable, it is excluded from the whole-project proven-owner set,
// so framework determination would otherwise refuse with "no results that can be
// compared" before the identity error surfaces. The target must resolve first, so
// the identity error is reported as `gtms status --run <tc-id>` reports it -- for
// both an inferred framework and explicit --framework-a/-b.
func TestENH256_TargetIdentityPreemptsFrameworkInference(t *testing.T) {
	// Ambiguous target, the only test case with results.
	amb := t.TempDir()
	compareSeedSpec(t, amb, "auth", "tc-22222222", "dup here")
	compareSeedSpec(t, amb, "reports", "tc-22222222", "dup there")
	seedLegacyRecord(t, amb, legacyRecord{TC: "tc-22222222", Framework: "actual"})
	compareSeedExec(t, amb, "task-a2", "tc-22222222", "actual", "pass", "n1")
	compareSeedExec(t, amb, "task-b2", "tc-22222222", "actual", "fail", "n2")

	for _, opts := range []CompareOptions{
		{RunA: "n1", RunB: "n2", Target: "tc-22222222"},
		{RunA: "n1", RunB: "n2", Target: "tc-22222222", FrameworkA: "actual", FrameworkB: "actual"},
	} {
		_, err := BuildComparison(amb, opts)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ambiguous", "the ambiguity error must surface")
		assert.NotContains(t, err.Error(), "no results that can be compared",
			"the identity error must preempt the framework-inference error")
	}

	// Undecodable target, the only test case with results.
	bad := t.TempDir()
	compareWriteRaw(t, bad, "gtms/test/cases/nightly/tc-33333333-malformed.md",
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: [unclosed\n---\nbody\n")
	seedLegacyRecord(t, bad, legacyRecord{TC: "tc-33333333", Framework: "actual"})
	compareSeedExec(t, bad, "task-a3", "tc-33333333", "actual", "pass", "n1")
	compareSeedExec(t, bad, "task-b3", "tc-33333333", "actual", "fail", "n2")

	for _, opts := range []CompareOptions{
		{RunA: "n1", RunB: "n2", Target: "tc-33333333"},
		{RunA: "n1", RunB: "n2", Target: "tc-33333333", FrameworkA: "actual", FrameworkB: "actual"},
	} {
		_, err := BuildComparison(bad, opts)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "no results that can be compared",
			"the identity error must preempt the framework-inference error")
		assert.Contains(t, err.Error(), "tc-33333333", "the identity error names the target")
	}
}

// --- framework error precedes a folder/whole-project target (REV-340 CODEX-001) ---

// A missing folder, or an invalid explicit framework, must not hide the framework
// errors that Owner Decision 2 works out from the whole project BEFORE the target.
// Only a test-case-ID target is the narrow REV-339 exception.
func TestENH256_FrameworkErrorPrecedesFolderTarget(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "bats"})
	// Run mix spans two frameworks (ambiguous on a side); run one is single-framework.
	compareSeedExec(t, root, "task-ma", "tc-11111111", "actual", "pass", "mix")
	compareSeedExec(t, root, "task-mf", "tc-11111111", "bats", "pass", "mix")
	compareSeedExec(t, root, "task-o1", "tc-11111111", "actual", "pass", "one")

	// Missing folder + multi-framework run on side A: the framework ambiguity wins,
	// not the missing-folder error.
	_, err := BuildComparison(root, CompareOptions{RunA: "mix", RunB: "one", Target: "nosuch"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "more than one framework")
	assert.NotContains(t, err.Error(), "does not exist")

	// Invalid explicit framework + missing folder: the framework-name error wins.
	_, err = BuildComparison(root, CompareOptions{RunA: "one", RunB: "one", Target: "nosuch", FrameworkA: "Bad FW", FrameworkB: "actual"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Bad FW")
	assert.NotContains(t, err.Error(), "does not exist")

	// A valid comparison still proceeds: run mix holds both frameworks, so comparing
	// its two frameworks under one run is accepted.
	ok, err := BuildComparison(root, CompareOptions{RunA: "mix", RunB: "mix", FrameworkA: "actual", FrameworkB: "bats"})
	require.NoError(t, err)
	assert.Equal(t, "actual", ok.A.Framework)
	assert.Equal(t, "bats", ok.B.Framework)
	assert.Equal(t, 1, ok.Counts.Compared)
}

// --- result values shown as status shows them (AC9) ----------------------

func TestENH256_SkipShownAsSkipped(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "nightly", "tc-11111111", "one")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "actual"})
	compareSeedExec(t, root, "task-a1", "tc-11111111", "actual", "skip", "n1")
	compareSeedExec(t, root, "task-b1", "tc-11111111", "actual", "error", "n2")

	comp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2"})
	require.NoError(t, err)
	require.Len(t, comp.Pairs, 1)
	assert.Equal(t, "skipped", comp.Pairs[0].ResultA)
	assert.Equal(t, "error", comp.Pairs[0].ResultB)
	assert.Equal(t, CompareDiffer, comp.Pairs[0].Compare)
}
