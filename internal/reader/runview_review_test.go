package reader

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// TestReadableExecutionRecord_RunValueTypes covers CODEX-001 (cycle 3): the run
// value is validated from the YAML node, so an unquoted number, boolean or date
// (which yaml.v3 would coerce to a string that slips past IsValidName) is a broken
// record, while a quoted string that satisfies the rule is accepted.
func TestReadableExecutionRecord_RunValueTypes(t *testing.T) {
	base := "schema_version: \"0.1\"\n" +
		"task_id: task-bbbb0001\n" +
		"framework: actual\n" +
		"adapter: act\n" +
		"run: %s\n" +
		"started_at: \"2026-12-01T10:00:00Z\"\n" +
		"completed_at: \"2026-12-01T10:00:00Z\"\n" +
		"results:\n" +
		"    - tc_id: tc-11111111\n" +
		"      outcome: pass\n" +
		"      message: hand-pass\n" +
		"      adapter: act\n"
	name := "task-bbbb0001--tc-11111111.results.yaml"

	// Accepted: quoted strings (including one that looks numeric).
	for _, good := range []string{`"a"`, `"123"`} {
		if _, err := readableExecutionRecord(writeTemp(t, name, fmt.Sprintf(base, good)), name); err != nil {
			t.Errorf("quoted run %s should be readable: %v", good, err)
		}
	}
	// Rejected: unquoted number, boolean, date.
	for _, bad := range []string{"123", "true", "2026-11-29"} {
		if _, err := readableExecutionRecord(writeTemp(t, name, fmt.Sprintf(base, bad)), name); err == nil {
			t.Errorf("unquoted run %q should be a broken record", bad)
		}
	}
}

// TestFolderSummaryForRun_ManualCoverageFromFile covers CODEX-001: under --run the
// manual-coverage counts come from the manual FILE (Owner Decision 7), while the
// executed/outcome counts come from the run. A recorded file with no run result
// counts as manual_recorded (not prepared); a primed file with a run result counts
// as manual_prepared (not recorded).
func TestFolderSummaryForRun_ManualCoverageFromFile(t *testing.T) {
	projectRoot := t.TempDir()
	tcDir := layout.TestCasesDir(projectRoot)

	testCases := []testCaseFrontmatter{
		{ID: "tc-44444444", SourceFile: filepath.Join(tcDir, "f", "tc-44444444.md")},
		{ID: "tc-55555555", SourceFile: filepath.Join(tcDir, "f", "tc-55555555.md")},
	}
	// Carrier Result is the RUN result: tc-44444444 has none under the run,
	// tc-55555555 passed under the run.
	carrier := map[string][]automationFrontmatter{
		"tc-44444444": {{TestCase: "tc-44444444", Framework: "manual", Status: "developed", Result: ""}},
		"tc-55555555": {{TestCase: "tc-55555555", Framework: "manual", Status: "developed", Result: "pass"}},
	}
	// Coverage override from the FILE: tc-44444444 is recorded, tc-55555555 primed.
	override := map[string]string{
		"tc-44444444": "recorded",
		"tc-55555555": "prepared",
	}

	entries := folderSummaryFromCarrier(projectRoot, testCases, "", carrier, map[string]bool{}, override)
	var f *FolderSummaryEntry
	for i := range entries {
		if entries[i].Folder == "f" {
			f = &entries[i]
		}
	}
	if f == nil {
		t.Fatal("folder f not found")
	}
	if f.ManualRecorded != 1 {
		t.Errorf("ManualRecorded = %d, want 1 (the recorded FILE, regardless of run)", f.ManualRecorded)
	}
	if f.ManualPrepared != 1 {
		t.Errorf("ManualPrepared = %d, want 1 (the primed FILE, regardless of run)", f.ManualPrepared)
	}
	// Outcome from the run: only tc-55555555 ran (pass).
	if f.Executed != 1 || f.Passing != 1 {
		t.Errorf("Executed/Passing = %d/%d, want 1/1 (from the run result)", f.Executed, f.Passing)
	}
}

