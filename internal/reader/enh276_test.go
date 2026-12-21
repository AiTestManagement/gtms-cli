package reader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-276: gtms compare --no-run-a / --no-run-b read the results recorded with no run
// name (run == ""), exactly as a named side reads a run. These cover the reader core:
// the unnamed side's run is "" (rendered "(no run)" / null by the CLI), the refusals
// take the no-run wording, and both unnamed sides with the same framework are the same
// set.

func TestENH276_CompareUnnamedSideAgainstNamedRun(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "checkout", "tc-11111111", "case")
	// A manual result with no run name, and one under n1.
	compareSeedExec(t, root, "task-u1", "tc-11111111", "manual", "pass", "")
	compareSeedExec(t, root, "task-n1", "tc-11111111", "manual", "fail", "n1")

	comp, err := BuildComparison(root, CompareOptions{NoRunA: true, RunB: "n1"})
	require.NoError(t, err)
	assert.Equal(t, "", comp.A.Run, "the unnamed side's run is empty (rendered (no run)/null)")
	assert.Equal(t, "n1", comp.B.Run)
	assert.Equal(t, "manual", comp.A.Framework)
	assert.Equal(t, "manual", comp.B.Framework)
	require.Len(t, comp.Pairs, 1)
	assert.Equal(t, "pass", comp.Pairs[0].ResultA, "side A is the unnamed pass")
	assert.Equal(t, "fail", comp.Pairs[0].ResultB, "side B is the n1 fail")
	assert.Equal(t, CompareDiffer, comp.Pairs[0].Compare)
}

func TestENH276_CompareNoRunSideWithNoRecord(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "checkout", "tc-11111111", "case")
	// Only a named-run record exists; the no-run side has nothing.
	compareSeedExec(t, root, "task-n1", "tc-11111111", "manual", "pass", "n1")

	_, err := BuildComparison(root, CompareOptions{NoRunA: true, RunB: "n1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no result is recorded with no run name.")
	assert.NotContains(t, err.Error(), "under run")
}

func TestENH276_CompareBothUnnamedSameFrameworkIsSameSet(t *testing.T) {
	root := t.TempDir()
	compareSeedSpec(t, root, "checkout", "tc-11111111", "case")
	compareSeedExec(t, root, "task-u1", "tc-11111111", "manual", "pass", "")

	_, err := BuildComparison(root, CompareOptions{NoRunA: true, NoRunB: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(),
		`both sides are the results with no run name and the same framework (framework "manual"); there is nothing to compare.`)
}

// noResultForSide takes the no-run wording for an unnamed side and names the run for a
// named side (ENH-276 Decision 14).
func TestENH276_NoResultForSideWording(t *testing.T) {
	assert.Equal(t, "no result is recorded with no run name.", noResultForSide("", true).Error())
	assert.Equal(t, `no result is recorded under run "n1".`, noResultForSide("n1", false).Error())
}
