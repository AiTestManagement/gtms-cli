package scaffold

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-272: the gtms-tests-prime starter skill gains four instructions (name the run, name the
// agent, edit in place, work through a folder) and joins the gtms init --force upgrade
// catalogue. These Go tests pin that the installed skill carries the four instructions
// (AC1-AC4a fixed strings) and that the pre-change v0.3.0-to-v0.4.1 text is registered as the
// skill's single recognised prior version. The CLI-level refresh behaviour (AC10-AC12) is
// covered generically by the BUG-203 tests that iterate commonUpgradeableAssets(), which this
// skill now joins.

// primeSkillCommandLines returns the lines of the installed prime skill that, once leading and
// trailing spaces are removed, begin with "gtms prime <tc-id>" or "gtms execute <tc-id>" --
// the command-line definition the acceptance specs use.
func primeSkillCommandLines(t *testing.T) []string {
	t.Helper()
	body := string(readEmbeddedPrimeSkill(t))
	var lines []string
	for _, raw := range strings.Split(body, "\n") {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "gtms prime <tc-id>") || strings.HasPrefix(l, "gtms execute <tc-id>") {
			lines = append(lines, l)
		}
	}
	return lines
}

func readEmbeddedPrimeSkill(t *testing.T) []byte {
	t.Helper()
	b, err := skillsFS.ReadFile("skills/gtms-tests-prime/SKILL.md")
	require.NoError(t, err)
	return b
}

// TestENH272_PrimeSkillCarriesFourInstructions pins the fixed strings and command shapes the
// skill must carry (AC1-AC4a, AC15 skill half, AC16).
func TestENH272_PrimeSkillCarriesFourInstructions(t *testing.T) {
	body := string(readEmbeddedPrimeSkill(t))

	// AC1/AC2/AC3/AC4a fixed strings.
	for _, s := range []string{
		"GTMS_EXECUTED_BY",
		"gtms status <folder> --run <name>",
		`no result is recorded under run "<name>".`,
		"gtms/manual/records/",
	} {
		assert.Contains(t, body, s, "prime skill must contain %q", s)
	}
	// AC3: edit in place.
	assert.Regexp(t, regexp.MustCompile(`(?i)in place`), body, "prime skill must say to edit in place")

	// AC15 (skill half): a paragraph (no blank line within) with gtms init --force, copy, again.
	assert.True(t, paragraphWithAll(body, "gtms init --force", "copy", "again"),
		"prime skill must have a refresh paragraph naming gtms init --force and telling the reader to copy an installed copy again")

	// AC16: no banned word (any case) and no record ID anywhere in the shipped text (ENH-266 / AC7).
	assertNoBannedShippedWord(t, body, "prime skill")
	assert.NotRegexp(t, regexp.MustCompile(`(CON|ENH|BUG|DOC|REV)-[0-9]+`), body, "prime skill must carry no record ID")
}

// TestENH272_PrimeSkillCommandShapes pins AC1/AC2: both prime forms and both execute forms are
// shown, and no agent-prime/agent-execute command line lacks --run.
func TestENH272_PrimeSkillCommandShapes(t *testing.T) {
	lines := primeSkillCommandLines(t)
	require.NotEmpty(t, lines)

	has := func(pred func(string) bool) bool {
		for _, l := range lines {
			if pred(l) {
				return true
			}
		}
		return false
	}
	hasFlag := func(l, flag string) bool { return strings.Contains(l, flag) }

	// prime with no --force.
	assert.True(t, has(func(l string) bool {
		return strings.HasPrefix(l, "gtms prime <tc-id>") && hasFlag(l, "--adapter agent-prime") &&
			hasFlag(l, "--run <name>") && !hasFlag(l, "--force")
	}), "a prime command without --force must be shown")
	// prime with --force.
	assert.True(t, has(func(l string) bool {
		return strings.HasPrefix(l, "gtms prime <tc-id>") && hasFlag(l, "--adapter agent-prime") &&
			hasFlag(l, "--run <name>") && hasFlag(l, "--force")
	}), "a prime command with --force must be shown")
	// execute with no --executed-by (environment supplies the name).
	assert.True(t, has(func(l string) bool {
		return strings.HasPrefix(l, "gtms execute <tc-id>") && hasFlag(l, "--adapter agent-execute") &&
			hasFlag(l, "--run <name>") && !hasFlag(l, "--executed-by")
	}), "an execute command without --executed-by must be shown")
	// execute with --executed-by "<name>".
	assert.True(t, has(func(l string) bool {
		return strings.HasPrefix(l, "gtms execute <tc-id>") && hasFlag(l, "--adapter agent-execute") &&
			hasFlag(l, "--run <name>") && hasFlag(l, `--executed-by "`)
	}), "an execute command with a quoted --executed-by must be shown")

	// No agent-prime/agent-execute command line may lack --run.
	for _, l := range lines {
		if strings.Contains(l, "--adapter agent-prime") || strings.Contains(l, "--adapter agent-execute") {
			assert.Contains(t, l, "--run", "every agent prime/execute command line must carry --run: %q", l)
		}
	}
}

