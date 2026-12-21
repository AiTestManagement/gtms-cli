package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-279: gtms compare carries, for each side of a pair that has a result, the
// kind of run, the recording adapter and the recorded name, worked out with the
// one shared rule (classifyRun) from the committed execution record only. These
// tests pair with and without a name on each side, across all four kinds and the
// unknown kind, and check the AC8b read baseline (two loads, no kept copy read in
// the reader).

// enh279SeedExec writes a committed execution record for (tc, framework) under run
// with a chosen adapter and, when non-empty, a top-level executed_by. taskID must
// be unique per record.
func enh279SeedExec(t *testing.T, root, taskID, tc, framework, adapter, outcome, run, executedBy string) {
	t.Helper()
	body := "schema_version: \"0.1\"\n" +
		"task_id: " + taskID + "\n" +
		"framework: " + framework + "\n" +
		"adapter: " + adapter + "\n" +
		"run: \"" + run + "\"\n"
	if executedBy != "" {
		body += "executed_by: \"" + executedBy + "\"\n"
	}
	body += "started_at: \"2026-12-01T10:00:00Z\"\n" +
		"completed_at: \"2026-12-01T10:00:00Z\"\n" +
		"results:\n" +
		"  - tc_id: " + tc + "\n" +
		"    outcome: " + outcome + "\n" +
		"    message: seed\n" +
		"    adapter: " + adapter + "\n"
	dir := filepath.Join(root, "gtms", "execution")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, taskID+"--"+tc+".results.yaml"), []byte(body), 0o644))
}

// findPair returns the pair with the given test case ID.
func findPair(t *testing.T, comp *Comparison, tc string) ComparePair {
	t.Helper()
	for _, p := range comp.Pairs {
		if p.TestCaseID == tc {
			return p
		}
	}
	t.Fatalf("pair %s not found", tc)
	return ComparePair{}
}

// The prime-path kinds under framework manual: agent (named), person (named) and an
// unknown kind (an adapter outside the four, under manual) shown as "manual" with no
// name -- even when a name is on the record (Decision 3/5).
func TestENH279_PrimePathSidesKindAndName(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []string{"tc-11111111", "tc-55555555", "tc-99999999"} {
		compareSeedSpec(t, root, "checkout", tc, "case")
	}
	// n1: the kind under test.
	enh279SeedExec(t, root, "task-a1", "tc-11111111", "manual", "agent-execute", "fail", "n1", "claude-opus-5-5")
	enh279SeedExec(t, root, "task-a5", "tc-55555555", "manual", "manual-execute", "pass", "n1", "Sam Tester")
	enh279SeedExec(t, root, "task-a9", "tc-99999999", "manual", "own", "pass", "n1", "Should Be Cleared")
	// n2: the other side.
	enh279SeedExec(t, root, "task-b1", "tc-11111111", "manual", "manual-execute", "pass", "n2", "Sam Tester")
	enh279SeedExec(t, root, "task-b5", "tc-55555555", "manual", "manual-execute", "pass", "n2", "Sam Tester")
	enh279SeedExec(t, root, "task-b9", "tc-99999999", "manual", "manual-execute", "fail", "n2", "Sam Tester")

	comp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", FrameworkA: "manual", FrameworkB: "manual", All: true})
	require.NoError(t, err)

	// Agent side A, person side B, each named -- and classifyRun is the source.
	p1 := findPair(t, comp, "tc-11111111")
	wantKindA, wantLabelA := classifyRun("agent-execute", "manual")
	assert.Equal(t, wantKindA, p1.RunKindA)
	assert.Equal(t, wantLabelA, p1.RunLabelA)
	assert.Equal(t, "agent", p1.RunKindA)
	assert.Equal(t, "agent", p1.RunLabelA)
	assert.Equal(t, "agent-execute", p1.LastRunAdapterA)
	assert.Equal(t, "claude-opus-5-5", p1.ExecutedByA)
	assert.Equal(t, "person", p1.RunKindB)
	assert.Equal(t, "manual", p1.RunLabelB)
	assert.Equal(t, "manual-execute", p1.LastRunAdapterB)
	assert.Equal(t, "Sam Tester", p1.ExecutedByB)

	// Same result, both a person.
	p5 := findPair(t, comp, "tc-55555555")
	assert.Equal(t, CompareSame, p5.Compare)
	assert.Equal(t, "person", p5.RunKindA)
	assert.Equal(t, "manual", p5.RunLabelA)
	assert.Equal(t, "Sam Tester", p5.ExecutedByA)

	// Unknown kind: "manual" label, adapter kept, no run_kind and no name -- the
	// name on the record is cleared (Decision 3/5).
	p9 := findPair(t, comp, "tc-99999999")
	assert.Equal(t, "", p9.RunKindA, "unknown kind has no run_kind")
	assert.Equal(t, "manual", p9.RunLabelA)
	assert.Equal(t, "own", p9.LastRunAdapterA)
	assert.Equal(t, "", p9.ExecutedByA, "unknown kind carries no name")
}