// TestReadableExecutionRecord_MultiDocument covers CODEX-003: a *.results.yaml
// with more than one YAML document, or a malformed trailing document, is a broken
// record (Owner Decision 13), not silently accepted on its first document.
func TestReadableExecutionRecord_MultiDocument(t *testing.T) {
	good := `schema_version: "0.1"
task_id: task-bbbb0001
framework: actual
adapter: act
run: a
started_at: "2026-12-01T10:00:00Z"
completed_at: "2026-12-01T10:00:00Z"
results:
    - tc_id: tc-11111111
      outcome: pass
      message: hand-pass
      adapter: act
`
	name := "task-bbbb0001--tc-11111111.results.yaml"

	if _, err := readableExecutionRecord(writeTemp(t, name, good), name); err != nil {
		t.Fatalf("single valid document should be readable: %v", err)
	}
	if _, err := readableExecutionRecord(writeTemp(t, name, good+"---\n"+good), name); err == nil {
		t.Error("two valid documents should be a broken record")
	}
	if _, err := readableExecutionRecord(writeTemp(t, name, good+"---\nresults: [\n"), name); err == nil {
		t.Error("a malformed trailing document should be a broken record")
	}
}

func findFramework(entry PipelineEntry, name string) (FrameworkEntry, bool) {
	for _, fe := range entry.Frameworks {
		if fe.Framework == name {
			return fe, true
		}
	}
	return FrameworkEntry{}, false
}

// TestRunMode_ManualOnly_FrameworkManualSelects covers CLAUDE-001 / CODEX-003 for
// a manual-only test case: under --run with --framework manual, the manual result
// is selected and its result comes from the run record, not the manual file.
func TestRunMode_ManualOnly_FrameworkManualSelects(t *testing.T) {
	tc := testCaseFrontmatter{ID: "tc-44444444", Title: "m"}
	manual := &manualRecord{TestCaseID: "tc-44444444", Framework: "manual", Result: "pass",
		ArtefactPath: "gtms/manual/records/tc-44444444--manual.result.yaml"}
	overlay := map[string]overlayHit{
		overlayKey("tc-44444444", "manual"): {
			RunView: true, Result: "fail", Run: "a",
			ExecutedAt: "2026-12-01T10:00:00Z", RecordedAt: "2026-12-01T10:00:00Z",
			Adapter: "manual-execute", Summary: "a-fail",
		},
	}
	entry := buildPipelineEntry(t.TempDir(), tc, nil, overlay, manual, "manual", true, true)

	if entry.SelectedFramework != "manual" {
		t.Errorf("SelectedFramework = %q, want manual", entry.SelectedFramework)
	}
	// Result from the run (fail), not from the manual file (pass).
	if entry.LastResult != "fail" {
		t.Errorf("LastResult = %q, want fail (from the run record)", entry.LastResult)
	}
	fe, ok := findFramework(entry, "manual")
	if !ok {
		t.Fatal("no manual framework entry")
	}
	if fe.LastResultHere != "fail" || fe.Run != "a" {
		t.Errorf("manual entry = {%q, run %q}, want {fail, a}", fe.LastResultHere, fe.Run)
	}
	// Owner Decision 7: no status/git/env under --run.
	if fe.LastStatusHere != "" || fe.GitCommit != "" || fe.Environment != "" {
		t.Errorf("manual entry leaked a non-run field: status=%q git=%q env=%q", fe.LastStatusHere, fe.GitCommit, fe.Environment)
	}
}

