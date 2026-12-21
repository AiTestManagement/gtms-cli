package scaffold

// BUG-227 fix round (D2, D3, Owner Decision 1). The live gtms.config is never touched
// by any of these; each covers the gtms.config.gtms-new companion or the merge-key
// classification that decides whether one is written.
//
//   D2  -- the companion is the user's own file plus the planned additions (comments,
//          unknown top-level keys and unknown adapter fields survive; demo/preset
//          adapters are present), for every unsafe shape, via a byte-preserving splice.
//   D3  -- a merge key (<<) makes a mapping unsafe only when an insertion targets it.
//   OD1 -- a repeat run that would write the same companion writes no new file; a
//          changed one gets the next free number; the scan is link-safe.
//
// The D4 "corpus" (record Verification Criteria) runs a broad set of valid configs
// through every merge route and asserts user values survive, there is never a silent
// partial write, the RAW TEXT of the written file keeps every comment / unknown key /
// unknown adapter field, and a second run changes nothing on disk -- live, backups AND
// the set of companion files (OD1).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- D3: insertion-gated merge-key classification ---

func TestBUG227_D3_MergeKeyUnsafeOnlyWhenInsertionTargets(t *testing.T) {
	// Negative (the fix, tc-2a2ed173 row R3): a `<<` in adapters.execute that NO
	// insertion targets must NOT force the companion. The demo execute adapters are
	// already present, so nothing is inserted into the merge-keyed execute bucket.
	t.Run("merge-key-not-targeted-merges-in-place", func(t *testing.T) {
		user := `project:
  name: "proj"
  repo: "org/proj"

base: &ex
  bats-runner:
    mode: sync
    script: gtms/adapters/bats-runner.sh

adapters:
  execute:
    <<: *ex
    demo-sh:
      mode: sync
      command: sh {artefact_file}
    demo-cmd:
      mode: sync
      command: cmd /c {artefact_file}
`
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		assert.False(t, plan.unsafe, "a merge key in a bucket NO insertion targets must not force the companion")
		require.NotNil(t, plan.mergedText, "the merge must be applied in place, not sent to the companion")
		assert.Contains(t, string(plan.mergedText), "<<: *ex", "the merge key line is preserved untouched")
		_, lerr := loadConfigBytes(plan.mergedText)
		assert.NoError(t, lerr)
	})

	// Positive (tc-2ff98323 row M): a `<<` in a command bucket an insertion DOES target
	// stays unsafe.
	t.Run("merge-key-targeted-bucket-stays-unsafe", func(t *testing.T) {
		user := `project:
  name: "proj"
  repo: "org/proj"

base: &ex
  bats-runner:
    mode: sync
    script: gtms/adapters/bats-runner.sh

adapters:
  execute:
    <<: *ex
`
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		assert.True(t, plan.unsafe, "demo inserts execute adapters INTO the merge-keyed bucket, so it stays unsafe")
		assert.Contains(t, plan.unsafeReason, "merge key")
	})

	// A merge key in a mapping outside the merge (tc-2a2ed173 row R4): `<<` in
	// adapters.prime, demo inserts only into create/automate/execute -> prime untouched,
	// merges in place.
	t.Run("merge-key-in-untouched-prime-merges-in-place", func(t *testing.T) {
		user := `project:
  name: "proj"
  repo: "org/proj"

base-prime: &pr
  manual-prime-script:
    mode: sync
    script: gtms/adapters/manual-prime-script.sh

adapters:
  prime:
    <<: *pr
  execute:
    manual-execute-script:
      mode: sync
      script: gtms/adapters/manual-execute-script.sh
`
		plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		assert.False(t, plan.unsafe, "a merge key in adapters.prime (nothing inserted there) must merge in place")
		require.NotNil(t, plan.mergedText)
		assert.Contains(t, string(plan.mergedText), "<<: *pr", "the prime merge key is preserved")
		assert.Contains(t, string(plan.mergedText), "demo-sh:", "the demo execute adapters were merged in")
		_, lerr := loadConfigBytes(plan.mergedText)
		assert.NoError(t, lerr)
	})
}

// --- D2: the companion is a faithful byte-splice for every unsafe shape ---

