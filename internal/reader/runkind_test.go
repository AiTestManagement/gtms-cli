package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// TestClassifyRun walks the Decision 20 table through the one rule (Decision 21),
// the unknown case included.
func TestClassifyRun(t *testing.T) {
	cases := []struct {
		adapter   string
		framework string
		wantKind  string
		wantLabel string
	}{
		{"manual-execute", "manual", "person", "manual"},
		{"manual-execute-script", "manual", "person", "manual"},
		{"agent-execute", "manual", "agent", "agent"},
		{"agent-execute-script", "manual", "agent", "agent"},
		{"import-junit", "playwright", "import", "playwright, imported"},
		{"import-junit", "fx", "import", "fx, imported"},
		{"act", "shell", "script", "shell"},
		{"playwright-run", "playwright", "script", "playwright"},
		{"mm", "manual", "", "manual"}, // adapter outside the four, under manual (AC7j)
		{"", "manual", "", "manual"},   // no adapter yet, under manual
	}
	for _, c := range cases {
		gotKind, gotLabel := classifyRun(c.adapter, c.framework)
		if gotKind != c.wantKind || gotLabel != c.wantLabel {
			t.Errorf("classifyRun(%q,%q) = (%q,%q), want (%q,%q)",
				c.adapter, c.framework, gotKind, gotLabel, c.wantKind, c.wantLabel)
		}
	}
}

// TestClassifyRunParityWithReservedNames cross-checks the four prime-path names
// classifyRun knows against the reader's parity copy of the Mode 3 list, so the two
// cannot drift apart. isReservedMode3ExecuteAdapter is itself source-shape-tied to
// adapter.IsMode3ExecuteAdapterName (bug210_mode3_parity_source_shape_test.go).
func TestClassifyRunParityWithReservedNames(t *testing.T) {
	for _, name := range []string{"manual-execute", "agent-execute", "manual-execute-script", "agent-execute-script"} {
		if !isReservedMode3ExecuteAdapter(name) {
			t.Errorf("%q is not a reserved Mode 3 adapter but classifyRun treats it as a prime-path kind", name)
		}
		if kind, _ := classifyRun(name, "manual"); kind == "" {
			t.Errorf("classifyRun(%q,\"manual\") returned unknown kind; expected person/agent", name)
		}
	}
	// A non-member under manual is unknown.
	if kind, _ := classifyRun("mm", "manual"); kind != "" {
		t.Errorf("classifyRun(\"mm\",\"manual\") kind = %q, want unknown", kind)
	}
}

// --- matchPrimePathRecord (Decision 16) ---

// writeRecordAndCopy writes a committed execution record and (optionally) its kept
// copy under projectRoot/gtms/execution, returning the copy's intended content so a
// caller can write a matching or diverging live result file.
func writeRecordAndCopy(t *testing.T, root, taskID, tcID, framework, adapter, executedBy, run, outcome, completedAt string, copyBody string) {
	t.Helper()
	rf := &execution.ResultsFile{
		SchemaVersion: "0.1",
		TaskID:        taskID,
		Framework:     framework,
		Adapter:       adapter,
		ExecutedBy:    executedBy,
		Run:           run,
		StartedAt:     completedAt,
		CompletedAt:   completedAt,
		Results:       []execution.TestResult{{TCID: tcID, Outcome: outcome}},
	}
	if _, err := execution.Write(root, rf); err != nil {
		t.Fatalf("write record: %v", err)
	}
	if copyBody != "" {
		copyPath := filepath.Join(layout.ExecutionDir(root), taskID+execution.ManualResultFileSuffix(tcID))
		if err := os.WriteFile(copyPath, []byte(copyBody), 0644); err != nil {
			t.Fatalf("write copy: %v", err)
		}
	}
}

// manualBody builds a manual result file / copy body. hash is the test_case_hash value.
func manualBody(tcID, hash, run, result string) string {
	body := "test_case_id: " + tcID + "\n" +
		"test_case_hash: " + hash + "\n" +
		"framework: manual\n" +
		"result: " + result + "\n"
	if run != "" {
		body += "run: " + run + "\n"
	}
	body += "steps:\n  - step: \"1\"\n    name: do a thing\n    status: pass\n    notes: \"\"\n"
	return body
}

