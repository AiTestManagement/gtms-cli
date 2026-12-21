package scaffold

// BUG-229: the byte-preserving gtms.config merge must never insert lines into the
// middle of a value that spans more than one physical line -- a plain, single- or
// double-quoted scalar continued across lines, or a bracketed (flow) list or mapping
// whose closing bracket is on a later line. At an insertion point such a value makes
// the run unsafe, routing it to a VALID gtms.config.gtms-new companion (the live file
// left byte-identical). Away from an insertion point the merge still happens in place
// (AC6). Block scalars (| and >) keep their existing behaviour (AC12).
//
// These are plan-level invariants (planConfigMerge is pure); the seven acceptance
// specs under gtms/test/cases/config-merge-multi-line-values/ cover the black-box
// behaviour end-to-end.

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// effectiveText returns the config text a user would end up loading after a plan: the
// companion when the run was diverted (unsafe/invalidMerged, live file untouched), else
// the in-place merged text. diverted reports which path was taken.
func effectiveText(t *testing.T, plan mergePlan) (text []byte, diverted bool) {
	t.Helper()
	if plan.unsafe || plan.invalidMerged {
		require.NotNil(t, plan.companionText, "a diverted plan must produce a companion")
		require.Nil(t, plan.mergedText, "a diverted plan leaves the live file untouched (no merged text)")
		return plan.companionText, true
	}
	require.NotNil(t, plan.mergedText, "an in-place plan must produce merged text")
	return plan.mergedText, false
}

// assertPairAdjacent asserts that first appears as a whole line and that second is the
// very next line (the multi-line value was not split). Comparison is EOL-insensitive.
func assertPairAdjacent(t *testing.T, text, first, second string) {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i+1 < len(lines); i++ {
		if lines[i] == first {
			require.Equal(t, second, lines[i+1],
				"the continuation line must immediately follow its first line (value not split)")
			return
		}
	}
	t.Fatalf("first line %q not found in effective config:\n%s", first, text)
}

// bug229Check plans a merge and asserts BUG-229 AC1-AC4 at the plan level: no planner
// error; the effective config loads; the continuation pair stays adjacent; and every
// wanted addition line is present. It returns the effective text and which route ran.
func bug229Check(t *testing.T, user string, flags mergeFlags, pairFirst, pairSecond string, additions ...string) ([]byte, bool) {
	t.Helper()
	plan, err := planConfigMerge([]byte(user), flags)
	require.NoError(t, err)
	text, diverted := effectiveText(t, plan)
	_, lerr := loadConfigBytes(text)
	require.NoError(t, lerr, "the effective gtms.config must load and validate")
	assertPairAdjacent(t, string(text), pairFirst, pairSecond)
	for _, add := range additions {
		assert.Contains(t, string(text), add, "the addition must be present in the effective config")
	}
	return text, diverted
}

// --- the three continuation shapes, as (first line, continuation line) pairs ---

type contShape struct {
	name        string
	first, cont string // the value key line and its continuation line
}

// adapterCommandShapes are command values continued onto a second line, at the adapter
// field indent used in the configs below (6 spaces for the key, 8 for the continuation).
func adapterCommandShapes() []contShape {
	return []contShape{
		{"plain", "      command: bats", "        --tap {artefact_file}"},
		{"single", "      command: 'bats", "        --tap {artefact_file}'"},
		{"double", "      command: \"bats", "        --tap {artefact_file}\""},
	}
}

