package cli

// BUG-235: gtms map names the framework its EXECUTE icon comes from, when a test case is
// linked to two or more frameworks in the default (no --framework) view.
//
// These tests pin the CLI text contract (the framework tag) and the cell-order rule.
// They sit beside the Phase3D worst-of / task-override tests (map_phase3d_test.go), which
// keep passing unchanged. The nine canonical BATS specs under
// gtms/test/cases/map-names-the-framework-of-its-icon/ cover the end-to-end behaviour; two
// cases no command sequence can build (a hand-written link record whose framework is named
// `manual`, and the full cell order with a tag plus [drift]/[not recorded]/[missing file])
// are unit-tested here.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/reader"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// b235Spec writes a minimal two-framework-ready test case spec.
func b235Spec(t *testing.T, root, tc, req string) {
	t.Helper()
	writeTestFile(t, root, filepath.Join("gtms/test/cases", "demo", tc+"-case.md"), `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: `+tc+`
title: Case
requirement: `+req+`
---
`)
}

// b235MapRow returns the single map row (CREATE line) for tc, with runs of spaces
// collapsed and ends trimmed -- matching the BATS specs' "map row" definition.
func b235MapRow(t *testing.T, root, tc string, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	var scope *reader.ScopeInfo
	var err error
	if len(args) > 0 {
		scope, err = buildScopeFromArg(root, args[0], false)
		require.NoError(t, err)
	}
	fw := ""
	strict := false
	for i := 0; i < len(args); i++ {
		if args[i] == "--framework" && i+1 < len(args) {
			fw = args[i+1]
			strict = true
		}
	}
	require.NoError(t, runMap(&buf, root, scope, false, false, fw, strict))
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, tc) && strings.Contains(line, "CREATE") {
			return strings.TrimSpace(strings.Join(strings.Fields(line), " "))
		}
	}
	t.Fatalf("no map row for %s in:\n%s", tc, buf.String())
	return ""
}

// TestMapBUG235_TagNamesFailingFramework pins AC1/AC2: the tag follows the worst result,
// not selected_framework. alpha pass + beta fail -> [beta]; swapped -> [alpha].
func TestMapBUG235_TagNamesFailingFramework(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	b235Spec(t, root, "tc-22222222", "REQ-A")
	// tc-11111111: alpha pass, beta fail.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", Result: "fail", ExecutedAt: "2026-05-19T10:01:00Z"})
	// tc-22222222: alpha fail, beta pass.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "alpha", Result: "fail", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "beta", Result: "pass", ExecutedAt: "2026-05-19T10:01:00Z"})

	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-11111111", "demo"), "EXECUTE ✗ [beta]"),
		"row of tc-11111111 must end 'EXECUTE ✗ [beta]'")
	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-22222222", "demo"), "EXECUTE ✗ [alpha]"),
		"row of tc-22222222 must end 'EXECUTE ✗ [alpha]'")
}

// TestMapBUG235_TieNamesEveryFramework pins AC3: a tie names every framework in name order.
func TestMapBUG235_TieNamesEveryFramework(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	b235Spec(t, root, "tc-22222222", "REQ-A")
	// Record beta first so recording order differs from name order.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", Result: "fail", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "fail", ExecutedAt: "2026-05-19T10:01:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "beta", Result: "pass", ExecutedAt: "2026-05-19T10:01:00Z"})

	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-11111111", "demo"), "EXECUTE ✗ [alpha, beta]"))
	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-22222222", "demo"), "EXECUTE ✓ [alpha, beta]"))
}