func TestBUG227_D2_CompanionKeepsUserContentAndAdditions(t *testing.T) {
	skipIfShort(t)
	const comment = "# owned by the qa team"
	const unknownTop = "team: qa"
	const unknownField = "x-owner: bill"

	cases := []struct {
		name        string
		config      string
		mustSurvive []string
	}{
		{
			name: "merge-key-in-execute", // tc-2ff98323 row M
			config: `project:
  name: "proj"
  repo: "org/proj"

# owned by the qa team
team: qa

base-execute: &ex
  manual-execute-script:
    mode: sync
    script: gtms/adapters/manual-execute-script.sh
    framework: manual
    x-owner: bill

adapters:
  execute:
    <<: *ex
`,
			mustSurvive: []string{comment, unknownTop, unknownField, "<<: *ex"},
		},
		{
			name: "anchored-adapters-mapping", // tc-2ff98323 row A
			config: `project:
  name: "proj"
  repo: "org/proj"

# owned by the qa team
team: qa

adapters: &a
  execute:
    manual-execute-script:
      mode: sync
      script: gtms/adapters/manual-execute-script.sh
      framework: manual
      x-owner: bill
`,
			mustSurvive: []string{comment, unknownTop, unknownField},
		},
		{
			name: "empty-flow-adapters", // tc-2ff98323 row F
			config: `project:
  name: "proj"
  repo: "org/proj"

# owned by the qa team
team: qa

adapters: {}
`,
			mustSurvive: []string{comment, unknownTop},
		},
		{
			name: "block-scalar-at-insertion", // the "fallback" case: keep content too
			config: `project:
  name: "proj"
  repo: "org/proj"

# owned by the qa team
team: qa

adapters:
  execute:
    custom-runner:
      mode: sync
      x-owner: bill
      command: |
        echo start
        # a hash line inside the block scalar
        echo done
`,
			mustSurvive: []string{comment, unknownTop, unknownField, "# a hash line inside the block scalar"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := planConfigMerge([]byte(tc.config), mergeFlags{demoSeed: true, seeded: false})
			require.NoError(t, err)
			require.True(t, plan.unsafe, "the shape must route to the companion")
			require.NotNil(t, plan.companionText)
			m := string(plan.companionText)

			for _, s := range tc.mustSurvive {
				assert.Containsf(t, m, s, "user content %q must survive in the companion", s)
			}
			// Planned demo additions are present.
			assert.Contains(t, m, "demo-sh:", "demo adapters must be in the companion")
			assert.Contains(t, m, "demo-cmd:")
			assert.Contains(t, m, "demo_seeded: true")
			// The companion is a valid, loadable config (tc-cf2d840d).
			_, lerr := loadConfigBytes(plan.companionText)
			assert.NoError(t, lerr, "the companion must load")
		})
	}
}

// --- Owner Decision 1: companion dedup + link-safe scan ---

func TestBUG227_OD1_CompanionNotDuplicatedOnRerun(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"

# owned by the qa team
team: qa

adapters: {}
`
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gtms.config")
	require.NoError(t, os.WriteFile(cfgPath, []byte(user), 0o644))

	plan := func(src []byte) mergePlan {
		p, err := planConfigMerge(src, mergeFlags{demoSeed: true, seeded: false})
		require.NoError(t, err)
		require.True(t, p.unsafe)
		return p
	}

	// Run 1: writes gtms.config.gtms-new.
	res1 := &Result{}
	require.NoError(t, applyMergePlan(dir, plan([]byte(user)), true, false, res1))
	assert.Equal(t, "gtms.config.gtms-new", res1.ConfigCompanion)
	news, _ := filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))
	require.Len(t, news, 1)
	proposal1, err := os.ReadFile(filepath.Join(dir, "gtms.config.gtms-new"))
	require.NoError(t, err)

	// Run 2 (identical input): no new companion; still names the existing one.
	res2 := &Result{}
	require.NoError(t, applyMergePlan(dir, plan([]byte(user)), true, false, res2))
	assert.Equal(t, "gtms.config.gtms-new", res2.ConfigCompanion, "OD1: the existing companion is named, not .gtms-new.2")
	news, _ = filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))
	assert.Len(t, news, 1, "OD1: no new companion written for an identical proposal")
	after, err := os.ReadFile(filepath.Join(dir, "gtms.config.gtms-new"))
	require.NoError(t, err)
	assert.Equal(t, string(proposal1), string(after), "the existing companion is byte-identical")
	joined := strings.Join(res2.Warnings, "\n")
	assert.Contains(t, joined, "gtms.config.gtms-new", "the warning still names the companion")

	// Run 3 (edited config): the merged text differs, so the next free number is used.
	edited := strings.Replace(user, "team: qa", "team: ops", 1)
	require.NoError(t, os.WriteFile(cfgPath, []byte(edited), 0o644))
	res3 := &Result{}
	require.NoError(t, applyMergePlan(dir, plan([]byte(edited)), true, false, res3))
	assert.Equal(t, "gtms.config.gtms-new.2", res3.ConfigCompanion)
	editedProposal, err := os.ReadFile(filepath.Join(dir, "gtms.config.gtms-new.2"))
	require.NoError(t, err)
	assert.Contains(t, string(editedProposal), "team: ops")
	unchanged, err := os.ReadFile(filepath.Join(dir, "gtms.config.gtms-new"))
	require.NoError(t, err)
	assert.Equal(t, string(proposal1), string(unchanged), "the earlier companion is left byte-identical")
}

func TestBUG227_OD1_CompanionScanIsLinkSafe(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"
adapters: {}
`
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	require.True(t, plan.unsafe)

	t.Run("symlink-at-companion-name-not-followed", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(user), 0o644))
		target := filepath.Join(dir, "secret.txt")
		require.NoError(t, os.WriteFile(target, []byte("do not touch"), 0o644))
		if err := os.Symlink(target, filepath.Join(dir, "gtms.config.gtms-new")); err != nil {
			t.Skipf("symlinks unavailable on this host: %v", err)
		}
		res := &Result{}
		require.NoError(t, applyMergePlan(dir, plan, true, false, res))
		assert.Equal(t, "gtms.config.gtms-new.2", res.ConfigCompanion, "the symlinked name is taken; the companion goes to the next number")
		// The symlink target is unchanged (never written through).
		tgt, rerr := os.ReadFile(target)
		require.NoError(t, rerr)
		assert.Equal(t, "do not touch", string(tgt))
		fi, lerr := os.Lstat(filepath.Join(dir, "gtms.config.gtms-new"))
		require.NoError(t, lerr)
		assert.NotZero(t, fi.Mode()&os.ModeSymlink, "the symlink is still a symlink")
	})

	t.Run("directory-at-companion-name-skipped", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(user), 0o644))
		require.NoError(t, os.Mkdir(filepath.Join(dir, "gtms.config.gtms-new"), 0o755))
		res := &Result{}
		require.NoError(t, applyMergePlan(dir, plan, true, false, res))
		assert.Equal(t, "gtms.config.gtms-new.2", res.ConfigCompanion, "a directory at the name is skipped")
	})

	t.Run("unreadable-regular-companion-errors", func(t *testing.T) {
		if os.Getenv("GTMS_TEST_RUNNING_AS_ROOT") == "1" {
			t.Skip("root bypasses read permissions")
		}
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(user), 0o644))
		companion := filepath.Join(dir, "gtms.config.gtms-new")
		require.NoError(t, os.WriteFile(companion, []byte("earlier"), 0o000))
		// If the OS still lets us read it (Windows ignores 0o000, some CI runs as root),
		// skip rather than assert an error that cannot occur.
		if _, rerr := os.ReadFile(companion); rerr == nil {
			t.Skip("host does not enforce the unreadable-file permission")
		}
		res := &Result{}
		err := applyMergePlan(dir, plan, true, false, res)
		require.Error(t, err, "an unreadable regular companion must stop the run")
		assert.Contains(t, err.Error(), "gtms.config.gtms-new")
	})
}