// TestBUG229_DemoCommandBucketAndAdapters covers reproductions A and B at the
// end-of-command-bucket and end-of-adapters insertion points (--demo route), for the
// plain, single- and double-quoted continuation shapes.
func TestBUG229_DemoCommandBucketAndAdapters(t *testing.T) {
	skipIfShort(t)
	for _, sh := range adapterCommandShapes() {
		t.Run(sh.name, func(t *testing.T) {
			user := "project:\n" +
				"  team-note: keep me\n" +
				"  name: \"proj\"\n" +
				"  repo: \"no-origin-remote\"\n" +
				"  preset: manual\n\n" +
				"guidance: true\n\n" +
				"adapters:\n" +
				"  execute:\n" +
				"    my-runner:\n" +
				"      mode: sync\n" +
				sh.first + "\n" + sh.cont + "\n"
			for _, cmd := range []mergeFlags{{demoSeed: true}, {demoSeed: true, forceRoute: true}} {
				text, _ := bug229Check(t, user, cmd, sh.first, sh.cont, "demo-sh:", "demo_seeded: true")
				assert.Contains(t, string(text), "team-note: keep me", "the unknown key survives (AC1)")
			}
		})
	}
}

// TestBUG229_ShippedAdapterGainsKey covers "the end of a top-level section (adapters)
// that gains a shipped key" (the --force --preset shipped route): a new adapter is
// added to the execute bucket whose last adapter command is a continuation value.
func TestBUG229_ShippedAdapterGainsKey(t *testing.T) {
	skipIfShort(t)
	for _, sh := range adapterCommandShapes() {
		t.Run(sh.name, func(t *testing.T) {
			user := "project:\n" +
				"  name: \"proj\"\n" +
				"  repo: \"org/proj\"\n\n" +
				"defaults:\n" +
				"  execute: my-runner\n\n" +
				"adapters:\n" +
				"  execute:\n" +
				"    my-runner:\n" +
				"      mode: sync\n" +
				sh.first + "\n" + sh.cont + "\n"
			shipped := "project:\n" +
				"  name: \"proj\"\n" +
				"  repo: \"org/proj\"\n" +
				"adapters:\n" +
				"  execute:\n" +
				"    my-runner:\n" +
				"      mode: sync\n" +
				"      command: bats {artefact_file}\n" +
				"    new-runner:\n" +
				"      mode: sync\n" +
				"      command: sh {artefact_file}\n" +
				"defaults:\n" +
				"  execute: my-runner\n"
			cat := testCatalogueFrom(t, user) // new-runner is not in the user (earlier shipped) catalogue
			shippedNode, perr := parseConfigNode([]byte(shipped))
			require.NoError(t, perr)
			bug229Check(t, user, mergeFlags{shippedNode: shippedNode, catalogue: cat, forceRoute: true},
				sh.first, sh.cont, "new-runner:")
		})
	}
}

// TestBUG229_EndOfFile covers reproduction D / D2: the continuation value is the last
// thing in the file, so demo_seeded and the absent adapters section anchor at EOF.
// Includes the no-final-newline and CRLF cases of AC9.
func TestBUG229_EndOfFile(t *testing.T) {
	skipIfShort(t)
	base := "project:\n" +
		"  team-note: keep me\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"guidance: true\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n"
	shapes := []contShape{
		{"plain", "      command: bats", "        --tap {artefact_file}"},
		{"double", "      command: \"bats", "        --tap {artefact_file}\""},
	}
	for _, sh := range shapes {
		for _, eof := range []string{"newline", "no-newline", "crlf"} {
			t.Run(sh.name+"-"+eof, func(t *testing.T) {
				user := base + sh.first + "\n" + sh.cont + "\n"
				switch eof {
				case "no-newline":
					user = base + sh.first + "\n" + sh.cont // no trailing newline
				case "crlf":
					user = strings.ReplaceAll(base+sh.first+"\n"+sh.cont+"\n", "\n", "\r\n")
				}
				text, _ := bug229Check(t, user, mergeFlags{demoSeed: true}, sh.first, sh.cont, "demo-sh:", "demo_seeded: true")
				// demo_seeded must be its own line, never glued to the continuation.
				norm := strings.ReplaceAll(string(text), "\r\n", "\n")
				assert.NotContains(t, norm, "demo_seeded: true\n"+sh.cont, "demo_seeded must not precede the continuation line")
			})
		}
	}
}