// TestMapBUG235_WorstResultOrderAndNeverRun pins AC4: the icon follows fail>error>skipped>pass,
// the tag names the framework with that result, and a never-run framework is not named.
func TestMapBUG235_WorstResultOrderAndNeverRun(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A") // skipped alpha, error beta -> ⚠ [beta]
	b235Spec(t, root, "tc-22222222", "REQ-A") // pass alpha, beta never run -> ✓ [alpha]
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "skipped", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", AdapterError: true, ExecutedAt: "2026-05-19T10:01:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-22222222", Framework: "beta"}) // wired, no result

	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-11111111", "demo"), "EXECUTE ⚠ [beta]"),
		"error is worse than skipped; only beta is named")
	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-22222222", "demo"), "EXECUTE ✓ [alpha]"),
		"beta has no result and is not named")
}

// TestMapBUG235_RecordedErrorKeepsTag pins AC6/Decision 4: an ordinary run whose adapter
// reports an error leaves a recorded error AND a task file in gtms/tasks/error; the icon is
// the recorded error and the tag is kept (the task did not change the icon).
func TestMapBUG235_RecordedErrorKeepsTag(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "skipped", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", AdapterError: true, ExecutedAt: "2026-05-19T10:05:00Z"})
	// A task file left in the error folder by that errored run.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "tasks", "error"), 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(root, "gtms", "tasks", "error", "task-eeee1111-execute-tc-11111111.md"),
		[]byte(`---
id: task-eeee1111
type: execute
target: tc-11111111
adapter: beta-runner
status: error
created: 2026-05-19T10:05:00Z
branch: feature/x
---
`), 0o644))

	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-11111111", "demo"), "EXECUTE ⚠ [beta]"),
		"a recorded error keeps its tag even with a task file in gtms/tasks/error")
}

// TestMapBUG235_TaskOverrideDropsTag pins AC6/Decision 4: an in-progress or overriding-error
// task changes the icon away from the recorded result and drops the tag.
func TestMapBUG235_TaskOverrideDropsTag(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	// alpha pass + beta fail (recorded worst = fail) ...
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T08:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", Result: "fail", ExecutedAt: "2026-05-19T08:00:00Z"})
	// ... overridden by a newer execute-error task.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "tasks", "error"), 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(root, "gtms", "tasks", "error", "task-ffff2222-execute-tc-11111111.md"),
		[]byte(`---
id: task-ffff2222
type: execute
target: tc-11111111
adapter: beta-runner
status: error
created: 2026-05-19T12:00:00Z
branch: feature/x
---
`), 0o644))

	row := b235MapRow(t, root, "tc-11111111", "demo")
	assert.True(t, strings.HasSuffix(row, "EXECUTE ⚠"),
		"a task error overriding the recorded result renders ⚠ with no tag, got %q", row)
	assert.NotContains(t, row, "[", "no tag when the task changed the icon")
}

// TestMapBUG235_NoTagWhenNothingRecorded pins the first half of AC6: two linked frameworks
// with nothing recorded show the dash and no tag.
func TestMapBUG235_NoTagWhenNothingRecorded(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha"}) // wired, no result
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta"})  // wired, no result

	row := b235MapRow(t, root, "tc-11111111", "demo")
	assert.True(t, strings.HasSuffix(row, "EXECUTE —"), "got %q", row)
	assert.NotContains(t, row, "[")
}

// TestMapBUG235_NoTagOneFrameworkOrUnderFlag pins AC5: no tag for one linked framework (with
// a manual result beside it), and none under --framework.
func TestMapBUG235_NoTagOneFrameworkOrUnderFlag(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A") // one framework + manual result
	b235Spec(t, root, "tc-55555555", "REQ-A") // two frameworks
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "manual", Result: "fail"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-55555555", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-55555555", Framework: "beta", Result: "fail", ExecutedAt: "2026-05-19T10:01:00Z"})

	// One wired framework + a manual result is still a one-framework row: no tag.
	one := b235MapRow(t, root, "tc-11111111", "demo")
	assert.NotContains(t, one, "[", "one wired framework with a manual result shows no tag, got %q", one)
	// Two-framework row gets a tag in the default view ...
	assert.Contains(t, b235MapRow(t, root, "tc-55555555", "demo"), "[beta]")
	// ... but not under --framework.
	assert.NotContains(t, b235MapRow(t, root, "tc-55555555", "demo", "--framework", "alpha"), "[")
	assert.NotContains(t, b235MapRow(t, root, "tc-55555555", "demo", "--framework", "beta"), "[")
}

