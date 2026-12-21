package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/pipeline"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// BUG-245: the reader works out which linked (wired) frameworks in scope have a
// missing test file, so the status/map rows and the card can show "[missing file]".
// These tests pin the reader-side decision (MissingFiles / NameMissingFiles and the
// scope rules) that the CLI formatting then reads.

func bug245WriteSpec(t *testing.T, root, tcID string) {
	t.Helper()
	writeFile(t, root, filepath.Join("gtms/test/cases/demo", tcID+"-case.md"),
		"---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tcID+"\ntitle: case\nrequirement: R\n---\n")
}

func bug245MissingNames(missing []MissingArtefactFramework) []string {
	out := make([]string, len(missing))
	for i, m := range missing {
		out[i] = m.Framework
	}
	return out
}

// TestBUG245_OneFramework_FileMissing: a test case linked to one script framework
// whose file is deleted carries a bare (unnamed) missing-file mark; restoring the
// framework count to one keeps it unnamed.
func TestBUG245_OneFramework_FileMissing(t *testing.T) {
	root := t.TempDir()
	bug245WriteSpec(t, root, "tc-11111111")
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-11111111", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-11111111.txt", SkipArtefactFile: true,
	})

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	e := entries[0]
	assert.False(t, e.FilteredOut)
	require.Len(t, e.MissingFiles, 1)
	assert.Equal(t, "alpha", e.MissingFiles[0].Framework)
	assert.Equal(t, "tests/alpha/tc-11111111.txt", e.MissingFiles[0].Artefact)
	assert.False(t, e.NameMissingFiles, "one linked framework -> bare mark, no names")
}

// TestBUG245_TwoFrameworks_NamesTheMissing: with two linked frameworks and no
// --framework, the missing set names each framework whose file is missing, in name
// order; a framework whose file is present is left out.
func TestBUG245_TwoFrameworks_NamesTheMissing(t *testing.T) {
	root := t.TempDir()
	bug245WriteSpec(t, root, "tc-22222222")
	// alpha missing, beta present.
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-22222222", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-22222222.txt", SkipArtefactFile: true,
	})
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-22222222", Framework: "beta", Result: "pass",
		Artefact: "tests/beta/tc-22222222.txt",
	})

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	e := entries[0]
	assert.True(t, e.NameMissingFiles, "two linked frameworks, no --framework -> name them")
	assert.Equal(t, []string{"alpha"}, bug245MissingNames(e.MissingFiles))

	// Delete beta's file too -> both named, in name order.
	require.NoError(t, os.Remove(filepath.Join(root, filepath.FromSlash("tests/beta/tc-22222222.txt"))))
	entries, err = PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, []string{"alpha", "beta"}, bug245MissingNames(entries[0].MissingFiles))
	assert.True(t, entries[0].NameMissingFiles)
}

// TestBUG245_FrameworkFilter_ScopesAndUnnames: --framework <fw> limits the mark to
// that framework and the mark then carries no name; a row the filter leaves as
// dashes (FilteredOut) carries no mark.
func TestBUG245_FrameworkFilter_ScopesAndUnnames(t *testing.T) {
	root := t.TempDir()
	bug245WriteSpec(t, root, "tc-33333333")
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-33333333", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-33333333.txt", SkipArtefactFile: true,
	})
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-33333333", Framework: "beta", Result: "pass",
		Artefact: "tests/beta/tc-33333333.txt",
	})

	// --framework alpha: the missing alpha is in scope, mark unnamed.
	ea, err := PipelineStatus(root, nil, "alpha", true)
	require.NoError(t, err)
	require.Len(t, ea, 1)
	assert.Equal(t, []string{"alpha"}, bug245MissingNames(ea[0].MissingFiles))
	assert.False(t, ea[0].NameMissingFiles, "under --framework the mark is bare")

	// --framework beta: beta's file is present, so nothing missing in scope.
	eb, err := PipelineStatus(root, nil, "beta", true)
	require.NoError(t, err)
	require.Len(t, eb, 1)
	assert.Empty(t, eb[0].MissingFiles)
}

// TestBUG245_ManualAgentResult_NoLink_NeverMarked: a prime-path manual or agent
// result has no link record, so it never carries the mark, even when its result
// file is gone (AC11). A FilteredOut row carries no mark.
func TestBUG245_ManualAgentResult_NoLink_NeverMarked(t *testing.T) {
	root := t.TempDir()
	bug245WriteSpec(t, root, "tc-44444444")
	seedLegacyRecord(t, root, legacyRecord{TC: "tc-44444444", Framework: "manual", Result: "pass"})

	// Delete the manual result file so its synthesized entry is artefact-absent.
	require.NoError(t, os.Remove(filepath.Join(root, "gtms", "manual", "records", "tc-44444444--manual.result.yaml")))

	// Default view: a synthesized manual entry (Wired:false) is never counted.
	e, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, e, 1)
	assert.Empty(t, e[0].MissingFiles, "a result with no link record never carries the mark")
}