// TestBUG229_AfterProjectGuidanceAbsent covers reproduction F: an absent guidance key
// is inserted after the project section, whose last value (name) is a continuation
// value, for all three shapes.
func TestBUG229_AfterProjectGuidanceAbsent(t *testing.T) {
	skipIfShort(t)
	off := false
	shapes := []contShape{
		{"plain", "  name: my", "    project"},
		{"single", "  name: 'my", "    project'"},
		{"double", "  name: \"my", "    project\""},
	}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			user := "project:\n" +
				"  repo: \"r\"\n" +
				"  preset: manual\n" +
				sh.first + "\n" + sh.cont + "\n\n" +
				"defaults:\n" +
				"  create: manual-create\n" +
				"  prime: manual-prime\n" +
				"  automate: manual-automate\n" +
				"  execute: manual-execute\n"
			bug229Check(t, user, mergeFlags{guidanceSet: &off}, sh.first, sh.cont, "guidance: false")
		})
	}
}

// TestBUG229_AfterProjectRepoPresetWriteBack covers reproduction C AND AC8: the preset
// write-back anchors after project.repo. When repo is a continuation value the write-back
// must keep repo whole and record a valid preset, and the WHOLE YAML tree the user set
// (unknown keys included) must survive -- compared as a generic tree, not the typed
// config (which has no preset field and drops unknown keys).
func TestBUG229_AfterProjectRepoPresetWriteBack(t *testing.T) {
	skipIfShort(t)
	shapes := []contShape{
		{"plain", "  repo: org/", "    repo-name"},
		{"single", "  repo: 'org/", "    repo-name'"},
		{"double", "  repo: \"org/", "    repo-name\""},
	}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			user := "project:\n" +
				"  team-note: keep me\n" +
				"  name: \"proj\"\n" +
				sh.first + "\n" + sh.cont + "\n\n" +
				"guidance: true\n\n" +
				"defaults:\n" +
				"  create: manual-create\n" +
				"  prime: manual-prime\n" +
				"  automate: manual-automate\n" +
				"  execute: manual-execute\n"
			text, _ := bug229Check(t, user, mergeFlags{presetWriteBack: "manual", preset: "manual", forceRoute: true},
				sh.first, sh.cont, "preset: manual")
			// AC8: every key path + value the user set survives in the effective config,
			// unknown keys included.
			assertWholeTreePreserved(t, user, string(text))
			// and project.preset is recorded.
			eff := flattenYAML(t, []byte(text))
			assert.Equal(t, "manual", eff["project.preset"], "project.preset recorded")
		})
	}
}

// TestBUG229_BracketedListAndMapping covers reproduction E (a bracketed list) and the
// bracketed-mapping shape: neither must gain lines before its closing bracket.
func TestBUG229_BracketedListAndMapping(t *testing.T) {
	skipIfShort(t)
	t.Run("list", func(t *testing.T) {
		user := "project:\n" +
			"  name: \"proj\"\n" +
			"  repo: \"no-origin-remote\"\n" +
			"  preset: manual\n\n" +
			"adapters:\n" +
			"  execute:\n" +
			"    my-runner:\n" +
			"      mode: sync\n" +
			"      command: bats {artefact_file}\n" +
			"      fail-exit-codes: [1,\n" +
			"        2\n" +
			"      ]\n\n" +
			"defaults:\n" +
			"  create: manual-create\n" +
			"  prime: manual-prime\n" +
			"  automate: manual-automate\n" +
			"  execute: manual-execute\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
		require.NoError(t, err)
		text, _ := effectiveText(t, plan)
		_, lerr := loadConfigBytes(text)
		require.NoError(t, lerr, "the effective config must load")
		assertBlockIntact(t, string(text), []string{"      fail-exit-codes: [1,", "        2", "      ]"})
		assert.Contains(t, string(text), "demo-sh:")
	})
	t.Run("mapping", func(t *testing.T) {
		user := "project:\n" +
			"  name: \"proj\"\n" +
			"  repo: \"no-origin-remote\"\n" +
			"  preset: manual\n\n" +
			"adapters:\n" +
			"  execute:\n" +
			"    my-runner:\n" +
			"      mode: sync\n" +
			"      command: bats {artefact_file}\n\n" +
			"defaults:\n" +
			"  create: manual-create\n" +
			"  prime: manual-prime\n" +
			"  automate: manual-automate\n" +
			"  execute: manual-execute\n" +
			"triage:\n" +
			"  values: {a: b,\n" +
			"    c: d\n" +
			"  }\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
		require.NoError(t, err)
		text, _ := effectiveText(t, plan)
		_, lerr := loadConfigBytes(text)
		require.NoError(t, lerr, "the effective config must load")
		assertBlockIntact(t, string(text), []string{"  values: {a: b,", "    c: d", "  }"})
		assert.Contains(t, string(text), "demo_seeded: true")
	})
}

