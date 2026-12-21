package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-197: the shared BATS TAP classifier decided a skip by searching the whole
// "ok" line for "# skip", so a passing test whose title contained that text was
// recorded as a skip; and each runner counted skips with a DIFFERENT search
// (`^ok .* # skip`), so the result and the summary on one record could disagree.
//
// Owner Decision option 1: an "ok" line is a skip when, and only when, it carries
// the skip marker -- a space, "#", a space, the word "skip" in any case, then end
// of line or a space. The classifier and a new count_bats_skips function apply the
// one rule, so the runner's result and its skip count cannot disagree. The runners
// take the count from the shared classifier and carry no skip search of their own.
//
// The real-shell behaviour (each AC2 line, the mixed-run count) is proved by the
// BATS cases in gtms/test/cases/bats-skip-marker-rule/ (tc-4d8206d7, tc-19837172,
// tc-33c4fb84, ...). These Go tests are the portable source-shape and
// upgrade-path guards; they do not spawn sh (REV-174 CLAUDE-001).

// TestBUG197_ShippedClassifierAndRunnerUseMarkerRule is a source-shape guard on
// the two LIVE scaffold constants: the classifier applies the marker rule through
// a shared predicate and exposes count_bats_skips; the runner takes its skip count
// from that function and carries no skip-text search of its own.
func TestBUG197_ShippedClassifierAndRunnerUseMarkerRule(t *testing.T) {
	// Classifier: the single marker rule, the shared predicate, and the counter.
	assert.Contains(t, batsTapHelper, `grep -Eqi ' # skip( |$)'`,
		"batsTapHelper must apply the BUG-197 skip marker as a single anchored rule")
	assert.Contains(t, batsTapHelper, "_bats_ok_line_is_skip()",
		"batsTapHelper must define the shared skip-line predicate")
	assert.Contains(t, batsTapHelper, "count_bats_skips()",
		"batsTapHelper must expose count_bats_skips for the runners")
	assert.NotContains(t, batsTapHelper, `grep -qi '# skip'`,
		"batsTapHelper must drop the old whole-line skip search")

	// Runner: count comes from the shared function; no skip search of its own.
	assert.Contains(t, batsRunnerScript, "count_bats_skips",
		"batsRunnerScript must take its skip count from the shared classifier")
	assert.NotContains(t, batsRunnerScript, `grep -Eci '^ok .* # skip'`,
		"batsRunnerScript must not carry a skip search of its own (BUG-197 AC6)")

	// AC6 guard, Go-level: no "#<opt-space>skip" token anywhere in the live runner
	// const. The BATS cases run the same check on the five on-disk runners.
	assert.NotRegexp(t, `#[[:space:]]*[Ss][Kk][Ii][Pp]`, batsRunnerScript,
		"the live runner const must carry no skip-directive token at all")
}

// TestBUG197_FrozenPriorBodiesAreGenuineAndDistinct proves the embedded pre-fix
// snapshots are the OLD bodies (so recognising them refreshes a real pre-fix
// project) and are NOT equal to the new shipped consts.
func TestBUG197_FrozenPriorBodiesAreGenuineAndDistinct(t *testing.T) {
	frozenClassifier := priorVersionFile("bats-tap-pre-bug197.sh")
	frozenRunner := priorVersionFile("bats-runner-pre-bug197.sh")

	// The frozen classifier is the pre-fix whole-line search, not the marker rule.
	assert.Contains(t, frozenClassifier, `grep -qi '# skip'`,
		"the frozen classifier snapshot must be the pre-BUG-197 whole-line search")
	assert.NotEqual(t, batsTapHelper, frozenClassifier,
		"the frozen classifier must differ from the current shipped classifier")

	// The frozen runner is the a4573f944 runner: the BUG-196 log: |2 block AND the
	// pre-fix skip-count search. That distinguishes it from the pre-BUG-196 runner.
	assert.Contains(t, frozenRunner, `grep -Eci '^ok .* # skip'`,
		"the frozen runner snapshot must carry the pre-BUG-197 skip-count search")
	assert.Contains(t, frozenRunner, "log: |2\n",
		"the frozen runner snapshot must be the post-BUG-196 (a4573f944) body")
	assert.NotEqual(t, batsRunnerScript, frozenRunner,
		"the frozen runner must differ from the current shipped runner")
}

