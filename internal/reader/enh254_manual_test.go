package reader

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ENH-254: the manual selector orders committed execution records by the TIME THE TEST RAN
// (a row's executed_at when present), not by the recorded completed_at -- the view part of
// AC18 and the order the spec delegates to Go (tc-60ce4ff3 Notes).

func writeManualExecutionRecordWithExecutedAt(t *testing.T, root, taskID, tc, outcome, completedAt, executedAt string) {
	t.Helper()
	rel := filepath.Join("gtms/execution", taskID+"--"+tc+".results.yaml")
	body := "schema_version: \"0.1\"\n" +
		"task_id: " + taskID + "\n" +
		"framework: manual\n" +
		"completed_at: " + completedAt + "\n" +
		"results:\n" +
		"  - tc_id: " + tc + "\n" +
		"    outcome: " + outcome + "\n"
	if executedAt != "" {
		body += "    executed_at: " + executedAt + "\n"
	}
	writeFile(t, root, rel, body)
}

func TestENH254_ManualSelectorOrdersByTimeRan(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// Record A was RECORDED later (completed_at 2026-11-30) but its test RAN earlier
	// (executed_at 2026-11-20). Record B was recorded earlier (2026-11-29) but ran later
	// (executed_at 2026-11-26). By the time the test ran, B wins.
	writeManualExecutionRecordWithExecutedAt(t, root, "task-aaaa1111", "tc-manualord", "pass", "2026-11-30T09:00:00Z", "2026-11-20T17:07:00Z")
	writeManualExecutionRecordWithExecutedAt(t, root, "task-bbbb2222", "tc-manualord", "pass", "2026-11-29T09:00:00Z", "2026-11-26T17:07:00Z")

	runAt, _, execAt, _ := manualExecutionLastRunAt(root, "tc-manualord", "pass")
	assert.Equal(t, "2026-11-26T17:07:00Z", execAt,
		"the winner is the record whose test RAN latest, not the one recorded latest")
	assert.Equal(t, "2026-11-29T09:00:00Z", runAt,
		"runAt is the winning record's recorded time (completed_at), canonicalised")
}

// The manual outcome always comes from the manual result file (CON-020). Decision 4's rule
// only picks among the execution records that match the file's current outcome; a record
// with another outcome is never chosen, even when its test ran later (REV-316 CODEX-004,
// dismissed; ENH-254 Decision 4 clarification).
func TestENH254_ManualSelectorIgnoresRecordsWithAnotherOutcome(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// A pass that ran on 26 Nov, then a fail that ran on 20 Nov loaded afterwards; the
	// result file now says fail.
	writeManualExecutionRecordWithExecutedAt(t, root, "task-eeee1111", "tc-crossout", "pass", "2026-11-30T09:00:00Z", "2026-11-26T17:07:00Z")
	writeManualExecutionRecordWithExecutedAt(t, root, "task-ffff2222", "tc-crossout", "fail", "2026-11-30T09:05:00Z", "2026-11-20T17:07:00Z")

	runAt, _, execAt, _ := manualExecutionLastRunAt(root, "tc-crossout", "fail")
	assert.Equal(t, "2026-11-20T17:07:00Z", execAt,
		"only records matching the file's outcome are ranked; the later-run pass is not chosen")
	assert.Equal(t, "2026-11-30T09:05:00Z", runAt, "times come from the winning fail record")
}

func TestENH254_ManualSelectorNoExecutedAtFallsBackToCompleted(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")

	// Neither record carries executed_at: the time the test ran falls back to completed_at,
	// so the later completed_at wins and execAt stays empty (a live, unloaded result).
	writeManualExecutionRecordWithExecutedAt(t, root, "task-cccc1111", "tc-noexec", "pass", "2026-11-20T09:00:00Z", "")
	writeManualExecutionRecordWithExecutedAt(t, root, "task-dddd2222", "tc-noexec", "pass", "2026-11-26T09:00:00Z", "")

	runAt, _, execAt, _ := manualExecutionLastRunAt(root, "tc-noexec", "pass")
	assert.Empty(t, execAt, "no supplied time -> no executed_at")
	assert.Equal(t, "2026-11-26T09:00:00Z", runAt, "falls back to the later completed_at")
}
