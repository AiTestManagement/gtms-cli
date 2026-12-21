package adapter

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// BUG-262 AC12: the four places that stamp git_dirty all use the one shared
// check, gitDirtyOutsideGTMS, so they can never disagree. This is a
// compile-time structure invariant (like the other *_source_shape_test.go
// guards), verified by reading the source rather than exercising each deep
// code path.
func TestGitDirtySourceShape_FourSitesUseOneCheck(t *testing.T) {
	readSrc := func(name string) string {
		b, err := os.ReadFile(name)
		require.NoError(t, err, "reading %s", name)
		return string(b)
	}
	invoker := readSrc("invoker.go")
	wiring := readSrc("wiring.go")

	// invoker.go has three of the four sites: stampGitContext, the re-stamp
	// after a synchronous script adapter returns, and the no-result execute path.
	require.Equal(t, 3, strings.Count(invoker, "gitDirtyOutsideGTMS("),
		"invoker.go must stamp git_dirty via gitDirtyOutsideGTMS at exactly its three sites")
	// wiring.go has the fourth: applyRunFacts, when the contract has no commit.
	require.Equal(t, 1, strings.Count(wiring, "gitDirtyOutsideGTMS("),
		"wiring.go applyRunFacts must stamp git_dirty via gitDirtyOutsideGTMS")

	// The old naive check must be gone from both: one check, used everywhere.
	require.NotContains(t, invoker, ".IsDirty(",
		"invoker.go must not call the removed git.IsDirty")
	require.NotContains(t, wiring, ".IsDirty(",
		"wiring.go must not call the removed git.IsDirty")
}