// TestBUG197_PriorVersionsRegistered proves the force-upgrade catalogue now
// recognises both pre-fix bodies (so init --force refreshes an untouched project)
// while still recognising the pre-BUG-196 runner, and treats the CURRENT bodies as
// current (not priors) and a v0.2.0-shaped body as unrecognised.
func TestBUG197_PriorVersionsRegistered(t *testing.T) {
	const classifierRel = "gtms/adapters/lib/bats-tap.sh"
	const runnerRel = "gtms/adapters/bats-runner.sh"

	frozenClassifier := priorVersionFile("bats-tap-pre-bug197.sh")
	frozenRunner := priorVersionFile("bats-runner-pre-bug197.sh")

	// Classifier: the pre-fix body is a recognised prior; the current body is not.
	require.NotEmpty(t, PresetAssetPriorVersions[classifierRel],
		"the classifier must now have a prior-versions entry")
	assert.True(t, isKnownPriorAsset(classifierRel, frozenClassifier),
		"the pre-fix classifier must be a recognised prior version")
	assert.False(t, isKnownPriorAsset(classifierRel, batsTapHelper),
		"the current classifier is current, not a prior version")

	// Runner: both the a4573f944 body and the pre-BUG-196 body are recognised.
	assert.True(t, isKnownPriorAsset(runnerRel, frozenRunner),
		"the a4573f944 runner must be a recognised prior version")
	assert.True(t, isKnownPriorAsset(runnerRel, batsRunnerScriptPreBUG196),
		"the pre-BUG-196 runner must still be a recognised prior version")
	assert.False(t, isKnownPriorAsset(runnerRel, batsRunnerScript),
		"the current runner is current, not a prior version")

	// A v0.2.0-shaped body (different first line) is deliberately not recognised.
	legacy := "#!/bin/bash\n# legacy v0.2.0-style classifier\n"
	assert.False(t, isKnownPriorAsset(classifierRel, legacy),
		"a non-catalogued classifier body must not be recognised (tc-e6254930)")
}

// TestBUG197_PreBUG196RunnerConstUnchanged pins the frozen batsRunnerScriptPreBUG196
// const: it must stay the bare-log, pre-fix body and must never gain the BUG-197
// shared-count call. (BUG-196's own test pins the log block; this adds BUG-197's.)
func TestBUG197_PreBUG196RunnerConstUnchanged(t *testing.T) {
	assert.NotContains(t, batsRunnerScriptPreBUG196, "count_bats_skips",
		"the frozen pre-BUG-196 runner const must not be rewritten by BUG-197")
	assert.Contains(t, batsRunnerScriptPreBUG196, `grep -Eci '^ok .* # skip'`,
		"the frozen pre-BUG-196 runner const must keep its original skip-count search")
}