// --- D4: merge-route invariant corpus (record Verification Criteria) ---

// bug227CorpusEntry is one valid config plus the user-content lines (comments, unknown
// top-level keys, unknown adapter fields) that MUST survive byte-for-byte in whatever
// file each route writes.
type bug227CorpusEntry struct {
	config   string
	survives []string
}

var bug227Corpus = map[string]bug227CorpusEntry{
	"block-standard": {config: `project:
  name: "proj"
  repo: "org/proj"

guidance: true

adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
      framework: bats
defaults:
  create: manual-create
  execute: bats-runner
`},
	"anchor-on-mode": {config: `project:
  name: "proj"
  repo: "org/proj"
adapters:
  execute:
    manual-execute-script:
      mode: &m sync
      script: gtms/adapters/manual-execute-script.sh
    agent-execute-script:
      mode: *m
      script: gtms/adapters/agent-execute-script.sh
`},
	"merge-key-execute": {config: `project:
  name: "proj"
  repo: "org/proj"

base: &ex
  bats-runner:
    mode: sync
    script: gtms/adapters/bats-runner.sh

adapters:
  execute:
    <<: *ex
`, survives: []string{"<<: *ex"}},
	"block-scalar-hash": {config: `project:
  name: "proj"
  repo: "org/proj"
adapters:
  execute:
    custom-runner:
      mode: sync
      command: |
        echo start
        # a comment line inside the block scalar
        echo done
`, survives: []string{"# a comment line inside the block scalar"}},
	"comments-everywhere": {config: `project:
  name: "proj"      # the project
  repo: "org/proj"  # the repo
# top comment
adapters:
  # create bucket
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
defaults:
  create: manual-create
`, survives: []string{"# top comment", "# create bucket"}},
	"mixed-quoting": {config: `project:
  name: proj
  repo: 'org/proj'
adapters:
  create:
    manual-create:
      mode: "sync"
      script: gtms/adapters/manual-create.sh
`},
	"demo-seeded-true": {config: `project:
  name: "proj"
  repo: "org/proj"
demo_seeded: true
adapters:
  create:
    demo:
      mode: sync
      script: _demo/adapters/create-demo.sh
`},
	"demo-seeded-True": {config: `project:
  name: "proj"
  repo: "org/proj"
demo_seeded: True
adapters:
  create:
    demo:
      mode: sync
      script: _demo/adapters/create-demo.sh
`},
	"demo-seeded-false": {config: `project:
  name: "proj"
  repo: "org/proj"
demo_seeded: false
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
`},
	"demo-seeded-False": {config: `project:
  name: "proj"
  repo: "org/proj"
demo_seeded: False
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
`},
	"missing-sections": {config: `project:
  name: "proj"
  repo: "org/proj"
guidance: true
`},
	"null-sections": {config: `project:
  name: "proj"
  repo: "org/proj"
adapters: null
defaults: null
`},
	"unknown-keys-and-fields": {config: `project:
  name: "proj"
  repo: "org/proj"
# owned by the qa team
team: qa
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
      x-owner: bill
`, survives: []string{"# owned by the qa team", "team: qa", "x-owner: bill"}},
	"empty-flow-with-unknowns": {config: `project:
  name: "proj"
  repo: "org/proj"
# owned by the qa team
team: qa
adapters: {}
`, survives: []string{"# owned by the qa team", "team: qa"}},
}