// TestBUG229_FoldedBlockScalarAtInsertionPoint covers the AC12 half for `>` and `>-`:
// a folded block scalar at the insertion point still routes to a valid companion with
// the SAME expectation shape as the existing `|` test, and is not changed to an
// in-place merge.
func TestBUG229_FoldedBlockScalarAtInsertionPoint(t *testing.T) {
	skipIfShort(t)
	for _, indicator := range []string{">", ">-"} {
		t.Run(indicator, func(t *testing.T) {
			user := "project:\n" +
				"  name: \"proj\"\n" +
				"  repo: \"org/proj\"\n\n" +
				"adapters:\n" +
				"  execute:\n" +
				"    bats-runner:\n" +
				"      mode: sync\n" +
				"      command: " + indicator + "\n" +
				"        echo one\n" +
				"        echo two\n"
			assertUnsafeCompanion(t, user, mergeFlags{demoSeed: true, seeded: false}, "block scalar")
		})
	}
}

// TestBUG229_MultiLineAwayFromInsertionPoint covers AC6: a config with continuation
// values that are NOT at an insertion point still merges IN PLACE (not diverted), with
// every original line preserved. Mirrors tc-66512492.
func TestBUG229_MultiLineAwayFromInsertionPoint(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: my\n" +
		"    project\n" +
		"  repo: \"r\"\n" +
		"  preset: manual\n\n" +
		"guidance: true\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n" +
		"      command: bats\n" +
		"        --tap {artefact_file}\n" +
		"    last-runner:\n" + // a real sibling of my-runner, AFTER the multi-line command
		"      mode: sync\n" +
		"      command: echo ok\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n"
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
	require.NoError(t, err)
	require.False(t, plan.unsafe, "a multi-line value NOT at an insertion point must merge in place (AC6)")
	require.False(t, plan.invalidMerged)
	require.NotNil(t, plan.mergedText)
	m := string(plan.mergedText)
	assertPairAdjacent(t, m, "  name: my", "    project")
	assertPairAdjacent(t, m, "      command: bats", "        --tap {artefact_file}")
	assert.Contains(t, m, "demo_seeded: true")
	// every original line survives, in order
	for _, ln := range strings.Split(strings.TrimRight(user, "\n"), "\n") {
		assert.Contains(t, m, ln)
	}
	_, lerr := loadConfigBytes(plan.mergedText)
	require.NoError(t, lerr)
}

// divertingGuidanceConfig has no guidance key (guidance is on by default) and a `>-`
// block scalar as the last project value, so inserting a guidance key after the project
// section lands inside the block -> the toggle's change is diverted to the proposal file
// both before and after the main BUG-229 fix.
const divertingGuidanceConfig = `project:
  repo: "r"
  preset: manual
  name: >-
    my
    project

defaults:
  create: manual-create
  prime: manual-prime
  automate: manual-automate
  execute: manual-execute
`

