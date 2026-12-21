package scaffold

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-267: the gtms-compare starter skill now tells the agent to show manual evidence
// (ENH-265) and who ran each side (ENH-279) on the rows that stand out, closes the
// ENH-245 wording gaps, and joins the gtms init --force upgrade catalogue with two
// recognised prior texts (ENH-245 at 67c3653d8 and ENH-276 at 39286d60a). These Go
// tests pin the shipped skill text (AC1-AC10, AC14, AC17) and the upgrade registration
// (AC11-AC13 / Decision 6). What an agent does with the skill is checked by hand
// (AC19-AC29). Modelled on enh272_test.go.

func readEmbeddedCompareSkill(t *testing.T) string {
	t.Helper()
	b, err := skillsFS.ReadFile("skills/gtms-compare/SKILL.md")
	require.NoError(t, err)
	return string(b)
}

// compareSkillFlat returns the skill body with every whitespace run collapsed to a
// single space, so phrase assertions are robust to Markdown line wrapping.
func compareSkillFlat(t *testing.T) string {
	t.Helper()
	return strings.Join(strings.Fields(readEmbeddedCompareSkill(t)), " ")
}

// TestENH267_CompareSkillStatesDecisions pins the fixed strings the rewritten skill must
// carry, one group per decision / AC.
func TestENH267_CompareSkillStatesDecisions(t *testing.T) {
	flat := compareSkillFlat(t)

	must := []struct{ ac, substr string }{
		// AC1 (Decision 1): the row rule, stated by page label, for both modes.
		{"AC1", "Show evidence for every row the skill makes stand out, and for no other row"},
		{"AC1", "Decide which rows stand out by the page label, not by the raw `compare` value"},
		{"AC1", "The rows labelled same show no evidence"},
		{"AC1", "The rows labelled both pass show no evidence"},
		// AC2 (Decision 2): one row under the row, one <details> per side, closed, no script.
		{"AC2", "one full-width table row placed straight after the row"},
		{"AC2", "one `<details>` element for each side, closed when the page opens"},
		{"AC2", "Add no script: the page stays one self-contained file"},
		// AC3 (Decision 3): the three cases with exact words, and the evidence fields named.
		{"AC3", "show `No result`"},
		{"AC3", "show `No evidence kept`"},
		{"AC3", "show the other fields and `No steps recorded`"},
		{"AC3", "show its `path`, its `skip_reason` when present, its `defect` entries when present"},
		{"AC3", "every step with its `step`, `name`, `status`, and its `notes` and `defect` when present"},
		// AC4 (Decision 4): an error object is never rendered; non-zero exit means no page.
		{"AC4", "Never render an evidence object that carries an `error`"},
		{"AC4", "stops the skill before any page is written"},
		{"AC4", "exits non-zero"},
		{"AC4", "write no page"},
		// AC5 (Decision 5): show run kind and recorded name from the pair's keys; never the
		// evidence object's executed_by.
		{"AC5", "run_kind_a"},
		{"AC5", "run_kind_b"},
		{"AC5", "executed_by_a"},
		{"AC5", "executed_by_b"},
		{"AC5", "never the `executed_by` inside an evidence object"},
		// AC6: every value escaped; the evidence fields named among them; multi-line notes keep
		// their line breaks; no external script/style/image.
		{"AC6", "escaped so that text is never read as HTML"},
		{"AC6", "keeps its line breaks on the page"},
		{"AC6", "no remote script"},
		// AC7 (Decision 7 + Decision 9): the stated rules.
		{"AC7", "This is the only GTMS read the skill makes"},
		{"AC7", "The file and folder checks of the save step"},
		{"AC7", "The first run the person names is side A and the second is side B"},
		{"AC7", "both `--framework-a` and `--framework-b` are needed"},
		{"AC7", "`a` and `b`"},
		{"AC7", "`counts`"},
		{"AC7", "`pairs`"},
		{"AC7", "2026-12-12T14:03:27Z"},
		{"AC7", "shows `no result` in its result cell"},
		{"AC7", "still write the page"},
		{"AC7", "the lowest free number from 2 upward"},
		{"AC7", "shown in the heading exactly as the person gave it"},
		{"AC7", "shown as `(no run)` in the heading"},
		{"AC7", "A side with no run name uses `no-run` in its place in the name"},
		{"AC7", "Two sides that are the same run under the same framework are refused"},
		{"AC7", "both have no run name, unless their frameworks differ"},
		{"AC7", "recorded under the framework `manual`"},
		// AC8 (Decision 10): the Windows and the Linux/macOS link checks.
		{"AC8", "reparse point"},
		{"AC8", "On Windows, stop and write nothing if the item is a reparse point"},
		{"AC8", "has more than one hard link"},
		{"AC8", "On Linux and macOS, stop and write nothing if the item is a symbolic link"},
		{"AC8", "has a link count above one"},
		// AC9 (Decision 8): no summary and no triage note; the page is not "results only".
		{"AC9", "The page carries no summary and no triage note"},
	}
	for _, c := range must {
		assert.Containsf(t, flat, c.substr, "%s: skill must state %q", c.ac, c.substr)
	}

	// MUST-contain tokens from tc-40fa8668 (also covered above, pinned directly here).
	for _, tok := range []string{
		"evidence_a", "evidence_b", "run_kind_a", "run_kind_b", "executed_by_a",
		"executed_by_b", "<details>", "No result", "No evidence kept", "No steps recorded",
		"(no run)", "no-run", "reparse point", "triage note",
	} {
		assert.Containsf(t, flat, tok, "skill must contain the token %q (tc-40fa8668)", tok)
	}

	// MUST-NOT-contain, from Decisions 7/9 and AC9 (tc-40fa8668).
	for _, banned := range []string{
		"The page shows results only",
		"adapt the copy before use",
		"Run exactly one GTMS read",
		"`--framework-a` or `--framework-b`",
	} {
		assert.NotContainsf(t, flat, banned, "skill must no longer contain %q", banned)
	}

	// AC17 (ENH-266): nothing shipped names the banned word, any case.
	assertNoBannedShippedWord(t, flat, "gtms-compare skill (ENH-266 / AC17)")

	// The frontmatter description must not say "results only" (tc-40fa8668 step 3).
	desc := regexp.MustCompile(`(?m)^description:.*$`).FindString(readEmbeddedCompareSkill(t))
	require.NotEmpty(t, desc, "the skill must carry a description")
	assert.NotContains(t, strings.ToLower(desc), "results only",
		"the frontmatter description must not say 'results only'")
}