// TestBUG197_ClassifierForceUpgradePath mirrors TestBUG196_BatsRunnerForceUpgradePath
// for the classifier, which BUG-197 makes an upgradeable asset (it had no prior
// entry before, so a present copy was always skipped). It also confirms the
// a4573f944 runner now refreshes in place.
func TestBUG197_ClassifierForceUpgradePath(t *testing.T) {
	skipIfShort(t)
	const classifierRel = "gtms/adapters/lib/bats-tap.sh"
	classifierPath := func(dir string) string {
		return filepath.Join(dir, "gtms", "adapters", "lib", "bats-tap.sh")
	}
	write := func(dir, content string) {
		p := classifierPath(dir)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o755))
	}
	read := func(dir string) string {
		b, err := os.ReadFile(classifierPath(dir))
		require.NoError(t, err)
		return string(b)
	}
	companion := func(dir string) string { return classifierPath(dir) + ".gtms-new" }
	frozenClassifier := priorVersionFile("bats-tap-pre-bug197.sh")

	t.Run("pristine pre-fix classifier + force -> refreshed in place", func(t *testing.T) {
		dir := initGitRepo(t)
		write(dir, frozenClassifier)
		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))
		assert.Equal(t, batsTapHelper, read(dir),
			"a pristine pre-fix classifier must be refreshed to the corrected body")
		assert.Contains(t, result.FilesCreated, classifierRel)
		assert.NoFileExists(t, companion(dir))
		assert.Contains(t, strings.Join(result.Notes, "\n"),
			"Upgraded gtms/adapters/lib/bats-tap.sh to the current shipped version.")
	})

	t.Run("user-edited classifier + force -> kept, companion written", func(t *testing.T) {
		dir := initGitRepo(t)
		edited := batsTapHelper + "\n# LOCAL EDIT: keep me.\n"
		write(dir, edited)
		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))
		assert.Equal(t, edited, read(dir), "an edited classifier must not be clobbered")
		cb, err := os.ReadFile(companion(dir))
		require.NoError(t, err)
		assert.Equal(t, batsTapHelper, string(cb), "the companion carries the corrected classifier")
		joined := strings.Join(result.Warnings, "\n")
		assert.Contains(t, joined, classifierRel)
		assert.Contains(t, joined, ".gtms-new")
	})

	t.Run("current classifier + force -> skipped", func(t *testing.T) {
		dir := initGitRepo(t)
		write(dir, batsTapHelper)
		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))
		assert.Contains(t, result.FilesSkipped, classifierRel)
		assert.NotContains(t, result.FilesCreated, classifierRel)
	})

	t.Run("pristine a4573f944 runner + force -> refreshed to corrected runner", func(t *testing.T) {
		dir := initGitRepo(t)
		runnerPath := filepath.Join(dir, "gtms", "adapters", "bats-runner.sh")
		require.NoError(t, os.MkdirAll(filepath.Dir(runnerPath), 0o755))
		require.NoError(t, os.WriteFile(runnerPath, []byte(priorVersionFile("bats-runner-pre-bug197.sh")), 0o755))
		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))
		b, err := os.ReadFile(runnerPath)
		require.NoError(t, err)
		assert.Equal(t, batsRunnerScript, string(b),
			"a pristine a4573f944 runner must be refreshed to the corrected body")
		assert.NoFileExists(t, runnerPath+".gtms-new")
	})
}

