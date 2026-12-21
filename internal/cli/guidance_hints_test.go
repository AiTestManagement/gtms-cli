package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
)

// BUG-252 grid: buildPrimeHint / buildCreateHint / primeNextBody / createNextBody cover the
// full matrix (every prime adapter with and without a run, the create adapters, every earlier
// shipped file form, edited and absent files). The ten acceptance specs take one route each.

// collapseHint reduces each line of a hint to the comparison form the ten BATS specs use
// (runs of spaces made one, ends trimmed), so these unit assertions are robust to the
// column-alignment padding (TR-001) exactly as the acceptance tests are.
func collapseHint(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.Join(lines, "\n")
}

func TestBuildPrimeHint_Grid_BUG252(t *testing.T) {
	// Decision 1 mapping for the four built-in prime adapters and an unknown one.
	t.Run("agent-with-run", func(t *testing.T) {
		for _, a := range []string{"agent-prime", "agent-prime-script"} {
			c := collapseHint(buildPrimeHint(a, "r1"))
			assert.Contains(t, c, `gtms execute <tc-id> --adapter agent-execute --run r1 --executed-by "<name>" -- record the agent's result`)
			assert.Contains(t, c, "gtms status <tc-id> --run r1 -- see detail for this test case")
			assert.NotContains(t, c, "manual-execute")
			// tc-cfec58cb takes the command up to " -- " from the NORMALISED line.
			cmd := strings.SplitN(strings.Split(c, "\n")[0], " -- ", 2)[0]
			assert.Equal(t, `gtms execute <tc-id> --adapter agent-execute --run r1 --executed-by "<name>"`, cmd)
		}
	})
	t.Run("agent-no-run", func(t *testing.T) {
		c := collapseHint(buildPrimeHint("agent-prime", ""))
		assert.Contains(t, c, `gtms execute <tc-id> --adapter agent-execute --executed-by "<name>" -- record the agent's result`)
		assert.NotContains(t, c, "--run")
		assert.Contains(t, c, "gtms status <tc-id> -- see detail for this test case")
	})
	t.Run("manual-no-run-byte-exact", func(t *testing.T) {
		// Decision 1 / AC5: byte for byte as before (NOT collapsed).
		for _, a := range []string{"manual-prime", "manual-prime-script"} {
			assert.Equal(t,
				primeManualExecuteLine+"\n"+primeManualStatusLine,
				buildPrimeHint(a, ""))
		}
	})
	t.Run("manual-with-run", func(t *testing.T) {
		c := collapseHint(buildPrimeHint("manual-prime", "r1"))
		assert.Contains(t, c, "gtms execute <tc-id> --adapter manual-execute --run r1 -- record the manual test result")
		assert.Contains(t, c, "gtms status <tc-id> --run r1 -- see detail for this test case")
		assert.NotContains(t, c, "--executed-by")
		assert.NotContains(t, c, "agent-execute")
	})
	t.Run("own-adapter", func(t *testing.T) {
		c := collapseHint(buildPrimeHint("team-prime", ""))
		assert.Contains(t, c, "gtms execute <tc-id> --adapter <execute-adapter> -- record the result")
		assert.NotContains(t, c, "manual-execute")
		assert.NotContains(t, c, "agent-execute")
		assert.NotContains(t, c, "--executed-by")
		c2 := collapseHint(buildPrimeHint("team-prime", "r1"))
		assert.Contains(t, c2, "gtms execute <tc-id> --adapter <execute-adapter> --run r1 -- record the result")
		assert.Contains(t, c2, "gtms status <tc-id> --run r1 -- see detail for this test case")
	})
	t.Run("env-never-appears", func(t *testing.T) {
		// Decision 2/AC7: the hint never carries --env. buildPrimeHint has no env input,
		// so this guards that no branch ever introduces one.
		for _, a := range []string{"agent-prime", "manual-prime", "team-prime"} {
			assert.NotContains(t, buildPrimeHint(a, "r1"), "--env")
		}
	})
	t.Run("dashes-column-aligned", func(t *testing.T) {
		// TR-001: the `--` of the two hint lines line up, as the person no-run block does.
		for _, h := range []string{
			buildPrimeHint("agent-prime", "r1"),
			buildPrimeHint("manual-prime", "r1"),
			buildPrimeHint("team-prime", "r1"),
			buildPrimeHint("manual-prime", ""),
		} {
			lines := strings.Split(h, "\n")
			require.Len(t, lines, 2)
			assert.Equal(t, strings.Index(lines[0], " -- "), strings.Index(lines[1], " -- "),
				"the two `--` columns should align in %q", h)
		}
	})
}

