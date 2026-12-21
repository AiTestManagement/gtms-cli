package adapter

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
)

// TestInvokeWithRoot_UnsupportedFramework_TypedErrorSurvives pins BUG-183: after
// InvokeWithRoot returns on the single-TC built-in automate path for an
// unsupported framework, the typed *UnsupportedAutomateFrameworkError must still
// be discoverable via errors.As. That discoverability is the mechanism the CLI
// (internal/cli/automate.go) relies on to render the clean headline-only
// diagnostic instead of leaking cobra's raw "Adapter invocation failed:" wrap.
//
// It is the unsupported-framework sibling of
// TestInvokeWithRoot_MissingExecuteAdapter_TypedErrorSurvives and, like that
// test, also asserts the STORED task/result summary strings are unchanged by the
// presentation fix (BUG-183 Owner Decision / AC3): the stored text deliberately
// keeps the internal "Adapter invocation failed:" prefix, and exactly one error
// task + one error result contract remain.
func TestInvokeWithRoot_UnsupportedFramework_TypedErrorSurvives(t *testing.T) {
	skipIfShort(t)

	// cypress has no registered automate FrameworkSupport
	// (LookupFrameworkSupport returns nil), so the built-in automate path fails
	// the framework-support precondition regardless of any execute-adapter config.
	root, cfg := setupAutomateTestProject(t)

	resolved := &ResolvedAdapter{
		Command: "automate", Name: "agent-automate",
		Config: &config.AdapterConfig{Mode: "sync"},
		Tier:   0, Mode: "sync",
	}
	flags := CommandFlags{Framework: "cypress"}

	_, err := InvokeWithRoot(context.Background(), root, cfg, resolved, "tc-auto", withOwner(t, root, "tc-auto", flags))
	require.Error(t, err)

	// Typed identity survives the invoker's wrap -- this is what the CLI matches.
	var unsupported *UnsupportedAutomateFrameworkError
	require.True(t, errors.As(err, &unsupported),
		"typed *UnsupportedAutomateFrameworkError must be discoverable via errors.As on the InvokeWithRoot error; got %q", err.Error())
	assert.Equal(t, "cypress", unsupported.Framework)
	// The typed message is the clean line the CLI prints (no internal wrap).
	assert.Equal(t, `no automate support found for framework "cypress"`, unsupported.Error())

	// The surfaced (== stored) summary keeps the internal wrap unchanged (AC3).
	const wantSummary = `Adapter invocation failed: no automate support found for framework "cypress"`
	assert.Equal(t, wantSummary, err.Error(),
		"returned error message (== stored summary) should keep the internal prefix; got %q", err.Error())

	// Exactly one error task, lifecycle moved to error, stored text unchanged.
	tf, ferr := task.FindByTarget(root, "automate", "tc-auto", "error")
	require.NoError(t, ferr)
	require.NotNil(t, tf, "an automate error task should have been produced")
	assert.Equal(t, "error", tf.Status)
	assert.Equal(t, wantSummary, tf.Error, "stored task Error should keep the internal prefix")

	// One error result contract: status error, same stored summary.
	rc, rerr := result.Read(result.ResultPath(root, tf.ID))
	require.NoError(t, rerr)
	assert.Equal(t, "error", rc.Status)
	assert.Equal(t, wantSummary, rc.Summary, "stored result summary should keep the internal prefix")

	// CODEX-001: the summary InvokeWithRoot actually produced on this (no
	// persistence failure, not cancelled) path is the canonical wrap, so the
	// CLI is cleared to substitute the clean headline.
	assert.True(t, SummaryIsCanonicalWrap(err),
		"a plain system-level invocation failure should be the canonical wrap; got %q", err.Error())
}

// TestSummaryIsCanonicalWrap_CODEX001 pins CODEX-001: the clean-headline
// substitution the CLI performs for an unsupported framework (BUG-183) must
// happen ONLY when the invoker's summary is the unmodified canonical
// "Adapter invocation failed: <cause>" wrap. errors.As still matches the typed
// cause when the summary was REPLACED (cancel/timeout) or APPENDED to (a
// handoff-persist or task-move failure note), so without this predicate those
// disclosures would be hidden behind the headline. This test builds each
// summary shape exactly as InvokeWithRoot builds it and proves the predicate
// discriminates while the typed cause stays discoverable in every case.
func TestSummaryIsCanonicalWrap_CODEX001(t *testing.T) {
	cause := &UnsupportedAutomateFrameworkError{Framework: "cypress"}

	canonical := &invocationError{summary: invocationFailurePrefix + cause.Error(), err: cause}
	// As built at invoker.go when persistTerminal returns an error.
	persistFailed := &invocationError{
		summary: invocationFailurePrefix + cause.Error() +
			"\n    (recording the error on the handoff failed: write .gtms/results: permission denied)",
		err: cause,
	}
	// As built when moveTaskToError returns an error.
	moveFailed := &invocationError{
		summary: invocationFailurePrefix + cause.Error() + "\n    (moving task to error: permission denied)",
		err:     cause,
	}
	// As built when ctx was cancelled / the deadline was exceeded (summary replaced).
	cancelled := &invocationError{summary: "adapter cancelled", err: cause}
	timedOut := &invocationError{summary: "adapter timed out after 30s", err: cause}

	// Only the unmodified canonical wrap clears the CLI to print the headline.
	assert.True(t, SummaryIsCanonicalWrap(canonical), "canonical wrap must be recognised")

	modified := map[string]*invocationError{
		"persist-failure appended": persistFailed,
		"move-failure appended":    moveFailed,
		"cancelled (replaced)":     cancelled,
		"timed out (replaced)":     timedOut,
	}
	for name, ie := range modified {
		t.Run(name, func(t *testing.T) {
			// Predicate is false -> the CLI returns err and surfaces the full
			// summary rather than the clean headline.
			assert.False(t, SummaryIsCanonicalWrap(ie),
				"modified summary must NOT be treated as canonical: %q", ie.summary)
			// ...yet the typed cause is still discoverable, which is exactly why
			// the predicate (not errors.As alone) is load-bearing.
			var u *UnsupportedAutomateFrameworkError
			assert.True(t, errors.As(ie, &u),
				"typed cause must remain discoverable via errors.As")
		})
	}

	// A non-invocationError (and a nil-cause invocationError) are never canonical.
	assert.False(t, SummaryIsCanonicalWrap(cause), "a bare typed error is not an invocationError wrap")
	assert.False(t, SummaryIsCanonicalWrap(&invocationError{summary: invocationFailurePrefix, err: nil}),
		"a nil-cause invocationError must not be treated as canonical")
}
