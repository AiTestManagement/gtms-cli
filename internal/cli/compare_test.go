package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// ENH-256: CLI-level rendering and flag-surface guards for gtms compare.

func TestENH256_CompareFlagSurface(t *testing.T) {
	cmd := newCompareCmd()
	for _, f := range []string{"framework-a", "framework-b", "all", "json"} {
		assert.NotNil(t, cmd.Flags().Lookup(f), "expected --%s flag", f)
	}
	// No date flags, no -r (AC17).
	assert.Nil(t, cmd.Flags().Lookup("until"))
	assert.Nil(t, cmd.Flags().Lookup("since"))
	assert.Nil(t, cmd.Flags().Lookup("recursive"))
	assert.Nil(t, cmd.Flags().ShorthandLookup("r"))
}

func TestENH256_CompareHelpStatesFacts(t *testing.T) {
	cmd := newCompareCmd()
	long := cmd.Long
	for _, fact := range []string{
		"gtms/execution", "status --run", "fresh clone", "reset",
		"same", "differ", "only in A", "only in B", "--all", "in neither",
	} {
		assert.Contains(t, long, fact, "help must state %q", fact)
	}
	// No record IDs (ENH-214).
	assert.NotContains(t, long, "ENH-")
	assert.NotContains(t, long, "Decision")
}

func TestENH256_RenderHumanNotSetAndCounts(t *testing.T) {
	comp := &reader.Comparison{
		A:      reader.CompareSide{Run: "n1", Framework: "actual"},
		B:      reader.CompareSide{Run: "n2", Framework: "actual"},
		Counts: reader.CompareCounts{Compared: 3, Same: 1, Differ: 1, OnlyInA: 1, OnlyInB: 0, InNeither: 2},
		Pairs: []reader.ComparePair{
			{TestCaseID: "tc-22222222", Slug: "reset", ResultA: "pass", ResultB: "fail", Compare: reader.CompareDiffer},
			{TestCaseID: "tc-33333333", Slug: "export", ResultA: "fail", ResultB: "", Compare: reader.CompareOnlyInA},
		},
	}
	var buf bytes.Buffer
	renderCompare(&buf, "", comp)
	out := buf.String()
	assert.Contains(t, out, "A: actual, run n1     B: actual, run n2")
	assert.Contains(t, out, "3 compared   1 same   1 differ   1 only in A   0 only in B")
	assert.NotContains(t, out, "in neither", "in neither must not show without --all")
	assert.Contains(t, out, "—", "a side with no result shows the not-set em-dash")
	assert.Contains(t, out, "only in A")

	comp.All = true
	buf.Reset()
	renderCompare(&buf, "", comp)
	assert.Contains(t, buf.String(), "2 in neither", "in neither count shows with --all")
}

func TestENH256_JSONNullAndInNeitherGating(t *testing.T) {
	comp := &reader.Comparison{
		A:      reader.CompareSide{Run: "n1", Framework: "actual"},
		B:      reader.CompareSide{Run: "n2", Framework: "actual"},
		Counts: reader.CompareCounts{Compared: 2, Same: 0, Differ: 1, OnlyInA: 1, OnlyInB: 0, InNeither: 3},
		Pairs: []reader.ComparePair{
			{TestCaseID: "tc-33333333", Title: "Export report", ResultA: "fail", ResultB: "", Compare: reader.CompareOnlyInA},
		},
	}
	var buf bytes.Buffer
	_, wjErr := writeCompareJSON(&buf, "", comp); require.NoError(t, wjErr)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &m))
	counts := m["counts"].(map[string]interface{})
	_, hasInNeither := counts["in_neither"]
	assert.False(t, hasInNeither, "in_neither absent without --all")
	pairs := m["pairs"].([]interface{})
	item := pairs[0].(map[string]interface{})
	assert.Equal(t, nil, item["result_b"], "a missing side is JSON null")
	assert.Contains(t, buf.String(), `"result_b": null`)
	assert.Equal(t, "Export report", item["title"])

	comp.All = true
	buf.Reset()
	_, wjErr = writeCompareJSON(&buf, "", comp)
	require.NoError(t, wjErr)
	require.NoError(t, json.Unmarshal(buf.Bytes(), &m))
	counts = m["counts"].(map[string]interface{})
	assert.Equal(t, float64(3), counts["in_neither"], "in_neither present with --all")

	// No evidence/meaning leakage.
	for _, bad := range []string{"adapter", "summary", "triage", "artefact", "2026-"} {
		assert.False(t, strings.Contains(buf.String(), bad), "JSON must not contain %q", bad)
	}
}