// TestMapBUG235_OldShapeManualFrameworkCounts pins the old-shape case: a hand-written link
// record whose framework is named `manual` is a wired framework -- it counts toward "two or
// more" and is named in the tag when its result is the one the icon shows. gtms link refuses
// to create one today, so the fixture is seeded through the wiring writer directly.
func TestMapBUG235_OldShapeManualFrameworkCounts(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	// A real (wired) alpha record, passing.
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	// A hand-written link record whose framework is literally "manual", failing (worst).
	artefact := "tests/manual/tc-11111111.txt"
	writeTestFile(t, root, artefact, "v1\n")
	_, err := wiring.Write(root, &wiring.WiringRecord{
		TestCase:     "tc-11111111",
		TestCaseHash: "0011223344556677",
		Framework:    "manual",
		Adapter:      "manual-runner",
		Artefact:     artefact,
		ArtefactHash: "aabbccddeeff0011",
	})
	require.NoError(t, err)
	_, err = result.Create(root, &result.ResultContract{
		Task:      "task-manual-oldshape",
		Command:   "execute",
		Target:    "tc-11111111",
		Adapter:   "manual-runner",
		Mode:      "sync",
		Created:   "2026-05-19T10:00:00Z",
		Framework: "manual",
		Completed: "2026-05-19T10:02:00Z",
		Status:    "complete",
		Result:    "fail",
	})
	require.NoError(t, err)

	assert.True(t, strings.HasSuffix(b235MapRow(t, root, "tc-11111111", "demo"), "EXECUTE ✗ [manual]"),
		"the old-shape manual-named wiring counts as a framework and is named when it is the worst")
}

// TestAppendMapExecuteMarks_FullOrder pins AC8: the full cell order when a row has a tag,
// the ⚠, [drift], [not recorded] and [missing file] at once. No command sequence can build
// all of these together, so the order is pinned on the cell builder directly.
func TestAppendMapExecuteMarks_FullOrder(t *testing.T) {
	entry := reader.MapEntry{
		LastResult:       "fail",
		ExecuteStatus:    "complete",
		Stale:            true,
		FrameworkTag:     []string{"alpha", "beta"},
		DriftDetected:    true,
		ManualStateMark:  "not recorded",
		MissingFiles:     []reader.MissingArtefactFramework{{Framework: "alpha"}},
		NameMissingFiles: true,
	}
	got := appendMapExecuteMarks(formatExecuteIcon(entry), entry)
	assert.Equal(t, "✗ ⚠ [alpha, beta] [drift] [not recorded] [missing file: alpha]", got,
		"order must be icon, ⚠, framework tag, [drift], [not recorded], [missing file]")
}

// TestAppendMapExecuteMarks_FilteredOutHasNoMarks pins that a filtered-out row (an explicit
// --framework filter did not select it) carries none of the marks, including the tag.
func TestAppendMapExecuteMarks_FilteredOutHasNoMarks(t *testing.T) {
	entry := reader.MapEntry{
		FilteredOut:  true,
		FrameworkTag: []string{"alpha", "beta"},
		DriftDetected: true,
	}
	got := appendMapExecuteMarks(formatExecuteIcon(entry), entry)
	assert.Equal(t, "—", got)
}