type bug227Route struct {
	name        string
	writeBackup bool
	demoRoute   bool
	guidance    bool
	flags       func(t *testing.T, cur []byte) mergeFlags
}

func bug227Routes() []bug227Route {
	guidanceOff := false
	return []bug227Route{
		{name: "force-preset", writeBackup: true, flags: func(t *testing.T, _ []byte) mergeFlags {
			shippedNode, curDefaults, err := shippedConfigNodeForPreset("proj", "org/proj", PresetBats, "gtms")
			require.NoError(t, err)
			return mergeFlags{shippedNode: shippedNode, currentDefaults: curDefaults, forceRoute: true}
		}},
		{name: "force-demo", writeBackup: true, demoRoute: true, flags: func(t *testing.T, cur []byte) mergeFlags {
			shippedNode, curDefaults, err := shippedConfigNodeForPreset("proj", "org/proj", PresetManual, "gtms")
			require.NoError(t, err)
			return mergeFlags{demoSeed: true, seeded: bug227IsSeeded(cur), forceRoute: true, shippedNode: shippedNode, currentDefaults: curDefaults}
		}},
		{name: "non-force-demo-unseeded", writeBackup: true, demoRoute: true, flags: func(t *testing.T, _ []byte) mergeFlags {
			return mergeFlags{demoSeed: true, seeded: false}
		}},
		{name: "non-force-demo-seeded", writeBackup: true, demoRoute: true, flags: func(t *testing.T, _ []byte) mergeFlags {
			return mergeFlags{demoSeed: true, seeded: true}
		}},
		{name: "guidance-toggle", writeBackup: false, guidance: true, flags: func(t *testing.T, _ []byte) mergeFlags {
			return mergeFlags{guidanceSet: &guidanceOff}
		}},
	}
}

func bug227IsSeeded(cur []byte) bool {
	cfg, err := loadConfigBytes(cur)
	if err != nil {
		return false
	}
	return cfg.DemoSeeded
}

func TestBUG227_D4_MergeRouteInvariants(t *testing.T) {
	skipIfShort(t)
	require.GreaterOrEqual(t, len(bug227Corpus), 12, "the corpus must hold at least 12 varied configs")
	for cname, entry := range bug227Corpus {
		userBytes := []byte(entry.config)
		baseCfg, err := loadConfigBytes(userBytes)
		require.NoErrorf(t, err, "corpus config %q must load", cname)
		for _, route := range bug227Routes() {
			t.Run(cname+"/"+route.name, func(t *testing.T) {
				dir := t.TempDir()
				cfgPath := filepath.Join(dir, "gtms.config")
				require.NoError(t, os.WriteFile(cfgPath, userBytes, 0o644))

				// --- run 1 ---
				plan, err := planConfigMerge(userBytes, route.flags(t, userBytes))
				require.NoError(t, err)
				res := &Result{}
				require.NoError(t, applyMergePlan(dir, plan, route.writeBackup, false, res))
				live1, err := os.ReadFile(cfgPath)
				require.NoError(t, err)

				companionWritten := res.ConfigCompanion != ""
				var written string // the file this route actually wrote (companion or live)
				if companionWritten {
					assert.Equal(t, string(userBytes), string(live1),
						"the live file must be byte-identical when a companion is written")
					cbytes, rerr := os.ReadFile(filepath.Join(dir, res.ConfigCompanion))
					require.NoError(t, rerr)
					resCfg, lerr := loadConfigBytes(cbytes)
					require.NoError(t, lerr, "the companion must be a valid config")
					bug227AssertUserValues(t, baseCfg, resCfg, route)
					written = string(cbytes)
				} else {
					resCfg, lerr := loadConfigBytes(live1)
					require.NoError(t, lerr, "the merged live file must be valid")
					bug227AssertUserValues(t, baseCfg, resCfg, route)
					if plan.mergedText != nil {
						assert.Equal(t, string(plan.mergedText), string(live1),
							"an in-place merge must write exactly the planned merged text")
					} else {
						assert.Equal(t, string(userBytes), string(live1),
							"a no-op run must leave the live file byte-identical")
					}
					written = string(live1)
				}

				// RAW-TEXT check: every user-content line survives verbatim in the written file.
				for _, s := range entry.survives {
					assert.Containsf(t, written, s,
						"raw user content %q must survive in the %s file", s, bug227WrittenKind(companionWritten))
				}

				baks1, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
				news1, _ := filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))

				// --- run 2 (identical, flags re-derived from the live file) ---
				plan2, err := planConfigMerge(live1, route.flags(t, live1))
				require.NoError(t, err)
				res2 := &Result{}
				require.NoError(t, applyMergePlan(dir, plan2, route.writeBackup, false, res2))
				live2, err := os.ReadFile(cfgPath)
				require.NoError(t, err)

				// Idempotency: the live file, the backups AND the companion set are all
				// identical after the second run (OD1 -- no new companion on a repeat).
				assert.Equal(t, string(live1), string(live2), "a second identical run must not change the live file")
				baks2, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
				assert.Equal(t, baks1, baks2, "no new backup on the second run")
				news2, _ := filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))
				assert.Equal(t, news1, news2, "OD1: no new companion on the second run")
			})
		}
	}
}