func TestBuildCreateHint_BUG252(t *testing.T) {
	tip := "Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template"
	t.Run("agent-no-tip", func(t *testing.T) {
		for _, a := range []string{"agent-create", "agent-create-script"} {
			c := collapseHint(buildCreateHint(a, tip)) // tip offered but must be dropped for agent
			assert.Contains(t, c, "gtms status <folder>")
			assert.Contains(t, c, "gtms prime <tc-id> --adapter agent-prime --run <name> -- stamp an agent result template")
			assert.NotContains(t, c, "--framework manual")
			assert.NotContains(t, c, "Tip:")
			assert.NotContains(t, c, "record")
		}
	})
	t.Run("person-carries-tip", func(t *testing.T) {
		h := buildCreateHint("manual-create", tip)
		assert.Contains(t, collapseHint(h), "gtms prime <tc-id> --framework manual -- stamp a manual result template")
		assert.Contains(t, h, tip)
		assert.NotContains(t, h, "record a manual test result")
		assert.NotContains(t, h, "agent-prime")
		// TR-001 / Decision 7: the person no-tip hint is byte-identical to the built-in
		// create block, which (via the scaffold test) matches the scaffolded file.
		assert.Equal(t, strings.TrimRight(config.DefaultGuidance()["create"], "\n"),
			buildCreateHint("manual-create", ""))
	})
	t.Run("person-no-tip", func(t *testing.T) {
		h := buildCreateHint("manual-create", "")
		assert.NotContains(t, h, "Tip:")
		assert.Contains(t, h, "stamp a manual result template")
	})
}

// writeGuidance writes a guidance file into projectRoot/.gtms and returns projectRoot.
func writeGuidance(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".gtms"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".gtms", "guidance.yaml"), []byte(content), 0o644))
	return dir
}

func TestPrimeNextBody_BUG252(t *testing.T) {
	t.Run("no-file-worked-out", func(t *testing.T) {
		dir := t.TempDir() // no .gtms/guidance.yaml
		assert.Contains(t, primeNextBody(dir, "agent-prime", "r1"), "agent-execute")
	})
	t.Run("shipped-file-worked-out", func(t *testing.T) {
		dir := writeGuidance(t, "prime: |\n"+
			"  gtms execute <tc-id> --adapter manual-execute  -- record the manual test result\n"+
			"  gtms status <tc-id>                            -- see detail for this test case\n")
		assert.Contains(t, primeNextBody(dir, "agent-prime", "r1"), "agent-execute")
	})
	t.Run("edited-file-verbatim", func(t *testing.T) {
		dir := writeGuidance(t, "prime: |\n  OUR TEAM: tell Sam when you have primed\n")
		got := primeNextBody(dir, "agent-prime", "r1")
		assert.Equal(t, "OUR TEAM: tell Sam when you have primed\n", got)
		assert.NotContains(t, got, "agent-execute")
	})
}

func TestCreateNextBody_BUG252(t *testing.T) {
	t.Run("no-file-no-tip", func(t *testing.T) {
		dir := t.TempDir()
		got := createNextBody(dir, "manual-create")
		assert.Contains(t, got, "stamp a manual result template")
		assert.NotContains(t, got, "Tip:")
	})
	t.Run("shipped-file-carries-tip", func(t *testing.T) {
		dir := writeGuidance(t, "create: |\n"+
			"  gtms status <folder>           -- see your test cases in the pipeline\n"+
			"  or\n"+
			"  gtms prime <tc-id> --framework manual   -- record a manual test result\n"+
			"  Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template\n")
		got := createNextBody(dir, "manual-create")
		assert.Contains(t, got, "stamp a manual result template")
		assert.Contains(t, got, "Tip: edit gtms/adapters/manual-create-script.sh")
		// Agent on the same file drops the tip.
		gotA := createNextBody(dir, "agent-create")
		assert.Contains(t, gotA, "agent-prime --run <name>")
		assert.NotContains(t, gotA, "Tip:")
	})
	t.Run("renamed-folder-tip-preserved", func(t *testing.T) {
		dir := writeGuidance(t, "create: |\n"+
			"  gtms status <folder>           -- see your test cases in the pipeline\n"+
			"  or\n"+
			"  gtms prime <tc-id> --framework manual   -- stamp a manual result template\n"+
			"  Tip: edit testing/adapters/manual-create-script.sh to customise the test case template\n")
		got := createNextBody(dir, "manual-create")
		assert.Contains(t, got, "Tip: edit testing/adapters/manual-create-script.sh")
	})
	t.Run("edited-file-verbatim", func(t *testing.T) {
		dir := writeGuidance(t, "create: |\n  OUR TEAM: add the case to the board\n  Tip: ours, keep it\n")
		got := createNextBody(dir, "agent-create")
		assert.Equal(t, "OUR TEAM: add the case to the board\nTip: ours, keep it\n", got)
		assert.NotContains(t, got, "agent-prime")
	})
}

func TestExtractTipLine_BUG252(t *testing.T) {
	assert.Equal(t, "Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template",
		extractTipLine("a\nb\nTip: edit gtms/adapters/manual-create-script.sh to customise the test case template\n"))
	assert.Equal(t, "Tip: x",
		extractTipLine("l1\r\nTip: x  \r\n"))
	assert.Equal(t, "", extractTipLine("no tip here\n"))
}

// TestBuiltInHintsASCII_BUG252 is AC14 at the cli layer: the worked-out hints GTMS prints
// when a project has no guidance file are ASCII.
func TestBuiltInHintsASCII_BUG252(t *testing.T) {
	hints := []string{
		buildPrimeHint("agent-prime", "r1"),
		buildPrimeHint("manual-prime", ""),
		buildPrimeHint("manual-prime", "r1"),
		buildPrimeHint("team-prime", "r1"),
		buildCreateHint("agent-create", ""),
		buildCreateHint("manual-create", ""),
	}
	for _, h := range hints {
		for i, b := range []byte(h) {
			require.Less(t, b, byte(128), "non-ASCII byte %d in hint %q", i, h)
		}
	}
}
