package scaffold

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-249 AC18: the gtms-tests-prime and gtms-tests-execute starter skills gain an --env note
// (the environment is recorded on the committed record and must not hold a secret). Each needs
// its pre-ENH-249 text registered as a recognised prior so gtms init --force upgrades a pristine
// earlier copy in place. The prime skill already had a prior (this appends); the execute skill
// was create-only and newly joins the upgrade path.

func readEmbeddedExecuteSkill(t *testing.T) string {
	t.Helper()
	b, err := skillsFS.ReadFile("skills/gtms-tests-execute/SKILL.md")
	require.NoError(t, err)
	return string(b)
}

// TestENH249_SkillsDescribeEnv pins that both skills describe --env and the committed/no-secret
// rule, and carry no record ID or the banned word (shipped-text hygiene; ENH-266 / AC7).
func TestENH249_SkillsDescribeEnv(t *testing.T) {
	prime := string(readEmbeddedPrimeSkill(t))
	execute := readEmbeddedExecuteSkill(t)

	for name, body := range map[string]string{"prime": prime, "execute": execute} {
		// Flatten whitespace so a line wrap does not split a pinned phrase.
		flat := strings.Join(strings.Fields(body), " ")
		assert.Contains(t, flat, "--env", "%s skill must describe --env", name)
		assert.Contains(t, flat, "must not hold a secret",
			"%s skill must say the environment must not hold a secret", name)
		assertNoBannedShippedWord(t, body, name+" skill")
		assert.NotRegexp(t, regexp.MustCompile(`(CON|ENH|BUG|DOC|REV)-[0-9]+`), body,
			"%s skill must carry no record ID", name)
	}
}

// TestENH249_SkillPriorVersionsRegistered pins that the pre-ENH-249 text of each skill is a
// recognised prior and that gtms init --force upgrades a pristine earlier copy in place, LF and
// CRLF, keeping an edited copy with a companion.
func TestENH249_SkillPriorVersionsRegistered(t *testing.T) {
	skipIfShort(t)

	cases := []struct {
		relPath    string
		priorFiles []string // every recognised earlier shipped body for this skill
		live       string
	}{
		{skillPrimeRelPath, []string{"gtms-tests-prime-SKILL-enh249.md"}, string(readEmbeddedPrimeSkill(t))},
		// CLAUDE-003: the execute skill registers three earlier bodies (v0.4.1/integration,
		// v0.3.3-v0.4.0 and v0.3.0); each must upgrade in place.
		{skillExecuteRelPath, []string{
			"gtms-tests-execute-SKILL-enh249.md",
			"gtms-tests-execute-SKILL-v033.md",
			"gtms-tests-execute-SKILL-v030.md",
		}, readEmbeddedExecuteSkill(t)},
	}

	common, err := commonUpgradeableAssets()
	require.NoError(t, err)

	for _, c := range cases {
		c := c
		var standIn PresetAsset
		for _, a := range common {
			if a.RelPath == c.relPath {
				standIn = a
			}
		}
		require.Equal(t, c.relPath, standIn.RelPath, "the catalogue must install %s", c.relPath)
		require.Equal(t, c.live, standIn.Content, "the catalogue must install the live skill")

		for _, pf := range c.priorFiles {
			pf := pf
			t.Run(c.relPath+"/"+pf, func(t *testing.T) {
				prior := priorVersionFile(pf)
				require.Zero(t, strings.Count(prior, "\r"), "the prior snapshot must stay LF-pinned")
				require.False(t, equalIgnoringEOL(prior, c.live),
					"the registered prior must differ from the new shipped skill, or no project would upgrade")
				assert.True(t, isKnownPriorAsset(c.relPath, prior), "the embedded prior must be recognised")

				t.Run("pristine earlier copy upgrades in place", func(t *testing.T) {
					dir := initGitRepo(t)
					bug203Write(t, dir, standIn.RelPath, prior, standIn.Perm)
					result := &Result{}
					require.NoError(t, applyUpgradeableAsset(dir, standIn, true, result))
					assert.Equal(t, standIn.Content, bug203Read(t, dir, standIn.RelPath),
						"a pristine earlier copy must upgrade to the new shipped body")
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
			})
		}
	}
}