func bug227WrittenKind(companion bool) string {
	if companion {
		return "companion"
	}
	return "merged live"
}

// bug227AssertUserValues asserts that every value the user set loads unchanged in res,
// except the decided exceptions for the route (demo_seeded false->true on a demo route,
// and the guidance value on the guidance toggle). The corpus uses the default "gtms"
// parent and no --name/--repo overrides, so those exceptions do not arise here.
func bug227AssertUserValues(t *testing.T, base, res *config.Config, route bug227Route) {
	t.Helper()
	assert.Equal(t, base.Project.Name, res.Project.Name, "project.name must be preserved")
	assert.Equal(t, base.Project.Repo, res.Project.Repo, "project.repo must be preserved")

	for command, bucket := range base.Adapters {
		for name, bac := range bucket {
			rbucket, ok := res.Adapters[command]
			require.Truef(t, ok, "adapters.%s must survive", command)
			rac, ok := rbucket[name]
			require.Truef(t, ok, "adapters.%s.%s must survive", command, name)
			assert.Equalf(t, bac.Mode, rac.Mode, "adapters.%s.%s.mode", command, name)
			assert.Equalf(t, bac.Command, rac.Command, "adapters.%s.%s.command", command, name)
			assert.Equalf(t, bac.Script, rac.Script, "adapters.%s.%s.script", command, name)
			assert.Equalf(t, bac.Module, rac.Module, "adapters.%s.%s.module", command, name)
			assert.Equalf(t, bac.Framework, rac.Framework, "adapters.%s.%s.framework", command, name)
		}
	}

	for command, val := range base.Defaults {
		assert.Equalf(t, val, res.Defaults[command], "defaults.%s must be preserved", command)
	}

	if route.demoRoute {
		assert.True(t, res.DemoSeeded, "a demo route ends with demo_seeded: true")
	} else {
		assert.Equal(t, base.DemoSeeded, res.DemoSeeded, "demo_seeded must be unchanged off a demo route")
	}

	if route.guidance {
		assert.False(t, res.Guidance, "the guidance toggle must set guidance off")
	} else {
		assert.Equal(t, base.Guidance, res.Guidance, "guidance must be unchanged off the guidance route")
	}
}

