package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/pipeline"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// ENH-252 / REV-399: the plain single-test-case detail view words its drift line from the
// CAUSE the reader recorded, not from whether a timestamp happens to be present.
//
//   - The later-edit cause (a `recorded` prime-path result with no execute-time drift
//     lines whose stored hash differs from the current spec) prints
//     "Drift detected: test case spec changed since this result was recorded".
//   - Execute-time drift keeps its timestamp, or "Drift detected: unknown" when the stored
//     drift carries no drift-detected-at -- exactly as before ENH-252 and as --run shows it.
//
// CLAUDE-001 / CODEX-001 (REV-399): before this, any empty drift-detected-at printed the
// later-edit sentence, mis-wording a timestamp-less execute-time drift.

func enh252SpecHash(t *testing.T, root, folder, tc string) string {
	t.Helper()
	h, err := pipeline.HashFile(filepath.Join(root, "gtms", "test", "cases", folder, tc+".md"))
	require.NoError(t, err)
	return h
}

func enh252AppendSpecLine(t *testing.T, root, folder, tc, line string) {
	t.Helper()
	p := filepath.Join(root, "gtms", "test", "cases", folder, tc+".md")
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(p, append(b, []byte("\n"+line+"\n")...), 0o644))
}

// enh252SeedRecordedManual writes a recorded prime-path result: the live result file, a
// committed execution record and a kept copy byte-equal to the live file (the BUG-258
// match), so the reader classes it `recorded`. extra is appended to the result body
// (e.g. execute-time drift lines) and goes into BOTH the live file and the kept copy so
// the match still holds.
func enh252SeedRecordedManual(t *testing.T, root, tc, hash, extra string) {
	t.Helper()
	body := "test_case_id: " + tc + "\ntest_case_hash: " + hash + "\nframework: manual\nresult: pass\n" +
		"steps:\n    - step: \"1\"\n      name: do\n      status: pass\n      notes: \"\"\n" + extra
	writeTestFile(t, root, filepath.Join("gtms/manual/records", tc+"--manual.result.yaml"), body)
	task := "task-" + tc[3:]
	writeTestFile(t, root, filepath.Join("gtms/execution", task+"--"+tc+".results.yaml"),
		"schema_version: \"0.1\"\ntask_id: "+task+"\nframework: manual\nadapter: manual-execute\nexecuted_by: Sam\n"+
			"started_at: \"2026-12-07T02:10:00Z\"\ncompleted_at: \"2026-12-07T02:10:00Z\"\n"+
			"results:\n    - tc_id: "+tc+"\n      outcome: pass\n")
	writeTestFile(t, root, filepath.Join("gtms/execution", task+"--"+tc+".manual-result.yaml"), body)
}

func TestENH252CLI_PlainDetailDriftWording(t *testing.T) {
	t.Run("later spec edit names the change", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
		writeCliSpec(t, root, "demo", "tc-ec520001")
		enh252SeedRecordedManual(t, root, "tc-ec520001", enh252SpecHash(t, root, "demo", "tc-ec520001"), "")
		enh252AppendSpecLine(t, root, "demo", "tc-ec520001", "edited later")

		restore := withGapsGlobals(t, root, &config.Config{})
		defer restore()
		cmd := newStatusCmd()
		var err error
		out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"tc-ec520001"}) })
		require.NoError(t, err)
		assert.Contains(t, out, "Drift detected: test case spec changed since this result was recorded")
		assert.NotContains(t, out, "Drift detected: unknown")
	})

	t.Run("execute-time drift without a timestamp keeps unknown", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
		writeCliSpec(t, root, "demo", "tc-ec520002")
		// Manual-only file carrying execute-time drift but no drift-detected-at.
		writeTestFile(t, root, "gtms/manual/records/tc-ec520002--manual.result.yaml",
			"test_case_id: tc-ec520002\nframework: manual\nresult: pass\ndrift-detected: true\n")

		restore := withGapsGlobals(t, root, &config.Config{})
		defer restore()
		cmd := newStatusCmd()
		var err error
		out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"tc-ec520002"}) })
		require.NoError(t, err)
		assert.Contains(t, out, "Drift detected: unknown")
		assert.NotContains(t, out, "spec changed since this result was recorded")
	})

	t.Run("recorded execute-time drift without timestamp and a later edit stays unknown and lists once", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "gtms.config", "project:\n  name: x\n  repo: x\n")
		writeCliSpec(t, root, "demo", "tc-ec520003")
		hash := enh252SpecHash(t, root, "demo", "tc-ec520003")
		// A recorded result that ALSO carries execute-time drift with no timestamp.
		enh252SeedRecordedManual(t, root, "tc-ec520003", hash, "drift-detected: true\n")
		// Edit the spec so the stored hash now differs too: the later-edit rule WOULD fire,
		// but the execute-time drift lines keep the "unknown" wording (Decision 4).
		enh252AppendSpecLine(t, root, "demo", "tc-ec520003", "edited later")

		restore := withGapsGlobals(t, root, &config.Config{})
		defer restore()
		cmd := newStatusCmd()
		var err error
		out := captureStdout(t, func() { err = cmd.RunE(cmd, []string{"tc-ec520003"}) })
		require.NoError(t, err)
		assert.Contains(t, out, "Drift detected: unknown")
		assert.NotContains(t, out, "spec changed since this result was recorded")

		// Listed exactly once in gaps: the execute-time drift path, never doubled by the
		// ENH-252 later-edit rule (which is gated on the absence of execute-time drift).
		report, gerr := reader.Gaps(root, nil, "", false)
		require.NoError(t, gerr)
		n := 0
		for _, g := range report.DriftDetected {
			if g.ID == "tc-ec520003" {
				n++
			}
		}
		assert.Equal(t, 1, n, "a recorded result with execute-time drift and a later edit is listed once")
	})
}