// TestBUG229_GuidanceToggleAC10 covers the Owner Decision second defect: a standalone
// guidance toggle whose change is diverted to the proposal file must fail loudly, while
// an in-place change or an already-satisfied request still succeeds.
func TestBUG229_GuidanceToggleAC10(t *testing.T) {
	skipIfShort(t)

	t.Run("diverted-off-fails-loudly", func(t *testing.T) {
		dir := t.TempDir()
		cfg := filepath.Join(dir, "gtms.config")
		require.NoError(t, os.WriteFile(cfg, []byte(divertingGuidanceConfig), 0o644))

		// First run: the change is diverted; the toggle must error, name the companion by
		// an absolute path, and say the companion was written by this run.
		err := ApplyGuidanceToggle(cfg, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "left unchanged")
		companionAbs := filepath.Join(dir, "gtms.config.gtms-new")
		assert.Contains(t, err.Error(), companionAbs, "the error names the proposal file by its absolute path")
		assert.NotContains(t, err.Error(), "already", "the first run does not say the file was already there")
		// the live file is untouched; the companion exists and loads.
		live, _ := os.ReadFile(cfg)
		assert.Equal(t, divertingGuidanceConfig, string(live), "the live gtms.config is unchanged")
		comp, rerr := os.ReadFile(companionAbs)
		require.NoError(t, rerr, "the companion was written")
		_, lerr := loadConfigBytes(comp)
		require.NoError(t, lerr, "the companion loads")
		assert.Contains(t, string(comp), "guidance: false")

		// Second run: same input -> the existing companion is reused, the error says it was
		// already there, and no numbered companion appears.
		err2 := ApplyGuidanceToggle(cfg, false)
		require.Error(t, err2)
		assert.Contains(t, err2.Error(), "already")
		_, statErr := os.Stat(filepath.Join(dir, "gtms.config.gtms-new.2"))
		assert.True(t, os.IsNotExist(statErr), "no second companion is written on a re-run")
	})

	t.Run("already-on-succeeds-even-if-proposal-written", func(t *testing.T) {
		// Guidance is on by default (no key); asking for ON is the already-satisfied case.
		dir := t.TempDir()
		cfg := filepath.Join(dir, "gtms.config")
		require.NoError(t, os.WriteFile(cfg, []byte(divertingGuidanceConfig), 0o644))
		assert.NoError(t, ApplyGuidanceToggle(cfg, true), "asking for the setting already in effect must succeed")
	})

	t.Run("in-place-change-succeeds", func(t *testing.T) {
		dir := t.TempDir()
		cfg := filepath.Join(dir, "gtms.config")
		inplace := "project:\n  name: \"proj\"\n  repo: \"r\"\n  preset: manual\n\nguidance: true\n\n" +
			"defaults:\n  create: manual-create\n  prime: manual-prime\n  automate: manual-automate\n  execute: manual-execute\n"
		require.NoError(t, os.WriteFile(cfg, []byte(inplace), 0o644))
		require.NoError(t, ApplyGuidanceToggle(cfg, false), "an in-place guidance change must succeed")
		after, _ := os.ReadFile(cfg)
		assert.Contains(t, string(after), "guidance: false")
		_, statErr := os.Stat(filepath.Join(dir, "gtms.config.gtms-new"))
		assert.True(t, os.IsNotExist(statErr), "no proposal file on an in-place change")
	})
}

// TestBUG229_SeqItemContinuationAtInsertionPoint covers REV-310 CLAUDE-001: a block
// sequence whose last item is a plain scalar continued onto a second line, as the last
// value before an insertion point (demo_seeded at EOF). Before the fix the item's
// continuation was not spanned (sequence children got keyIndent -1), so demo_seeded was
// inserted between the item's two lines; now the span is anchored on the dash column.
func TestBUG229_SeqItemContinuationAtInsertionPoint(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"guidance: true\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n" +
		"      command: bats {artefact_file}\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n\n" +
		"notes-list:\n" +
		"  - first\n" +
		"  - a long\n" +
		"    note\n"
	text, _ := bug229Check(t, user, mergeFlags{demoSeed: true}, "  - a long", "    note", "demo_seeded: true", "demo-sh:")
	assert.Contains(t, string(text), "- first", "the earlier list item survives")
}

