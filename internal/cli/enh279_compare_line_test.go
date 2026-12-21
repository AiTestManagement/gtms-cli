package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// ENH-279: the line under a pair, the per-side --json keys, and the removal of the
// "Executed by:" line from the compare evidence block.

// collapse makes every run of spaces one space and trims the ends, as the
// acceptance specs compare lines.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// isSideLine reports whether a line, with its leading spaces removed, starts with
// "A: " and contains " B: " -- the acceptance-spec definition of a side line.
func isSideLine(line string) bool {
	trimmed := strings.TrimLeft(line, " ")
	if trimmed == line { // no leading spaces: the header, not a side line
		return false
	}
	return strings.HasPrefix(trimmed, "A: ") && strings.Contains(trimmed, " B: ")
}

func sideLines(out string) []string {
	var got []string
	for _, l := range strings.Split(out, "\n") {
		if isSideLine(l) {
			got = append(got, l)
		}
	}
	return got
}

func TestENH279_SideLinePredicateAndFormat(t *testing.T) {
	// Each side line requires a four-space indent and the label[, name] form.
	differ := reader.ComparePair{
		TestCaseID: "tc-11111111", Slug: "case", ResultA: "fail", ResultB: "pass", Compare: reader.CompareDiffer,
		RunKindA: "agent", RunLabelA: "agent", LastRunAdapterA: "agent-execute", ExecutedByA: "claude-opus-5-5",
		RunKindB: "person", RunLabelB: "manual", LastRunAdapterB: "manual-execute", ExecutedByB: "Sam Tester",
	}
	assert.Equal(t, "A: agent, claude-opus-5-5 B: manual, Sam Tester", collapse(compareSideLine(differ, false)))
	assert.True(t, strings.HasPrefix(compareSideLine(differ, false), "    A: "), "four-space indent")

	// Unknown kind: label alone, no name.
	unknown := reader.ComparePair{
		TestCaseID: "tc-99999999", Slug: "case", ResultA: "pass", ResultB: "fail", Compare: reader.CompareDiffer,
		RunLabelA: "manual", LastRunAdapterA: "own", // no RunKindA, no ExecutedByA
		RunKindB: "person", RunLabelB: "manual", ExecutedByB: "Sam Tester",
	}
	assert.Equal(t, "A: manual B: manual, Sam Tester", collapse(compareSideLine(unknown, false)))

	// same: no line without --all, a line with --all.
	same := reader.ComparePair{
		TestCaseID: "tc-44444444", Compare: reader.CompareSame,
		RunKindA: "agent", RunLabelA: "agent", ExecutedByA: "claude-opus-5-5",
		RunKindB: "agent", RunLabelB: "agent", ExecutedByB: "claude-sonnet-5-5",
	}
	assert.Equal(t, "", compareSideLine(same, false), "same gets no line without --all")
	assert.Equal(t, "A: agent, claude-opus-5-5 B: agent, claude-sonnet-5-5", collapse(compareSideLine(same, true)))

	// only in A / in neither: never a line.
	onlyA := reader.ComparePair{Compare: reader.CompareOnlyInA, RunLabelA: "manual", ExecutedByA: "Sam Tester"}
	assert.Equal(t, "", compareSideLine(onlyA, true))
	neither := reader.ComparePair{Compare: reader.CompareInNeither}
	assert.Equal(t, "", compareSideLine(neither, true))
}

