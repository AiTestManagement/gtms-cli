package reader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// recSpec is a hand-written execution record for the run-reader tests. An empty
// executed leaves the executed_at line off the row.
type recSpec struct {
	taskID    string
	tc        string
	framework string
	run       string
	completed string
	executed  string
	outcome   string
	message   string
}

func writeExecRecord(t *testing.T, dir string, r recSpec) {
	t.Helper()
	execLine := ""
	if r.executed != "" {
		execLine = "      executed_at: \"" + r.executed + "\"\n"
	}
	content := "schema_version: \"0.1\"\n" +
		"task_id: " + r.taskID + "\n" +
		"framework: " + r.framework + "\n" +
		"adapter: act\n" +
		"run: " + r.run + "\n" +
		"started_at: \"" + r.completed + "\"\n" +
		"completed_at: \"" + r.completed + "\"\n" +
		"results:\n" +
		"    - tc_id: " + r.tc + "\n" +
		"      outcome: " + r.outcome + "\n" +
		execLine +
		"      message: " + r.message + "\n" +
		"      adapter: act\n"
	path := filepath.Join(dir, r.taskID+"--"+r.tc+".results.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing record %s: %v", path, err)
	}
}

func execDir(t *testing.T) (projectRoot, dir string) {
	t.Helper()
	projectRoot = t.TempDir()
	dir = layout.ExecutionDir(projectRoot)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir execution: %v", err)
	}
	return projectRoot, dir
}

// TestLoadRunResults_SelectionOrder mirrors tc-17765b9d: within a run the shown
// record follows the ENH-254 order (time ran, then recorded time, then non-pass
// over pass, then greatest task ID), and records of other runs never take part.
func TestLoadRunResults_SelectionOrder(t *testing.T) {
	projectRoot, dir := execDir(t)

	recs := []recSpec{
		{"task-aaaa0001", "tc-11111111", "actual", "t1", "2026-12-01T10:00:00Z", "", "pass", "t1-early"},
		{"task-aaaa0002", "tc-11111111", "actual", "t1", "2026-12-01T10:00:05Z", "", "fail", "t1-late"},
		{"task-aaaa0003", "tc-11111111", "actual", "t2", "2026-12-01T10:00:00Z", "2026-11-20T09:00:00Z", "pass", "t2-ran-first"},
		{"task-aaaa0004", "tc-11111111", "actual", "t2", "2026-12-01T09:00:00Z", "2026-11-21T09:00:00Z", "fail", "t2-ran-last"},
		{"task-aaaa0005", "tc-11111111", "actual", "t3", "2026-12-01T10:00:00Z", "2026-11-20T09:00:00Z", "pass", "t3-first"},
		{"task-aaaa0006", "tc-11111111", "actual", "t3", "2026-12-01T10:00:07Z", "2026-11-20T09:00:00Z", "pass", "t3-second"},
		{"task-aaaa0007", "tc-11111111", "actual", "t4", "2026-12-01T10:00:00Z", "", "fail", "t4-fail"},
		{"task-ffff0008", "tc-11111111", "actual", "t4", "2026-12-01T10:00:00Z", "", "pass", "t4-pass"},
		{"task-aaaa0009", "tc-11111111", "actual", "t5", "2026-12-01T10:00:00Z", "", "pass", "t5-low"},
		{"task-ffff000a", "tc-11111111", "actual", "t5", "2026-12-01T10:00:00Z", "", "pass", "t5-high"},
		{"task-aaaa000b", "tc-11111111", "actual", "t6", "2026-12-01T10:00:00Z", "", "pass", "t6-live"},
		{"task-aaaa000c", "tc-11111111", "actual", "t6", "2026-12-01T11:00:00Z", "2026-11-20T09:00:00Z", "fail", "t6-loaded"},
		{"task-ffff000d", "tc-11111111", "actual", "zz", "2026-12-02T10:00:00Z", "", "error", "zz-other-run"},
	}
	for _, r := range recs {
		writeExecRecord(t, dir, r)
	}

	key := overlayKey("tc-11111111", "actual")
	want := map[string]string{
		"t1": "t1-late",
		"t2": "t2-ran-last",
		"t3": "t3-second",
		"t4": "t4-fail",
		"t5": "t5-high",
		"t6": "t6-live",
		"zz": "zz-other-run",
	}
	for run, summary := range want {
		rr, err := LoadRunResults(projectRoot, run)
		if err != nil {
			t.Fatalf("run %s: unexpected error: %v", run, err)
		}
		if !rr.Found() {
			t.Fatalf("run %s: expected found", run)
		}
		hit, ok := rr.overlay[key]
		if !ok {
			t.Fatalf("run %s: no overlay hit", run)
		}
		if hit.Summary != summary {
			t.Errorf("run %s: chosen summary = %q, want %q", run, hit.Summary, summary)
		}
		if !hit.RunView {
			t.Errorf("run %s: hit should be RunView", run)
		}
	}
}