// TestBUG227_RawTextCheckCatchesDroppedKey is the guard the record requires: a build that
// drops an unknown key from the written file must make the raw-text corpus check fail.
// Here we mimic a content-dropping companion and assert the same substring check reports
// the loss.
func TestBUG227_RawTextCheckCatchesDroppedKey(t *testing.T) {
	entry := bug227Corpus["unknown-keys-and-fields"]
	// A struct-re-marshal style output drops the comment, the unknown top-level key and
	// the unknown adapter field -- exactly the regression D2 forbids.
	dropped := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
demo_seeded: true
`
	var missing []string
	for _, s := range entry.survives {
		if !strings.Contains(dropped, s) {
			missing = append(missing, s)
		}
	}
	require.NotEmpty(t, missing, "the raw-text check must flag dropped user content")
	assert.ElementsMatch(t, entry.survives, missing, "every user-content line was dropped and must be flagged")
}

// --- BUG-227 Decision 2: refuse the shapes a faithful companion cannot cover ---

// TestBUG227_Decision2_RefusedShapes covers the shapes that now STOP the run before any
// change (no companion, live file untouched) with an error naming the shape and key path.
func TestBUG227_Decision2_RefusedShapes(t *testing.T) {
	skipIfShort(t)
	cases := []struct {
		name    string
		config  string
		flags   mergeFlags
		shape   string
		keyPath string
	}{
		{
			name: "non-empty-flow-adapters",
			config: `project:
  name: "proj"
  repo: "org/proj"
adapters: {create: {manual-create: {mode: sync, script: gtms/adapters/manual-create.sh}}}
`,
			flags: mergeFlags{demoSeed: true, seeded: false}, shape: "flow mapping", keyPath: "adapters",
		},
		{
			name: "alias-adapters-value",
			config: `project:
  name: "proj"
  repo: "org/proj"
base: &b
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
adapters: *b
`,
			flags: mergeFlags{demoSeed: true, seeded: false}, shape: "an alias", keyPath: "adapters",
		},
		{
			name: "anchored-command-bucket",
			config: `project:
  name: "proj"
  repo: "org/proj"
adapters:
  execute: &e
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
`,
			flags: mergeFlags{demoSeed: true, seeded: false}, shape: "anchored mapping", keyPath: "adapters.execute",
		},
		{
			name: "aliased-command-entry",
			config: `project:
  name: "proj"
  repo: "org/proj"
base: &e
  bats-runner:
    mode: sync
    script: gtms/adapters/bats-runner.sh
adapters:
  execute: *e
`,
			flags: mergeFlags{demoSeed: true, seeded: false}, shape: "an alias", keyPath: "adapters.execute",
		},
		{
			name: "non-empty-flow-command-entry",
			config: `project:
  name: "proj"
  repo: "org/proj"
adapters:
  execute: {bats-runner: {mode: sync, script: gtms/adapters/bats-runner.sh}}
`,
			flags: mergeFlags{demoSeed: true, seeded: false}, shape: "flow mapping", keyPath: "adapters.execute",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The plan refuses (no companion / merged text).
			assertMergeRefused(t, tc.config, tc.flags, tc.shape, tc.keyPath)
			// Applying the caller contract: a plan error means applyMergePlan is never
			// called, so the live file is untouched and nothing is written.
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "gtms.config")
			require.NoError(t, os.WriteFile(cfgPath, []byte(tc.config), 0o644))
			_, err := planConfigMerge([]byte(tc.config), tc.flags)
			require.Error(t, err)
			after, rerr := os.ReadFile(cfgPath)
			require.NoError(t, rerr)
			assert.Equal(t, tc.config, string(after), "the live file must be byte-identical after a refusal")
			news, _ := filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))
			assert.Empty(t, news, "no companion on a refusal")
			baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
			assert.Empty(t, baks, "no backup on a refusal")
		})
	}
}

// TestBUG227_Decision2_EmptyFlowCommandEntryFilled: `execute: {}` is filled like
// `adapters: {}`, not refused -- the companion carries the planned execute demo adapters.
func TestBUG227_Decision2_EmptyFlowCommandEntryFilled(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  execute: {}
`
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err, "an empty flow command entry is filled, not refused")
	require.True(t, plan.unsafe, "a flow command entry routes to the companion")
	require.NotNil(t, plan.companionText)
	m := string(plan.companionText)
	assert.Contains(t, m, "demo-sh:", "the execute demo adapters must be in the companion")
	assert.Contains(t, m, "demo-cmd:")
	assert.Contains(t, m, "demo_seeded: true")
	cfg, lerr := loadConfigBytes(plan.companionText)
	require.NoError(t, lerr, "the companion must load")
	require.NotNil(t, cfg.Adapters["execute"]["demo-sh"], "execute.demo-sh must be present in the adopted companion")
	require.NotNil(t, cfg.Adapters["execute"]["demo-cmd"], "execute.demo-cmd must be present in the adopted companion")
}

// TestBUG227_Decision2_BlockScalarExplicitIndent covers CODEX-003: a block scalar with
// an explicit indentation indicator (`|2`) whose first content line is MORE indented
// than a later content line. The span must cover the whole body so the companion insert
// lands AFTER it and the companion is valid (the old auto-detect dedented too early and
// produced invalid YAML).
func TestBUG227_Decision2_BlockScalarExplicitIndent(t *testing.T) {
	skipIfShort(t)
	user := "project:\n" +
		"  name: \"proj\"\n" +
		"  repo: \"org/proj\"\n" +
		"adapters:\n" +
		"  execute:\n" +
		"    custom-runner:\n" +
		"      mode: sync\n" +
		"      command: |2\n" +
		"          echo start\n" + // 10 spaces: over-indented first content line
		"        echo done\n" + //    8 spaces: later content line at the |2 level
		""
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	require.True(t, plan.unsafe, "a block scalar at the insertion point routes to the companion")
	require.NotNil(t, plan.companionText)
	m := string(plan.companionText)
	assert.Contains(t, m, "echo start")
	assert.Contains(t, m, "echo done")
	assert.Contains(t, m, "demo-sh:")
	cfg, lerr := loadConfigBytes(plan.companionText)
	require.NoError(t, lerr, "the companion must be valid YAML (insert placed after the block scalar body)")
	require.NotNil(t, cfg.Adapters["execute"]["custom-runner"], "the user's block-scalar adapter must survive")
}

// bug227Manifest returns a map of every file under root (slash-relative path -> content),
// used to assert a refused run changes nothing on disk.
func bug227Manifest(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return werr
		}
		if info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		b, berr := os.ReadFile(p)
		if berr != nil {
			// An unreadable file (e.g. a 0o000 companion in the CODEX-002 test) is
			// recorded by a stable marker, so before/after still compare equal when it
			// is left untouched.
			m[filepath.ToSlash(rel)] = "<unreadable>"
			return nil
		}
		m[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	require.NoError(t, err)
	return m
}