// TestBUG229_PlainScalarWithInteriorBlankLine covers REV-310 CODEX-002/CLAUDE-002: a
// plain scalar value with a blank line in the middle (`command: bats` / blank /
// `--tap ...`), as the last value before an insertion point. Before the fix the scan
// stopped at the blank line, recorded no span, and the demo insert split the value;
// now the blank is recognised as interior and the whole value is spanned.
func TestBUG229_PlainScalarWithInteriorBlankLine(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n" +
		"      command: bats\n\n" +
		"        --tap {artefact_file}\n"
	// Sanity: the starting config parses as intended (command is one multi-line scalar).
	cfg, lerr := loadConfigBytes([]byte(user))
	require.NoError(t, lerr, "the starting config must load")
	require.Contains(t, cfg.Adapters["execute"]["my-runner"].Command, "--tap",
		"the blank line must be interior to the plain command scalar")
	bug229Check(t, user, mergeFlags{demoSeed: true}, "      command: bats", "", "demo-sh:")
}

// TestBUG229_FlowValueQuotedBracketAcrossLines covers REV-310 CODEX-001: a flow list
// whose first item is a double-quoted string that contains a `]` and spans two lines,
// with the real closing bracket two lines later and plain items between. Before the fix
// the quote state reset per line, so the `]` inside the string terminated the scan early,
// the span was too short, and the demo insert (anchored at the last item, before the real
// `]`) was NOT relocated -> the companion was invalid and planConfigMerge returned an
// error. With the fix the quote state carries across lines, the span reaches the real
// `]`, and the companion is valid.
func TestBUG229_FlowValueQuotedBracketAcrossLines(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n" +
		"      command: bats {artefact_file}\n" +
		"      labels: [\"a\n" +
		"        b]\",\n" +
		"        2,\n" +
		"        3\n" +
		"      ]\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n"
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
	require.NoError(t, err, "the run must not error: the companion must be buildable and valid")
	text, _ := effectiveText(t, plan)
	_, lerr := loadConfigBytes(text)
	require.NoError(t, lerr, "the effective config must load (AC3)")
	assertBlockIntact(t, string(text), []string{"      labels: [\"a", "        b]\",", "        2,", "        3", "      ]"})
	assert.Contains(t, string(text), "demo-sh:")
}

// --- REV-310 cycle 2: findings against the character scanner, fixed by the
// structure-derived span computation. Each fails on the cycle-1 scanner. ---

// baseExecuteConfig returns a valid manual config whose execute.my-runner ends with the
// given extra field lines (already indented), so the last value before the demo insert
// point is the shape under test.
func baseExecuteConfig(extra string) string {
	return "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    my-runner:\n" +
		"      mode: sync\n" +
		extra +
		"\ndefaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n"
}

// TestBUG229_C2_AnchoredQuotedValue covers CODEX-001 (HIGH): a multi-line double-quoted
// value carrying a `&anchor` before the quote. yaml.v3 Column points at the anchor, not
// the opening quote, so the cycle-1 scanner recorded no span and the insert split the
// value in the LIVE file. Structure needs no column.
func TestBUG229_C2_AnchoredQuotedValue(t *testing.T) {
	skipIfShort(t)
	user := baseExecuteConfig("      command: &cmd \"bats\n        --tap x\"\n")
	bug229Check(t, user, mergeFlags{demoSeed: true}, "      command: &cmd \"bats", "        --tap x\"", "demo-sh:")
}

// TestBUG229_C2_TaggedQuotedValue covers CODEX-001 (HIGH) for a `!!str` tag prefix.
func TestBUG229_C2_TaggedQuotedValue(t *testing.T) {
	skipIfShort(t)
	user := baseExecuteConfig("      command: !!str \"bats\n        --tap x\"\n")
	bug229Check(t, user, mergeFlags{demoSeed: true}, "      command: !!str \"bats", "        --tap x\"", "demo-sh:")
}

