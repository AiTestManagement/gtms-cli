package reader

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ENH-279 AC8b: one rule works out the kind for gtms status and for gtms compare.
// This source-shape test shows that both views reach the single predicate
// classifyRun: the status/map path through applyRunKinds in runkind.go, and the
// compare path in compare.go. If a future change were to inline the kind mapping
// in either place instead of calling classifyRun, this guard fails.
func TestENH279_BothViewsCallClassifyRun(t *testing.T) {
	for _, f := range []string{"runkind.go", "compare.go"} {
		data, err := os.ReadFile(f)
		require.NoError(t, err, "reading %s", f)
		require.Contains(t, string(data), "classifyRun(",
			"%s must call the one kind rule classifyRun; neither view may inline the mapping", f)
	}
	// And the status/map path specifically routes through applyRunKinds, which owns
	// the single call site for the plain and --run views.
	data, err := os.ReadFile("runkind.go")
	require.NoError(t, err)
	src := string(data)
	require.True(t, strings.Contains(src, "func applyRunKinds("),
		"applyRunKinds (the status/map call site of classifyRun) must exist in runkind.go")
}