// TestENH267_CompareSkillPriorsRegistered pins that the two earlier shipped texts are
// registered as recognised priors and that gtms init --force upgrades a pristine earlier
// copy in place while keeping an edited copy with a companion (Decision 6 / AC11-AC13).
func TestENH267_CompareSkillPriorsRegistered(t *testing.T) {
	skipIfShort(t)

	live := readEmbeddedCompareSkill(t)
	first := priorVersionFile("gtms-compare-SKILL-first.md")
	second := priorVersionFile("gtms-compare-SKILL-second.md")
	// ENH-266 Decision 6: the pre-wording-change (ENH-267 shipped) skill is a third prior.
	third := priorVersionFile("gtms-compare-SKILL-third.md")

	require.Zero(t, strings.Count(first, "\r"), "the first prior snapshot must stay LF-pinned")
	require.Zero(t, strings.Count(second, "\r"), "the second prior snapshot must stay LF-pinned")
	require.Zero(t, strings.Count(third, "\r"), "the third prior snapshot must stay LF-pinned")

	// The two ENH-267 priors are the ENH-245 and ENH-276 texts: one without --no-run, one with.
	assert.Contains(t, first, "The page shows results only", "the first prior is the ENH-245 text")
	assert.NotContains(t, first, "--no-run-a", "the ENH-245 text predates the --no-run flags")
	assert.Contains(t, second, "--no-run-a", "the second prior is the ENH-276 text")
	assert.NotContains(t, first, "evidence_a", "no ENH-267 prior names the evidence keys")
	assert.NotContains(t, second, "evidence_a", "no ENH-267 prior names the evidence keys")
	// The third prior is the ENH-267 shipped body: it names the evidence keys and still carries
	// the two sentences ENH-266 reworded (so it differs from the live skill).
	assert.Contains(t, third, "evidence_a", "the third prior is the ENH-267 shipped body")
	assert.Contains(t, third, "against an earlier prediction",
		"the third prior keeps the pre-ENH-266 reference-side wording")

	require.False(t, equalIgnoringEOL(first, live), "a prior must differ from the new shipped skill")
	require.False(t, equalIgnoringEOL(second, live), "a prior must differ from the new shipped skill")
	require.False(t, equalIgnoringEOL(third, live), "a prior must differ from the new shipped skill")
	require.False(t, equalIgnoringEOL(first, second), "the priors must differ from each other")
	require.False(t, equalIgnoringEOL(first, third), "the priors must differ from each other")
	require.False(t, equalIgnoringEOL(second, third), "the priors must differ from each other")

	priors := PresetAssetPriorVersions[skillCompareRelPath]
	require.Len(t, priors, 3, "the compare skill must declare exactly its three earlier texts")
	assert.True(t, isKnownPriorAsset(skillCompareRelPath, first), "the ENH-245 prior must be recognised")
	assert.True(t, isKnownPriorAsset(skillCompareRelPath, second), "the ENH-276 prior must be recognised")
	assert.True(t, isKnownPriorAsset(skillCompareRelPath, third), "the ENH-267 (pre-ENH-266) prior must be recognised")

	// The real shipped asset, exactly as gtms init --force installs it.
	var standIn PresetAsset
	common, err := commonUpgradeableAssets()
	require.NoError(t, err)
	for _, a := range common {
		if a.RelPath == skillCompareRelPath {
			standIn = a
		}
	}
	require.Equal(t, skillCompareRelPath, standIn.RelPath, "the catalogue must install the compare skill")
	require.Equal(t, live, standIn.Content, "the catalogue must install the live compare skill")

	for _, tc := range []struct {
		name  string
		prior string
	}{
		{"ENH-245 prior", first},
		{"ENH-276 prior", second},
		{"ENH-267 prior", third},
	} {
		prior := tc.prior
		t.Run(tc.name+"/pristine upgrades in place", func(t *testing.T) {
			dir := initGitRepo(t)
			bug203Write(t, dir, standIn.RelPath, prior, standIn.Perm)
			result := &Result{}
			require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
			assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath),
				"a pristine earlier compare skill must upgrade to the new shipped body")
			assert.Contains(t, strings.Join(result.Notes, "\n"),
				"Upgraded "+standIn.RelPath+" to the current shipped version.")
			assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(standIn.RelPath))+".gtms-new")
		})

		t.Run(tc.name+"/pristine CRLF upgrades in place with LF", func(t *testing.T) {
			dir := initGitRepo(t)
			bug203Write(t, dir, standIn.RelPath, strings.ReplaceAll(prior, "\n", "\r\n"), standIn.Perm)
			result := &Result{}
			require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
			assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath),
				"a pristine CRLF earlier copy must still upgrade in place")
		})

		t.Run(tc.name+"/edited copy kept with companion", func(t *testing.T) {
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
}

// TestENH267_ReadmePriorUpgradesInPlace is the REV-389 F1 guard: the seven-skill catalogue
// README that shipped on integration before ENH-267 is a recognised prior, so gtms init
// --force upgrades a pristine copy of it (LF and CRLF) in place to the new refresh-note README,
// with no .gtms-new companion. Without this, an untouched ENH-245/ENH-276-era README would be
// kept with a companion instead of refreshed. Modelled on TestENH267_CompareSkillPriorsRegistered.
func TestENH267_ReadmePriorUpgradesInPlace(t *testing.T) {
	skipIfShort(t)

	prior := priorVersionFile("skills-README-pre-enh267.md")
	require.Zero(t, strings.Count(prior, "\r"), "the pre-enh267 README snapshot must stay LF-pinned")
	assert.Contains(t, prior, "gtms-compare", "the pre-enh267 README is the seven-skill README")
	assert.Contains(t, prior, "upgrades two files", "the pre-enh267 README carries the old refresh note")

	var readmeAsset PresetAsset
	common, err := commonUpgradeableAssets()
	require.NoError(t, err)
	for _, a := range common {
		if a.RelPath == skillCatalogueReadmeRelPath {
			readmeAsset = a
		}
	}
	require.Equal(t, skillCatalogueReadmeRelPath, readmeAsset.RelPath, "the catalogue must install the README")
	require.False(t, equalIgnoringEOL(prior, readmeAsset.Content),
		"the pre-enh267 README must differ from the new shipped README, or no project would upgrade")
	assert.True(t, isKnownPriorAsset(skillCatalogueReadmeRelPath, prior), "the pre-enh267 README must be recognised")

	t.Run("pristine upgrades in place", func(t *testing.T) {
		dir := initGitRepo(t)
		bug203Write(t, dir, readmeAsset.RelPath, prior, readmeAsset.Perm)
		result := &Result{}
		require.NoError(t, applyUpgradeableAsset(dir, readmeAsset, true, result))
		assert.Equal(t, readmeAsset.Content, bug203Read(t, dir, readmeAsset.RelPath),
			"a pristine pre-enh267 README must upgrade to the new shipped body")
		assert.Contains(t, strings.Join(result.Notes, "\n"),
			"Upgraded "+readmeAsset.RelPath+" to the current shipped version.")
		assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(readmeAsset.RelPath))+".gtms-new")
	})

	t.Run("pristine CRLF upgrades in place", func(t *testing.T) {
		dir := initGitRepo(t)
		bug203Write(t, dir, readmeAsset.RelPath, strings.ReplaceAll(prior, "\n", "\r\n"), readmeAsset.Perm)
		result := &Result{}
		require.NoError(t, applyUpgradeableAsset(dir, readmeAsset, true, result))
		assert.Equal(t, readmeAsset.Content, bug203Read(t, dir, readmeAsset.RelPath),
			"a CRLF pre-enh267 README must still upgrade in place")
		assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(readmeAsset.RelPath))+".gtms-new")
	})
}