// TestBUG229_C2_MultibytePrefix covers CODEX-001 (HIGH), absorbing cycle-1 CLAUDE-003: a
// non-ASCII character before a multi-line quoted value makes yaml.v3 Column (a rune
// count) misplace the byte-indexed scan. Structure reads no characters.
func TestBUG229_C2_MultibytePrefix(t *testing.T) {
	skipIfShort(t)
	// The key ends in e-acute (UTF-8 bytes 0xC3 0xA9), a 2-byte rune, so the value's
	// rune-column and byte-offset differ. Building the bytes at runtime keeps this source
	// file ASCII (the scaffold_source_shape_test ASCII guard) while still producing the
	// multibyte key the test needs.
	key := "      caf" + string([]byte{0xC3, 0xA9})
	user := baseExecuteConfig(key + ": \"bats\n        --tap x\"\n")
	bug229Check(t, user, mergeFlags{demoSeed: true}, key+": \"bats", "        --tap x\"", "demo-sh:")
}

// TestBUG229_C2_AnchoredBlockSequenceItem covers CODEX-002 (Medium): a block sequence
// introduced with `&items` whose last item is a plain scalar continued onto a second
// line. The cycle-1 walk used the sequence node's Column (the anchor's) as the item
// indent, so the continuation was missed and the EOF insert split the item.
func TestBUG229_C2_AnchoredBlockSequenceItem(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n\n" +
		"notes: &items\n" +
		"  - first\n" +
		"  - a long\n" +
		"    note\n"
	bug229Check(t, user, mergeFlags{demoSeed: true}, "  - a long", "    note", "demo_seeded: true")
}

// TestBUG229_C2_FlowColumnZeroComment covers CODEX-003 (Medium): a `#` at column 0 inside
// a multi-line flow collection. The cycle-1 scanner only treated `#` as a comment when
// preceded by whitespace, so a `]` in a column-0 comment ended the span early and the
// insert landed before the real `]`, writing an invalid proposal (AC3).
func TestBUG229_C2_FlowColumnZeroComment(t *testing.T) {
	skipIfShort(t)
	user := baseExecuteConfig("      command: bats {artefact_file}\n" +
		"      fail-exit-codes: [1,\n" +
		"        2,\n" +
		"#]\n" +
		"        3\n" +
		"      ]\n")
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
	require.NoError(t, err, "the companion must be buildable and valid")
	text, _ := effectiveText(t, plan)
	_, lerr := loadConfigBytes(text)
	require.NoError(t, lerr, "the effective config must load (AC3)")
	assertBlockIntact(t, string(text), []string{"      fail-exit-codes: [1,", "        2,", "#]", "        3", "      ]"})
	assert.Contains(t, string(text), "demo-sh:")
}

// TestBUG229_C2_ApostropheInUnquotedFlowItem covers CLAUDE-001 (Medium), introduced by
// the cycle-1 CODEX-001 fix: an apostrophe inside an UNQUOTED flow item (`[don't, x`)
// made the carried quote state true for the rest of the collection, so the closing
// bracket was never found, no span was recorded, and an invalid proposal was written.
func TestBUG229_C2_ApostropheInUnquotedFlowItem(t *testing.T) {
	skipIfShort(t)
	user := baseExecuteConfig("      command: bats {artefact_file}\n" +
		"      labels: [don't, x\n" +
		"        y\n" +
		"      ]\n")
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
	require.NoError(t, err, "the companion must be buildable and valid")
	text, _ := effectiveText(t, plan)
	_, lerr := loadConfigBytes(text)
	require.NoError(t, lerr, "the effective config must load (AC3)")
	assertBlockIntact(t, string(text), []string{"      labels: [don't, x", "        y", "      ]"})
	assert.Contains(t, string(text), "demo-sh:")
}