func writeLive(t *testing.T, root, tcID, body string) string {
	t.Helper()
	dir := filepath.Join(root, layout.Current().Manual, "records")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir manual: %v", err)
	}
	p := filepath.Join(dir, tcID+"--manual.result.yaml")
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("write live: %v", err)
	}
	return p
}

func TestMatchPrimePathRecord_MatchesAndReportsAdapterAndName(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude-opus-5-5", "n1", "pass", "2026-12-07T02:10:00Z", body)
	live := writeLive(t, root, tcID, body)

	adapter, name, ok := matchPrimePathRecord(root, tcID, live)
	if !ok || adapter != "agent-execute" || name != "claude-opus-5-5" {
		t.Fatalf("got (%q,%q,%v), want (agent-execute, claude-opus-5-5, true)", adapter, name, ok)
	}
}

func TestMatchPrimePathRecord_OnlyHashLineDiffersStillMatches(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	// Live file differs only in test_case_hash (as gtms prime --update-hash leaves it).
	live := writeLive(t, root, tcID, manualBody(tcID, "bbbbbbbbbbbbbbbb", "n1", "pass"))

	if _, _, ok := matchPrimePathRecord(root, tcID, live); !ok {
		t.Fatal("expected a match when only test_case_hash differs (AC7i)")
	}
}

func TestMatchPrimePathRecord_OtherLineDifferNoMatch(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	// A line other than test_case_hash changed (a step name): no match (AC7b/AC7i).
	live := writeLive(t, root, tcID, copyBody+"edited: afterwards\n")

	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("expected no match when a line other than test_case_hash differs")
	}
}

func TestMatchPrimePathRecord_NonManualFrameworkNeverMatches(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	// Record framework is shell, even though a matching copy sits beside it.
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "shell", "act", "x", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	live := writeLive(t, root, tcID, copyBody)

	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("a record whose framework is not manual must never match (Decision 16)")
	}
}

func TestMatchPrimePathRecord_MissingCopyPassedOver(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	// No copy written.
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", "")
	live := writeLive(t, root, tcID, body)

	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("a record with no kept copy must be passed over (AC7h)")
	}
}

// TestPrimeRecordIndex_SharedIndexMatchesOneOffForEveryTC shows the peer-review
// advisory fix: gtms/execution is listed once per command (one newPrimeRecordIndex
// build groups every prime-path test case's record), and matching through that
// shared index gives the same (adapter, name, ok) as the per-test-case one-off form
// -- so behaviour does not change.
func TestPrimeRecordIndex_SharedIndexMatchesOneOffForEveryTC(t *testing.T) {
	root := t.TempDir()
	type seed struct{ tc, task, adapter, name string }
	seeds := []seed{
		{"tc-11111111", "task-aaaaaaaa", "agent-execute", "claude-opus-5-5"},
		{"tc-22222222", "task-bbbbbbbb", "manual-execute", "Sam Tester"},
		{"tc-33333333", "task-cccccccc", "agent-execute-script", "nightly-bot-7"},
	}
	lives := map[string]string{}
	for _, s := range seeds {
		body := manualBody(s.tc, "aaaaaaaaaaaaaaaa", "n1", "pass")
		writeRecordAndCopy(t, root, s.task, s.tc, "manual", s.adapter, s.name, "n1", "pass", "2026-12-07T02:10:00Z", body)
		lives[s.tc] = writeLive(t, root, s.tc, body)
	}

	// One listing covers every prime-path test case in the view.
	idx := newPrimeRecordIndex(root)
	if len(idx.byTC) != len(seeds) {
		t.Fatalf("one newPrimeRecordIndex build grouped %d test cases, want %d", len(idx.byTC), len(seeds))
	}

	// The shared index gives the same result as a per-test-case one-off match.
	for _, s := range seeds {
		sa, sn, sok := idx.match(s.tc, lives[s.tc])
		oa, on, ook := matchPrimePathRecord(root, s.tc, lives[s.tc])
		if sa != oa || sn != on || sok != ook {
			t.Fatalf("%s: shared index (%q,%q,%v) != one-off (%q,%q,%v)", s.tc, sa, sn, sok, oa, on, ook)
		}
		if !sok || sa != s.adapter || sn != s.name {
			t.Fatalf("%s: shared index gave (%q,%q,%v), want (%q,%q,true)", s.tc, sa, sn, sok, s.adapter, s.name)
		}
	}
}

