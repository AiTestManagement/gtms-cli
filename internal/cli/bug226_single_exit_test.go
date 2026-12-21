package cli

// BUG-226 regression coverage: the exit status of a single
// `gtms execute <tc-id>` follows the recorded outcome. pass and skip exit 0;
// fail, result error and status error exit non-zero. The rule is on the
// returned result, so it holds for every adapter; these tests prove it with a
// faked invoker, independent of any adapter tier.

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/adapter"
)

var bug226Matrix = []struct {
	name    string
	res     *adapter.InvokeResult
	wantErr bool
}{
	{"pass", &adapter.InvokeResult{Status: "complete", Result: "pass", Target: enh231TC, Started: true}, false},
	{"skip", &adapter.InvokeResult{Status: "complete", Result: "skip", Target: enh231TC, Started: true}, false},
	{"fail", &adapter.InvokeResult{Status: "complete", Result: "fail", Target: enh231TC, Started: true}, true},
	{"result error", &adapter.InvokeResult{Status: "complete", Result: "error", Target: enh231TC, Started: true}, true},
	{"status error", &adapter.InvokeResult{Status: "error", Summary: "adapter broke", Target: enh231TC, Started: true}, true},
}

// Pure unit test: runs in -short mode.
func TestBUG226_SingleExecuteExitError_Matrix(t *testing.T) {
	for _, tc := range bug226Matrix {
		t.Run(tc.name, func(t *testing.T) {
			err := singleExecuteExitError(tc.res)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestBUG226_SingleExecute_ExitMatrix(t *testing.T) {
	for _, tc := range bug226Matrix {
		t.Run(tc.name, func(t *testing.T) {
			skipIfShort(t)
			root := enh231SingleProject(t, "")
			setInvokeExecuteAdapter(t, func() (*adapter.InvokeResult, error) { return tc.res, nil })

			out, err := runSingle(t, root, enh231Config(t, ""), enh231TC)

			if tc.wantErr {
				require.Error(t, err, "a %s run must exit non-zero: %s", tc.name, out)
			} else {
				require.NoError(t, err, "a %s run must exit 0: %s", tc.name, out)
			}
		})
	}
}