// TestBUG229_C3_DocumentMarkerAtEOF covers REV-310 cycle-3 CODEX-001/CLAUDE-002: a
// gtms.config that ends with a column-0 `...` (or trailing `---`) document marker. The
// last value's structural boundary is the end of the file, so before the fix the marker
// was treated as value content, the root-level demo inserts (the absent adapters section
// and demo_seeded) were relocated AFTER the marker, and yaml.v3 ignored them as a second
// document -- the loaded config silently lost the additions. The fix stops a value at the
// marker, keeping root inserts in the active document.
func TestBUG229_C3_DocumentMarkerAtEOF(t *testing.T) {
	skipIfShort(t)
	base := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"no-origin-remote\"\n" +
		"  preset: manual\n\n" +
		"defaults:\n" +
		"  create: manual-create\n" +
		"  prime: manual-prime\n" +
		"  automate: manual-automate\n" +
		"  execute: manual-execute\n"
	for _, marker := range []string{"...", "---"} {
		t.Run(marker, func(t *testing.T) {
			user := base + marker + "\n"
			plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true})
			require.NoError(t, err)
			text, _ := effectiveText(t, plan)
			cfg, lerr := loadConfigBytes(text)
			require.NoError(t, lerr, "the effective config must load")
			// The demo additions must be in the ACTIVE document, so a load sees them.
			require.NotNil(t, cfg.Adapters["execute"], "execute adapters must be in the active document")
			assert.NotNil(t, cfg.Adapters["execute"]["demo-sh"], "demo-sh must survive the load (not stranded after the marker)")
			assert.NotNil(t, cfg.Adapters["create"]["demo"], "demo create adapter must survive the load")
		})
	}
}

// --- helpers for the bracketed-block and whole-tree checks ---

// assertBlockIntact asserts the given consecutive lines appear consecutively (in order,
// nothing inserted between them) in text. EOL-insensitive.
func assertBlockIntact(t *testing.T, text string, block []string) {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i+len(block) <= len(lines); i++ {
		if lines[i] != block[0] {
			continue
		}
		match := true
		for k := 1; k < len(block); k++ {
			if lines[i+k] != block[k] {
				match = false
				break
			}
		}
		if match {
			return
		}
	}
	t.Fatalf("block %v not found intact in:\n%s", block, text)
}

// flattenYAML parses config bytes into a flat map of dotted key path -> scalar value
// (string form), for the whole-tree comparison (AC8). Sequences are indexed [i].
func flattenYAML(t *testing.T, data []byte) map[string]string {
	t.Helper()
	var root interface{}
	require.NoError(t, yaml.Unmarshal(data, &root))
	out := map[string]string{}
	var walk func(prefix string, v interface{})
	walk = func(prefix string, v interface{}) {
		switch n := v.(type) {
		case map[string]interface{}:
			for k, cv := range n {
				p := k
				if prefix != "" {
					p = prefix + "." + k
				}
				walk(p, cv)
			}
		case []interface{}:
			for i, cv := range n {
				walk(prefix+"."+strconv.Itoa(i), cv)
			}
		default:
			out[prefix] = scalarString(v)
		}
	}
	walk("", root)
	return out
}

func scalarString(v interface{}) string {
	b, _ := yaml.Marshal(v)
	return strings.TrimRight(string(b), "\n")
}

// assertWholeTreePreserved asserts every key path + scalar value in user is present and
// equal in effective (AC8). It does not forbid additions (the merge adds keys).
func assertWholeTreePreserved(t *testing.T, user, effective string) {
	t.Helper()
	before := flattenYAML(t, []byte(user))
	after := flattenYAML(t, []byte(effective))
	paths := make([]string, 0, len(before))
	for p := range before {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		av, ok := after[p]
		require.True(t, ok, "key path %q from the user config is missing after the merge", p)
		assert.Equal(t, before[p], av, "value at %q changed", p)
	}
}
