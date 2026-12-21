package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/reader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-245: the gtms-compare starter skill ships as a Markdown-only comparison skill (the
// seventh starter skill), the catalogue README gains its row, and both six-skill READMEs
// (v0.4.1 and the integration README before this change) are registered as recognised priors
// so gtms init --force upgrades a pristine six-skill README in place. Modelled on enh232_test.go.

// TestENH245_InitScaffoldsCompareSkill verifies a fresh init writes the seventh skill as a
// single SKILL.md whose name matches its folder, carries a non-empty description and the
// provenance anchor, that the catalogue README lists it, and that the six existing skills
// still ship (AC1, AC5).
func TestENH245_InitScaffoldsCompareSkill(t *testing.T) {
	skipIfShort(t)
	dir := initGitRepo(t)
	_, err := Init(Options{ProjectRoot: dir, Name: "cmp", Repo: "org/cmp", Preset: PresetManual})
	require.NoError(t, err)

	skillDir := filepath.Join(dir, "gtms", "skills", "gtms-compare")
	entries, err := os.ReadDir(skillDir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "gtms-compare must ship only SKILL.md")
	assert.Equal(t, "SKILL.md", entries[0].Name())
	assert.False(t, entries[0].IsDir())

	body, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	require.NoError(t, err)
	content := string(body)
	assert.Contains(t, content, "name: gtms-compare",
		"frontmatter name must match the folder name")
	assert.Regexp(t, `(?m)^description:\s*\S`, content,
		"frontmatter must carry a non-empty description")
	assert.Contains(t, content, "This is a GTMS starter skill",
		"skill body must carry the provenance anchor")

	readme, err := os.ReadFile(filepath.Join(dir, "gtms", "skills", "README.md"))
	require.NoError(t, err)
	assert.Contains(t, string(readme), "gtms-compare",
		"the catalogue README must list the new skill")

	// The six existing skills still ship.
	for _, name := range []string{
		"gtms-tests-create", "gtms-tests-automate", "gtms-tests-execute",
		"gtms-tests-prime", "gtms-tests-verify-intent", "gtms-okf-index",
	} {
		assert.FileExists(t, filepath.Join(dir, "gtms", "skills", name, "SKILL.md"), "missing %s", name)
	}
}

// TestENH245_SkillIsMarkdownOnly is the Go-level drift guard for Decision 2 / AC5: the shipped
// gtms-compare skill runs no interpreter in a fenced block and references no bundled script.
// Mirrors TestENH232_SkillIsMarkdownOnly.
func TestENH245_SkillIsMarkdownOnly(t *testing.T) {
	raw, err := skillsFS.ReadFile("skills/gtms-compare/SKILL.md")
	require.NoError(t, err)
	content := string(raw)

	forbiddenFirstWord := map[string]bool{
		"python": true, "python3": true, "py": true, "node": true, "npx": true,
		"deno": true, "bun": true, "pwsh": true, "powershell": true, "go": true,
		"ruby": true, "perl": true,
	}
	inFence := false
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if !inFence {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		assert.False(t, forbiddenFirstWord[strings.ToLower(fields[0])],
			"fenced line starts with a forbidden interpreter word: %q", line)
		for _, w := range fields {
			lw := strings.ToLower(w)
			for _, ext := range []string{".py", ".js", ".ps1", ".rb"} {
				assert.False(t, strings.HasSuffix(lw, ext),
					"fenced line references a script file %q (ext %s)", w, ext)
			}
		}
	}
}

// TestENH245_SkillBodyEncodesDecisions is the drift guard for AC6-AC13: the shipped skill body
// states each ENH-245 decision. Each required substring is written into the skill, so a
// regression that drops a decision fails here. These are the Go-test checks the record assigns
// to AC5-AC13 (the way ENH-232's Go tests read gtms-okf-index).
func TestENH245_SkillBodyEncodesDecisions(t *testing.T) {
	raw, err := skillsFS.ReadFile("skills/gtms-compare/SKILL.md")
	require.NoError(t, err)
	// Collapse all whitespace runs to single spaces so phrase assertions are robust to
	// Markdown line wrapping (a phrase may wrap across lines in the source).
	body := strings.Join(strings.Fields(string(raw)), " ")

	cases := []struct {
		ac     string
		substr string
	}{
		// AC6: one reading, --all --json, the framework flags, drop in_neither, nothing else.
		{"AC6", "gtms compare <run-a> <run-b> [target] --all --json"},
		{"AC6", "--framework-a"},
		{"AC6", "--framework-b"},
		{"AC6", "in_neither"},
		{"AC6", "Use nothing else from GTMS"},
		// AC7 (reworded by ENH-266/Bill's Decision 5 change): neutral labels, the order tried,
		// the four plain reference labels, and totals only (no recall/precision/rate/percentage).
		{"AC7", "`same`, `differ`, `only_in_a` or `only_in_b`"},
		{"AC7", "`same`, `differ`, `only in A` and `only in B`"},
		{"AC7", "Try these three rows first"},
		{"AC7", "both fail"},
		{"AC7", "reference fail, measured pass"},
		{"AC7", "reference pass, measured fail"},
		{"AC7", "both pass"},
		{"AC7", "no rate, ratio or percentage"},
		// AC8: the reference side is named by the person, never worked out.
		{"AC8", "named by the person"},
		{"AC8", "Never work it out from a framework name or a run name"},
		{"AC8", "has not said which side is the reference, ask"},
		// AC9: no summary/triage. ENH-267 removed "The page shows results only" and the
		// sentence keeping evidence off the page (the page now shows manual evidence and who
		// ran each side); the no-summary / no-triage-note rule and the word "evidence" stay.
		{"AC9", "evidence"},
		{"AC9", "triage note"},
		// AC10: save location, filename from frameworks+runs only, 120-char rule, no clobber.
		{"AC10", "`compare` folder inside that GTMS folder"},
		{"AC10", "gtms-compare-<framework-a>-<run-a>-vs-<framework-b>-<run-b>.html"},
		{"AC10", "longer than 120 characters, use `gtms-compare.html`"},
		{"AC10", "never replace an existing ordinary file without the person's say-so"},
		{"AC10", "`-2`, `-3`"},
		{"AC10", "The target is never part of the file name"},
		// AC10a: find the GTMS folder by exactly one ordinary .gtms-root; stop otherwise.
		{"AC10a", "an ordinary `.gtms-root` file"},
		{"AC10a", "There must be exactly one"},
		{"AC10a", "When the marker is missing, is a link, or there is more than one, stop and write nothing"},
		// CODEX-001 (REV-342): a linked compare folder or a linked/non-regular destination must
		// not redirect the write out of the GTMS folder.
		{"AC10a", "must end up inside the GTMS folder's own"},
		{"AC10a", "is a symbolic link or a junction, stop and write nothing"},
		{"AC10a", "symbolic link, a hard link or anything other than an ordinary file"},
		// CODEX-001 (REV-343): the folder holding .gtms-root must itself be a real folder
		// inside the project; a linked/junction GTMS folder must stop the write.
		{"AC10a", "if that direct-child folder is a symbolic link or a junction, or does not resolve to a folder inside the project root"},
		// AC11: self-contained page, heading says what was compared, escaping.
		{"AC11", "loads nothing from outside itself"},
		{"AC11", "no remote script"},
		{"AC11", "the whole project"},
		{"AC11", "escaped so that text is never read as HTML"},
		// AC12: compare refusal -> stop, show message, write nothing; multi-framework -> ask.
		{"AC12", "exits non-zero"},
		{"AC12", "is not the JSON object you"},
		{"AC12", "write no page"},
		{"AC12", "more than one framework, show the"},
		// AC13 (reworded): Decision 9 now has two rules -- no per-test score, and no offer to
		// execute the tests that differ -- plus the reads-only/no-writing rule from Decision 3.
		{"AC13", "no score for any single test"},
		{"AC13", "never offers or instructs to execute the tests that differ"},
		{"AC13", "Run no command that writes a result or a note"},
	}
	for _, c := range cases {
		assert.Containsf(t, body, c.substr, "%s: skill body must state %q", c.ac, c.substr)
	}

	// AC7 negative: the shipped skill must not use the label names or figures that moved to
	// the kit outside the product. Case-insensitive.
	lower := strings.ToLower(body)
	for _, banned := range []string{"hit", "missed", "false alarm", "recall", "precision"} {
		assert.NotContainsf(t, lower, banned,
			"AC7: shipped skill must not use the kit term %q", banned)
	}
}

// TestENH245_SkillNamesCompareJSONValues ties the skill's neutral-label instruction to the
// actual CompareValue constants emitted in the --json output (internal/reader/compare.go), so
// the skill and the JSON contract cannot drift apart again (REV-342 CLAUDE-001 / CODEX-002).
// The skill must name the raw underscored JSON values it reads, not only the spaced page labels.
func TestENH245_SkillNamesCompareJSONValues(t *testing.T) {
	raw, err := skillsFS.ReadFile("skills/gtms-compare/SKILL.md")
	require.NoError(t, err)
	body := strings.Join(strings.Fields(string(raw)), " ")

	for _, v := range []reader.CompareValue{
		reader.CompareSame, reader.CompareDiffer, reader.CompareOnlyInA, reader.CompareOnlyInB,
	} {
		assert.Containsf(t, body, string(v),
			"skill must name the JSON compare value %q so it cannot drift from internal/reader/compare.go", string(v))
	}
	// The skill reads --all and then drops in_neither pairs; it still names the value it drops.
	assert.Contains(t, body, string(reader.CompareInNeither),
		"skill must name the in_neither value it drops")
}

// TestENH245_AC13aShippedTextHasNoBannedWord is the AC13a guard (ENH-266 / Decision 10): the
// banned word must not appear, in any case, in the shipped gtms-compare skill or the shipped
// catalogue README. GTMS is a generic test-management tool; a team may name its own framework
// that word, but nothing GTMS ships names it. The search token is assembled from pieces so the
// literal does not appear in this test's own source, which AC13a also covers.
func TestENH245_AC13aShippedTextHasNoBannedWord(t *testing.T) {
	for _, path := range []string{
		"skills/gtms-compare/SKILL.md",
		"skills/README.md",
	} {
		raw, err := skillsFS.ReadFile(path)
		require.NoError(t, err, "reading shipped %s", path)
		assertNoBannedShippedWord(t, string(raw), path)
	}
}

// TestENH245_ReadmePriorsRegistered verifies the catalogue README upgrade catalogue recognises
// all three older shipped READMEs (the v0.3.0-v0.4.0 five-skill, the v0.4.1 six-skill, and the
// integration six-skill before this change), none of which equals the live seven-skill README,
// which lists gtms-compare (Decision 2 / AC3).
func TestENH245_ReadmePriorsRegistered(t *testing.T) {
	priors := PresetAssetPriorVersions[skillCatalogueReadmeRelPath]
	require.Len(t, priors, 5, "the catalogue README must declare the v030, v041, pre-compare, pre-enh267 and pre-bug260 priors (BUG-260 added the pre-fix three-skill-bullet README)")

	// [0] must stay the v0.3.0-v0.4.0 five-skill prior (TestENH232 depends on this order).
	assert.NotContains(t, priors[0], "gtms-okf-index", "priors[0] must be the five-skill README")

	live, err := skillsFS.ReadFile("skills/README.md")
	require.NoError(t, err)
	assert.Contains(t, string(live), "gtms-compare", "the live README lists the seventh skill")

	v041 := priorVersionFile("skills-README-v041.md")
	preCompare := priorVersionFile("skills-README-pre-compare.md")
	require.Zero(t, strings.Count(v041, "\r"), "the v0.4.1 snapshot must stay LF-pinned")
	require.Zero(t, strings.Count(preCompare, "\r"), "the pre-compare snapshot must stay LF-pinned")

	for _, p := range []string{v041, preCompare} {
		assert.Contains(t, p, "gtms-okf-index", "a six-skill prior lists gtms-okf-index")
		assert.NotContains(t, p, "gtms-compare", "a six-skill prior must predate gtms-compare")
		assert.False(t, equalIgnoringEOL(p, string(live)), "no prior may equal the live README")
		assert.True(t, isKnownPriorAsset(skillCatalogueReadmeRelPath, p),
			"a six-skill README must be a recognised prior")
	}
	assert.False(t, equalIgnoringEOL(v041, preCompare), "the two six-skill READMEs must differ")
}

// TestENH245_InitForceUpgradesSixSkillReadme covers Decision 2 / AC3 end-to-end for each
// registered older README: a pristine copy (LF and CRLF) upgrades in place, and an edited copy
// is kept with exactly one companion. Mirrors TestENH232_InitForceUpgradesPristineReadme, over
// all three snapshots so the v0.4.1 defect fix is proven.
func TestENH245_InitForceUpgradesSixSkillReadme(t *testing.T) {
	skipIfShort(t)

	// The real shipped README asset, exactly as gtms init --force installs it.
	var readmeAsset PresetAsset
	common, err := commonUpgradeableAssets()
	require.NoError(t, err)
	for _, a := range common {
		if a.RelPath == skillCatalogueReadmeRelPath {
			readmeAsset = a
		}
	}
	require.Equal(t, skillCatalogueReadmeRelPath, readmeAsset.RelPath)
	require.Contains(t, readmeAsset.Content, "gtms-compare", "the catalogue installs the seven-skill README")

	snapshots := map[string]string{
		"five-skill-v030":       priorVersionFile("skills-README-v030.md"),
		"six-skill-v041":        priorVersionFile("skills-README-v041.md"),
		"six-skill-pre-compare": priorVersionFile("skills-README-pre-compare.md"),
	}

	for name, prior := range snapshots {
		prior := prior
		t.Run(name+"/pristine upgrades in place", func(t *testing.T) {
			dir := initGitRepo(t)
			bug203Write(t, dir, readmeAsset.RelPath, prior, readmeAsset.Perm)
			result := &Result{}
			require.NoError(t, applyUpgradeableAsset(dir, readmeAsset, true, result))
			assert.Equal(t, readmeAsset.Content, bug203Read(t, dir, readmeAsset.RelPath),
				"a pristine older README must upgrade to the seven-skill body")
			assert.Contains(t, strings.Join(result.Notes, "\n"),
				"Upgraded "+readmeAsset.RelPath+" to the current shipped version.")
			assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(readmeAsset.RelPath))+".gtms-new")
		})

		t.Run(name+"/pristine CRLF upgrades in place", func(t *testing.T) {
			dir := initGitRepo(t)
			bug203Write(t, dir, readmeAsset.RelPath, strings.ReplaceAll(prior, "\n", "\r\n"), readmeAsset.Perm)
			result := &Result{}
			require.NoError(t, applyUpgradeableAsset(dir, readmeAsset, true, result))
			assert.Equal(t, readmeAsset.Content, bug203Read(t, dir, readmeAsset.RelPath),
				"a CRLF older README must upgrade to the seven-skill body")
			assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(readmeAsset.RelPath))+".gtms-new")
		})

		t.Run(name+"/edited kept with one companion", func(t *testing.T) {
			dir := initGitRepo(t)
			edited := prior + "\n# team customisation: keep this line\n"
			bug203Write(t, dir, readmeAsset.RelPath, edited, readmeAsset.Perm)
			result := &Result{}
			require.NoError(t, applyUpgradeableAsset(dir, readmeAsset, true, result))
			assert.Equal(t, edited, bug203Read(t, dir, readmeAsset.RelPath),
				"an edited README must never be clobbered")
			companion := filepath.Join(dir, filepath.FromSlash(readmeAsset.RelPath)) + ".gtms-new"
			cb, rerr := os.ReadFile(companion)
			require.NoError(t, rerr)
			assert.Equal(t, readmeAsset.Content, string(cb), "the companion carries the seven-skill README")
			assert.Contains(t, strings.Join(result.Warnings, "\n"),
				readmeAsset.RelPath+" differs from the shipped version and was left untouched.")
		})
	}
}