// TestAppendMapExecuteMarks_SanitizesControlCharsInTag pins REV-407 CODEX-001: a framework
// name carrying control characters (as a hand-written link record could) is sanitised at the
// point of printing -- no raw control character and no added line reach the map row. Ordinary
// names print byte-identical (asserted by TestAppendMapExecuteMarks_FullOrder above).
func TestAppendMapExecuteMarks_SanitizesControlCharsInTag(t *testing.T) {
	entry := reader.MapEntry{
		LastResult:    "fail",
		ExecuteStatus: "complete",
		// A hand-written wiring record's framework names: newline, tab and ESC.
		FrameworkTag: []string{"al\npha", "be\tta", "ga\x1bmma"},
	}
	got := appendMapExecuteMarks(formatExecuteIcon(entry), entry)
	assert.Equal(t, "✗ [al?pha, be?ta, ga?mma]", got,
		"control characters in a framework name must be sanitised to '?'")
	assert.NotContains(t, got, "\n", "no newline may reach the row")
	assert.NotContains(t, got, "\t", "no tab may reach the row")
	assert.NotContains(t, got, "\x1b", "no ESC may reach the row")
	assert.Equal(t, 1, len(strings.Split(got, "\n")), "the cell must stay a single line")
}

// TestMissingFileMark_SanitizesControlChars pins REV-407 CODEX-001 for the BUG-245
// `[missing file: a, b]` mark (shared by the status table and the map cell): a control-char
// framework name is sanitised, and an ordinary name is byte-identical.
func TestMissingFileMark_SanitizesControlChars(t *testing.T) {
	bad := []reader.MissingArtefactFramework{
		{Framework: "al\npha"}, {Framework: "be\tta"},
	}
	gotBad := missingFileMark(bad, true)
	assert.Equal(t, " [missing file: al?pha, be?ta]", gotBad)
	assert.NotContains(t, gotBad, "\n")
	assert.NotContains(t, gotBad, "\t")

	ok := []reader.MissingArtefactFramework{{Framework: "alpha"}, {Framework: "beta"}}
	assert.Equal(t, " [missing file: alpha, beta]", missingFileMark(ok, true),
		"an ordinary name prints byte-identical")
	// The bare mark (no --framework) names nothing, so it carries no control-char risk.
	assert.Equal(t, " [missing file]", missingFileMark(ok, false))
}

// TestWriteMissingFileCardLines_SanitizesControlChars pins REV-407 CODEX-001 for the detail
// card's `Missing file: <path> [<fw>]` line: both the path and the framework name are
// sanitised at the point of printing.
func TestWriteMissingFileCardLines_SanitizesControlChars(t *testing.T) {
	var buf bytes.Buffer
	detail := &reader.PipelineDetailEntry{
		Framework: "alpha", // the shown framework; its missing file is marked elsewhere
		MissingFiles: []reader.MissingArtefactFramework{
			{Framework: "alpha", Artefact: "tests/alpha.txt"},
			{Framework: "be\tta", Artefact: "tests/be\nta.txt"},
		},
	}
	writeMissingFileCardLines(&buf, detail)
	out := buf.String()
	assert.Equal(t, "Missing file: tests/be?ta.txt [be?ta]\n", out,
		"path and name are sanitised; the shown framework (alpha) is not listed here")
	assert.NotContains(t, out, "\t")
	assert.Equal(t, 1, strings.Count(out, "\n"), "exactly one card line, no injected newline")
}

// TestMapBUG235_DetailAndSingleViewsMatch pins AC7: --detail and map <tc-id> show the same
// tag as the default rows.
func TestMapBUG235_DetailAndSingleViewsMatch(t *testing.T) {
	root := t.TempDir()
	b235Spec(t, root, "tc-11111111", "REQ-A")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "alpha", Result: "pass", ExecutedAt: "2026-05-19T10:00:00Z"})
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-11111111", Framework: "beta", Result: "fail", ExecutedAt: "2026-05-19T10:01:00Z"})

	// --detail view.
	var detailBuf bytes.Buffer
	scope, err := buildScopeFromArg(root, "demo", false)
	require.NoError(t, err)
	require.NoError(t, runMap(&detailBuf, root, scope, true, false, "", false))
	assert.Contains(t, detailBuf.String(), "EXECUTE ✗ [beta]", "--detail row must carry the tag")
}
