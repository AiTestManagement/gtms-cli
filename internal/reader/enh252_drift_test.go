package reader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// ENH-252: the plain views mark a recorded prime-path result whose spec was edited
// AFTER it was recorded, reusing the BUG-079 drift mark with no time and no second
// hash. These Go tests pin the comparison helpers and the reader join (status + gaps).
// The command-line surfaces are pinned by the canonical specs in
// gtms/test/cases/spec-changed-after-a-recorded-result/.

func TestENH252_IsCanonicalTestCaseHash(t *testing.T) {
	// 16 lowercase hex -> yes.
	assert.True(t, isCanonicalTestCaseHash("9839fb78189f3f25"))
	assert.True(t, isCanonicalTestCaseHash("0000000000000000"))
	assert.True(t, isCanonicalTestCaseHash("abcdef1234567890"))
	// Decision 6 rejects: empty, short, long, upper-case, other text.
	assert.False(t, isCanonicalTestCaseHash(""))
	assert.False(t, isCanonicalTestCaseHash("9839fb78189f3f2"))  // 15
	assert.False(t, isCanonicalTestCaseHash("9839fb78189f3f255")) // 17
	assert.False(t, isCanonicalTestCaseHash("9839FB78189F3F25")) // upper-case
	assert.False(t, isCanonicalTestCaseHash("hhhhhhhhhhhhhhhh"))  // non-hex letters
	assert.False(t, isCanonicalTestCaseHash("not-a-hash------"))
}

func TestENH252_SpecChangedSinceRecorded(t *testing.T) {
	root := enh253Project(t)
	writeTCSpec(t, root, "tc-11111111")
	specAbs := testSpecAbs(t, root, "tc-11111111")
	require.NotEmpty(t, specAbs)
	cur := computeTestCaseHash(t, specAbs)

	// Same hash -> not changed.
	assert.False(t, specChangedSinceRecorded(specAbs, cur))
	// A canonical hash that differs -> changed.
	assert.True(t, specChangedSinceRecorded(specAbs, "0000000000000000"))
	// No hash / non-canonical hash -> never (graceful, Decision 6).
	assert.False(t, specChangedSinceRecorded(specAbs, ""))
	assert.False(t, specChangedSinceRecorded(specAbs, "hhhhhhhhhhhhhhhh"))
	// Empty / missing spec -> never.
	assert.False(t, specChangedSinceRecorded("", cur))
	assert.False(t, specChangedSinceRecorded(root+"/nope.md", cur))
}

// statusEntryByID runs the plain PipelineStatus and returns the entry for tc.
func statusEntryByID(t *testing.T, root, tc string) PipelineEntry {
	t.Helper()
	entries, err := PipelineStatus(root, nil, "", false)
	require.NoError(t, err)
	for _, e := range entries {
		if e.TestCaseID == tc {
			return e
		}
	}
	t.Fatalf("no status entry for %s", tc)
	return PipelineEntry{}
}

// seedRecorded makes tc a recorded prime-path result whose stored test_case_hash equals
// the current spec hash (so before any edit it is recorded and not drifted). extra is
// appended to the result-file body (e.g. execute-time drift lines); when non-empty it is
// written to BOTH the kept copy and the live file so the BUG-258 match still holds.
func seedRecorded(t *testing.T, root, tc, extra string) string {
	t.Helper()
	writeTCSpec(t, root, tc)
	specAbs := testSpecAbs(t, root, tc)
	require.NotEmpty(t, specAbs)
	hash := computeTestCaseHash(t, specAbs)
	body := manualBody(tc, hash, "a", "pass") + extra
	writeRecordAndCopy(t, root, "task-"+tc[3:], tc, "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", body)
	writeLive(t, root, tc, body)
	return specAbs
}

func TestENH252_StatusMarksRecordedAfterLaterSpecEdit(t *testing.T) {
	root := enh253Project(t)
	specAbs := seedRecorded(t, root, "tc-11111111", "")

	// Before the edit: recorded, no drift mark.
	require.Equal(t, ManualStateRecorded, enh253State(t, root, "tc-11111111"))
	before := statusEntryByID(t, root, "tc-11111111")
	assert.False(t, before.DriftDetected, "a recorded result whose spec is unchanged is not marked")

	// Edit the spec afterwards.
	appendLine(t, specAbs, "edited later")

	after := statusEntryByID(t, root, "tc-11111111")
	assert.True(t, after.DriftDetected, "a recorded result whose spec changed afterwards is marked (AC1)")
	assert.Empty(t, after.DriftDetectedAt, "no time was recorded (Decision 4)")
	assert.Empty(t, after.TestCaseHashAtExecute, "no second hash was recorded (Decision 4)")

	// The read wrote nothing to the result file (tc-1461619d step 5).
	data, err := os.ReadFile(writeLivePath(root, "tc-11111111"))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "drift-detected")
}