// TestBUG245_OldShapeManualLinkRecord_IsMarked (Decision 2): a hand-written/old link
// record whose framework is itself named "manual" IS a link record, so its missing
// file is marked without --framework and under --framework manual -- but not under
// --framework agent, where the row is filtered out.
func TestBUG245_OldShapeManualLinkRecord_IsMarked(t *testing.T) {
	root := t.TempDir()
	specRel := "gtms/test/cases/demo/tc-55555555-case.md"
	bug245WriteSpec(t, root, "tc-55555555")
	specHash, err := pipeline.HashFile(filepath.Join(root, filepath.FromSlash(specRel)))
	require.NoError(t, err)

	// A link record named "manual" pointing at a file that does NOT exist on disk.
	artefact := "tests/manual/tc-55555555.txt"
	_, err = wiring.Write(root, &wiring.WiringRecord{
		TestCase: "tc-55555555", TestCaseHash: specHash,
		Framework: "manual", Adapter: "manual-execute",
		Artefact: artefact, ArtefactHash: "aabbccddeeff0011",
	})
	require.NoError(t, err)

	// Without --framework: marked.
	def, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	require.Len(t, def, 1)
	assert.False(t, def[0].FilteredOut)
	assert.Equal(t, []string{"manual"}, bug245MissingNames(def[0].MissingFiles))
	assert.False(t, def[0].NameMissingFiles, "one linked framework -> bare mark")

	// Under --framework manual: still marked (not filtered out).
	man, err := PipelineStatus(root, nil, "manual", true)
	require.NoError(t, err)
	require.Len(t, man, 1)
	assert.False(t, man[0].FilteredOut)
	assert.Equal(t, []string{"manual"}, bug245MissingNames(man[0].MissingFiles))

	// Under --framework agent: the row is filtered out, no mark.
	ag, err := PipelineStatus(root, nil, "agent", true)
	require.NoError(t, err)
	require.Len(t, ag, 1)
	assert.True(t, ag[0].FilteredOut)
	assert.Empty(t, ag[0].MissingFiles)
}

// TestBUG245_OldShapeManualLink_SurvivesTaskFilteredOutFlip is the CLAUDE-001 / REV-405
// regression. computeMissingFiles must NOT gate on FilteredOut, because applyTaskStatus
// runs after buildPipelineEntry and can clear FilteredOut back to false. Here: an old-shape
// link record named `manual` whose file is missing, a committed agent result for the
// manual file (so the manual entry's run_kind is "agent" and reconcileRunKindFilter marks
// the row FilteredOut under --framework manual), plus an in-flight Mode-3 execute task
// (which makes applyTaskStatus clear FilteredOut back to false). The row is then shown, and
// the [missing file] mark must survive. With the old FilteredOut gate the mark was dropped.
func TestBUG245_OldShapeManualLink_SurvivesTaskFilteredOutFlip(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	tc := "tc-91919191"
	writeTCSpec(t, root, tc)

	// A committed AGENT result matching the current manual result file -> run_kind "agent",
	// so reconcileRunKindFilter marks the row FilteredOut under --framework manual.
	body := manualBody(tc, "aaaaaaaaaaaaaaaa", "n2", "pass")
	writeRecordAndCopy(t, root, "task-agent245", tc, "manual", "agent-execute", "nightly-bot-7", "n2", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)

	// An old-shape link record named "manual" pointing at a MISSING file.
	specAbs := filepath.Join(root, "gtms", "test", "cases", "checkout", tc+".md")
	specHash, err := pipeline.HashFile(specAbs)
	require.NoError(t, err)
	_, err = wiring.Write(root, &wiring.WiringRecord{
		TestCase: tc, TestCaseHash: specHash,
		Framework: "manual", Adapter: "manual-execute",
		Artefact: "tests/manual/" + tc + ".txt", ArtefactHash: "aabbccddeeff0011",
	})
	require.NoError(t, err)

	// An in-flight prime-path (Mode-3) execute task -> under --framework manual
	// applyTaskStatus clears FilteredOut back to false, AFTER computeMissingFiles ran.
	writeExecTaskFile(t, root, tc, "in-progress", "task-rerun245", "agent-execute")

	entries, err := PipelineStatus(root, nil, "manual", true)
	require.NoError(t, err)
	e := findEntry(entries, tc)
	require.NotNil(t, e)
	assert.False(t, e.FilteredOut, "the Mode-3 lifecycle flip shows the row under --framework manual")
	require.Len(t, e.MissingFiles, 1, "the missing-file mark must survive the FilteredOut flip (CLAUDE-001)")
	assert.Equal(t, "manual", e.MissingFiles[0].Framework)
}

// TestBUG245_Map_CarriesTheMark: gtms map's MapEntry carries the same MissingFiles /
// NameMissingFiles the status entry does, for one framework (bare) and two (named).
func TestBUG245_Map_CarriesTheMark(t *testing.T) {
	root := t.TempDir()
	// One framework, missing.
	bug245WriteSpec(t, root, "tc-66666666")
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-66666666", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-66666666.txt", SkipArtefactFile: true,
	})
	// Two frameworks, one missing.
	bug245WriteSpec(t, root, "tc-77777777")
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-77777777", Framework: "alpha", Result: "pass",
		Artefact: "tests/alpha/tc-77777777.txt", SkipArtefactFile: true,
	})
	seedLegacyRecord(t, root, legacyRecord{
		TC: "tc-77777777", Framework: "beta", Result: "pass",
		Artefact: "tests/beta/tc-77777777.txt",
	})

	m, err := Map(root, nil, "", false)
	require.NoError(t, err)
	byID := map[string]MapEntry{}
	for _, g := range m.Groups {
		for _, e := range g.TestCases {
			byID[e.TestCaseID] = e
		}
	}
	one := byID["tc-66666666"]
	assert.Equal(t, []string{"alpha"}, bug245MissingNames(one.MissingFiles))
	assert.False(t, one.NameMissingFiles)

	two := byID["tc-77777777"]
	assert.Equal(t, []string{"alpha"}, bug245MissingNames(two.MissingFiles))
	assert.True(t, two.NameMissingFiles)
}
