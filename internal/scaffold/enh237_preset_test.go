package scaffold

// ENH-237 unit coverage: reading the recorded field (OD1), detection (OD3/OD4),
// resolution (OD4/OD6), the write-back merge (OD2), the OD15 project-shape refusal and
// the per-preset catalogue (OD7/OD8, AC14). These drive the pure/read-only seams
// directly so the behaviour is proven without a full binary build; the BATS specs in
// gtms/test/cases/init-record-detect-preset/ cover the CLI surface end to end.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func nodeFrom(t *testing.T, s string) *yaml.Node {
	t.Helper()
	n, err := parseConfigNode([]byte(s))
	require.NoError(t, err)
	require.NotNil(t, n)
	return n
}

// --- OD1: reading the recorded field ---

func TestENH237_RecordedPreset(t *testing.T) {
	cases := []struct {
		name          string
		cfg           string
		wantValue     string
		wantPresent   bool
		wantInvalid   bool
	}{
		{"recorded-bats", "project:\n  name: p\n  repo: r\n  preset: bats\n", "bats", true, false},
		{"missing", "project:\n  name: p\n  repo: r\n", "", false, false},
		{"null", "project:\n  name: p\n  repo: r\n  preset:\n", "", false, false},
		{"empty-string", "project:\n  name: p\n  repo: r\n  preset: \"\"\n", "", false, false},
		{"unknown-scalar", "project:\n  name: p\n  repo: r\n  preset: foo\n", "foo", true, true},
		{"list", "project:\n  name: p\n  repo: r\n  preset: [bats]\n", "", true, true},
		{"map", "project:\n  name: p\n  repo: r\n  preset: {name: bats}\n", "", true, true},
		{"via-merge-key", "base: &b\n  preset: playwright\nproject:\n  name: p\n  repo: r\n  <<: *b\n", "playwright", true, false},
		// CODEX-003: project itself (and project.preset) supplied through a TOP-LEVEL merge key.
		{"top-level-merge-key", "holder: &b\n  project:\n    name: p\n    repo: r\n    preset: bats\n<<: *b\n", "bats", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, present, invalid, _ := recordedPreset(nodeFrom(t, tc.cfg))
			assert.Equal(t, tc.wantValue, v)
			assert.Equal(t, tc.wantPresent, present)
			assert.Equal(t, tc.wantInvalid, invalid)
		})
	}
}

// --- OD3: detection by shape (no filesystem runner files) ---

func TestENH237_DetectPreset_ConfigSignal(t *testing.T) {
	dir := t.TempDir() // no runner files on disk
	manual := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    manual-execute-script:\n      mode: sync\n      script: gtms/adapters/manual-execute-script.sh\n      framework: manual\ndefaults:\n  execute: manual-execute-script\n"
	bats := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      script: gtms/adapters/bats-runner.sh\n      framework: bats\ndefaults:\n  execute: bats-runner\n"
	pw := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    playwright-runner:\n      mode: sync\n      script: gtms/adapters/playwright-runner.sh\n      framework: playwright\ndefaults:\n  execute: playwright-runner\n"
	both := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      framework: bats\n    playwright-runner:\n      mode: sync\n      framework: playwright\n"
	undetectable := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    my-runner:\n      mode: sync\n      script: tools/my.sh\n      framework: pytest\ndefaults:\n  execute: my-runner\n"
	// manual answer via a built-in default with no execute bucket entry for it
	builtinManual := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    agent-execute-script:\n      mode: sync\n      framework: manual\ndefaults:\n  execute: agent-execute\n"

	tests := []struct {
		name string
		cfg  string
		want []string
	}{
		{"manual", manual, []string{PresetManual}},
		{"bats", bats, []string{PresetBats}},
		{"playwright", pw, []string{PresetPlaywright}},
		{"both-runners-conflict", both, []string{PresetBats, PresetPlaywright}},
		{"undetectable", undetectable, []string{}},
		{"builtin-agent-execute-manual", builtinManual, []string{PresetManual}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			det := detectPreset(nodeFrom(t, tc.cfg), dir, "gtms")
			assert.Equal(t, tc.want, det.candidates)
		})
	}
}