// The script kinds under a stored framework: a script adapter shows the framework's
// name and its recorded name; an imported result shows "<fw>, imported" and no name.
func TestENH279_ScriptSidesFrameworkAndImported(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []string{"tc-22222222", "tc-33333333"} {
		compareSeedSpec(t, root, "checkout", tc, "case")
		seedLegacyRecord(t, root, legacyRecord{TC: tc, Framework: "shell"})
	}
	enh279SeedExec(t, root, "task-a2", "tc-22222222", "shell", "act", "pass", "n1", "ci runner 4")
	enh279SeedExec(t, root, "task-a3", "tc-33333333", "shell", "import-junit", "pass", "n1", "")
	enh279SeedExec(t, root, "task-b2", "tc-22222222", "shell", "act", "fail", "n2", "ci runner 9")
	enh279SeedExec(t, root, "task-b3", "tc-33333333", "shell", "import-junit", "fail", "n2", "")

	comp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", FrameworkA: "shell", FrameworkB: "shell"})
	require.NoError(t, err)

	p2 := findPair(t, comp, "tc-22222222")
	assert.Equal(t, "script", p2.RunKindA)
	assert.Equal(t, "shell", p2.RunLabelA)
	assert.Equal(t, "act", p2.LastRunAdapterA)
	assert.Equal(t, "ci runner 4", p2.ExecutedByA)
	assert.Equal(t, "ci runner 9", p2.ExecutedByB)

	p3 := findPair(t, comp, "tc-33333333")
	assert.Equal(t, "import", p3.RunKindA)
	assert.Equal(t, "shell, imported", p3.RunLabelA)
	assert.Equal(t, "import-junit", p3.LastRunAdapterA)
	assert.Equal(t, "", p3.ExecutedByA, "an imported result records no name")
	assert.Equal(t, "import", p3.RunKindB)
	assert.Equal(t, "shell, imported", p3.RunLabelB)
}

// AC8b read baseline: BuildComparison makes exactly two record loads (one per side)
// and no more, and the reader reads no kept copy -- the kinds and names are derived
// from the two loads, so they come through although no *.manual-result.yaml copy
// exists on disk at all (Decision 14).
func TestENH279_ReadBaselineTwoLoadsNoKeptCopy(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "checkout", "tc-11111111", "case")
	enh279SeedExec(t, root, "task-a1", "tc-11111111", "manual", "agent-execute", "fail", "n1", "claude-opus-5-5")
	enh279SeedExec(t, root, "task-b1", "tc-11111111", "manual", "manual-execute", "pass", "n2", "Sam Tester")

	var loads int
	orig := compareLoadRun
	compareLoadRun = func(projectRoot, runName string) (*RunRead, error) {
		loads++
		return orig(projectRoot, runName)
	}
	defer func() { compareLoadRun = orig }()

	comp, err := BuildComparison(root, CompareOptions{RunA: "n1", RunB: "n2", FrameworkA: "manual", FrameworkB: "manual"})
	require.NoError(t, err)
	assert.Equal(t, 2, loads, "exactly two record loads, one per side")

	// No kept copy was seeded; the kind and name still come through, proving the
	// reader does not read the copy for them.
	entries, derr := os.ReadDir(filepath.Join(root, "gtms", "execution"))
	require.NoError(t, derr)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".manual-result.yaml", "no kept copy exists in this fixture")
	}
	p := findPair(t, comp, "tc-11111111")
	assert.Equal(t, "agent", p.RunKindA)
	assert.Equal(t, "claude-opus-5-5", p.ExecutedByA)
	assert.Equal(t, "person", p.RunKindB)
	assert.Equal(t, "Sam Tester", p.ExecutedByB)
}