// TestENH272_PrimeSkillPriorVersionRegistered pins that the pre-change text is registered as the
// skill's recognised prior version and that gtms init --force upgrades a pristine earlier copy
// in place (Decision 6 / AC11).
func TestENH272_PrimeSkillPriorVersionRegistered(t *testing.T) {
	skipIfShort(t)

	live := string(readEmbeddedPrimeSkill(t))
	prior := priorVersionFile("gtms-tests-prime-SKILL.md")

	require.Zero(t, strings.Count(prior, "\r"), "the prior snapshot must stay LF-pinned")
	require.False(t, equalIgnoringEOL(prior, live),
		"the registered prior must differ from the new shipped skill, or no project would upgrade")

	priors := PresetAssetPriorVersions[skillPrimeRelPath]
	require.NotEmpty(t, priors, "the prime skill must declare a prior version")
	assert.True(t, isKnownPriorAsset(skillPrimeRelPath, prior), "the embedded prior must be recognised")

	// The real shipped asset, exactly as gtms init --force installs it.
	var standIn PresetAsset
	common, err := commonUpgradeableAssets()
	require.NoError(t, err)
	for _, a := range common {
		if a.RelPath == skillPrimeRelPath {
			standIn = a
		}
	}
	require.Equal(t, skillPrimeRelPath, standIn.RelPath, "the catalogue must install the prime skill")
	require.Equal(t, live, standIn.Content, "the catalogue must install the live prime skill")

	t.Run("pristine earlier copy upgrades in place", func(t *testing.T) {
		dir := initGitRepo(t)
		bug203Write(t, dir, standIn.RelPath, prior, standIn.Perm)
		result := &Result{}
		require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
		assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath),
			"a pristine earlier prime skill must upgrade to the new shipped body")
		assert.Contains(t, strings.Join(result.Notes, "\n"),
			"Upgraded "+standIn.RelPath+" to the current shipped version.")
		assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(standIn.RelPath))+".gtms-new")
	})

	t.Run("pristine CRLF earlier copy upgrades in place with LF", func(t *testing.T) {
		dir := initGitRepo(t)
		bug203Write(t, dir, standIn.RelPath, strings.ReplaceAll(prior, "\n", "\r\n"), standIn.Perm)
		result := &Result{}
		require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
		assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath),
			"a pristine CRLF earlier copy must still upgrade in place")
	})

	t.Run("edited copy kept with companion", func(t *testing.T) {
		dir := initGitRepo(t)
		edited := prior + "\n# team customisation: keep this line\n"
		bug203Write(t, dir, standIn.RelPath, edited, standIn.Perm)
		result := &Result{}
		require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
		assert.Equal(t, edited, bug203Read(t, dir, standIn.RelPath), "an edited copy must be kept")
		assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath+".gtms-new"),
			"the shipped body must be written beside an edited copy as .gtms-new")
	})
}

// paragraphWithAll reports whether body has a paragraph (a run of non-blank lines) that contains
// all of the given substrings (case-insensitively).
func paragraphWithAll(body string, subs ...string) bool {
	for _, para := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		lower := strings.ToLower(para)
		all := true
		for _, s := range subs {
			if !strings.Contains(lower, strings.ToLower(s)) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// TestENH272_PrimeSkillDoneMeansAResultUnderTheRun pins the review fix: the
// by-run status lists every test case of the folder, so the skill must not say
// that every listed test case is done. Only a row with a result under the run is.
func TestENH272_PrimeSkillDoneMeansAResultUnderTheRun(t *testing.T) {
	body := string(readEmbeddedPrimeSkill(t))
	flat := strings.Join(strings.Fields(body), " ")

	assert.NotContains(t, flat, "The test cases it lists are done",
		"status --run lists every test case; listed does not mean done")
	assert.Contains(t, flat, "A test case whose row shows a result under the run is done",
		"the skill must say done means a result under the run")
	assert.Contains(t, flat, "A row that shows `not run`, or no result, is not done yet",
		"the skill must say a not-run row is not done")
	assert.Contains(t, flat, "gtms status <tc-id> --run <name>",
		"the verify step must read the result under the run")
}

// TestENH272_PrimeSkillSaysAFailExitsOne pins the owner's addition of
// 2026-12-08: a recorded fail makes gtms execute exit 1, the result is still
// saved, and the agent must not run it again.
func TestENH272_PrimeSkillSaysAFailExitsOne(t *testing.T) {
	flat := strings.Join(strings.Fields(string(readEmbeddedPrimeSkill(t))), " ")
	for _, s := range []string{
		"When the result you recorded is `fail`, `gtms execute` exits with code 1.",
		"The result is still recorded, so do not run it again",
		"A `pass` or a `skip` exits with 0.",
	} {
		assert.Contains(t, flat, s, "prime skill must say %q", s)
	}
}