// AC6a: a bats runner in the config with no runner file on disk is still one fit; a
// runner file with a manual config is a conflict.
func TestENH237_DetectPreset_FileSignal(t *testing.T) {
	batsCfg := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      framework: bats\ndefaults:\n  execute: bats-runner\n"
	manualCfg := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    manual-execute-script:\n      mode: sync\n      framework: manual\ndefaults:\n  execute: manual-execute-script\n"

	t.Run("bats-config-no-file-still-bats", func(t *testing.T) {
		dir := t.TempDir()
		det := detectPreset(nodeFrom(t, batsCfg), dir, "gtms")
		assert.Equal(t, []string{PresetBats}, det.candidates)
	})

	t.Run("manual-config-with-bats-file-conflict", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms", "adapters"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", "adapters", "bats-runner.sh"), []byte("#!/bin/sh\n"), 0o755))
		det := detectPreset(nodeFrom(t, manualCfg), dir, "gtms")
		assert.Equal(t, []string{PresetBats, PresetManual}, det.candidates)
	})

	// Orchestrator fix to logged decision 2 / OD3 signal 2: a runner file ONLY confirms
	// or conflicts, never creates a candidate. An undetectable config with a stray runner
	// file on disk stays undetectable (refused), not silently promoted to that preset.
	t.Run("undetectable-config-with-bats-file-stays-undetectable", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms", "adapters"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", "adapters", "bats-runner.sh"), []byte("#!/bin/sh\n"), 0o755))
		undetectableCfg := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    my-runner:\n      mode: sync\n      framework: pytest\ndefaults:\n  execute: my-runner\n"
		det := detectPreset(nodeFrom(t, undetectableCfg), dir, "gtms")
		assert.Empty(t, det.candidates, "a lone runner file must not make an undetectable config detectable")
	})
}

// CODEX-004: a runner inherited through a `<<` merge key but shadowed by a literal
// adapter of the same name must not count as that framework's signal.
func TestENH237_DetectPreset_ShadowedMergeEntry(t *testing.T) {
	dir := t.TempDir()
	// execute.bats-runner is supplied by `<<: *be` as framework bats, then shadowed by a
	// literal bats-runner with framework manual. The effective runner is manual, so no
	// bats signal -> detected manual, not a bats conflict.
	cfg := "project:\n  name: p\n  repo: r\n" +
		"base-exec: &be\n  bats-runner:\n    mode: sync\n    framework: bats\n" +
		"adapters:\n  execute:\n    <<: *be\n    bats-runner:\n      mode: sync\n      framework: manual\n" +
		"defaults:\n  execute: bats-runner\n"
	det := detectPreset(nodeFrom(t, cfg), dir, "gtms")
	assert.Equal(t, []string{PresetManual}, det.candidates, "the literal manual adapter shadows the merged bats runner")
	assert.NotContains(t, det.candidates, PresetBats)
}

// CODEX-001: ResolvePresetForInit refuses a non-regular gtms.config (symlink/FIFO/...)
// before reading it, the same boundary scaffold.Init enforces.
func TestENH237_ResolvePresetForInit_RefusesNonRegularConfig(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", ".gtms-root"), []byte(""), 0o644))
	target := filepath.Join(dir, "real-config.yaml")
	require.NoError(t, os.WriteFile(target, []byte("project:\n  name: p\n  repo: r\n"), 0o644))
	if err := os.Symlink(target, filepath.Join(dir, "gtms.config")); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
	_, err := ResolvePresetForInit(dir, "")
	require.Error(t, err, "a symlinked gtms.config must be refused before reading")
	assert.Contains(t, err.Error(), "not a regular file")
}

// --- OD4/OD6: resolution ---