// TestBUG227_Decision2_DemoRefusalWritesNothing is the defect fix (found by BATS on
// tc-d49027c0 A1): a Decision 2 refusal on the demo route must happen BEFORE any demo
// file, guide or config write, so a refused run leaves the whole project byte-identical
// -- no _demo/, no changed or new file. Covers both --force --demo and plain --demo
// (the refusal shape is force-independent), exercising DemoSeed's pre-write plan.
func TestBUG227_Decision2_DemoRefusalWritesNothing(t *testing.T) {
	skipIfShort(t)
	// An anchored execute command bucket (tc-d49027c0 A1 shape): the demo inserts
	// execute adapters into it, so Decision 2 refuses.
	refused := `project:
  name: "proj"
  repo: "no-origin-remote"
guidance: true
adapters:
  create:
    manual-create:
      mode: sync
      script: gtms/adapters/manual-create.sh
  execute: &exec
    manual-execute:
      mode: sync
      script: gtms/adapters/manual-execute.sh
defaults:
  create: manual-create
  execute: manual-execute
`
	for _, force := range []bool{true, false} {
		label := "non-force-demo"
		if force {
			label = "force-demo"
		}
		t.Run(label, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", ".gtms-root"), []byte(""), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(refused), 0o644))
			before := bug227Manifest(t, dir)

			_, err := DemoSeed(dir, DemoOptions{Force: force, Name: "proj", Repo: "no-origin-remote"})
			require.Error(t, err, "a refused shape must stop DemoSeed")
			assert.Contains(t, err.Error(), "anchored mapping", "the error names the shape")
			assert.Contains(t, err.Error(), "adapters.execute", "the error names the key path")

			after := bug227Manifest(t, dir)
			assert.Equal(t, before, after, "a refused DemoSeed must leave every file byte-identical")
			_, statErr := os.Stat(filepath.Join(dir, "_demo"))
			assert.True(t, os.IsNotExist(statErr), "_demo/ must not be created on a refusal")
			news, _ := filepath.Glob(filepath.Join(dir, "gtms.config.gtms-new*"))
			assert.Empty(t, news, "no companion on a refusal")
			baks, _ := filepath.Glob(filepath.Join(dir, "gtms.config.bak*"))
			assert.Empty(t, baks, "no backup on a refusal")
		})
	}
}

// TestBUG227_Decision2_PreflightDemoMergeRefuses covers the --force --demo guard the CLI
// runs BEFORE Init (which would otherwise scaffold folders/.gitignore/assets first): the
// preflight is read-only and returns the refusal, so the CLI stops before Init writes.
func TestBUG227_Decision2_PreflightDemoMergeRefuses(t *testing.T) {
	skipIfShort(t)
	refused := `project:
  name: "proj"
  repo: "no-origin-remote"
adapters:
  execute: &exec
    manual-execute:
      mode: sync
      script: gtms/adapters/manual-execute.sh
`
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", ".gtms-root"), []byte(""), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(refused), 0o644))
	before := bug227Manifest(t, dir)

	err := PreflightDemoMerge(dir, DemoOptions{Force: true, Name: "proj", Repo: "no-origin-remote"})
	require.Error(t, err, "the preflight must surface the refusal")
	assert.Contains(t, err.Error(), "anchored mapping")
	assert.Contains(t, err.Error(), "adapters.execute")

	after := bug227Manifest(t, dir)
	assert.Equal(t, before, after, "the preflight is read-only and must change nothing")

	// A mergeable project (plain block adapters) passes the preflight.
	ok := `project:
  name: "proj"
  repo: "no-origin-remote"
adapters:
  execute:
    manual-execute:
      mode: sync
      script: gtms/adapters/manual-execute.sh
`
	dir2 := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir2, "gtms"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir2, "gtms", ".gtms-root"), []byte(""), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir2, "gtms.config"), []byte(ok), 0o644))
	require.NoError(t, PreflightDemoMerge(dir2, DemoOptions{Force: true, Name: "proj", Repo: "no-origin-remote"}),
		"a mergeable config must pass the preflight")
}

// --- REV-303 cycle-2 findings ---

// TestBUG227_REV303_CLAUDE001_MergeKeySuppliedPathRefusedOnRenamedForce: on a renamed
// folder (OD16 repair active), an execute-bucket `<<` whose anchor lives outside adapters
// and carries a gtms/-rooted path the repair would change must REFUSE -- the literal
// repair walk cannot see a merge-supplied path, so merging in place would leave it
// unrepaired (the same hidden-by-reference case as an alias-valued path).
func TestBUG227_REV303_CLAUDE001_MergeKeySuppliedPathRefusedOnRenamedForce(t *testing.T) {
	skipIfShort(t)
	// `<<` supplies the demo execute adapters (so nothing is inserted into execute and D3
	// would otherwise merge in place) AND a bats-runner with a gtms/ path.
	user := `project:
  name: "proj"
  repo: "org/proj"
base-exec: &ex
  demo-sh:
    mode: sync
    command: sh {artefact_file}
  demo-cmd:
    mode: sync
    command: cmd /c {artefact_file}
  bats-runner:
    mode: sync
    script: gtms/adapters/bats-runner.sh
adapters:
  execute:
    <<: *ex
`
	assertMergeRefused(t, user,
		mergeFlags{demoSeed: true, seeded: false, forceRoute: true, activeParent: "testing"},
		"renamed-folder repair must rewrite", "adapters.execute")
}