// TestENH245_InitForceAddsSkillAndUpgradesReadme covers AC2 + AC3 through the full Init path on
// the integration six-skill README: the seventh skill is added and the README upgraded in place.
func TestENH245_InitForceAddsSkillAndUpgradesReadme(t *testing.T) {
	skipIfShort(t)
	dir := initGitRepo(t)
	_, err := Init(Options{ProjectRoot: dir, Name: "r", Repo: "org/r", Preset: PresetManual})
	require.NoError(t, err)

	// Simulate a pristine six-skill catalogue: remove the new skill, restore the pre-compare README.
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "gtms", "skills", "gtms-compare")))
	preCompare := priorVersionFile("skills-README-pre-compare.md")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gtms", "skills", "README.md"), []byte(preCompare), 0o644))

	result, err := Init(Options{ProjectRoot: dir, Name: "r", Repo: "org/r", Preset: PresetManual, Force: true})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(dir, "gtms", "skills", "gtms-compare", "SKILL.md"),
		"the seventh skill must be added by the forced refresh")
	readme := bug203Read(t, dir, skillCatalogueReadmeRelPath)
	assert.Contains(t, readme, "gtms-compare", "the pristine six-skill README must upgrade in place")
	assert.Contains(t, strings.Join(result.Notes, "\n"),
		"Upgraded "+skillCatalogueReadmeRelPath+" to the current shipped version.")
	assert.NoFileExists(t, filepath.Join(dir, "gtms", "skills", "README.md.gtms-new"))
}
