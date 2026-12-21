package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-266: the `gtms compare` agent refusal must name the flag that was given
// (--framework-a / --framework-b, or both), not --framework, which compare has no such flag.
// The refusal is raised in TWO places and both must be right: the shared pre-run check in
// framework_reserved.go (refuseReservedFrameworkPreRun, the refusal a user actually sees) and
// compare's own RunE check in compare.go. These tests exercise each check ON ITS OWN, so a fix
// to only one of them does not make the suite pass (BUG-266 Automated Test Recommendations).

const (
	bug266FirstLine = "an agent's results are recorded under the framework 'manual', not 'agent'."
	bug266AdviceA   = "Use --framework-a manual to work with an agent's results."
	bug266AdviceB   = "Use --framework-b manual to work with an agent's results."
	bug266AdviceAB  = "Use --framework-a manual and --framework-b manual to work with an agent's results."
	bug266OldAdvice = "Use --framework manual to work with an agent's results."
)

// bug266AssertRefusal checks the two-line refusal: the first line always present, the expected
// advice present, and the old single-`--framework` advice absent (so a reverted check is caught).
func bug266AssertRefusal(t *testing.T, stderr, wantAdvice string) {
	t.Helper()
	assert.Contains(t, stderr, bug266FirstLine, "first line must be unchanged")
	assert.Contains(t, stderr, wantAdvice, "second line must name the flag given")
	if wantAdvice != bug266OldAdvice {
		// The A/B/both advice embed `--framework-a`/`-b`; the old advice is `--framework ` with a
		// trailing space. Guard on that exact token so a reverted check (printing the old advice)
		// fails here.
		assert.NotContains(t, stderr, bug266OldAdvice,
			"a compare refusal must not print the old --framework advice")
	}
	// The first line must appear exactly once (one refusal), covering the both-sides case.
	assert.Equal(t, 1, strings.Count(stderr, bug266FirstLine),
		"the refusal (and its first line) must be printed once")
}

// TestBUG266_SharedCheck_NamesCompareFlags drives the SHARED pre-run check directly
// (refuseReservedFrameworkPreRun), with no RunE in the way. If that check is reverted to the old
// loop-and-return-first over single-`--framework` refusals, the both-sides and single-side
// assertions below fail.
func TestBUG266_SharedCheck_NamesCompareFlags(t *testing.T) {
	cases := []struct {
		name   string
		args   []string // flags only; the shared check reads parsed flag values, not positionals
		advice string
	}{
		{"framework-a agent", []string{"--framework-a", "agent"}, bug266AdviceA},
		{"framework-b agent", []string{"--framework-b", "agent"}, bug266AdviceB},
		{"both agent a-then-b", []string{"--framework-a", "agent", "--framework-b", "agent"}, bug266AdviceAB},
		{"both agent b-then-a", []string{"--framework-b", "agent", "--framework-a", "agent"}, bug266AdviceAB},
		{"a agent b manual", []string{"--framework-a", "agent", "--framework-b", "manual"}, bug266AdviceA},
		{"a manual b agent", []string{"--framework-a", "manual", "--framework-b", "agent"}, bug266AdviceB},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newCompareCmd()
			// Parse only the flags; the shared check never reads positionals.
			require.NoError(t, cmd.ParseFlags(tc.args))
			var err error
			stderr := captureStderr(t, func() { err = refuseReservedFrameworkPreRun(cmd) })
			require.Error(t, err, "the shared check must refuse")
			bug266AssertRefusal(t, stderr, tc.advice)
		})
	}

	t.Run("no agent is not refused", func(t *testing.T) {
		cmd := newCompareCmd()
		require.NoError(t, cmd.ParseFlags([]string{"--framework-a", "manual", "--framework-b", "bats"}))
		assert.NoError(t, refuseReservedFrameworkPreRun(cmd))
	})

	// Decision 4: a seven-command single-`--framework` flag keeps its advice through the same
	// shared check. automate is one of them.
	t.Run("automate keeps --framework advice", func(t *testing.T) {
		cmd := newAutomateCmd()
		require.NoError(t, cmd.ParseFlags([]string{"--framework", "agent"}))
		var err error
		stderr := captureStderr(t, func() { err = refuseReservedFrameworkPreRun(cmd) })
		require.Error(t, err)
		assert.Contains(t, stderr, bug266FirstLine)
		assert.Contains(t, stderr, bug266OldAdvice, "the seven --framework commands keep their advice")
	})
}

// TestBUG266_CompareOwnCheck_NamesCompareFlags drives COMPARE'S OWN RunE check. It executes a
// standalone newCompareCmd() (not rootCmd), so the root PersistentPreRunE -- and thus the shared
// check -- never runs; only compare's own refusal fires. If compare.go's own check is reverted to
// the old two single-`--framework` calls, the both-sides case prints the old advice and fails, and
// the single-side cases print the old advice and fail.
func TestBUG266_CompareOwnCheck_NamesCompareFlags(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		advice string
	}{
		{"framework-a agent", []string{"r1", "r2", "--framework-a", "agent"}, bug266AdviceA},
		{"framework-b agent", []string{"r1", "r2", "--framework-b", "agent"}, bug266AdviceB},
		{"both agent a-then-b", []string{"r1", "r2", "--framework-a", "agent", "--framework-b", "agent"}, bug266AdviceAB},
		{"both agent b-then-a", []string{"r1", "r2", "--framework-b", "agent", "--framework-a", "agent"}, bug266AdviceAB},
		{"a agent b manual", []string{"r1", "r2", "--framework-a", "agent", "--framework-b", "manual"}, bug266AdviceA},
		{"a manual b agent", []string{"r1", "r2", "--framework-a", "manual", "--framework-b", "agent"}, bug266AdviceB},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newCompareCmd()
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			cmd.SetArgs(tc.args)
			var err error
			stderr := captureStderr(t, func() { err = cmd.Execute() })
			require.Error(t, err, "compare's own check must refuse before any run look-up")
			bug266AssertRefusal(t, stderr, tc.advice)
		})
	}
}