func TestMatchPrimePathRecord_LatestAmongIdenticalCopiesWins(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	body := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	// Two records, identical copies, person earlier, agent later -> later wins (AC7g).
	writeRecordAndCopy(t, root, "task-11111111", tcID, "manual", "manual-execute", "Priya", "n1", "pass", "2026-12-07T02:10:00Z", body)
	writeRecordAndCopy(t, root, "task-22222222", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:12:00Z", body)
	live := writeLive(t, root, tcID, body)

	adapter, name, ok := matchPrimePathRecord(root, tcID, live)
	if !ok || adapter != "agent-execute" || name != "claude" {
		t.Fatalf("got (%q,%q,%v), want the later agent record (agent-execute, claude, true)", adapter, name, ok)
	}
}

// --- BUG-258: the three drift lines an execute appends are GTMS's own, so a
// drift-warned prime-path result still matches its kept copy. ---

// withDriftLines appends the three drift lines in the BUILT-IN adapter layout: no
// blank line before the block (internal/adapter/builtin_action.go).
func withDriftLines(body string) string {
	return body +
		"drift-detected: true\n" +
		"drift-detected-at: 2026-12-07T02:11:00Z\n" +
		"test_case_hash_at_execute: cccccccccccccccc\n"
}

// withScriptDriftLines appends the three drift lines in the SCRIPT adapter layout:
// a blank line precedes the block, as the scaffolded scripts write it
// (`printf '\ndrift-detected: true\n'`, internal/scaffold/templates.go). BUG-258
// round 2: the match must ignore that blank line too.
func withScriptDriftLines(body string) string {
	return body +
		"\ndrift-detected: true\n" +
		"drift-detected-at: 2026-12-07T02:11:00Z\n" +
		"test_case_hash_at_execute: cccccccccccccccc\n"
}

// TestMatchPrimePathRecord_DriftLinesOnLiveStillMatches: the kept copy was taken
// before the adapter ran, so it has no drift lines; the live file gained them. The
// match must still succeed and report the recording adapter and name (AC1), for the
// built-in person/agent layout AND the script layout (blank line before the block).
// Fixing the agent-script case to use the real script layout is the BUG-258 round-2
// fix of the existing unit fixture, which previously used the built-in layout.
func TestMatchPrimePathRecord_DriftLinesOnLiveStillMatches(t *testing.T) {
	cases := []struct {
		name           string
		adapter        string
		executedBy     string
		driftFmt       func(string) string
		wantAdapter    string
		wantExecutedBy string
	}{
		{"agent", "agent-execute", "claude-opus-5-5", withDriftLines, "agent-execute", "claude-opus-5-5"},
		{"person", "manual-execute", "Sam Tester", withDriftLines, "manual-execute", "Sam Tester"},
		{"agent-script", "agent-execute-script", "nightly-bot-7", withScriptDriftLines, "agent-execute-script", "nightly-bot-7"},
		{"person-script", "manual-execute-script", "Sam Tester", withScriptDriftLines, "manual-execute-script", "Sam Tester"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			tcID := "tc-11111111"
			copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
			writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", c.adapter, c.executedBy, "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
			// Live file is the copy plus the three drift lines the execute appended.
			live := writeLive(t, root, tcID, c.driftFmt(copyBody))

			adapter, name, ok := matchPrimePathRecord(root, tcID, live)
			if !ok || adapter != c.wantAdapter || name != c.wantExecutedBy {
				t.Fatalf("got (%q,%q,%v), want (%q,%q,true)", adapter, name, ok, c.wantAdapter, c.wantExecutedBy)
			}
		})
	}
}

// TestMatchPrimePathRecord_ScriptDriftTwiceStillMatches: a second drift-warned execute
// with a script adapter removes only the old drift lines, not the old blank line, so a
// second blank line accumulates. The match must still succeed (BUG-258 round 2 (a)).
func TestMatchPrimePathRecord_ScriptDriftTwiceStillMatches(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute-script", "nightly-bot-7", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	// Two blank lines before the block, as two script executes in a row leave.
	live := writeLive(t, root, tcID, copyBody+"\n\ndrift-detected: true\ndrift-detected-at: 2026-12-07T02:12:00Z\ntest_case_hash_at_execute: cccccccccccccccc\n")

	if _, _, ok := matchPrimePathRecord(root, tcID, live); !ok {
		t.Fatal("expected a match after two script drift executes (accumulated blank lines, BUG-258 round 2)")
	}
}

