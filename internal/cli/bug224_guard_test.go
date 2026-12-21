package cli

// BUG-224 regression coverage.
//
// Part A: an accepted-drift run reported as "not started" with no error must
// never count as success. No real adapter produces that state, so the tests
// swap the invokeExecuteAdapter seam for a fake.
//
// Part B: a script that vanishes or becomes unreadable between the BUG-200
// availability pre-check and the drift check is reported as missing /
// unreadable on the single path (bulk already did this).

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/adapter"
	"github.com/aitestmanagement/gtms-cli/internal/config"
)

// setInvokeExecuteAdapter installs fn as the execute invoker for this test only.
func setInvokeExecuteAdapter(t *testing.T, fn func() (*adapter.InvokeResult, error)) {
	t.Helper()
	orig := invokeExecuteAdapter
	invokeExecuteAdapter = func(_ context.Context, _ string, _ *config.Config, _ *adapter.ResolvedAdapter, _ string, _ adapter.CommandFlags) (*adapter.InvokeResult, error) {
		return fn()
	}
	t.Cleanup(func() { invokeExecuteAdapter = orig })
}

// notStartedResults are the results that may accompany "not started, no error".
var notStartedResults = []struct {
	name string
	res  *adapter.InvokeResult
}{
	{"nil result", nil},
	{"success-shaped result", &adapter.InvokeResult{Status: "complete", Result: "pass"}},
	{"error-status result", &adapter.InvokeResult{Status: "error", Summary: "boom"}},
}

func TestBUG224_Single_AcceptedNotStartedNoErrorExitsNonZero(t *testing.T) {
	for _, tc := range notStartedResults {
		t.Run(tc.name, func(t *testing.T) {
			skipIfShort(t)
			root := enh231SingleProject(t, "")
			newArt := enh231EditScript(t, root)
			setInvokeExecuteAdapter(t, func() (*adapter.InvokeResult, error) { return tc.res, nil })

			out, err := runSingle(t, root, enh231Config(t, ""), enh231TC)

			require.Error(t, err, "a run that did not start must not exit 0: %s", out)
			assert.Contains(t, err.Error(), enh231TC, "the error names the test case")
			assert.Contains(t, out, "GTMS could not start "+enh231TC)
			assert.NotContains(t, out, "GTMS accepted the change and ran")
			assert.Equal(t, newArt, wiringArtefactHash(t, root, enh231TC), "the accepted change is kept")
		})
	}
}

func TestBUG224_Bulk_AcceptedNotStartedNoErrorCountsErrored(t *testing.T) {
	for _, tc := range notStartedResults {
		t.Run(tc.name, func(t *testing.T) {
			skipIfShort(t)
			root := enh231SingleProject(t, "")
			enh231EditScript(t, root)
			setInvokeExecuteAdapter(t, func() (*adapter.InvokeResult, error) { return tc.res, nil })

			out, err := runBulk(t, root, "drift", enh231Config(t, ""), false)

			require.Error(t, err, "a run that did not start must exit non-zero: %s", out)
			// The summary line goes to stdout; the returned error carries the tally.
			assert.Contains(t, err.Error(), "0 failed, 1 errored, 0 not run out of 1")
			assert.Contains(t, out, "error: the adapter could not be started")
			assert.NotContains(t, out, "pass       (")
			assert.Contains(t, out, "GTMS could not start "+enh231TC)
			assert.NotContains(t, out, "GTMS accepted the change and ran")
		})
	}
}

// Control: with the start signal true, a success-shaped result is still a pass
// on both paths. The guard must not demote genuine passes.
func TestBUG224_StartedSuccessShapedResultStillPasses(t *testing.T) {
	skipIfShort(t)
	started := func() (*adapter.InvokeResult, error) {
		return &adapter.InvokeResult{Status: "complete", Result: "pass", Started: true}, nil
	}

	t.Run("single", func(t *testing.T) {
		root := enh231SingleProject(t, "")
		enh231EditScript(t, root)
		setInvokeExecuteAdapter(t, started)
		out, err := runSingle(t, root, enh231Config(t, ""), enh231TC)
		require.NoError(t, err, out)
		assert.Contains(t, out, "GTMS accepted the change and ran "+enh231TC)
	})
	t.Run("bulk", func(t *testing.T) {
		root := enh231SingleProject(t, "")
		enh231EditScript(t, root)
		setInvokeExecuteAdapter(t, started)
		out, err := runBulk(t, root, "drift", enh231Config(t, ""), false)
		require.NoError(t, err, out)
		assert.Contains(t, out, "pass       (1/1)")
		assert.Contains(t, out, "GTMS accepted the change and ran 1 test case.")
	})
}

// --- Part B ---

// vanish models the race: it changes the script after the availability
// pre-check but before the drift check.
type vanish struct {
	name      string
	apply     func(t *testing.T, artefact string)
	singleMsg string // Draft I / J lead line fragment
	bulkLine  string
}

var vanishCases = []vanish{
	{
		name:      "missing",
		apply:     func(t *testing.T, a string) { require.NoError(t, os.Remove(a)) },
		singleMsg: "was not run because its automation script is missing",
		bulkLine:  "not run (script missing)",
	},
	{
		name: "unreadable",
		apply: func(t *testing.T, a string) {
			require.NoError(t, os.Remove(a))
			require.NoError(t, os.Mkdir(a, 0755)) // a directory reads as unreadable
		},
		singleMsg: "was not run because its automation script could not be read",
		bulkLine:  "not run (script unreadable)",
	},
}

func TestBUG224_Single_ScriptVanishesDuringDriftCheck(t *testing.T) {
	for _, vc := range vanishCases {
		for _, specAlsoChanged := range []bool{false, true} {
			name := vc.name
			if specAlsoChanged {
				name += "/spec also changed"
			}
			t.Run(name, func(t *testing.T) {
				skipIfShort(t)
				root := enh231SingleProject(t, "")
				enh231EditScript(t, root)
				if specAlsoChanged {
					enh231EditSpec(t, root)
				}
				artefact := enh231ArtefactPath(root)
				setExecuteTestHook(t, func(stage string) {
					if stage == "pre-drift" {
						vc.apply(t, artefact)
					}
				})
				before := wiringBytes(t, root, enh231TC)
				handoffs, tasks := countHandoffs(t, root), countExecuteTasks(t, root)

				out, err := runSingle(t, root, enh231Config(t, ""), enh231TC)

				require.Error(t, err, out)
				assert.Contains(t, out, enh231TC+" "+vc.singleMsg)
				assert.Contains(t, err.Error(), vc.singleMsg)
				assert.NotContains(t, out, "script changed")
				assert.NotContains(t, out, "spec changed")
				assert.NotContains(t, out, "--refresh")
				enh231AssertNoMutation(t, root, before, handoffs, tasks)
			})
		}
	}
}

// Bulk control: the reference behaviour for the same race stays as it is.
func TestBUG224_Bulk_ScriptVanishesDuringDriftCheckControl(t *testing.T) {
	for _, vc := range vanishCases {
		t.Run(vc.name, func(t *testing.T) {
			skipIfShort(t)
			root := enh231SingleProject(t, "")
			enh231EditScript(t, root)
			artefact := enh231ArtefactPath(root)
			setExecuteTestHook(t, func(stage string) {
				if stage == "pre-drift" {
					vc.apply(t, artefact)
				}
			})

			out, err := runBulk(t, root, "drift", enh231Config(t, ""), false)

			require.Error(t, err, out)
			assert.Contains(t, out, vc.bulkLine)
			assert.Contains(t, err.Error(), "1 not run", "the run exits non-zero with the not-run bucket")
		})
	}
}