// TestLoadRunResults_UntrustedTimes mirrors tc-2044b3e6: an untrusted executed_at
// ranks its record below a trusted one, never stops the command, and is never
// shown; exactly 5 minutes after completed is trusted; and when no record has a
// trusted time one is still chosen by recorded time.
func TestLoadRunResults_UntrustedTimes(t *testing.T) {
	projectRoot, dir := execDir(t)

	recs := []recSpec{
		{"task-aaaa0011", "tc-11111111", "actual", "u1", "2026-12-01T12:00:00Z", "yesterday", "fail", "u1-unreadable"},
		{"task-aaaa0012", "tc-11111111", "actual", "u1", "2026-12-01T09:00:00Z", "", "pass", "u1-trusted"},
		{"task-aaaa0013", "tc-11111111", "actual", "u2", "2026-12-01T10:00:00Z", "2026-12-01T10:05:01Z", "fail", "u2-over"},
		{"task-aaaa0014", "tc-11111111", "actual", "u2", "2026-12-01T08:00:00Z", "", "pass", "u2-trusted"},
		{"task-aaaa0015", "tc-11111111", "actual", "u3", "2026-12-01T10:00:00Z", "2026-12-01T10:05:00Z", "fail", "u3-exact"},
		{"task-aaaa0016", "tc-11111111", "actual", "u3", "2026-12-01T10:04:00Z", "", "pass", "u3-other"},
		{"task-aaaa0017", "tc-11111111", "actual", "u4", "2026-12-01T10:00:00Z", "yesterday", "pass", "u4-only"},
		{"task-aaaa0018", "tc-11111111", "actual", "u5", "2026-12-01T10:00:00Z", "yesterday", "pass", "u5-first"},
		{"task-aaaa0019", "tc-11111111", "actual", "u5", "2026-12-01T11:00:00Z", "2030-01-01T00:00:00Z", "pass", "u5-second"},
	}
	for _, r := range recs {
		writeExecRecord(t, dir, r)
	}

	key := overlayKey("tc-11111111", "actual")
	cases := []struct {
		run              string
		summary          string
		lastExecuted     string // "" means the hit must show no time ran
		lastRecorded     string
		forbidInExecuted string
	}{
		{"u1", "u1-trusted", "2026-12-01T09:00:00Z", "", ""},
		{"u2", "u2-trusted", "2026-12-01T08:00:00Z", "", ""},
		{"u3", "u3-exact", "2026-12-01T10:05:00Z", "2026-12-01T10:00:00Z", ""},
		{"u4", "u4-only", "", "2026-12-01T10:00:00Z", "yesterday"},
		{"u5", "u5-second", "", "2026-12-01T11:00:00Z", "yesterday"},
	}
	for _, c := range cases {
		rr, err := LoadRunResults(projectRoot, c.run)
		if err != nil {
			t.Fatalf("run %s: unexpected error: %v", c.run, err)
		}
		hit := rr.overlay[key]
		if hit.Summary != c.summary {
			t.Errorf("run %s: summary = %q, want %q", c.run, hit.Summary, c.summary)
		}
		// ExecutedAt is the overlay's "time ran"; "" when untrusted-or-absent in a way
		// that leaves no displayed time ran. RecordedAt is always the completed time.
		if c.lastExecuted == "" {
			// For u4/u5 the time ran must not be the untrusted supplied value; the
			// display rule leaves ExecutedAt empty and RecordedAt = completed.
			if hit.ExecutedAt != "" {
				t.Errorf("run %s: ExecutedAt = %q, want empty (untrusted)", c.run, hit.ExecutedAt)
			}
			if hit.RecordedAt != c.lastRecorded {
				t.Errorf("run %s: RecordedAt = %q, want %q", c.run, hit.RecordedAt, c.lastRecorded)
			}
		} else {
			if hit.ExecutedAt != c.lastExecuted {
				t.Errorf("run %s: ExecutedAt = %q, want %q", c.run, hit.ExecutedAt, c.lastExecuted)
			}
		}
	}
}

