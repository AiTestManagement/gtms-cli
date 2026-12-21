package scaffold

// REV-299 fixes: trailing-comment preservation on changed lines (CLAUDE-001/
// CODEX-006), mixed-EOL preservation (CLAUDE-002), null/empty section handling
// (CODEX-003), demo_seeded boolean-spelling flip (CODEX-004), and companion
// permission capping (CODEX-001). Pure/merge-level where possible.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

// TestENH238_CLAUDE001_TrailingCommentsPreserved covers CLAUDE-001/CODEX-006: an
// in-place value replacement (guidance flip, name override, demo_seeded flip) must
// keep any trailing inline comment on the changed line (OD3).
func TestENH238_CLAUDE001_TrailingCommentsPreserved(t *testing.T) {
	user := `project:
  name: "proj"  # team name
  repo: "org/proj"

guidance: true  # keep guidance on
demo_seeded: false  # seeding flag

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
`
	plan, err := planConfigMerge([]byte(user), mergeFlags{
		demoSeed:     true,
		seeded:       false,
		nameOverride: strPtr("renamed"),
		guidanceSet:  boolPtr(false),
	})
	require.NoError(t, err)
	require.True(t, plan.changed)
	require.NotNil(t, plan.mergedText)
	m := string(plan.mergedText)
	assert.Contains(t, m, `  name: "renamed"  # team name`, "name override keeps its inline comment")
	assert.Contains(t, m, `guidance: false  # keep guidance on`, "guidance flip keeps its inline comment")
	assert.Contains(t, m, `demo_seeded: true  # seeding flag`, "demo_seeded flip keeps its inline comment")
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr)
}

// TestENH238_CLAUDE001_RemapCommentPreserved covers the OD16 path-remap arm: a
// remapped gtms/ path value keeps a trailing inline comment.
func TestENH238_CLAUDE001_RemapCommentPreserved(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh  # my create runner
`
	plan, err := planConfigMerge([]byte(user), mergeFlags{forceRoute: true, activeParent: "testing"})
	require.NoError(t, err)
	require.True(t, plan.changed)
	m := string(plan.mergedText)
	assert.Contains(t, m, "testing/adapters/manual-create.sh", "the path is remapped to the active folder")
	assert.Contains(t, m, "# my create runner", "the remapped line keeps its inline comment")
	assert.NotContains(t, m, "gtms/adapters/manual-create.sh")
}

// TestENH238_CLAUDE002_MixedEOLPreserved covers CLAUDE-002: an all-CRLF file stays
// all-CRLF, an all-LF file stays all-LF, and a mixed-EOL file keeps each unchanged
// line's original terminator (OD3/AC3).
func TestENH238_CLAUDE002_MixedEOLPreserved(t *testing.T) {
	base := "project:\n  name: \"proj\"\n  repo: \"org/proj\"\n\nadapters:\n  create:\n    manual-create:\n      mode: sync\n      script: gtms/adapters/manual-create.sh\n"
	demoFlags := mergeFlags{demoSeed: true, seeded: false}

	// All-CRLF -> no bare LF anywhere in the merged output.
	crlf := strings.ReplaceAll(base, "\n", "\r\n")
	pc, err := planConfigMerge([]byte(crlf), demoFlags)
	require.NoError(t, err)
	require.True(t, pc.changed)
	for i := 0; i < len(pc.mergedText); i++ {
		if pc.mergedText[i] == '\n' {
			require.True(t, i > 0 && pc.mergedText[i-1] == '\r', "all-CRLF merge must have no bare LF at byte %d", i)
		}
	}
	assert.Contains(t, string(pc.mergedText), "demo-sh:")

	// All-LF -> no CR anywhere.
	pl, err := planConfigMerge([]byte(base), demoFlags)
	require.NoError(t, err)
	require.True(t, pl.changed)
	assert.NotContains(t, string(pl.mergedText), "\r", "all-LF merge must contain no CR")

	// Mixed: make the project.name line CRLF but keep the rest LF; after a demo
	// merge the unchanged CRLF line keeps its CRLF and the LF lines keep LF.
	mixed := strings.Replace(base, "  name: \"proj\"\n", "  name: \"proj\"\r\n", 1)
	pm, err := planConfigMerge([]byte(mixed), demoFlags)
	require.NoError(t, err)
	require.True(t, pm.changed)
	mm := string(pm.mergedText)
	assert.Contains(t, mm, "  name: \"proj\"\r\n", "the one CRLF line keeps CRLF")
	assert.Contains(t, mm, "  repo: \"org/proj\"\n", "an adjacent LF line keeps LF")
	assert.NotContains(t, mm, "  repo: \"org/proj\"\r\n", "an LF line is not converted to CRLF")
}

// TestENH238_CODEX003_NullSectionBuiltAsBlock covers CODEX-003: `adapters: null`
// is treated as an absent section and rebuilt as a proper block (valid, in place),
// not spliced beneath the scalar; and `adapters: {}` still goes to the companion.
func TestENH238_CODEX003_NullSectionBuiltAsBlock(t *testing.T) {
	nullUser := `project:
  name: "proj"
  repo: "org/proj"

adapters: null
`
	plan, err := planConfigMerge([]byte(nullUser), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	require.False(t, plan.unsafe, "a null section is rebuilt in place, not sent to the companion")
	require.True(t, plan.changed)
	require.NotNil(t, plan.mergedText)
	m := string(plan.mergedText)
	assert.Contains(t, m, "\nadapters:\n", "the null scalar is rewritten to a bare adapters:")
	assert.NotContains(t, m, "adapters: null")
	assert.Contains(t, m, "demo-sh:")
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr, "the rebuilt config must be valid YAML")

	// Contrast: an explicit flow mapping is still unsafe -> companion.
	flowUser := strings.Replace(nullUser, "adapters: null", "adapters: {}", 1)
	fp, err := planConfigMerge([]byte(flowUser), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	assert.True(t, fp.unsafe, "adapters: {} (flow mapping) still goes to the companion")
}

// TestENH238_CODEX003_NullDefaultsSectionBuilt covers the generic (non-demo) arm:
// a new defaults key added to a `defaults: null` section is rebuilt as a block.
func TestENH238_CODEX003_NullDefaultsSectionBuilt(t *testing.T) {
	user := `project:
  name: "proj"
  repo: "org/proj"

adapters:
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual

defaults: null
`
	shipped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  prime:
    manual-prime:
      mode: sync
      script: gtms/adapters/manual-prime.sh
      framework: manual
defaults:
  prime: manual-prime
`
	cat := testCatalogueFrom(t, user) // defaults.prime absent from the catalogue -> new
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)
	plan, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true})
	require.NoError(t, err)
	require.False(t, plan.unsafe)
	require.True(t, plan.changed)
	m := string(plan.mergedText)
	assert.Contains(t, m, "\ndefaults:\n", "the null defaults scalar is rewritten to a bare defaults:")
	assert.NotContains(t, m, "defaults: null")
	assert.Contains(t, m, "prime: manual-prime")
	_, lerr := loadConfigBytes(plan.mergedText)
	assert.NoError(t, lerr)
}