// TestMatchPrimePathRecord_CopyEndsWithBlankLineStillMatches: a result file already
// ending in a blank line when stamped (so its kept copy does too) still matches after a
// drift-warned execute (BUG-258 round 2 (b)).
func TestMatchPrimePathRecord_CopyEndsWithBlankLineStillMatches(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass") + "\n" // trailing blank line
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "manual-execute-script", "Sam Tester", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	live := writeLive(t, root, tcID, withScriptDriftLines(copyBody))

	if _, _, ok := matchPrimePathRecord(root, tcID, live); !ok {
		t.Fatal("expected a match when the stamped file already ended with a blank line (BUG-258 round 2)")
	}
}

// TestMatchPrimePathRecord_DriftAndHashDifferStillMatches: both the test_case_hash
// line AND the three drift lines differ between the live file and the copy. All four
// are GTMS-maintained, so the match still succeeds (AC1/AC3 together).
func TestMatchPrimePathRecord_DriftAndHashDifferStillMatches(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	// Live file has a different hash (as --update-hash leaves it) and the drift lines.
	live := writeLive(t, root, tcID, withDriftLines(manualBody(tcID, "bbbbbbbbbbbbbbbb", "n1", "pass")))

	if _, _, ok := matchPrimePathRecord(root, tcID, live); !ok {
		t.Fatal("expected a match when only the four GTMS-maintained lines differ (BUG-258)")
	}
}

// TestMatchPrimePathRecord_DriftPlusOtherLineNoMatch: a non-GTMS line changed on the
// live file, even with the drift lines present, still breaks the match (AC4). This is
// the test that would fail if the strip were broadened past the four GTMS keys.
func TestMatchPrimePathRecord_DriftPlusOtherLineNoMatch(t *testing.T) {
	root := t.TempDir()
	tcID := "tc-11111111"
	copyBody := manualBody(tcID, "aaaaaaaaaaaaaaaa", "n1", "pass")
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tcID, "manual", "agent-execute", "claude", "n1", "pass", "2026-12-07T02:10:00Z", copyBody)
	// A user line changed (an appended note) AND the drift lines are present.
	live := writeLive(t, root, tcID, withDriftLines(copyBody+"note: edited by hand\n"))

	if _, _, ok := matchPrimePathRecord(root, tcID, live); ok {
		t.Fatal("a change to a non-GTMS line must still break the match even with drift lines present (AC4)")
	}
}

// TestStripGTMSMaintainedLines checks the strip removes exactly the four GTMS keys,
// drops a blank line directly before the drift block and any trailing empty lines, and
// keeps every other line (including a user line whose value merely resembles a drift
// key's name). The canonical body is what every variant below must reduce to.
func TestStripGTMSMaintainedLines(t *testing.T) {
	canonical := "test_case_id: tc-11111111\n" +
		"framework: manual\n" +
		"result: pass\n" +
		"note: mentions drift-detected in prose"
	base := "test_case_id: tc-11111111\n" +
		"test_case_hash: aaaaaaaaaaaaaaaa\n" +
		"framework: manual\n" +
		"result: pass\n" +
		"note: mentions drift-detected in prose\n"
	drift := "drift-detected: true\n" +
		"drift-detected-at: 2026-12-07T02:11:00Z\n" +
		"test_case_hash_at_execute: cccccccccccccccc\n"
	cases := []struct {
		name string
		in   string
	}{
		{"builtin-no-blank", base + drift},
		{"script-one-blank", base + "\n" + drift},
		{"script-two-blanks", base + "\n\n" + drift},
		{"no-final-newline", "test_case_id: tc-11111111\ntest_case_hash: aaaaaaaaaaaaaaaa\nframework: manual\nresult: pass\nnote: mentions drift-detected in prose"},
		{"trailing-blank-lines", base + "\n\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(stripGTMSMaintainedLines([]byte(c.in))); got != canonical {
				t.Fatalf("stripGTMSMaintainedLines:\n got %q\nwant %q", got, canonical)
			}
		})
	}
}