func TestENH237_ResolvePreset(t *testing.T) {
	dir := t.TempDir()
	recordedBats := "project:\n  name: p\n  repo: r\n  preset: bats\n"
	detectBats := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      framework: bats\ndefaults:\n  execute: bats-runner\n"
	conflict := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      framework: bats\n    playwright-runner:\n      mode: sync\n      framework: playwright\n"
	undetectable := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    my-runner:\n      mode: sync\n      framework: pytest\ndefaults:\n  execute: my-runner\n"

	t.Run("recorded-no-flag", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, recordedBats), dir, "gtms", "")
		assert.True(t, r.Decided())
		assert.Equal(t, PresetBats, r.Preset)
		assert.Equal(t, PresetSourceRecorded, r.Source)
		assert.False(t, r.WriteBack)
	})
	t.Run("recorded-matching-flag", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, recordedBats), dir, "gtms", "bats")
		assert.True(t, r.Decided())
		assert.False(t, r.WriteBack)
	})
	t.Run("recorded-mismatch-refused", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, recordedBats), dir, "gtms", "manual")
		assert.False(t, r.Decided())
		err := r.RefusalError(false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bats")
		assert.Contains(t, err.Error(), "manual")
		assert.Contains(t, err.Error(), "not supported")
		assert.Contains(t, err.Error(), "gtms init --force")
	})
	t.Run("detected-written-back", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, detectBats), dir, "gtms", "")
		assert.True(t, r.Decided())
		assert.Equal(t, PresetBats, r.Preset)
		assert.Equal(t, PresetSourceDetected, r.Source)
		assert.True(t, r.WriteBack)
	})
	t.Run("conflict-no-flag-refused", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, conflict), dir, "gtms", "")
		assert.False(t, r.Decided())
		assert.Contains(t, r.RefusalError(false).Error(), "--preset")
		demoErr := r.RefusalError(true)
		assert.Contains(t, demoErr.Error(), "gtms init --force --preset")
		assert.Contains(t, demoErr.Error(), "gtms init --force --demo")
	})
	t.Run("conflict-settled-by-candidate", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, conflict), dir, "gtms", "bats")
		assert.True(t, r.Decided())
		assert.Equal(t, PresetBats, r.Preset)
		assert.True(t, r.WriteBack)
		assert.NotEmpty(t, r.ConflictNote)
	})
	t.Run("conflict-non-candidate-refused", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, conflict), dir, "gtms", "manual")
		assert.False(t, r.Decided())
		assert.Contains(t, r.RefusalError(false).Error(), "bats")
	})
	t.Run("undetectable-no-flag-refused", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, undetectable), dir, "gtms", "")
		assert.False(t, r.Decided())
		err := r.RefusalError(false)
		assert.Contains(t, err.Error(), "manual")
		assert.Contains(t, err.Error(), "bats")
		assert.Contains(t, err.Error(), "playwright")
	})
	t.Run("undetectable-settled-by-flag", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, undetectable), dir, "gtms", "playwright")
		assert.True(t, r.Decided())
		assert.Equal(t, PresetPlaywright, r.Preset)
		assert.True(t, r.WriteBack)
	})
	t.Run("invalid-value-refused", func(t *testing.T) {
		r := resolvePreset(nodeFrom(t, "project:\n  name: p\n  repo: r\n  preset: foo\n"), dir, "gtms", "")
		assert.False(t, r.Decided())
		err := r.RefusalError(false)
		assert.Contains(t, err.Error(), "project.preset")
		assert.Contains(t, err.Error(), "foo")
	})
}

// --- OD2: write-back through the merge ---

func TestENH237_WriteBack_InsertAndFill(t *testing.T) {
	t.Run("insert-after-repo", func(t *testing.T) {
		user := "project:\n  name: \"p\"\n  repo: \"org/p\"\nguidance: true\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{presetWriteBack: PresetBats})
		require.NoError(t, err)
		require.True(t, plan.changed)
		require.NotNil(t, plan.mergedText)
		assert.Contains(t, plan.addedKeyPaths, "project.preset")
		got := string(plan.mergedText)
		assert.Contains(t, got, "  repo: \"org/p\"\n  preset: bats\n")
		cfg, lerr := loadConfigBytes(plan.mergedText)
		require.NoError(t, lerr)
		_ = cfg
	})
	t.Run("fill-bare-null", func(t *testing.T) {
		user := "project:\n  name: \"p\"\n  repo: \"org/p\"\n  preset:\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{presetWriteBack: PresetBats})
		require.NoError(t, err)
		require.NotNil(t, plan.mergedText)
		got := string(plan.mergedText)
		assert.Contains(t, got, "  preset: bats\n")
		assert.Equal(t, 1, countPresetLines(got), "exactly one preset line")
	})
	t.Run("fill-empty-string", func(t *testing.T) {
		user := "project:\n  name: \"p\"\n  repo: \"org/p\"\n  preset: \"\"\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{presetWriteBack: PresetPlaywright})
		require.NoError(t, err)
		require.NotNil(t, plan.mergedText)
		got := string(plan.mergedText)
		assert.Contains(t, got, "  preset: playwright\n")
		assert.Equal(t, 1, countPresetLines(got))
	})
	t.Run("recorded-not-rewritten", func(t *testing.T) {
		// A present, valid field is never rewritten: resolvePreset returns WriteBack=false,
		// so the planner is never asked to write it back. Here we assert that asking to
		// write back when the field is present-and-valid does nothing surprising: the
		// planner only fills null/empty or inserts when absent.
		user := "project:\n  name: \"p\"\n  repo: \"org/p\"\n  preset: bats\n"
		plan, err := planConfigMerge([]byte(user), mergeFlags{presetWriteBack: PresetBats})
		require.NoError(t, err)
		assert.False(t, plan.changed, "a present, non-empty preset is never rewritten")
	})
}

func countPresetLines(s string) int {
	n := 0
	for _, line := range splitLines(s) {
		trimmed := line
		for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t') {
			trimmed = trimmed[1:]
		}
		if len(trimmed) >= 7 && trimmed[:7] == "preset:" {
			n++
		}
	}
	return n
}

// --- OD15: write-back into an unusual project shape is refused ---