// TestRunMode_Wired_FrameworkManualSelects covers CODEX-003 for a wired test case
// whose manual result file is gone: --framework manual still selects the manual
// result from the run record.
func TestRunMode_Wired_FrameworkManualSelects(t *testing.T) {
	tc := testCaseFrontmatter{ID: "tc-11111111", Title: "w"}
	wrecs := []*wiring.WiringRecord{{TestCase: "tc-11111111", Framework: "actual", Artefact: "gtms/scripts/x.yaml", Adapter: "act"}}
	overlay := map[string]overlayHit{
		overlayKey("tc-11111111", "manual"): {
			RunView: true, Result: "pass", Run: "a",
			ExecutedAt: "2026-12-01T10:00:00Z", RecordedAt: "2026-12-01T10:00:00Z",
			Adapter: "manual-execute", Summary: "a-pass",
		},
	}
	// manual = nil: the file is gone; the run record alone must make manual selectable.
	entry := buildPipelineEntry(t.TempDir(), tc, wrecs, overlay, nil, "manual", true, true)

	if !entry.Wired {
		t.Fatal("entry should be wired")
	}
	if entry.SelectedFramework != "manual" {
		t.Errorf("SelectedFramework = %q, want manual", entry.SelectedFramework)
	}
	if entry.LastResult != "pass" {
		t.Errorf("LastResult = %q, want pass (from the run record)", entry.LastResult)
	}
}

// TestRunMode_PrimedNotRun_KeepsManualState covers CLAUDE-002: a manual-only test
// case primed/recorded in the file but with no record in the run keeps its
// automate/manual-coverage state (Owner Decision 7); only the result is "not run".
func TestRunMode_PrimedNotRun_KeepsManualState(t *testing.T) {
	tc := testCaseFrontmatter{ID: "tc-44444444", Title: "m"}
	manual := &manualRecord{TestCaseID: "tc-44444444", Framework: "manual", Result: "pass",
		ArtefactPath: "gtms/manual/records/tc-44444444--manual.result.yaml"}
	overlay := map[string]overlayHit{} // no record under the run for this TC

	entry := buildPipelineEntry(t.TempDir(), tc, nil, overlay, manual, "", false, true)

	if entry.AutomateStatus != "manual" {
		t.Errorf("AutomateStatus = %q, want manual (automate state unchanged by --run)", entry.AutomateStatus)
	}
	if entry.ManualCoverage != "recorded" {
		t.Errorf("ManualCoverage = %q, want recorded (from the manual file)", entry.ManualCoverage)
	}
	if !entry.ManualReady {
		t.Error("ManualReady should be true (the manual file exists)")
	}
	// CLAUDE-001 / CODEX-002 (cycle 2): Framework is set so the renderer shows
	// "not run" (a framework the row represents with no run result), not an em-dash.
	if entry.Framework != "manual" {
		t.Errorf("Framework = %q, want manual (so the row renders 'not run')", entry.Framework)
	}
	if entry.LastResult != "none" {
		t.Errorf("LastResult = %q, want none (not run under this run)", entry.LastResult)
	}
	fe, ok := findFramework(entry, "manual")
	if !ok {
		t.Fatal("no manual framework entry")
	}
	if fe.LastResultHere != "" {
		t.Errorf("manual entry LastResultHere = %q, want empty (not run)", fe.LastResultHere)
	}
}

// TestLoadRunResults_ExecutionDirSymlinkRefused covers CODEX-002: a gtms/execution
// that is a symlink pointing outside the project is refused, not followed.
func TestLoadRunResults_ExecutionDirSymlinkRefused(t *testing.T) {
	projectRoot := t.TempDir()
	outside := t.TempDir()
	// A readable record lives OUTSIDE the project; following the symlink would read it.
	writeExecRecord(t, outside, recSpec{"task-aaaa0001", "tc-11111111", "actual", "a", "2026-12-01T10:00:00Z", "", "pass", "a-pass"})

	link := filepath.Join(projectRoot, "gtms", "execution")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not permitted on this platform/account: %v", err)
	}

	_, err := LoadRunResults(projectRoot, "a")
	if err == nil {
		t.Fatal("expected a refusal for a gtms/execution symlinked outside the project")
	}
}