func TestENH279_RenderInterleavesAndPreservesTable(t *testing.T) {
	comp := &reader.Comparison{
		A:      reader.CompareSide{Run: "n1", Framework: "manual"},
		B:      reader.CompareSide{Run: "n2", Framework: "manual"},
		All:    true,
		Counts: reader.CompareCounts{Compared: 4, Same: 1, Differ: 1, OnlyInA: 1, OnlyInB: 0, InNeither: 1},
		Pairs: []reader.ComparePair{
			{TestCaseID: "tc-11111111", Slug: "case", ResultA: "fail", ResultB: "pass", Compare: reader.CompareDiffer,
				RunKindA: "agent", RunLabelA: "agent", LastRunAdapterA: "agent-execute", ExecutedByA: "claude-opus-5-5",
				RunKindB: "person", RunLabelB: "manual", LastRunAdapterB: "manual-execute", ExecutedByB: "Sam Tester"},
			{TestCaseID: "tc-44444444", Slug: "case", ResultA: "pass", ResultB: "pass", Compare: reader.CompareSame,
				RunKindA: "person", RunLabelA: "manual", ExecutedByA: "Sam Tester",
				RunKindB: "person", RunLabelB: "manual", ExecutedByB: "Sam Tester"},
			{TestCaseID: "tc-66666666", Slug: "case", ResultA: "pass", ResultB: "", Compare: reader.CompareOnlyInA,
				RunKindA: "person", RunLabelA: "manual", ExecutedByA: "Sam Tester"},
			{TestCaseID: "tc-88888888", Slug: "case", Compare: reader.CompareInNeither},
		},
	}
	var buf bytes.Buffer
	renderCompare(&buf, "", comp)
	out := buf.String()
	lines := strings.Split(out, "\n")

	// A side line follows the differ row and the same row, and nothing else.
	got := sideLines(out)
	require.Len(t, got, 2)
	assert.Equal(t, "A: agent, claude-opus-5-5 B: manual, Sam Tester", collapse(got[0]))
	assert.Equal(t, "A: manual, Sam Tester B: manual, Sam Tester", collapse(got[1]))

	// The side line sits directly under its row.
	for i, l := range lines {
		if strings.Contains(l, "tc-11111111") {
			assert.True(t, isSideLine(lines[i+1]), "line directly under the differ row")
		}
		if strings.Contains(l, "tc-66666666") {
			assert.False(t, isSideLine(lines[i+1]), "no line under an only-in-A row")
		}
	}

	// The output with the side lines removed is the plain table: header, counts and
	// the four rows survive unchanged.
	var without []string
	for _, l := range lines {
		if !isSideLine(l) {
			without = append(without, l)
		}
	}
	plain := strings.Join(without, "\n")
	assert.Contains(t, plain, "A: manual, run n1     B: manual, run n2")
	assert.Contains(t, plain, "4 compared   1 same   1 differ   1 only in A   0 only in B   1 in neither")
	for _, tc := range []string{"tc-11111111", "tc-44444444", "tc-66666666", "tc-88888888"} {
		assert.Contains(t, plain, tc)
	}
}

// CODEX-001 (REV-383, cycle 2): a slug carrying a newline (a crafted spec title
// or file name) must never drop or misattribute a row, and must not cost the OTHER
// pairs their side line. renderCompare splits the table by pair, so every
// qualifying pair -- the newline one included -- keeps its line directly after its
// own last row line, and the table bytes are unchanged.
func TestENH279_NewlineInSlugNeverDropsARow(t *testing.T) {
	pairs := []reader.ComparePair{
		{TestCaseID: "tc-11111111", Slug: "re\nset", ResultA: "fail", ResultB: "pass", Compare: reader.CompareDiffer,
			RunKindA: "agent", RunLabelA: "agent", LastRunAdapterA: "agent-execute", ExecutedByA: "claude-opus-5-5",
			RunKindB: "person", RunLabelB: "manual", LastRunAdapterB: "manual-execute", ExecutedByB: "Sam Tester"},
		{TestCaseID: "tc-22222222", Slug: "export", ResultA: "pass", ResultB: "fail", Compare: reader.CompareDiffer,
			RunKindA: "person", RunLabelA: "manual", LastRunAdapterA: "manual-execute", ExecutedByA: "Sam Tester",
			RunKindB: "agent", RunLabelB: "agent", LastRunAdapterB: "agent-execute", ExecutedByB: "claude-opus-5-5"},
	}
	comp := &reader.Comparison{
		A:      reader.CompareSide{Run: "n1", Framework: "manual"},
		B:      reader.CompareSide{Run: "n2", Framework: "manual"},
		Counts: reader.CompareCounts{Compared: 2, Differ: 2},
		Pairs:  pairs,
	}
	var buf bytes.Buffer
	renderCompare(&buf, "", comp)
	out := buf.String()
	lines := strings.Split(out, "\n")

	// (a) No row is dropped: every pair's content still appears.
	for _, want := range []string{"tc-11111111", "tc-22222222", "fail", "pass", "export", "set"} {
		assert.Contains(t, out, want, "every row's content must survive")
	}

	// (b) Both qualifying pairs -- the newline one included -- keep their side line,
	// directly after that pair's LAST row line (the one carrying the verdict).
	wantA := "A: agent, claude-opus-5-5 B: manual, Sam Tester"
	wantB := "A: manual, Sam Tester B: agent, claude-opus-5-5"
	require.Len(t, sideLines(out), 2, "each differing pair keeps its line")
	for _, want := range []string{wantA, wantB} {
		idx := -1
		for i, l := range lines {
			if isSideLine(l) && collapse(l) == want {
				idx = i
				break
			}
		}
		require.GreaterOrEqual(t, idx, 1, "side line %q present", want)
		prev := collapse(lines[idx-1])
		assert.True(t, strings.HasSuffix(prev, "differ"),
			"side line %q must sit directly after its pair's last row line (got prev %q)", want, prev)
	}

	// (c) The output with the side lines removed equals the plain table render.
	pt := output.NewTable("TEST CASE", "A", "B", "COMPARE")
	for _, p := range pairs {
		pt.AddRow(formatTestCaseColumn(p.TestCaseID, p.Slug), compareResultCell(p.ResultA), compareResultCell(p.ResultB), compareWord(p.Compare))
	}
	plain := strings.TrimRight(pt.String(), "\n")
	var section []string
	started := false
	for _, l := range lines {
		if isSideLine(l) {
			continue
		}
		if strings.HasPrefix(l, "TEST CASE") {
			started = true
		}
		if started {
			section = append(section, l)
		}
	}
	got := strings.TrimRight(strings.Join(section, "\n"), "\n")
	assert.Equal(t, plain, got, "table bytes are unchanged once the side lines are removed")
}

