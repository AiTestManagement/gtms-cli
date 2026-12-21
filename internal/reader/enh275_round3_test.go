package reader

import (
	"testing"
)

// TestENH275_ScriptTaskCountsInFlightUnderItsFilter (PEER round 3 / Decision 11): a pending or
// in-progress script execute task counts in the folder summary's in_flight under no filter AND
// under that framework's own filter, whether or not the test case already has a result -- the
// count follows the tasks the filter selects, not the row's ExecuteStatus (a pending task over
// a result leaves ExecuteStatus at the result). These are the values the 79327f267 build gave.
func TestENH275_ScriptTaskCountsInFlightUnderItsFilter(t *testing.T) {
	for _, taskStatus := range []string{"pending", "in-progress"} {
		for _, withResult := range []bool{true, false} {
			name := taskStatus
			if withResult {
				name += "/with-earlier-result"
			} else {
				name += "/no-earlier-result"
			}
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				writeFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
				tc := "tc-22222222"
				writeTCSpec(t, root, tc)
				// Wired to a script framework; optionally already run and passed.
				rec := legacyRecord{TC: tc, Framework: "shell", Adapter: "shell-runner"}
				if withResult {
					rec.Result = "pass"
				}
				seedLegacyRecord(t, root, rec)
				// A script execute task (adapter act, a non-Mode-3 shell adapter) is queued.
				writeExecTaskFile(t, root, tc, taskStatus, "task-srun1", "act")

				assert_ := func(filter string, want int) {
					got := folderCount(t, root, filter).InFlight
					if got != want {
						t.Errorf("in_flight under %q = %d, want %d", filter, got, want)
					}
				}
				assert_("", 1)      // no filter: any queued execute task counts (carrier path)
				assert_("shell", 1) // the script's own filter counts its queued task
				// A run-kind filter does not select a script task.
				assert_("agent", 0)
				assert_("manual", 0)
			})
		}
	}
}
