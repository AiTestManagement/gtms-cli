package reader

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/scaffold"
)

// BUG-258 round 2: the match must tolerate the drift lines the REAL scaffolded script
// adapters write -- a blank line precedes the block and accumulates on repeats. These
// tests build their drift from the actual generated manual-execute-script.sh and
// agent-execute-script.sh (not hand-written strings), so they catch any future change to
// the scripts' drift format. They run the scripts, so they are full-tier only.
//
// The owner's five tests (REV-395) are: (1) one drift-warned execute with each script
// adapter keeps the label/Run by/run_kind/last_run_adapter/executed_by and is selected
// by the matching --framework; (2) two drift executes in a row still match; (3) each
// followed by gtms prime --update-hash still match; (4) a result file already ending in
// a blank line still matches; (5) a user line changed after the execute still breaks the
// match. End-to-end is asserted through PipelineStatus and its --framework filters.

func skipIfShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping: runs the scaffolded execute scripts via sh")
	}
}

// realExecuteScripts scaffolds a throwaway manual-preset project and returns the paths of
// the two real generated execute scripts. They are self-contained sh scripts, so they can
// be run from anywhere against a result file in another project.
func realExecuteScripts(t *testing.T) (manualScript, agentScript string) {
	t.Helper()
	dir := t.TempDir()
	_, err := scaffold.Init(scaffold.Options{
		ProjectRoot: dir,
		Name:        "Drift Scripts",
		Repo:        "org/drift",
		Preset:      scaffold.PresetManual,
	})
	require.NoError(t, err)
	manualScript = filepath.Join(dir, "gtms", "adapters", "manual-execute-script.sh")
	agentScript = filepath.Join(dir, "gtms", "adapters", "agent-execute-script.sh")
	require.FileExists(t, manualScript)
	require.FileExists(t, agentScript)
	return manualScript, agentScript
}

// runRealDriftExecute runs a real scaffolded execute script against liveFile with a
// current hash different from the prime-time hash, so the script's drift branch fires and
// appends its real drift lines (with the leading blank line) to liveFile.
func runRealDriftExecute(t *testing.T, script, liveFile, taskID, tc, hashNow, hashPrime string) {
	t.Helper()
	cmd := exec.Command("sh", script)
	cmd.Env = append(os.Environ(),
		"GTMS_TASK_ID="+taskID,
		"GTMS_TESTCASE="+tc,
		"GTMS_TESTCASE_HASH="+hashNow,
		"GTMS_RESULT_TEMPLATE="+liveFile,
		"GTMS_RESULT_VALUE=pass",
		"GTMS_RESULT_TESTCASE_HASH="+hashPrime,
		"GTMS_RESULT_FILE="+filepath.Join(t.TempDir(), "handoff.yaml"),
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "execute script failed: %s", string(out))
	require.Contains(t, string(out), "drift diagnostics recorded",
		"the script should have reported drift")
}

// primeHash is the test_case_hash manualBody stamps; hashNow differs so drift fires.
const (
	bug258PrimeHash = "aaaaaaaaaaaaaaaa"
	bug258NowHash   = "bbbbbbbbbbbbbbbb"
)

// assertPrimePathMatched checks the plain view and both --framework filters agree the
// prime-path result is labelled from its execution record.
func assertPrimePathMatched(t *testing.T, root, tc, wantAdapter, wantName, wantKind, wantLabel string) {
	t.Helper()

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	e := findEntry(entries, tc)
	require.NotNil(t, e, "plain-view entry for %s", tc)
	var fe *FrameworkEntry
	for i := range e.Frameworks {
		if e.Frameworks[i].Framework == "manual" {
			fe = &e.Frameworks[i]
		}
	}
	require.NotNil(t, fe, "manual framework entry for %s", tc)
	require.Equal(t, wantKind, fe.RunKind, "run_kind")
	require.Equal(t, wantName, fe.ExecutedBy, "executed_by")
	require.Equal(t, wantAdapter, fe.LastRunAdapter, "last_run_adapter")
	require.Equal(t, wantLabel, e.Label, "bracket label")

	// --framework agent selects an agent's result; --framework manual a person's. The
	// selection is driven by manualSelectedByFilter -- the single predicate both the row
	// builder and the folder summary call (Decision 14) -- applied to the kind the match
	// just produced from the real drift-warned file. (The full CLI hide/dash behaviour of
	// --framework is covered by the canonical acceptance specs tc-e8031e6f / tc-7838d93f.)
	require.True(t, manualSelectedByFilter("agent", fe.RunKind) == (wantKind == RunKindAgent),
		"--framework agent selects iff the matched kind is agent")
	require.True(t, manualSelectedByFilter("manual", fe.RunKind) == (wantKind != RunKindAgent),
		"--framework manual selects iff the matched kind is not agent")
}

func bug258Setup(t *testing.T, root, tc, taskID, adapter, name string) (liveFile string) {
	t.Helper()
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTCSpec(t, root, tc)
	body := manualBody(tc, bug258PrimeHash, "n1", "pass")
	writeRecordAndCopy(t, root, taskID, tc, "manual", adapter, name, "n1", "pass", "2026-12-07T02:10:00Z", body)
	return writeLive(t, root, tc, body)
}

