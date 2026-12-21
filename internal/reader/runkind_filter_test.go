package reader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestManualSelectedByFilter pins the one shared selection rule (ENH-275): `agent` selects a
// prime-path result only when its kind is agent; `manual` selects it when the kind is not
// agent (a person's, or not known); a script framework's name never selects a prime-path
// result.
func TestManualSelectedByFilter(t *testing.T) {
	cases := []struct {
		filter string
		kind   string
		want   bool
	}{
		{"agent", RunKindAgent, true},
		{"agent", RunKindPerson, false},
		{"agent", "", false}, // unknown kind
		{"manual", RunKindPerson, true},
		{"manual", "", true}, // unknown kind selected by manual
		{"manual", RunKindAgent, false},
		{"shell", RunKindAgent, false},
		{"shell", RunKindPerson, false},
		{"shell", "", false},
		{"bats", RunKindPerson, false},
	}
	for _, c := range cases {
		if got := manualSelectedByFilter(c.filter, c.kind); got != c.want {
			t.Errorf("manualSelectedByFilter(%q, %q) = %v, want %v", c.filter, c.kind, got, c.want)
		}
	}
}

func TestIsRunKindFilter(t *testing.T) {
	for _, yes := range []string{"agent", "manual"} {
		assert.True(t, isRunKindFilter(yes), "%q is a run-kind filter", yes)
	}
	for _, no := range []string{"", "bats", "shell", "playwright"} {
		assert.False(t, isRunKindFilter(no), "%q is not a run-kind filter", no)
	}
}

// TestENH275_FilteredStatus_ReadsOnlyItsOwnRecords: AC18 for the per-test-case rows under a
// run-kind filter. The plain filtered view lists gtms/execution at most once per command and
// opens no out-of-view record, exactly as the unfiltered view does (BUG-253).
func TestENH275_FilteredStatus_ReadsOnlyItsOwnRecords(t *testing.T) {
	for _, fw := range []string{"agent", "manual"} {
		t.Run(fw, func(t *testing.T) {
			root := bug253Project(t, 50)
			cs := installCountingSeams(t)

			entries, err := PipelineStatus(root, nil, fw, true)
			require.NoError(t, err)
			require.Len(t, entries, 3)

			assert.LessOrEqual(t, cs.listCalls, 1, "AC18: gtms/execution listed at most once under --framework %s", fw)
			assertNoOutOfViewReads(t, cs.reads)
			for name, n := range cs.reads {
				assert.LessOrEqualf(t, n, 1, "AC18: %s opened more than once", name)
			}
		})
	}
}

// TestENH275_FilteredFolderSummary_ReadsOnlyItsOwnRecords: AC18 for the summary by folder
// under a run-kind filter. It is the one place the summary reads committed records (Decision
// 15), and it still lists gtms/execution at most once and opens no out-of-view record.
func TestENH275_FilteredFolderSummary_ReadsOnlyItsOwnRecords(t *testing.T) {
	for _, fw := range []string{"agent", "manual"} {
		t.Run(fw, func(t *testing.T) {
			root := bug253Project(t, 50)
			cs := installCountingSeams(t)

			_, _, err := PipelineFolderSummaryWithDiagnostics(root, fw, false)
			require.NoError(t, err)

			assert.LessOrEqual(t, cs.listCalls, 1, "AC18: filtered folder summary lists gtms/execution at most once (%s)", fw)
			assertNoOutOfViewReads(t, cs.reads)
		})
	}
}

// TestENH253_NoFilterFolderSummary_ReadsOnlyInViewRecords: ENH-253 (AC13) makes the
// no-filter folder summary report the manual recording-state counts (manual_filled /
// manual_unknown), so it now works out each prime-path result's state through ONE shared
// per-command index of gtms/execution. The BUG-253 invariant is preserved: the directory
// is listed at most once, each in-view record is opened at most once, and no out-of-view
// record is opened. (Before ENH-253 this summary read nothing, but it could not then
// distinguish a typed-in result from a recorded one -- Decision 1.)
func TestENH253_NoFilterFolderSummary_ReadsOnlyInViewRecords(t *testing.T) {
	root := bug253Project(t, 50)
	cs := installCountingSeams(t)

	_, _, err := PipelineFolderSummaryWithDiagnostics(root, "", false)
	require.NoError(t, err)

	assert.LessOrEqual(t, cs.listCalls, 1, "AC13/BUG-253: the folder summary lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
	for name, n := range cs.reads {
		assert.LessOrEqualf(t, n, 1, "BUG-253: %s opened more than once", name)
	}
}

// TestENH275_ScriptFilterFolderSummary_ReadsOnlyItsOwnRecords: a script framework's filter now
// counts what the rows show (CLAUDE-001), so like a run-kind filter it reads committed records
// through ONE per-command index -- listing gtms/execution at most once and opening no
// out-of-view record (AC18).
func TestENH275_ScriptFilterFolderSummary_ReadsOnlyItsOwnRecords(t *testing.T) {
	root := bug253Project(t, 50)
	cs := installCountingSeams(t)

	_, _, err := PipelineFolderSummaryWithDiagnostics(root, "bats", false)
	require.NoError(t, err)

	assert.LessOrEqual(t, cs.listCalls, 1, "AC18: a script-filter folder summary lists gtms/execution at most once")
	assertNoOutOfViewReads(t, cs.reads)
}