func TestENH279_SideLineNameMadeSafe(t *testing.T) {
	const esc = "\x1b"
	p := reader.ComparePair{
		Compare:   reader.CompareDiffer,
		RunLabelA: "manual", ExecutedByA: "Eve" + esc + "[31m Red" + "\n" + "Second",
		RunLabelB: "agent", ExecutedByB: "claude-opus-5-5",
	}
	line := compareSideLine(p, false)
	assert.NotContains(t, line, esc, "no escape character reaches the terminal")
	assert.NotContains(t, line, "\n", "the name is kept on one line")
	assert.Contains(t, line, "Eve")
	assert.Contains(t, line, "Red")
	assert.Contains(t, line, "Second")
}

func TestENH279_JSONPerSideKeys(t *testing.T) {
	comp := &reader.Comparison{
		A: reader.CompareSide{Run: "n1", Framework: "manual"},
		B: reader.CompareSide{Run: "n2", Framework: "manual"},
		Pairs: []reader.ComparePair{
			// agent A, person B: all three keys each.
			{TestCaseID: "tc-11111111", Title: "case", ResultA: "fail", ResultB: "pass", Compare: reader.CompareDiffer,
				RunKindA: "agent", LastRunAdapterA: "agent-execute", ExecutedByA: "claude-opus-5-5",
				RunKindB: "person", LastRunAdapterB: "manual-execute", ExecutedByB: "Sam Tester"},
			// unknown kind A: adapter only, no run_kind, no executed_by.
			{TestCaseID: "tc-99999999", Title: "case", ResultA: "pass", ResultB: "fail", Compare: reader.CompareDiffer,
				LastRunAdapterA: "own",
				RunKindB:        "person", LastRunAdapterB: "manual-execute", ExecutedByB: "Sam Tester"},
			// only in A: side A keys, no side B keys.
			{TestCaseID: "tc-66666666", Title: "case", ResultA: "pass", ResultB: "", Compare: reader.CompareOnlyInA,
				RunKindA: "person", LastRunAdapterA: "manual-execute", ExecutedByA: "Sam Tester"},
		},
	}
	var buf bytes.Buffer
	_, err := writeCompareJSON(&buf, "", comp)
	require.NoError(t, err)

	// No new key is ever empty or null.
	raw := buf.String()
	for _, bad := range []string{`"run_kind_a": ""`, `"run_kind_a": null`, `"last_run_adapter_a": ""`, `"executed_by_a": ""`, `"executed_by_a": null`} {
		assert.NotContains(t, raw, bad)
	}

	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &m))
	pairs := m["pairs"].([]interface{})

	p1 := pairs[0].(map[string]interface{})
	assert.Equal(t, "agent-execute", p1["last_run_adapter_a"])
	assert.Equal(t, "agent", p1["run_kind_a"])
	assert.Equal(t, "claude-opus-5-5", p1["executed_by_a"])
	assert.Equal(t, "manual-execute", p1["last_run_adapter_b"])
	assert.Equal(t, "person", p1["run_kind_b"])
	assert.Equal(t, "Sam Tester", p1["executed_by_b"])

	p9 := pairs[1].(map[string]interface{})
	assert.Equal(t, "own", p9["last_run_adapter_a"])
	_, hasKind := p9["run_kind_a"]
	assert.False(t, hasKind, "unknown kind has no run_kind_a")
	_, hasName := p9["executed_by_a"]
	assert.False(t, hasName, "unknown kind has no executed_by_a")

	p6 := pairs[2].(map[string]interface{})
	assert.Equal(t, "manual-execute", p6["last_run_adapter_a"])
	for _, k := range []string{"last_run_adapter_b", "run_kind_b", "executed_by_b"} {
		_, has := p6[k]
		assert.False(t, has, "only-in-A pair has no side-B key %s", k)
	}
	// The seven keys of today are still present.
	for _, k := range []string{"test_case_id", "title", "result_a", "result_b", "compare", "evidence_a", "evidence_b"} {
		_, has := p6[k]
		assert.True(t, has, "pair keeps its original key %s", k)
	}
}