// Test 1: one drift-warned execute with each real script adapter.
func TestBUG258_ScriptDriftOnce_KeepsLabelAndFilters(t *testing.T) {
	skipIfShort(t)
	manualScript, agentScript := realExecuteScripts(t)
	cases := []struct {
		name          string
		script        string
		recordAdapter string
		executedBy    string
		wantKind      string
		wantLabel     string
	}{
		{"agent-script", agentScript, "agent-execute-script", "nightly-bot-7", RunKindAgent, "agent"},
		{"person-script", manualScript, "manual-execute-script", "Sam Tester", RunKindPerson, "manual"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			tc := "tc-11111111"
			live := bug258Setup(t, root, tc, "task-aaaaaaaa", c.recordAdapter, c.executedBy)
			runRealDriftExecute(t, c.script, live, "task-aaaaaaaa", tc, bug258NowHash, bug258PrimeHash)
			assertPrimePathMatched(t, root, tc, c.recordAdapter, c.executedBy, c.wantKind, c.wantLabel)
		})
	}
}

// Test 2: two drift-warned executes in a row leave accumulated blank lines; still matched.
func TestBUG258_ScriptDriftTwice_StillMatched(t *testing.T) {
	skipIfShort(t)
	_, agentScript := realExecuteScripts(t)
	root := t.TempDir()
	tc := "tc-11111111"
	live := bug258Setup(t, root, tc, "task-aaaaaaaa", "agent-execute-script", "nightly-bot-7")
	runRealDriftExecute(t, agentScript, live, "task-aaaaaaaa", tc, bug258NowHash, bug258PrimeHash)
	runRealDriftExecute(t, agentScript, live, "task-aaaaaaaa", tc, "cccccccccccccccc", bug258PrimeHash)
	assertPrimePathMatched(t, root, tc, "agent-execute-script", "nightly-bot-7", RunKindAgent, "agent")
}

// Test 3: a drift-warned execute followed by gtms prime --update-hash still matches.
// The drift is real-script; the update-hash step applies internal/cli/prime.go's
// documented transform (strip the three drift lines, rewrite test_case_hash) -- the real
// CLI command for this case is locked by the canonical spec tc-fd1e6cb8 and by
// status-shows-how-a-test-was-run/tc-36683028 (green on the Linux server).
func TestBUG258_ScriptDriftThenUpdateHash_StillMatched(t *testing.T) {
	skipIfShort(t)
	_, agentScript := realExecuteScripts(t)
	root := t.TempDir()
	tc := "tc-11111111"
	live := bug258Setup(t, root, tc, "task-aaaaaaaa", "agent-execute-script", "nightly-bot-7")
	runRealDriftExecute(t, agentScript, live, "task-aaaaaaaa", tc, bug258NowHash, bug258PrimeHash)
	emulateUpdateHash(t, live, "dddddddddddddddd")
	assertPrimePathMatched(t, root, tc, "agent-execute-script", "nightly-bot-7", RunKindAgent, "agent")
}

// Test 4: a result file already ending in a blank line when stamped (so its kept copy
// does too), then a drift-warned execute, still matches.
func TestBUG258_StampedWithTrailingBlank_StillMatched(t *testing.T) {
	skipIfShort(t)
	manualScript, _ := realExecuteScripts(t)
	root := t.TempDir()
	tc := "tc-11111111"
	writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
	writeTCSpec(t, root, tc)
	body := manualBody(tc, bug258PrimeHash, "n1", "pass") + "\n" // trailing blank line when stamped
	writeRecordAndCopy(t, root, "task-aaaaaaaa", tc, "manual", "manual-execute-script", "Sam Tester", "n1", "pass", "2026-12-07T02:10:00Z", body)
	live := writeLive(t, root, tc, body)
	runRealDriftExecute(t, manualScript, live, "task-aaaaaaaa", tc, bug258NowHash, bug258PrimeHash)
	assertPrimePathMatched(t, root, tc, "manual-execute-script", "Sam Tester", RunKindPerson, "manual")
}

// Test 5: a user line changed after the drift-warned execute still breaks the match (AC4).
func TestBUG258_ScriptDriftThenUserEdit_NoMatch(t *testing.T) {
	skipIfShort(t)
	_, agentScript := realExecuteScripts(t)
	root := t.TempDir()
	tc := "tc-11111111"
	live := bug258Setup(t, root, tc, "task-aaaaaaaa", "agent-execute-script", "nightly-bot-7")
	runRealDriftExecute(t, agentScript, live, "task-aaaaaaaa", tc, bug258NowHash, bug258PrimeHash)
	// A person edits a step note after the execute.
	appendToFile(t, live, "note: edited by hand after the execute\n")

	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	e := findEntry(entries, tc)
	require.NotNil(t, e)
	for i := range e.Frameworks {
		if e.Frameworks[i].Framework == "manual" {
			require.Empty(t, e.Frameworks[i].RunKind, "a user edit must break the match (AC4)")
			require.Empty(t, e.Frameworks[i].ExecutedBy, "a user edit must break the match (AC4)")
		}
	}
}

// emulateUpdateHash mirrors internal/cli/prime.go manualUpdateHash: strip the three drift
// lines and rewrite test_case_hash. Kept tiny and local because internal/cli imports
// internal/reader (the real command cannot be called from a reader test without a cycle).
var bug258DriftLineRe = regexp.MustCompile(`(?m)^(drift-detected|drift-detected-at|test_case_hash_at_execute):.*\n?`)
var bug258HashRe = regexp.MustCompile(`(?m)^test_case_hash:.*$`)

func emulateUpdateHash(t *testing.T, file, newHash string) {
	t.Helper()
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	s := bug258DriftLineRe.ReplaceAllString(string(data), "")
	s = strings.TrimRight(s, "\n") + "\n"
	s = bug258HashRe.ReplaceAllString(s, "test_case_hash: "+newHash)
	require.NoError(t, os.WriteFile(file, []byte(s), 0o644))
}

func appendToFile(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	defer f.Close()
	_, err = f.WriteString(text)
	require.NoError(t, err)
}