// TestENH238_CODEX004_DemoSeededSpellings covers CODEX-004: every valid false
// spelling (false / False / FALSE) is reseeded to true (decision 21).
func TestENH238_CODEX004_DemoSeededSpellings(t *testing.T) {
	for _, spelling := range []string{"false", "False", "FALSE"} {
		spelling := spelling
		t.Run(spelling, func(t *testing.T) {
			user := "project:\n  name: \"proj\"\n  repo: \"org/proj\"\n\nadapters:\n  create:\n    demo:\n      mode: sync\n      script: _demo/adapters/create-demo.sh\n  automate:\n    demo-sh:\n      mode: sync\n      script: _demo/adapters/automate-demo-sh.sh\n    demo-cmd:\n      mode: sync\n      script: _demo/adapters/automate-demo-cmd.sh\n  execute:\n    demo-sh:\n      mode: sync\n      command: sh {artefact_file}\n    demo-cmd:\n      mode: sync\n      command: cmd /c {artefact_file}\n\ndemo_seeded: " + spelling + "\n"
			// Reseed cycle: seeded=false (flag spelled variously), all demo adapters
			// already present, so only demo_seeded flips.
			plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
			require.NoError(t, err)
			require.True(t, plan.demoSeededChanged, "spelling %q must be recognised as false and flipped", spelling)
			require.True(t, plan.changed)
			assert.Contains(t, string(plan.mergedText), "demo_seeded: true")
			assert.NotContains(t, string(plan.mergedText), "demo_seeded: "+spelling)
		})
	}
}

// TestENH238_CODEX001_CompanionPermCapped covers CODEX-001 on POSIX: both fallback
// paths (unsafe shape, decision 23; invalid merge, OD9) write the companion with
// the live config's bits capped at 0600, never wider.
func TestENH238_CODEX001_CompanionPermCapped(t *testing.T) {
	skipIfShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits (Windows mode is advisory)")
	}
	writeLive := func(dir, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(body), 0o644))
		require.NoError(t, os.Chmod(filepath.Join(dir, "gtms.config"), 0o600))
	}

	// Unsafe shape (adapters: {} flow mapping) -> companion.
	t.Run("unsafe-shape", func(t *testing.T) {
		dir := t.TempDir()
		body := "project:\n  name: \"proj\"\n  repo: \"org/proj\"\n\nadapters: {}\n"
		writeLive(dir, body)
		plan, err := planConfigMerge([]byte(body), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		require.True(t, plan.unsafe)
		require.NoError(t, applyMergePlan(dir, plan, true, false, &Result{}))
		info, err := os.Stat(filepath.Join(dir, "gtms.config.gtms-new"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "companion must not be wider than 0600")
	})

	// Invalid merge (new defaults key names a missing adapter) -> companion.
	t.Run("invalid-merge", func(t *testing.T) {
		dir := t.TempDir()
		body := "project:\n  name: \"proj\"\n  repo: \"org/proj\"\n\nadapters:\n  create:\n    manual-create:\n      mode: sync\n      script: gtms/adapters/manual-create.sh\ndefaults:\n  create: manual-create\n"
		shipped := body + "  prime: ghost-prime\n"
		writeLive(dir, body)
		cat := testCatalogueFrom(t, body)
		shippedNode, err := parseConfigNode([]byte(shipped))
		require.NoError(t, err)
		plan, err := planConfigMerge([]byte(body), mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true})
		require.NoError(t, err)
		require.True(t, plan.invalidMerged)
		require.NoError(t, applyMergePlan(dir, plan, true, false, &Result{}))
		info, err := os.Stat(filepath.Join(dir, "gtms.config.gtms-new"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "companion must not be wider than 0600")
	})
}
