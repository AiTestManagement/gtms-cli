package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-385 CLAUDE-001 / CODEX-001: `gtms status` must decide --no-run by the parsed
// boolean VALUE, not by whether the flag was typed. So `--no-run=false` behaves as if
// absent (the latest view, no conflict with --run).

// enh276WriteProject writes a minimal modern project (gtms.config, the root sentinel,
// an empty gtms/test/cases/) so status resolves a project root.
func enh276WriteProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms.config"),
		[]byte("project:\n  name: p\n  repo: org/p\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "test", "cases"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", ".gtms-root"), []byte(""), 0o644))
	return root
}

// enh276ResetStatusFlags clears any flag state left on the shared rootCmd's status
// subcommand by an earlier Execute, so a test that does not pass a flag truly runs
// without it (pflag does not reset values between Execute calls).
func enh276ResetStatusFlags(t *testing.T) {
	t.Helper()
	for _, c := range rootCmd.Commands() {
		if c.Name() == "status" {
			c.Flags().VisitAll(func(f *pflag.Flag) {
				_ = f.Value.Set(f.DefValue)
				f.Changed = false
			})
		}
	}
}

// enh276RunStatus runs `gtms status <args>` against root, capturing stdout and stderr
// and returning them with the Execute error.
func enh276RunStatus(t *testing.T, root string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	origDir, derr := os.Getwd()
	require.NoError(t, derr)
	t.Cleanup(func() { _ = os.Chdir(origDir); rootCmd.SetArgs(nil) })
	require.NoError(t, os.Chdir(root))
	enh276ResetStatusFlags(t)
	rootCmd.SetArgs(append([]string{"status"}, args...))
	stdout = captureStdout(t, func() {
		stderr = captureStderr(t, func() { err = Execute() })
	})
	return stdout, stderr, err
}

func TestENH276_StatusNoRunRoutesByValue(t *testing.T) {
	root := enh276WriteProject(t)

	heading := "Showing results recorded with no run name."

	// --no-run (true): the no-run view, which prints the heading.
	out, _, err := enh276RunStatus(t, root, "--no-run")
	require.NoError(t, err)
	assert.Contains(t, out, heading, "--no-run must select the no-run view")

	// --no-run=false: behaves as absent -> the latest view, no heading.
	out, _, err = enh276RunStatus(t, root, "--no-run=false")
	require.NoError(t, err)
	assert.NotContains(t, out, heading, "--no-run=false must fall through to the latest view")

	// Plain status (no flag): same, no heading.
	out, _, err = enh276RunStatus(t, root)
	require.NoError(t, err)
	assert.NotContains(t, out, heading, "plain status must not print the no-run heading")
}

func TestENH276_StatusRunWithNoRunFalseIsNotConflict(t *testing.T) {
	root := enh276WriteProject(t)
	conflict := "--run and --no-run cannot be used together."

	// --run x --no-run=false: the no-run flag is false, so no conflict; the --run path
	// runs and reports the unused run name instead.
	_, stderr, err := enh276RunStatus(t, root, "--run", "nosuch", "--no-run=false")
	require.Error(t, err)
	assert.NotContains(t, stderr, conflict, "--no-run=false must not trigger the conflict refusal")
	assert.Contains(t, stderr, `no result is recorded under run "nosuch".`,
		"the --run path should run and report the unused run name")

	// --run x --no-run (true): the conflict IS refused.
	_, stderr, err = enh276RunStatus(t, root, "--run", "nosuch", "--no-run")
	require.Error(t, err)
	assert.Contains(t, stderr, conflict, "--run with --no-run=true must be refused")
}

// REV-385 CODEX-002: the unscoped --triage refusal hint keeps the flag the user is on,
// so following it does not switch result sets. runStatusByRun emits the refusal before
// any record is read, so a bare temp dir is enough.
func TestENH276_StatusNoRunTriageHint(t *testing.T) {
	root := t.TempDir()

	// --no-run: the hint points at --no-run.
	stderr := captureStderr(t, func() {
		_ = runStatusByRun(root, nil, "", false, false, "", "", false, false, "environment", nil, true)
	})
	assert.Contains(t, stderr, "Try 'gtms status -r --no-run --triage environment'.")
	assert.NotContains(t, stderr, "--run <name>")

	// a named run: the hint keeps the --run <name> form.
	stderr = captureStderr(t, func() {
		_ = runStatusByRun(root, nil, "r", false, false, "", "", false, false, "environment", nil, false)
	})
	assert.Contains(t, stderr, "Try 'gtms status -r --run <name> --triage environment'.")
}