// TestLoadRunResults_FoundAndMissing: a name no record carries is not found; a
// name any record carries is found even when a scope has no result under it.
func TestLoadRunResults_FoundAndMissing(t *testing.T) {
	projectRoot, dir := execDir(t)
	writeExecRecord(t, dir, recSpec{"task-aaaa0001", "tc-11111111", "actual", "a", "2026-12-01T10:00:00Z", "", "pass", "a-pass"})

	rr, err := LoadRunResults(projectRoot, "a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rr.Found() {
		t.Errorf("run a should be found")
	}
	rr2, err := LoadRunResults(projectRoot, "nope")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rr2.Found() {
		t.Errorf("run nope should not be found")
	}
	// No execution dir at all -> not found, no error.
	empty := t.TempDir()
	rr3, err := LoadRunResults(empty, "a")
	if err != nil {
		t.Fatalf("unexpected error on empty project: %v", err)
	}
	if rr3.Found() {
		t.Errorf("run a should not be found in an empty project")
	}
}

// TestReadableExecutionRecord_BrokenForms covers the Decision 13 list: every
// broken form stops the command with a RunRecordError naming the file.
func TestReadableExecutionRecord_BrokenForms(t *testing.T) {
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

	// Sanity: the good record is readable.
	if _, err := readableExecutionRecord(writeTemp(t, name, good), name); err != nil {
		t.Fatalf("good record should be readable: %v", err)
	}

	broken := map[string]string{
		"invalid YAML":         "results: [",
		"unknown schema":       replace(good, `schema_version: "0.1"`, `schema_version: "9.9"`),
		"no task_id":           removeLine(good, "task_id:"),
		"no framework":         removeLine(good, "framework:"),
		"no top-level adapter": removeFirst(good, "adapter: act\n"),
		"no completed_at":      removeLine(good, "completed_at:"),
		"completed not a time": replace(good, `completed_at: "2026-12-01T10:00:00Z"`, `completed_at: "soon"`),
		"no result row":        replace(good, "results:\n    - tc_id: tc-11111111\n      outcome: pass\n      message: hand-pass\n      adapter: act\n", "results: []\n"),
		"two result rows":      good + "    - tc_id: tc-11111111\n      outcome: pass\n      message: again\n      adapter: act\n",
		"unknown outcome":      replace(good, "outcome: pass", "outcome: maybe"),
		"bad run name":         replace(good, "run: a", `run: "Bad Name"`),
		"task id mismatch":     replace(good, "task_id: task-bbbb0001", "task_id: task-cccc0002"),
		"tc id mismatch":       replace(good, "tc_id: tc-11111111", "tc_id: tc-22222222"),
	}
	for label, body := range broken {
		if _, err := readableExecutionRecord(writeTemp(t, name, body), name); err == nil {
			t.Errorf("%s: expected a readability error, got nil", label)
		}
	}
}

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	return p
}

func replace(s, old, newStr string) string { return strings.Replace(s, old, newStr, 1) }

func removeLine(s, prefix string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), prefix) {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// removeFirst removes the first exact occurrence of sub.
func removeFirst(s, sub string) string { return strings.Replace(s, sub, "", 1) }