func TestENH237_WriteBack_OD15_RefusedShapes(t *testing.T) {
	cases := []struct {
		name   string
		cfg    string
		phrase string
	}{
		{"flow-mapping", "project: {name: p, repo: r}\n", "is a flow mapping"},
		{"anchored", "project: &pj\n  name: p\n  repo: r\n", "is an anchored mapping"},
		{"alias", "base: &b\n  name: p\n  repo: r\nproject: *b\n", "is an alias"},
		{"merge-key", "base: &b\n  name: p\n  repo: r\nproject:\n  <<: *b\n", "YAML merge key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planConfigMerge([]byte(tc.cfg), mergeFlags{presetWriteBack: PresetBats})
			require.Error(t, err, "an unusual project shape must refuse write-back")
			assert.Contains(t, err.Error(), "project")
			assert.Contains(t, err.Error(), tc.phrase)
			assert.Contains(t, err.Error(), "block style")
		})
	}
	t.Run("recorded-field-in-flow-shape-refreshes", func(t *testing.T) {
		// AC16a: the same shapes with the field already recorded refresh normally (no
		// write-back requested, so no refusal).
		cfg := "project: {name: p, repo: r, preset: bats}\n"
		_, err := planConfigMerge([]byte(cfg), mergeFlags{})
		require.NoError(t, err)
	})
}

// --- OD7/OD8/AC14: the "shipped before" catalogue is per preset ---

func TestENH237_AC14_CataloguePerPreset(t *testing.T) {
	// A key shipped before by preset "other" but new to preset "mine" must be ADDED to a
	// project of preset "mine". Inject a controlled per-preset registry.
	otherOnly := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    special-runner:\n      mode: sync\n      script: gtms/adapters/special-runner.sh\n"
	otherCat, err := buildPresetCatalogue(map[string][]byte{"other-v1.0.0.yaml": []byte(otherOnly)})
	require.NoError(t, err)

	saved := activePerPresetCatalogues
	activePerPresetCatalogues = map[string]*presetCatalogue{
		"other": otherCat,
		"mine":  emptyPresetCatalogue(),
	}
	t.Cleanup(func() { activePerPresetCatalogues = saved })

	user := "project:\n  name: p\n  repo: r\nadapters:\n  create:\n    manual-create:\n      mode: sync\n      script: gtms/adapters/manual-create.sh\n"
	shipped := "project:\n  name: p\n  repo: r\nadapters:\n  execute:\n    special-runner:\n      mode: sync\n      script: gtms/adapters/special-runner.sh\n"
	shippedNode, err := parseConfigNode([]byte(shipped))
	require.NoError(t, err)

	// For preset "other", special-runner shipped before -> NOT added.
	planOther, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, forceRoute: true, preset: "other"})
	require.NoError(t, err)
	assert.NotContains(t, planOther.addedKeyPaths, "adapters.execute.special-runner",
		"a key shipped before by this preset must not be re-added")

	// For preset "mine", special-runner is new -> added.
	planMine, err := planConfigMerge([]byte(user), mergeFlags{shippedNode: shippedNode, forceRoute: true, preset: "mine"})
	require.NoError(t, err)
	assert.Contains(t, planMine.addedKeyPaths, "adapters.execute.special-runner",
		"a key new to this preset (only another preset shipped it) must be added")
}

// --- AC18: preset-bearing configs survive every route (field is an unknown-to-struct key) ---

func TestENH237_AC18_PresetFieldSurvivesRoutes(t *testing.T) {
	skipIfShort(t)
	configs := map[string]string{
		"recorded-bats": "project:\n  name: \"proj\"\n  repo: \"org/proj\"\n  preset: bats\nadapters:\n  execute:\n    bats-runner:\n      mode: sync\n      script: gtms/adapters/bats-runner.sh\n      framework: bats\ndefaults:\n  execute: bats-runner\n",
		"recorded-manual-comments": "project:\n  name: \"proj\"      # the project\n  repo: \"org/proj\"\n  preset: manual\n# top comment\nguidance: true\n",
	}
	for cname, cfg := range configs {
		for _, route := range bug227Routes() {
			t.Run(cname+"/"+route.name, func(t *testing.T) {
				dir := t.TempDir()
				cfgPath := filepath.Join(dir, "gtms.config")
				require.NoError(t, os.WriteFile(cfgPath, []byte(cfg), 0o644))
				plan, err := planConfigMerge([]byte(cfg), route.flags(t, []byte(cfg)))
				require.NoError(t, err)
				res := &Result{}
				require.NoError(t, applyMergePlan(dir, plan, route.writeBackup, false, res))
				written := cfg
				if res.ConfigCompanion != "" {
					b, rerr := os.ReadFile(filepath.Join(dir, res.ConfigCompanion))
					require.NoError(t, rerr)
					written = string(b)
				} else if plan.mergedText != nil {
					written = string(plan.mergedText)
				}
				// The recorded preset line survives verbatim in whatever file was written.
				assert.Contains(t, written, "preset: "+presetOf(cname))
			})
		}
	}
}

func presetOf(cname string) string {
	if cname == "recorded-bats" {
		return "bats"
	}
	return "manual"
}