// TestBUG227_REV303_CODEX001_MergeSuppliedAdapterNotOverridden: when a command-bucket
// `<<` already supplies a targeted adapter name (a custom demo-sh), the planner must NOT
// insert an explicit shipped demo-sh that overrides it. The companion keeps the user's
// inherited definition and still adds the genuinely-new demo-cmd.
func TestBUG227_REV303_CODEX001_MergeSuppliedAdapterNotOverridden(t *testing.T) {
	skipIfShort(t)
	user := `project:
  name: "proj"
  repo: "org/proj"
base-exec: &ex
  demo-sh:
    mode: sync
    command: echo CUSTOM-USER-DEMO-SH
adapters:
  execute:
    <<: *ex
`
	plan, err := planConfigMerge([]byte(user), mergeFlags{demoSeed: true, seeded: false})
	require.NoError(t, err)
	require.True(t, plan.unsafe, "demo-cmd is still inserted into the merge-keyed bucket -> companion")
	require.NotNil(t, plan.companionText)
	m := string(plan.companionText)
	assert.Contains(t, m, "<<: *ex", "the merge key line is preserved")
	assert.Contains(t, m, "echo CUSTOM-USER-DEMO-SH", "the user's inherited demo-sh definition survives")
	assert.Contains(t, m, "demo-cmd:", "the genuinely-new demo-cmd is added")
	assert.NotContains(t, m, "command: sh {artefact_file}",
		"the shipped demo-sh must NOT be spliced in to override the inherited one")
	// Effective definition after adopting the companion: demo-sh is the user's custom one.
	cfg, lerr := loadConfigBytes(plan.companionText)
	require.NoError(t, lerr)
	require.NotNil(t, cfg.Adapters["execute"]["demo-sh"])
	assert.Equal(t, "echo CUSTOM-USER-DEMO-SH", cfg.Adapters["execute"]["demo-sh"].Command,
		"the inherited demo-sh definition must be unchanged in the adopted companion")
}

// TestBUG227_REV303_CODEX002_UnreadableCompanionStopsBeforeWrites: an unreadable regular
// gtms.config.gtms-new must stop the run with an error and NOTHING written, detected by
// the read-only pre-check before any demo/Init write (not only at apply time).
func TestBUG227_REV303_CODEX002_UnreadableCompanionStopsBeforeWrites(t *testing.T) {
	skipIfShort(t)
	// An anchored adapters mapping routes to the companion (not refused), so the Decision 1
	// companion scan runs.
	user := `project:
  name: "proj"
  repo: "no-origin-remote"
adapters: &a
  execute:
    manual-execute:
      mode: sync
      script: gtms/adapters/manual-execute.sh
`
	setup := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", ".gtms-root"), []byte(""), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms.config"), []byte(user), 0o644))
		companion := filepath.Join(dir, "gtms.config.gtms-new")
		require.NoError(t, os.WriteFile(companion, []byte("earlier companion"), 0o000))
		if _, rerr := os.ReadFile(companion); rerr == nil {
			t.Skip("host does not enforce the unreadable-file permission")
		}
		return dir
	}

	t.Run("DemoSeed-force", func(t *testing.T) {
		dir := setup(t)
		before := bug227Manifest(t, dir)
		_, err := DemoSeed(dir, DemoOptions{Force: true, Name: "proj", Repo: "no-origin-remote"})
		require.Error(t, err, "an unreadable companion must stop the run")
		assert.Contains(t, err.Error(), "gtms.config.gtms-new")
		assert.Equal(t, before, bug227Manifest(t, dir), "the project must be unchanged (no _demo/, no new file)")
		_, statErr := os.Stat(filepath.Join(dir, "_demo"))
		assert.True(t, os.IsNotExist(statErr), "_demo/ must not be created")
	})

	t.Run("DemoSeed-non-force", func(t *testing.T) {
		dir := setup(t)
		before := bug227Manifest(t, dir)
		_, err := DemoSeed(dir, DemoOptions{Force: false, Name: "proj", Repo: "no-origin-remote"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "gtms.config.gtms-new")
		assert.Equal(t, before, bug227Manifest(t, dir))
	})

	t.Run("PreflightDemoMerge-force-demo", func(t *testing.T) {
		dir := setup(t)
		before := bug227Manifest(t, dir)
		err := PreflightDemoMerge(dir, DemoOptions{Force: true, Name: "proj", Repo: "no-origin-remote"})
		require.Error(t, err, "the --force --demo preflight must catch the unreadable companion before Init")
		assert.Contains(t, err.Error(), "gtms.config.gtms-new")
		assert.Equal(t, before, bug227Manifest(t, dir), "the preflight writes nothing")
	})
}
