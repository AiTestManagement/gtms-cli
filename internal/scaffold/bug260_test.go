package scaffold

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-260 Decision 4: three shipped texts list the starter-skill files a gtms init --force
// refresh upgrades in place -- the catalogue README (gtms/skills/README.md), the gtms skills /
// gtms help skills topic (internal/cli/help/skills-overview.md), and the gtms init help
// (internal/cli/init.go). This test ties all three lists to the code's OWN set of upgraded
// skills: the skill files under gtms/skills/ that commonUpgradeableAssets() holds and that have
// an earlier text registered in PresetAssetPriorVersions. So the next skill to join the upgrade
// path cannot be left out of a list unnoticed, and a skill a refresh does not upgrade cannot be
// added to one unnoticed.
//
// Each of the three texts names the skills twice -- once in the all-skills table further up, and
// once in the upgrade list -- and gtms-tests-execute already appears in the table on every build.
// So the test reads ONLY the upgrade bullet of each text, never the whole text.

// bug260AllSkillFolders is the set of every starter-skill folder name. The detector decides which
// of these appear in an upgrade bullet; none is a substring of another, so plain Contains is safe.
var bug260AllSkillFolders = []string{
	"gtms-tests-create",
	"gtms-tests-automate",
	"gtms-tests-execute",
	"gtms-tests-prime",
	"gtms-tests-verify-intent",
	"gtms-okf-index",
	"gtms-compare",
}

// bug260SkillsNamedIn returns the set of starter-skill folder names that appear in bullet.
func bug260SkillsNamedIn(bullet string) map[string]bool {
	got := map[string]bool{}
	for _, name := range bug260AllSkillFolders {
		if strings.Contains(bullet, name) {
			got[name] = true
		}
	}
	return got
}

// bug260Bullet slices the one upgrade list item out of text: from the first occurrence of
// startMarker to the next ";". Line breaks and leading spaces are collapsed so a wrapped bullet
// reads as one line, matching how the specs read it.
func bug260Bullet(t *testing.T, text, startMarker, label string) string {
	t.Helper()
	i := strings.Index(text, startMarker)
	require.GreaterOrEqualf(t, i, 0, "%s: start marker %q not found", label, startMarker)
	rest := text[i:]
	j := strings.Index(rest, ";")
	require.GreaterOrEqualf(t, j, 0, "%s: no terminating ';' after %q", label, startMarker)
	bullet := rest[:j]
	return strings.Join(strings.Fields(bullet), " ")
}

// bug260ExpectedUpgradedSkills derives the set of skill folder names the code upgrades: the
// commonUpgradeableAssets entries whose RelPath is gtms/skills/<folder>/SKILL.md and that have an
// earlier text registered. The catalogue README (gtms/skills/README.md) is excluded -- it is not
// a SKILL.md and is listed separately in each text.
func bug260ExpectedUpgradedSkills(t *testing.T) map[string]bool {
	t.Helper()
	common, err := commonUpgradeableAssets()
	require.NoError(t, err)
	exp := map[string]bool{}
	for _, a := range common {
		if !strings.HasPrefix(a.RelPath, "gtms/skills/") || !strings.HasSuffix(a.RelPath, "/SKILL.md") {
			continue
		}
		if len(PresetAssetPriorVersions[a.RelPath]) == 0 {
			continue
		}
		folder := strings.TrimSuffix(strings.TrimPrefix(a.RelPath, "gtms/skills/"), "/SKILL.md")
		exp[folder] = true
	}
	return exp
}

// TestBUG260_UpgradeListsNameEveryUpgradedSkill is the Decision-4 guard: the skills named in the
// upgrade bullet of each of the three shipped texts equal the code's set of upgraded skill files.
func TestBUG260_UpgradeListsNameEveryUpgradedSkill(t *testing.T) {
	expected := bug260ExpectedUpgradedSkills(t)
	// Sanity: the code's set is the four skills BUG-260 is about. If this changes, the shipped
	// texts (and this expectation) must change with it -- which is exactly what the test enforces.
	require.Equal(t, map[string]bool{
		"gtms-tests-create":  true,
		"gtms-tests-prime":   true,
		"gtms-tests-execute": true,
		"gtms-compare":       true,
	}, expected, "the code upgrades exactly these four starter skills")

	readme, err := skillsFS.ReadFile("skills/README.md")
	require.NoError(t, err)
	overview, err := os.ReadFile("../cli/help/skills-overview.md")
	require.NoError(t, err)
	initGo, err := os.ReadFile("../cli/init.go")
	require.NoError(t, err)

	texts := []struct {
		label  string
		text   string
		marker string
	}{
		{"catalogue README (gtms/skills/README.md)", string(readme), "upgrades a few files in place"},
		{"gtms skills topic (skills-overview.md)", string(overview), "upgrades a few files in place"},
		{"gtms init help (init.go)", string(initGo), "Upgradeable scaffold files:"},
	}

	for _, tc := range texts {
		bullet := bug260Bullet(t, tc.text, tc.marker, tc.label)
		got := bug260SkillsNamedIn(bullet)
		assert.Equalf(t, expected, got,
			"%s: the upgrade bullet must name exactly the skills the code upgrades\nbullet: %s", tc.label, bullet)
	}
}

// TestBUG260_UpgradeListTieFailsBothDirections proves the tie is bidirectional: the equality check
// fails when a skill is removed from a list, and fails when a non-upgraded skill is added to one.
// It operates on copies of the real README upgrade bullet so it tests the detector + comparison,
// not the shipped files (which the test above pins to the correct set).
func TestBUG260_UpgradeListTieFailsBothDirections(t *testing.T) {
	expected := bug260ExpectedUpgradedSkills(t)

	readme, err := skillsFS.ReadFile("skills/README.md")
	require.NoError(t, err)
	bullet := bug260Bullet(t, string(readme), "upgrades a few files in place", "README")

	// Baseline: the real bullet matches.
	require.Equal(t, expected, bug260SkillsNamedIn(bullet), "the real README bullet must match the code's set")

	// Direction 1: a skill removed from the list no longer matches. Blank out the token so the
	// detector cannot find it, as if the execute skill had been dropped from the list.
	removed := strings.Replace(bullet, "gtms-tests-execute", "a-removed-skill", 1)
	require.NotContains(t, removed, "gtms-tests-execute", "the removal fixture must hide the token")
	assert.NotEqual(t, expected, bug260SkillsNamedIn(removed),
		"removing a skill from a list must break the tie")

	// Direction 2: a skill a refresh does NOT upgrade, added to the list, no longer matches.
	added := bullet + " gtms-tests-automate/SKILL.md"
	assert.NotEqual(t, expected, bug260SkillsNamedIn(added),
		"adding a non-upgraded skill to a list must break the tie")
}