func TestENH252_FilledAndPreparedNotMarked(t *testing.T) {
	root := enh253Project(t)

	// Filled: a result typed in with the right hash but no matching record.
	writeTCSpec(t, root, "tc-22222222")
	specFilled := testSpecAbs(t, root, "tc-22222222")
	writeLive(t, root, "tc-22222222", manualBody("tc-22222222", computeTestCaseHash(t, specFilled), "", "pass"))
	require.Equal(t, ManualStateFilled, enh253State(t, root, "tc-22222222"))
	appendLine(t, specFilled, "edited later")
	assert.False(t, statusEntryByID(t, root, "tc-22222222").DriftDetected, "a filled result is not marked (AC8)")

	// Prepared: stamped, no result.
	writeTCSpec(t, root, "tc-33333333")
	specPrep := testSpecAbs(t, root, "tc-33333333")
	writeLive(t, root, "tc-33333333", "test_case_id: tc-33333333\ntest_case_hash: "+computeTestCaseHash(t, specPrep)+"\nframework: manual\nresult:\n")
	require.Equal(t, ManualStatePrepared, enh253State(t, root, "tc-33333333"))
	appendLine(t, specPrep, "edited later")
	assert.False(t, statusEntryByID(t, root, "tc-33333333").DriftDetected, "a prepared result is not marked (AC8)")
}

func TestENH252_NoHashAndNonCanonicalHashNotMarked(t *testing.T) {
	root := enh253Project(t)

	// Recorded but the live file has no test_case_hash line: nothing to compare.
	writeTCSpec(t, root, "tc-44444444")
	specAbs := testSpecAbs(t, root, "tc-44444444")
	bodyNoHash := "test_case_id: tc-44444444\nframework: manual\nresult: pass\nrun: a\nsteps:\n  - step: \"1\"\n    name: do\n    status: pass\n    notes: \"\"\n"
	writeRecordAndCopy(t, root, "task-44440001", "tc-44444444", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", bodyNoHash)
	writeLive(t, root, "tc-44444444", bodyNoHash)
	// The state with the hash line deleted is not what is under test (tc-31e71cd0 note):
	// the point is that without a hash there is nothing to compare, so no mark.
	appendLine(t, specAbs, "edited later")
	assert.False(t, statusEntryByID(t, root, "tc-44444444").DriftDetected, "no test_case_hash -> not marked (AC8)")

	// Recorded but the live file's test_case_hash is not a canonical GTMS hash.
	writeTCSpec(t, root, "tc-55555555")
	specAbs2 := testSpecAbs(t, root, "tc-55555555")
	bodyBadHash := manualBody("tc-55555555", "not-a-real-hash0", "a", "pass") // 16 chars, non-hex
	writeRecordAndCopy(t, root, "task-55550001", "tc-55555555", "manual", "manual-execute", "Sam", "a", "pass", "2026-12-07T02:10:00Z", bodyBadHash)
	writeLive(t, root, "tc-55555555", bodyBadHash)
	require.Equal(t, ManualStateRecorded, enh253State(t, root, "tc-55555555"),
		"a non-hash test_case_hash does not affect the BUG-258 match, so the result is still recorded")
	appendLine(t, specAbs2, "edited later")
	assert.False(t, statusEntryByID(t, root, "tc-55555555").DriftDetected, "non-canonical test_case_hash -> not marked (Decision 6)")
}

func TestENH252_ExecuteTimeDriftKeptAndNotDoubled(t *testing.T) {
	root := enh253Project(t)
	extra := "drift-detected: true\ndrift-detected-at: 2026-05-15T07:43:25Z\ntest_case_hash_at_execute: 9839fb78189f3f25\n"
	specAbs := seedRecorded(t, root, "tc-66666666", extra)

	// Edit the spec again afterwards: the later-edit rule WOULD fire, but the
	// execute-time drift keeps its stamped time and hash (Decision 4).
	appendLine(t, specAbs, "edited later")

	e := statusEntryByID(t, root, "tc-66666666")
	assert.True(t, e.DriftDetected)
	assert.Equal(t, "2026-05-15T07:43:25Z", e.DriftDetectedAt, "execute-time time is kept, not blanked")
	assert.Equal(t, "9839fb78189f3f25", e.TestCaseHashAtExecute, "execute-time hash is kept, not blanked")

	// gaps lists it exactly once (AC7).
	report, err := Gaps(root, nil, "", false)
	require.NoError(t, err)
	n := 0
	for _, g := range report.DriftDetected {
		if g.ID == "tc-66666666" {
			n++
		}
	}
	assert.Equal(t, 1, n, "a result with both kinds of drift is listed once")
}

func TestENH252_GapsListsRecordedAfterLaterSpecEdit(t *testing.T) {
	root := enh253Project(t)
	specAbs := seedRecorded(t, root, "tc-77777777", "")

	// Before: not in the drift list.
	report, err := Gaps(root, nil, "", false)
	require.NoError(t, err)
	assert.False(t, gapListHas(report.DriftDetected, "tc-77777777"))
	// The stale-testcase-hash category is about link records, never a prime-path result.
	assert.False(t, gapListHas(report.StaleTestCaseHash, "tc-77777777"))

	// After the edit: listed under drift, still not under stale-testcase-hash (AC3).
	appendLine(t, specAbs, "edited later")
	report, err = Gaps(root, nil, "", false)
	require.NoError(t, err)
	assert.True(t, gapListHas(report.DriftDetected, "tc-77777777"))
	assert.False(t, gapListHas(report.StaleTestCaseHash, "tc-77777777"))
}

func gapListHas(entries []GapEntry, id string) bool {
	for _, e := range entries {
		if e.ID == id {
			return true
		}
	}
	return false
}

// appendLine appends a line to a file (edits the spec after a result is recorded).
func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	require.NoError(t, err)
	defer f.Close()
	_, err = f.WriteString("\n" + line + "\n")
	require.NoError(t, err)
}

func writeLivePath(root, tc string) string {
	return filepath.Join(root, layout.Current().Manual, "records", tc+"--manual.result.yaml")
}
