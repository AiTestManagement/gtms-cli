package reader

import (
	"os"
	"path/filepath"
	"testing"
)

// Helpers shared by the review-cycle-1 reader tests.

func enh265WriteCopyAt(t *testing.T, root, rel, body string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func enh265ManualHit(copyRel, rawResult, run string) overlayHit {
	return overlayHit{RunView: true, Result: rawResult, RawResult: rawResult, Run: run, EvidenceCopyRel: copyRel}
}

// CLAUDE-001: a manual result recorded with --run X on an unnamed result file (the
// ENH-240 R4 path) keeps a copy with no run line; status --run X and compare must
// both show it and not report it unreadable. Both read sides go through
// ReadEvidence, so this exercises both.
func TestENH265_UnnamedCopyReadsBackUnderNamedRun(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-33334444"
	rel := "gtms/execution/task-77778888--" + tcID + ".manual-result.yaml"
	// The copy has NO run: line (unnamed), as the R4 path leaves it.
	enh265WriteCopyAt(t, root, rel, "test_case_id: "+tcID+`
test_case_hash: 0123456789abcdef
framework: manual
result: pass
steps:
  - step: "1"
    name: "Open the basket"
    status: pass
    notes: "UNNAMED-NOTE"
`)

	// status --run a path: AttachEvidenceToDetailForRun.
	detail := &PipelineDetailEntry{
		TestCaseID: tcID,
		Framework:  "manual",
		Frameworks: []FrameworkEntry{{Framework: "manual"}},
	}
	rr := &RunRead{runName: "a", found: true, overlay: map[string]overlayHit{
		overlayKey(tcID, "manual"): enh265ManualHit(rel, "pass", "a"),
	}}
	AttachEvidenceToDetailForRun(root, detail, rr)
	ev := detail.Frameworks[0].Evidence
	if ev == nil || ev.Broken() || ev.IsNull() {
		t.Fatalf("status --run should show the unnamed copy under run a, got %+v", ev)
	}

	// compare path: EvidenceSource.Read with the named run.
	src := &EvidenceSource{CopyRel: rel, TestCaseID: tcID, RawResult: "pass", Run: "a"}
	cev := src.Read(root)
	if cev == nil || cev.Broken() {
		t.Fatalf("compare should show the unnamed copy under run a, got %+v", cev)
	}
}

// CLAUDE-002 / CODEX-003: when the shown framework is not manual, the manual copy
// is never located or read, so a broken manual copy under the same run does not
// attach, cannot exit non-zero on screen, and cannot leak into the JSON.
func TestENH265_NoManualEvidenceWhenAnotherFrameworkShown(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-55556666"
	rel := "gtms/execution/task-99990000--" + tcID + ".manual-result.yaml"
	// A broken manual copy under run a.
	enh265WriteCopyAt(t, root, rel, ": not yaml: [")

	rr := &RunRead{runName: "a", found: true, overlay: map[string]overlayHit{
		overlayKey(tcID, "manual"): enh265ManualHit(rel, "pass", "a"),
		overlayKey(tcID, "fx"):     {RunView: true, Result: "pass", RawResult: "pass", Run: "a"},
	}}

	// fx is the shown framework: no manual evidence attached.
	fxDetail := &PipelineDetailEntry{
		TestCaseID: tcID,
		Framework:  "fx",
		Frameworks: []FrameworkEntry{{Framework: "manual"}, {Framework: "fx"}},
	}
	AttachEvidenceToDetailForRun(root, fxDetail, rr)
	for _, fe := range fxDetail.Frameworks {
		if fe.Evidence != nil {
			t.Fatalf("no evidence must be attached when fx is shown; %s has %+v", fe.Framework, fe.Evidence)
		}
	}

	// Control: when manual IS shown, the broken copy does attach (so the gate, not a
	// missing copy, is what suppressed it above).
	manualDetail := &PipelineDetailEntry{
		TestCaseID: tcID,
		Framework:  "manual",
		Frameworks: []FrameworkEntry{{Framework: "manual"}, {Framework: "fx"}},
	}
	AttachEvidenceToDetailForRun(root, manualDetail, rr)
	if manualDetail.Frameworks[0].Evidence == nil || !manualDetail.Frameworks[0].Evidence.Broken() {
		t.Fatalf("with manual shown, the broken copy should attach as broken, got %+v", manualDetail.Frameworks[0].Evidence)
	}
}
