package reader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// ENH-265 AC13: the evidence shown for a run is that of the result the run shows,
// at every level of the ENH-254 order. The order itself is resulttime.More; this
// test pins that the chosen execution record's own manual-result copy (found by
// the record's name) is the one the --run reader points at, for the order levels
// the CLI cannot set up reliably.

func enh265WriteRecordAndCopy(t *testing.T, root, taskID, tcID, run, outcome, executedAt, completedAt, note string) {
	t.Helper()
	rf := &execution.ResultsFile{
		SchemaVersion: "0.1",
		TaskID:        taskID,
		Framework:     "manual",
		Adapter:       "manual-execute",
		Run:           run,
		StartedAt:     "2026-11-01T00:00:00Z",
		CompletedAt:   completedAt,
		Artefact:      "gtms/manual/records/" + tcID + "--manual.result.yaml",
		Results: []execution.TestResult{
			{TCID: tcID, Outcome: outcome, ExecutedAt: executedAt, Adapter: "manual-execute"},
		},
	}
	if _, err := execution.Write(root, rf); err != nil {
		t.Fatal(err)
	}
	copyPath, err := execution.ManualResultFilePath(root, taskID, tcID)
	if err != nil {
		t.Fatal(err)
	}
	result := outcome
	body := "test_case_id: " + tcID + "\n" +
		"test_case_hash: 0123456789abcdef\n" +
		"framework: manual\n" +
		"result: " + result + "\n" +
		"run: \"" + run + "\"\n" +
		"steps:\n  - step: \"1\"\n    name: \"Open the basket\"\n    status: " + result + "\n    notes: \"" + note + "\"\n"
	if err := os.WriteFile(copyPath, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func enh265ChosenCopyRel(t *testing.T, root, tcID string) string {
	t.Helper()
	rr, err := LoadRunResults(root, "r")
	if err != nil {
		t.Fatal(err)
	}
	hit, ok := rr.overlay[overlayKey(tcID, "manual")]
	if !ok || !hit.RunView {
		t.Fatal("no manual run hit")
	}
	return hit.EvidenceCopyRel
}

func TestENH265_EvidenceFollowsShownResult_AllOrderLevels(t *testing.T) {
	tcID := "tc-11112222"
	type rec struct {
		task, outcome, executed, completed, note string
	}
	cases := []struct {
		name    string
		a, b    rec
		winTask string // the task whose copy must be chosen
	}{
		{
			name:    "later-executed-wins",
			a:       rec{"task-aaaa0001", "pass", "2026-11-10T10:00:00Z", "2026-11-10T10:00:00Z", "EARLIER"},
			b:       rec{"task-aaaa0002", "fail", "2026-11-20T10:00:00Z", "2026-11-20T10:00:00Z", "LATER"},
			winTask: "task-aaaa0002",
		},
		{
			name:    "equal-executed-later-recorded-wins",
			a:       rec{"task-bbbb0001", "pass", "2026-11-15T10:00:00Z", "2026-11-16T10:00:00Z", "RECORDED-EARLIER"},
			b:       rec{"task-bbbb0002", "fail", "2026-11-15T10:00:00Z", "2026-11-17T10:00:00Z", "RECORDED-LATER"},
			winTask: "task-bbbb0002",
		},
		{
			name:    "full-tie-nonpass-wins",
			a:       rec{"task-cccc0001", "pass", "2026-11-15T10:00:00Z", "2026-11-15T10:00:00Z", "A-PASS"},
			b:       rec{"task-cccc0002", "fail", "2026-11-15T10:00:00Z", "2026-11-15T10:00:00Z", "B-FAIL"},
			winTask: "task-cccc0002",
		},
		{
			name:    "equal-outcome-greater-task-wins",
			a:       rec{"task-dddd0001", "pass", "2026-11-15T10:00:00Z", "2026-11-15T10:00:00Z", "A"},
			b:       rec{"task-dddd0002", "pass", "2026-11-15T10:00:00Z", "2026-11-15T10:00:00Z", "B"},
			winTask: "task-dddd0002",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(layout.ExecutionDir(root), 0755); err != nil {
				t.Fatal(err)
			}
			enh265WriteRecordAndCopy(t, root, c.a.task, tcID, "r", c.a.outcome, c.a.executed, c.a.completed, c.a.note)
			enh265WriteRecordAndCopy(t, root, c.b.task, tcID, "r", c.b.outcome, c.b.executed, c.b.completed, c.b.note)
			got := enh265ChosenCopyRel(t, root, tcID)
			wantSuffix := c.winTask + execution.ManualResultFileSuffix(tcID)
			if !strings.HasSuffix(filepath.ToSlash(got), wantSuffix) {
				t.Fatalf("%s: chosen copy %q should end %q", c.name, got, wantSuffix)
			}
		})
	}
}