// TestBUG197_RunnerClassifierCoupledUpgrade covers the BUG-197 fix-round defect
// (REV-321 CLAUDE-001 / CODEX-001): the bats runner and classifier must upgrade
// together under gtms init --force. A pristine prior runner refreshed to the new
// body (which calls count_bats_skips) beside a stale classifier (which does not
// define it) would, under set -e, kill the runner on a skipped run before it wrote
// a result contract. The fix keeps the old runner when the classifier stays stale.
func TestBUG197_RunnerClassifierCoupledUpgrade(t *testing.T) {
	skipIfShort(t)
	runnerPath := func(dir string) string { return filepath.Join(dir, "gtms", "adapters", "bats-runner.sh") }
	classPath := func(dir string) string { return filepath.Join(dir, "gtms", "adapters", "lib", "bats-tap.sh") }
	write := func(p, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o755))
	}
	read := func(p string) string {
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		return string(b)
	}
	frozenRunner := priorVersionFile("bats-runner-pre-bug197.sh")
	frozenClassifier := priorVersionFile("bats-tap-pre-bug197.sh")

	t.Run("pristine prior runner + locally edited stale classifier -> runner kept, both companioned", func(t *testing.T) {
		dir := initGitRepo(t)
		// The coordinator's scenario: an untouched (pristine prior) runner and a
		// locally edited classifier on a v0.3.x-v0.4.1 project. The edited classifier
		// is the pre-fix body plus a local change: not current, not a known prior.
		editedClassifier := frozenClassifier + "\n# LOCAL EDIT: keep me.\n"
		write(runnerPath(dir), frozenRunner)
		write(classPath(dir), editedClassifier)

		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))

		// The runner is KEPT as the old prior, not refreshed to the new body...
		assert.Equal(t, frozenRunner, read(runnerPath(dir)),
			"the runner must be kept when the classifier stays stale, not upgraded")
		// ...and the corrected runner is offered beside it.
		assert.Equal(t, batsRunnerScript, read(runnerPath(dir)+".gtms-new"),
			"the corrected runner must be written as a companion")
		// The classifier is kept (edited), corrected one offered beside it.
		assert.Equal(t, editedClassifier, read(classPath(dir)),
			"the edited classifier must not be clobbered")
		assert.Equal(t, batsTapHelper, read(classPath(dir)+".gtms-new"),
			"the corrected classifier must be written as a companion")

		// The core invariant: the on-disk pair is self-consistent. The kept old
		// runner does NOT call count_bats_skips (it uses its own skip count), so it
		// cannot die on an undefined function; it still writes a terminal contract on
		// a skip, with result and summary from the same old search.
		assert.NotContains(t, read(runnerPath(dir)), "count_bats_skips",
			"the kept old runner must not call the function the stale classifier lacks")
		assert.NotContains(t, read(classPath(dir)), "count_bats_skips",
			"the stale classifier does not define count_bats_skips (hence the coupling)")

		// The dangerous combination must never be produced.
		dangerous := read(runnerPath(dir)) == batsRunnerScript &&
			!strings.Contains(read(classPath(dir)), "count_bats_skips")
		assert.False(t, dangerous,
			"a new runner that calls count_bats_skips must never sit beside a classifier that lacks it")

		// REV-323 CODEX-002: a deferred present runner gets the exact conflict
		// wording the refresh specs assert, naming the actual companion, plus the
		// apply-order guidance naming the (remapped) classifier.
		joined := strings.Join(result.Warnings, "\n")
		assert.Contains(t, joined,
			"gtms/adapters/bats-runner.sh differs from the shipped version and was left untouched.",
			"the deferred runner must carry the conflict wording tc-4f5438fe/tc-e6254930 assert")
		assert.Contains(t, joined, "gtms/adapters/bats-runner.sh.gtms-new",
			"the warning must name the runner companion that was written")
		assert.Contains(t, joined, batsClassifierRelPath,
			"the guidance must name the classifier to apply first")
	})

	t.Run("pristine prior runner + pristine prior classifier -> both refreshed (coupling does not over-block)", func(t *testing.T) {
		dir := initGitRepo(t)
		write(runnerPath(dir), frozenRunner)
		write(classPath(dir), frozenClassifier)

		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))

		assert.Equal(t, batsRunnerScript, read(runnerPath(dir)),
			"a pristine prior runner upgrades in place when the classifier also does")
		assert.Equal(t, batsTapHelper, read(classPath(dir)),
			"a pristine prior classifier upgrades in place")
		assert.NoFileExists(t, runnerPath(dir)+".gtms-new")
		assert.NoFileExists(t, classPath(dir)+".gtms-new")
	})

	// REV-322 CLAUDE-002 / CODEX-001: an ABSENT runner beside a stale classifier
	// must not be written at the live path -- only the companion.
	t.Run("absent runner + stale classifier -> companion only, no working runner", func(t *testing.T) {
		dir := initGitRepo(t)
		editedClassifier := frozenClassifier + "\n# LOCAL EDIT\n"
		write(classPath(dir), editedClassifier)
		// Runner deliberately absent.

		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))

		assert.NoFileExists(t, runnerPath(dir),
			"no working runner may be created beside a stale classifier")
		assert.Equal(t, batsRunnerScript, read(runnerPath(dir)+".gtms-new"),
			"the corrected runner is offered as a companion")
		assert.Equal(t, editedClassifier, read(classPath(dir)),
			"the edited classifier is kept")
		assert.Equal(t, batsTapHelper, read(classPath(dir)+".gtms-new"))
		joined := strings.Join(result.Warnings, "\n")
		assert.Contains(t, joined, batsClassifierRelPath,
			"a warning must tell the user to apply the classifier proposal first")
		assert.Contains(t, joined, "gtms/adapters/bats-runner.sh.gtms-new",
			"the warning must name the runner companion that was written (REV-323 CODEX-002)")
		assert.Contains(t, joined, "was not installed",
			"the absent-runner warning must say the runner was not installed, not that it 'differs'")
	})

	// REV-323 CODEX-001 / CLAUDE-001: a NON-force init keeps an existing classifier
	// without upgrading it, so a config-less repo with an old bats-tap.sh and no
	// runner must not get the new runner beside the stale classifier.
	t.Run("non-force init + stale classifier + absent runner -> runner companion only", func(t *testing.T) {
		dir := initGitRepo(t)
		write(classPath(dir), frozenClassifier) // old pre-fix classifier; lacks count_bats_skips
		// Runner deliberately absent.

		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, false, result)) // NON-force

		assert.NoFileExists(t, runnerPath(dir),
			"a non-force init must not install a new runner beside a stale classifier")
		assert.Equal(t, batsRunnerScript, read(runnerPath(dir)+".gtms-new"),
			"the corrected runner is offered as a companion")
		assert.Equal(t, frozenClassifier, read(classPath(dir)),
			"a non-force init keeps the existing classifier untouched")
		assert.NoFileExists(t, classPath(dir)+".gtms-new",
			"a non-force init does not upgrade or companion the kept classifier")
		joined := strings.Join(result.Warnings, "\n")
		assert.Contains(t, joined, "gtms/adapters/bats-runner.sh.gtms-new",
			"the warning must name the runner companion that was written")
		assert.Contains(t, joined, batsClassifierRelPath,
			"the guidance must name the classifier to apply first")
	})

	// REV-322 CODEX-001 / CLAUDE-001: a symlinked classifier pointing at the
	// current body is refused by the apply path (non-regular leaf) and must read
	// as "not current", so the runner must NOT be upgraded. The pre-fix pre-check
	// read through the symlink and upgraded the runner beside a refused classifier.
	t.Run("symlinked classifier -> runner not upgraded, symlink left untouched", func(t *testing.T) {
		dir := initGitRepo(t)
		target := filepath.Join(dir, "elsewhere-bats-tap.sh")
		require.NoError(t, os.WriteFile(target, []byte(batsTapHelper), 0o644))
		require.NoError(t, os.MkdirAll(filepath.Dir(classPath(dir)), 0o755))
		if err := os.Symlink(target, classPath(dir)); err != nil {
			t.Skipf("symlinks unsupported here (needs privilege on Windows): %v", err)
		}
		write(runnerPath(dir), frozenRunner)

		result := &Result{}
		require.NoError(t, installPresetAssets(dir, PresetBats, true, result))

		assert.Equal(t, frozenRunner, read(runnerPath(dir)),
			"a symlinked (refused) classifier must not let the runner upgrade")
		assert.Equal(t, batsRunnerScript, read(runnerPath(dir)+".gtms-new"),
			"the corrected runner is offered as a companion")
		fi, err := os.Lstat(classPath(dir))
		require.NoError(t, err)
		assert.NotZero(t, fi.Mode()&os.ModeSymlink,
			"the classifier symlink must be left untouched by the refusing apply path")
	})

	// REV-322 CODEX-001: applying the classifier FIRST means a failed classifier
	// apply aborts before the runner is touched, so a half-applied refresh never
	// leaves an incompatible new-runner + old-classifier pair.
	t.Run("classifier apply error aborts before the runner is touched", func(t *testing.T) {
		dir := initGitRepo(t)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "gtms", "adapters"), 0o755))
		write(runnerPath(dir), frozenRunner)
		// Make the classifier's parent a regular file, so its apply fails.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", "adapters", "lib"), []byte("x"), 0o644))

		result := &Result{}
		err := installPresetAssets(dir, PresetBats, true, result)
		require.Error(t, err, "a failed classifier apply must abort the bats install")
		assert.Equal(t, frozenRunner, read(runnerPath(dir)),
			"the runner must be untouched when the classifier apply fails")
		assert.NoFileExists(t, runnerPath(dir)+".gtms-new",
			"no runner companion when the install aborted before the runner")
	})
}
