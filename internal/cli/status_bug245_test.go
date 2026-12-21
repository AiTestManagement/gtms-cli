package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// BUG-245 CLI formatting tests: the missing-file mark's order on a row, the card's
// "Missing file:" lines (name order and placement before "Last run:"), and the
// end-to-end table/card render.

// TestBUG245_AppendRowMarks_Order pins Decision 4: the missing-file mark is the LAST
// mark on the LAST RESULT cell, after [drift] and after the prime-path not-recorded
// mark. No command sequence puts all three on one row today except the old-shape
// manual link record, so this is a unit test of the cell builder.
func TestBUG245_AppendRowMarks_Order(t *testing.T) {
	e := reader.PipelineEntry{
		LastResult:       "pass",
		Label:            "manual",
		DriftDetected:    true,
		ManualStateMark:  "not recorded",
		MissingFiles:     []reader.MissingArtefactFramework{{Framework: "alpha"}},
		NameMissingFiles: false,
	}
	cell := appendRowMarks(formatLastResult(e.LastResult, e.LastResultDate, e.Label), e)
	assert.Equal(t, "pass [manual] [drift] [not recorded] [missing file]", cell)

	// Named form when two or more linked frameworks and no --framework.
	e.MissingFiles = []reader.MissingArtefactFramework{{Framework: "alpha"}, {Framework: "beta"}}
	e.NameMissingFiles = true
	cell = appendRowMarks(formatLastResult(e.LastResult, e.LastResultDate, e.Label), e)
	assert.Equal(t, "pass [manual] [drift] [not recorded] [missing file: alpha, beta]", cell)

	// Nothing missing -> no mark; other marks unaffected.
	e.MissingFiles = nil
	e.NameMissingFiles = false
	cell = appendRowMarks(formatLastResult(e.LastResult, e.LastResultDate, e.Label), e)
	assert.Equal(t, "pass [manual] [drift] [not recorded]", cell)
}

// TestBUG245_CardMissingFileLines_NameOrder pins Decision 5: a "Missing file:" line
// per OTHER in-scope linked framework whose file is missing, in framework-name order,
// and that the shown framework is skipped (it is marked on the Automation: line).
func TestBUG245_CardMissingFileLines_NameOrder(t *testing.T) {
	detail := &reader.PipelineDetailEntry{
		Framework: "alpha",
		MissingFiles: []reader.MissingArtefactFramework{
			{Framework: "alpha", Artefact: "tests/alpha/x.txt"},
			{Framework: "beta", Artefact: "tests/beta/x.txt"},
			{Framework: "gamma", Artefact: "tests/gamma/x.txt"},
		},
	}
	var buf bytes.Buffer
	writeMissingFileCardLines(&buf, detail)
	assert.Equal(t,
		"Missing file: tests/beta/x.txt [beta]\nMissing file: tests/gamma/x.txt [gamma]\n",
		buf.String(),
		"only the OTHER frameworks, in name order; the shown framework (alpha) is skipped")
}

// TestBUG245_Card_LinesPlacedBeforeLastRun renders the real plain card for a test case
// linked to three frameworks (the shown one present, two missing) with a differing
// last-run path, and asserts the "Missing file:" lines sit directly under
// "Automation:" and before "Last run:".
func TestBUG245_Card_LinesPlacedBeforeLastRun(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "tc-bb000001-x.md"), `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-bb000001
title: card placement
---
`)
	// alpha: present and executed (with a differing run artefact -> a "Last run:" line).
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000001", Framework: "alpha", Adapter: "alpha-runner", Result: "pass",
		Artefact: "tests/alpha/tc-bb000001.txt", ExecutedArtefact: "tests/alpha/ran.txt",
	})
	// beta, gamma: linked but their files are missing.
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000001", Framework: "beta", Result: "pass",
		Artefact: "tests/beta/tc-bb000001.txt", SkipArtefactFile: true,
	})
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000001", Framework: "gamma", Result: "pass",
		Artefact: "tests/gamma/tc-bb000001.txt", SkipArtefactFile: true,
	})

	var buf bytes.Buffer
	require.NoError(t, runStatusDetail(&buf, statusTestSnap(t, root), root, "tc-bb000001", false, "", false, false, "", nil))
	out := buf.String()
	lines := strings.Split(out, "\n")

	idx := func(prefix string) int {
		for i, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return i
			}
		}
		return -1
	}
	iAuto := idx("Automation:")
	iBeta := idx("Missing file: tests/beta/tc-bb000001.txt [beta]")
	iGamma := idx("Missing file: tests/gamma/tc-bb000001.txt [gamma]")
	iLast := idx("Last run:")

	require.GreaterOrEqual(t, iAuto, 0, "card has an Automation: line")
	require.GreaterOrEqual(t, iBeta, 0, "beta missing-file line present\n"+out)
	require.GreaterOrEqual(t, iGamma, 0, "gamma missing-file line present")
	require.GreaterOrEqual(t, iLast, 0, "card has a Last run: line\n"+out)

	assert.Equal(t, iAuto+1, iBeta, "beta line directly under Automation:")
	assert.Equal(t, iBeta+1, iGamma, "gamma line directly after beta (name order)")
	assert.Less(t, iGamma, iLast, "the missing-file lines come before Last run:")
	// The shown framework's file is present, so no "(file missing)" suffix on Automation:.
	assert.NotContains(t, lines[iAuto], "(file missing)")
}

// TestBUG245_Map_RendersMark end-to-end: one linked framework missing -> bare mark;
// two linked frameworks one missing -> named mark; both last on the EXECUTE cell.
func TestBUG245_Map_RendersMark(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "tc-bb000002-x.md"), `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-bb000002
title: one framework missing
requirement: R1
---
`)
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000002", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-bb000002.txt", SkipArtefactFile: true,
	})
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "tc-bb000003-x.md"), `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-bb000003
title: two frameworks one missing
requirement: R1
---
`)
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000003", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-bb000003.txt", SkipArtefactFile: true,
	})
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-bb000003", Framework: "beta", Result: "pass",
		Artefact: "tests/beta/tc-bb000003.txt",
	})

	var buf bytes.Buffer
	require.NoError(t, runMap(&buf, root, nil, false, false, "", false))
	out := buf.String()

	rowOf := func(id string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, id) && strings.Contains(l, "CREATE") {
				return l
			}
		}
		return ""
	}
	one := rowOf("tc-bb000002")
	require.NotEmpty(t, one, out)
	assert.True(t, strings.HasSuffix(strings.TrimRight(one, " "), "[missing file]"),
		"one-framework row ends with the bare mark: %q", one)

	two := rowOf("tc-bb000003")
	require.NotEmpty(t, two, out)
	assert.True(t, strings.HasSuffix(strings.TrimRight(two, " "), "[missing file: alpha]"),
		"two-framework row ends with the named mark: %q", two)
}
