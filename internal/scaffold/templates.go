// Package scaffold provides project scaffolding for gtms init.
// It creates directory structures, generates config files from presets,
// and writes starter prompt templates and adapter stub scripts.
package scaffold

import (
	"fmt"
	"os"
	"strings"
)

// loadPreset reads a preset YAML file from the embedded filesystem and substitutes
// {name} and {repo} placeholders with the project-specific values.
// ENH-128: presets are now external .yaml files instead of compiled Go string literals.
func loadPreset(preset, name, repo string) (string, error) {
	data, err := presetsFS.ReadFile("presets/" + preset + ".yaml")
	if err != nil {
		return "", fmt.Errorf("reading preset %s: %w", preset, err)
	}
	content := string(data)
	content = strings.ReplaceAll(content, "{name}", yamlSafeString(name))
	content = strings.ReplaceAll(content, "{repo}", yamlSafeString(repo))
	return content, nil
}

// Valid preset names for the --preset flag.
// BUG-111: presets are workflow bundles (command routes, adapters, frameworks,
// installed assets), not authoring-tool selectors.
const (
	PresetManual     = "manual"
	PresetBats       = "bats"
	PresetPlaywright = "playwright"
)

// PresetDescription returns a one-line description for the given preset.
var PresetDescriptions = map[string]string{
	PresetManual:     "Manual testing workflow with result templates and schema validation",
	PresetBats:       "BATS shell testing with local runner and TAP classification",
	PresetPlaywright: "Playwright browser testing with local TC-specific spec execution",
}

// PresetAsset describes a file that a specific preset installs beyond common scaffold.
type PresetAsset struct {
	RelPath string
	Content string
	Perm    os.FileMode
}

// PresetAssets maps each preset to the files it installs beyond common scaffold.
// BUG-111 / ADR-022: framework-specific assets are preset-owned, not unconditional.
var PresetAssets = map[string][]PresetAsset{
	PresetManual: {}, // no extra assets (manual framework has no automate stage -- `gtms automate` on a manual TC returns the prime/execute hint per BUG-120)
	PresetBats: {
		{RelPath: "gtms/adapters/bats-runner.sh", Content: batsRunnerScript, Perm: 0o755},
		{RelPath: "gtms/adapters/lib/bats-tap.sh", Content: batsTapHelper, Perm: 0o755},
		// ENH-162: per-framework automate skeleton template
		{RelPath: "gtms/automation/templates/bats.template.bats", Content: BATSAutomateTemplate, Perm: 0o644},
	},
	PresetPlaywright: {
		{RelPath: "gtms/adapters/playwright-runner.sh", Content: playwrightRunnerScript, Perm: 0o755},
		// ENH-162: per-framework automate skeleton template
		{RelPath: "gtms/automation/templates/playwright.template.spec.ts", Content: PlaywrightAutomateTemplate, Perm: 0o644},
	},
}

// PresetAssetPriorVersions maps a preset asset's RelPath to known, byte-exact
// prior shipped contents of that file. The gtms init --force upgrade path uses
// it to recognise a pristine older copy in an existing project that is safe to
// refresh in place; an asset with no entry here keeps the plain
// absent->write / present->skip behaviour even under --force (BUG-189).
var PresetAssetPriorVersions = map[string][]string{
	"gtms/adapters/playwright-runner.sh":           playwrightRunnerScriptPriorVersions,
	"gtms/adapters/bats-runner.sh":                 batsRunnerScriptPriorVersions,
	"gtms/automation/templates/bats.template.bats": batsAutomateTemplatePriorVersions,
}

// --- BUG-203: v0.3.x common-asset upgrade catalogue ---
//
// The all-preset scaffolded producer files below (and the demo create adapter) were
// skipped by gtms init --force in v0.4.0, so a v0.3.x project kept emitting the pre-v2
// header and gtms create then failed strict validation. They now join the same upgrade
// path the preset-owned runners use (BUG-189/196/202): an unedited v0.3.x copy is
// refreshed in place, an edited copy is kept with a .gtms-new companion, a current copy
// is left alone. Each file's single recognised prior version is the byte-exact v0.3.x
// snapshot embedded under priorversions/ (captured from tag v0.3.3; see embed.go).

// skillCreateRelPath is the starter skill that joins the BUG-203 upgrade catalogue. Its
// current content comes from skillsFS (not a Go const), so commonUpgradeableAssets reads
// it at call time and WriteExampleSkills stops writing this one path.
const skillCreateRelPath = "gtms/skills/gtms-tests-create/SKILL.md"

// skillCatalogueReadmeRelPath is the starter-skills catalogue README. ENH-232 Decision 9
// moves it from the create-only skills walker into the common upgrade catalogue so gtms
// init --force upgrades a pristine five-skill README in place (and keeps an edited one with
// a .gtms-new companion) once the shipped README gains the sixth skill. Its current content
// comes from skillsFS, so commonUpgradeableAssets reads it at call time and
// writeExampleSkillsForParent stops writing this one path.
const skillCatalogueReadmeRelPath = "gtms/skills/README.md"

// skillPrimeRelPath is the gtms-tests-prime starter skill. ENH-272 joins it to the common
// upgrade catalogue by the same rules as gtms-tests-create: its current content comes from
// skillsFS (not a Go const), so commonUpgradeableAssets reads it at call time and
// writeExampleSkillsForParent stops writing this one path. Its single recognised prior version
// is the byte-exact v0.3.0-to-v0.4.1 text embedded under priorversions/ (LF-pinned), so gtms
// init --force refreshes a pristine earlier copy in place and keeps an edited one with a
// .gtms-new companion.
const skillPrimeRelPath = "gtms/skills/gtms-tests-prime/SKILL.md"

// skillCompareRelPath is the gtms-compare starter skill. ENH-267 Decision 6 joins it to the
// common upgrade catalogue by the same rules as gtms-tests-create and gtms-tests-prime: its
// current content comes from skillsFS (not a Go const), so commonUpgradeableAssets reads it at
// call time and writeExampleSkillsForParent stops writing this one path. It has two recognised
// prior texts (ENH-245 at 67c3653d8 and ENH-276 at 39286d60a), both LF-pinned under
// priorversions/, so gtms init --force refreshes a pristine earlier copy in place and keeps an
// edited one with a .gtms-new companion. Before ENH-267 the skill was create-only and never
// upgraded (the behaviour the removed spec tc-5ba15233 pinned).
const skillCompareRelPath = "gtms/skills/gtms-compare/SKILL.md"

// skillExecuteRelPath is the gtms-tests-execute starter skill. ENH-249 joins it to the common
// upgrade catalogue by the same rules as gtms-tests-create/prime/compare: its current content
// comes from skillsFS (not a Go const), so commonUpgradeableAssets reads it at call time and
// writeExampleSkillsForParent stops writing this one path. Before ENH-249 it was create-only and
// never upgraded; its single recognised prior is the pre-ENH-249 text embedded under
// priorversions/ (LF-pinned), so gtms init --force refreshes a pristine earlier copy in place and
// keeps an edited one with a .gtms-new companion.
const skillExecuteRelPath = "gtms/skills/gtms-tests-execute/SKILL.md"

// demoCreateScriptRelPath is the demo create adapter, upgraded under gtms init --force --demo.
const demoCreateScriptRelPath = "_demo/adapters/create-demo.sh"

// bug203PriorVersionFile maps each BUG-203 upgradeable RelPath to its embedded v0.3.x
// snapshot filename under priorversions/. Both testcase templates share one snapshot;
// both result templates share one snapshot (AgentResultTemplateYAML == manualResultTemplate).
var bug203PriorVersionFile = map[string]string{
	"gtms/test/templates/manual-testcase.template.md":    "manual-testcase.template.md",
	"gtms/test/templates/agent-testcase.template.md":     "agent-testcase.template.md",
	"gtms/manual/templates/manual-result.template.yaml":  "manual-result.template.yaml",
	"gtms/manual/templates/agent-result.template.yaml":   "manual-result.template.yaml",
	"gtms/adapters/manual-create-script.sh":              "manual-create-script.sh",
	"gtms/adapters/agent-create-script.sh":               "agent-create-script.sh",
	"gtms/adapters/manual-prime-script.sh":               "manual-prime-script.sh",
	"gtms/adapters/agent-prime-script.sh":                "agent-prime-script.sh",
	"gtms/test/guides/gtms-test-case-authoring-guide.md": "gtms-test-case-authoring-guide.md",
	"gtms/schemas/manual-result.schema.json":             "manual-result.schema.json",
	skillCreateRelPath:                                   "gtms-tests-create-SKILL.md",
	skillCatalogueReadmeRelPath:                          "skills-README-v030.md",
	skillPrimeRelPath:                                    "gtms-tests-prime-SKILL.md",
	demoCreateScriptRelPath:                              "create-demo.sh",
}

// bug203ExtraPriorVersionFiles registers ADDITIONAL recognised prior versions beyond the
// single v0.3.3 snapshot in bug203PriorVersionFile. ENH-232 Decision 1 adds the untouched
// v0.4.0 gtms-tests-create/SKILL.md body as a second recognised prior, pinned to LF, so
// DOC-071 can later change the shipped create skill and an untouched v0.4.0 project still
// upgrades in place. While the live create skill equals this v0.4.0 snapshot, the
// current-content check in applyUpgradeableAsset wins (a pristine v0.4.0 copy reads as
// current and is skipped); once the live body changes, this snapshot becomes the upgrade
// source.
var bug203ExtraPriorVersionFiles = map[string][]string{
	skillCreateRelPath: {"gtms-tests-create-SKILL-v040.md"},
}

// bug215PriorVersionFiles registers the pre-fix v0.4.x body of each of the nine BUG-215
// scaffolded scripts (the bodies shipped through v0.4.1, before the safe-artefact fix) as
// a recognised prior version. gtms init --force then upgrades an untouched pre-fix copy to
// the safely-serialised version. For the five scripts that changed in v0.4.0
// (manual/agent create, manual/agent prime, create-demo) this APPENDS to the v0.3.3 prior
// already in bug203PriorVersionFile. The other four (the two execute scripts and the two
// demo automate scripts) have had a single body since v0.3.0, so this is their only
// recognised prior; they also newly join the upgrade path (commonUpgradeableAssets and the
// demo upgrade loop, BUG-215 Decision 5). The v0.2.0 bodies are deliberately NOT registered
// (Decision 6, matching BUG-197): an unrecognised v0.2.0 copy falls through to the
// .gtms-new companion path.
var bug215PriorVersionFiles = map[string][]string{
	"gtms/adapters/manual-create-script.sh":  {"manual-create-script-v041.sh"},
	"gtms/adapters/agent-create-script.sh":   {"agent-create-script-v041.sh"},
	"gtms/adapters/manual-prime-script.sh":   {"manual-prime-script-v041.sh"},
	"gtms/adapters/agent-prime-script.sh":    {"agent-prime-script-v041.sh"},
	demoCreateScriptRelPath:                  {"create-demo-v041.sh"},
	"gtms/adapters/manual-execute-script.sh": {"manual-execute-script-v041.sh"},
	"gtms/adapters/agent-execute-script.sh":  {"agent-execute-script-v041.sh"},
	"_demo/adapters/automate-demo-sh.sh":     {"automate-demo-sh-v041.sh"},
	"_demo/adapters/automate-demo-cmd.sh":    {"automate-demo-cmd-v041.sh"},
}

// enh245ReadmePriorVersionFiles registers the two six-skill catalogue READMEs as recognised
// priors so gtms init --force upgrades an untouched six-skill README in place once the shipped
// README gains the seventh starter skill (gtms-compare). ENH-245 Decision 2.
//
//   - skills-README-v041.md is the README v0.4.1 scaffolded. It was never registered as a prior,
//     so an untouched v0.4.1 project got a .gtms-new companion instead of an in-place upgrade;
//     registering it here is the Decision 2 / AC3 defect fix.
//   - skills-README-pre-compare.md is the README integration scaffolded before this change.
//
// The v0.3.0-v0.4.0 five-skill README stays registered via bug203PriorVersionFile
// (skills-README-v030.md), which this APPENDS to, so all three six/five-skill READMEs upgrade in
// place. isKnownPriorAsset scans the whole slice.
var enh245ReadmePriorVersionFiles = map[string][]string{
	skillCatalogueReadmeRelPath: {"skills-README-v041.md", "skills-README-pre-compare.md"},
}

// enh267CompareSkillPriorVersionFiles registers the two earlier shipped gtms-compare skill texts
// as recognised priors so gtms init --force upgrades an untouched earlier copy in place (ENH-267
// Decision 6). There are two because ENH-276 changed the skill once after ENH-245 shipped it:
//
//   - gtms-compare-SKILL-first.md is the skill at commit 67c3653d8 (the last ENH-245 change),
//     before the --no-run flags.
//   - gtms-compare-SKILL-second.md is the skill at commit 39286d60a (ENH-276), with the --no-run
//     flags. It is the text shipped on integration before this change.
//
// Both are LF-pinned via priorversions/.gitattributes; recognition is EOL-insensitive regardless,
// so a copy checked out with CRLF endings is still refreshed in place. isKnownPriorAsset scans the
// whole slice.
var enh267CompareSkillPriorVersionFiles = map[string][]string{
	skillCompareRelPath: {"gtms-compare-SKILL-first.md", "gtms-compare-SKILL-second.md"},
}

// enh266CompareSkillPriorVersionFiles registers the gtms-compare skill text shipped on
// integration just before the ENH-266 wording change (the reference-side example and the
// removed "unsure" sentence) as a THIRD recognised prior, so gtms init --force still upgrades
// an untouched copy of that text in place (ENH-266 Decision 6). The two earlier ENH-267 texts
// stay registered and byte-unchanged; this APPENDS a third after them. isKnownPriorAsset scans
// the whole slice, so a project holding any of the three is recognised and upgraded.
//
//   - gtms-compare-SKILL-third.md is the skill at commit ee926a1fc (the ENH-267 shipped body),
//     the text a project made by the last interim build holds.
//
// It is LF-pinned via priorversions/.gitattributes; recognition is EOL-insensitive regardless.
var enh266CompareSkillPriorVersionFiles = map[string][]string{
	skillCompareRelPath: {"gtms-compare-SKILL-third.md"},
}

// enh267ReadmePriorVersionFiles registers the seven-skill catalogue README that shipped on
// integration from ENH-245 (3143e3ba7) through the ENH-267 base (40c690b5f) as a recognised
// prior (REV-389 CLAUDE-001 / F1). ENH-267 edits the README (the gtms-compare row and the
// refresh note), so without this an untouched copy of that seven-skill README would be kept
// with a .gtms-new companion instead of upgraded in place. It is appended after the three
// five/six-skill priors ENH-245 registered; isKnownPriorAsset scans the whole slice.
var enh267ReadmePriorVersionFiles = map[string][]string{
	skillCatalogueReadmeRelPath: {"skills-README-pre-enh267.md"},
}

// enh249SkillPriorVersionFiles registers the pre-ENH-249 shipped text of the gtms-tests-prime
// and gtms-tests-execute starter skills as recognised priors, so gtms init --force refreshes an
// untouched earlier copy in place once ENH-249 adds the --env note to each (ENH-249 AC18). The
// prime skill already had a prior (bug203 / ENH-272); this APPENDS to it. The execute skill was
// create-only and never upgraded before ENH-249, so this is its first prior and it newly joins
// commonUpgradeableAssets. Both snapshots are LF-pinned via priorversions/.gitattributes;
// recognition is EOL-insensitive, so a copy checked out with CRLF endings is still refreshed in
// place. isKnownPriorAsset scans the whole slice.
//
// CLAUDE-003: the execute skill was create-only before ENH-249, so init --force never upgraded
// it and no earlier text was ever registered. Register its pre-ENH-249 (v0.4.1 / integration)
// body AND the two distinct earlier shipped bodies -- v0.3.0 and v0.3.3-v0.4.0 -- so an untouched
// copy from any of those releases upgrades in place to the --env note instead of getting a
// .gtms-new companion. All three are byte-exact LF snapshots; recognition is EOL-insensitive.
var enh249SkillPriorVersionFiles = map[string][]string{
	skillPrimeRelPath: {"gtms-tests-prime-SKILL-enh249.md"},
	skillExecuteRelPath: {
		"gtms-tests-execute-SKILL-enh249.md", // v0.4.1 / integration (pre-ENH-249)
		"gtms-tests-execute-SKILL-v033.md",   // v0.3.3 and v0.4.0 (identical)
		"gtms-tests-execute-SKILL-v030.md",   // v0.3.0
	},
}

// bug260ReadmePriorVersionFiles registers the catalogue README as it shipped on integration
// before BUG-260 (the three-skill upgrade bullet, without gtms-tests-execute) as a fifth
// recognised prior. BUG-260 corrects the shipped README's upgrade list, so without this an
// untouched copy of the pre-fix README would be kept with a .gtms-new companion instead of
// upgraded in place. It is appended AFTER the four priors registered today (v030 five-skill,
// v041 six-skill, pre-compare six-skill, pre-enh267 seven-skill); index 0 stays the v030
// prior, on which other tests depend. The snapshot is LF-pinned via priorversions/.gitattributes;
// recognition is EOL-insensitive. isKnownPriorAsset scans the whole slice.
var bug260ReadmePriorVersionFiles = map[string][]string{
	skillCatalogueReadmeRelPath: {"skills-README-pre-bug260.md"},
}

// priorVersionFile reads a byte-exact v0.3.x snapshot from priorVersionsFS. A missing
// file is a build-time invariant failure (the //go:embed would not compile), so a read
// error is fatal.
func priorVersionFile(name string) string {
	data, err := priorVersionsFS.ReadFile("priorversions/" + name)
	if err != nil {
		panic("scaffold: embedded prior version missing: " + name + ": " + err.Error())
	}
	return string(data)
}

func init() {
	// Register the BUG-203 prior versions into the shared catalogue the init --force
	// upgrade path consults (PresetAssetPriorVersions, keyed by RelPath). This lets
	// isKnownPriorAsset recognise a pristine v0.3.x common asset exactly as it does a
	// pristine older runner.
	for rel, file := range bug203PriorVersionFile {
		PresetAssetPriorVersions[rel] = []string{priorVersionFile(file)}
	}
	// ENH-232 Decision 1: append extra recognised priors (the v0.4.0 create skill body)
	// without displacing the v0.3.3 snapshot. isKnownPriorAsset already scans the whole
	// slice, so a project holding any registered prior is recognised and upgraded.
	for rel, files := range bug203ExtraPriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// BUG-215: append the pre-fix v0.4.x body of each of the nine scaffolded scripts as a
	// recognised prior, so an untouched pre-fix copy upgrades to the safe-artefact version.
	// isKnownPriorAsset scans the whole slice, so the v0.3.3 priors (five scripts) stay
	// recognised too; the four newly-upgradeable scripts gain their first prior entry here.
	for rel, files := range bug215PriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// BUG-197: changing the shipped bats runner and classifier (the skip-marker rule)
	// turns their pre-fix bodies -- as shipped at a4573f944 (the runner v0.3.3-v0.4.1,
	// the classifier v0.3.0-v0.4.1) -- into recognised prior versions, so gtms init
	// --force --preset bats refreshes an untouched existing project in place. Each body
	// is the byte-exact snapshot embedded under priorversions/; recognition is
	// EOL-insensitive. The runner keeps its earlier pre-BUG-196 prior (appended, not
	// displaced). The classifier had no prior entry before, so a present copy was always
	// skipped; it now gains one. The v0.2.0 runner and classifier are deliberately NOT
	// registered -- they fall through to the .gtms-new companion path (tc-55884862,
	// tc-e6254930).
	PresetAssetPriorVersions["gtms/adapters/bats-runner.sh"] = append(
		PresetAssetPriorVersions["gtms/adapters/bats-runner.sh"],
		priorVersionFile("bats-runner-pre-bug197.sh"))
	PresetAssetPriorVersions["gtms/adapters/lib/bats-tap.sh"] = []string{
		priorVersionFile("bats-tap-pre-bug197.sh"),
	}
	// ENH-245 Decision 2: register both six-skill catalogue READMEs (v0.4.1 and the integration
	// README before the seventh skill) as recognised priors, appended after the v0.3.0-v0.4.0
	// five-skill prior so an untouched six-skill README upgrades in place to the seven-skill one.
	for rel, files := range enh245ReadmePriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// ENH-267 Decision 6: register the two earlier gtms-compare skill texts (ENH-245 and
	// ENH-276) as recognised priors so gtms init --force refreshes an untouched earlier copy in
	// place. The skill had no prior entry before (it was create-only), so these are its first.
	for rel, files := range enh267CompareSkillPriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// ENH-266 Decision 6: append the pre-wording-change gtms-compare skill (the ENH-267 shipped
	// body) as a third recognised prior, after the two ENH-267 texts, so an untouched copy of
	// the last interim build's skill upgrades in place to the reworded skill.
	for rel, files := range enh266CompareSkillPriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// REV-389 F1: register the seven-skill catalogue README that shipped on integration before
	// ENH-267 as a recognised prior, appended after the five/six-skill priors, so an untouched
	// copy upgrades in place to the new refresh-note README.
	for rel, files := range enh267ReadmePriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// ENH-249 AC18: register the pre-ENH-249 prime and execute starter-skill texts as recognised
	// priors so an untouched earlier copy upgrades in place to the --env note. The prime entry is
	// appended after its bug203/ENH-272 prior; the execute skill gains its first prior here and
	// newly joins the upgrade path (commonUpgradeableAssets + the writeExampleSkills skip).
	for rel, files := range enh249SkillPriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
	// BUG-260 Decision 3: register the pre-BUG-260 catalogue README (the three-skill upgrade
	// bullet) as a fifth recognised prior, appended after the four existing README priors, so an
	// untouched copy upgrades in place to the corrected four-skill README instead of getting a
	// .gtms-new companion. The four earlier priors keep their order; index 0 stays v030.
	for rel, files := range bug260ReadmePriorVersionFiles {
		for _, file := range files {
			PresetAssetPriorVersions[rel] = append(PresetAssetPriorVersions[rel], priorVersionFile(file))
		}
	}
}

// commonUpgradeableAssets returns the all-preset scaffolded producer files that gtms init
// --force upgrades (BUG-203). Current content comes from the live producer consts; the
// skill's current content is read from skillsFS. The two testcase templates and the two
// result templates deliberately share content but are listed under their own RelPaths.
func commonUpgradeableAssets() ([]PresetAsset, error) {
	skill, err := skillsFS.ReadFile("skills/gtms-tests-create/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("reading embedded gtms-tests-create skill: %w", err)
	}
	// ENH-232 Decision 9: the catalogue README is layout-neutral shipped content read
	// from skillsFS, so it upgrades in place from the pristine five-skill prior and keeps
	// an edited copy with a companion.
	readme, err := skillsFS.ReadFile("skills/README.md")
	if err != nil {
		return nil, fmt.Errorf("reading embedded skills catalogue README: %w", err)
	}
	// ENH-272: the gtms-tests-prime skill is layout-neutral shipped content read from
	// skillsFS, so it upgrades in place from its pristine earlier prior and keeps an edited
	// copy with a companion -- exactly as the gtms-tests-create skill does.
	primeSkill, err := skillsFS.ReadFile("skills/gtms-tests-prime/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("reading embedded gtms-tests-prime skill: %w", err)
	}
	// ENH-267 Decision 6: the gtms-compare skill is layout-neutral shipped content read from
	// skillsFS, so it upgrades in place from either earlier prior and keeps an edited copy with
	// a companion -- exactly as the gtms-tests-create and gtms-tests-prime skills do.
	compareSkill, err := skillsFS.ReadFile("skills/gtms-compare/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("reading embedded gtms-compare skill: %w", err)
	}
	// ENH-249 AC18: the gtms-tests-execute skill is layout-neutral shipped content read from
	// skillsFS, so it upgrades in place from its pre-ENH-249 prior and keeps an edited copy with
	// a companion -- exactly as the other starter skills do. It joins the upgrade path here.
	executeSkill, err := skillsFS.ReadFile("skills/gtms-tests-execute/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("reading embedded gtms-tests-execute skill: %w", err)
	}
	return []PresetAsset{
		{RelPath: "gtms/test/templates/manual-testcase.template.md", Content: TestcaseTemplateMD, Perm: 0o644},
		{RelPath: "gtms/test/templates/agent-testcase.template.md", Content: TestcaseTemplateMD, Perm: 0o644},
		{RelPath: "gtms/manual/templates/manual-result.template.yaml", Content: manualResultTemplate, Perm: 0o644},
		{RelPath: "gtms/manual/templates/agent-result.template.yaml", Content: AgentResultTemplateYAML, Perm: 0o644},
		{RelPath: "gtms/adapters/manual-create-script.sh", Content: manualCreateScript, Perm: 0o755},
		{RelPath: "gtms/adapters/agent-create-script.sh", Content: agentCreateScript, Perm: 0o755},
		{RelPath: "gtms/adapters/manual-prime-script.sh", Content: manualPrimeScript, Perm: 0o755},
		{RelPath: "gtms/adapters/agent-prime-script.sh", Content: agentPrimeScript, Perm: 0o755},
		// BUG-215 Decision 5: the two execute scripts join the upgrade path (were
		// create-only via writeParentFileIfNotExists). An untouched earlier copy is
		// refreshed in place; an edited copy is kept with a .gtms-new companion.
		{RelPath: "gtms/adapters/manual-execute-script.sh", Content: manualExecuteScript, Perm: 0o755},
		{RelPath: "gtms/adapters/agent-execute-script.sh", Content: agentExecuteScript, Perm: 0o755},
		{RelPath: "gtms/test/guides/gtms-test-case-authoring-guide.md", Content: starterGuideContent, Perm: 0o644},
		{RelPath: "gtms/schemas/manual-result.schema.json", Content: manualResultSchema, Perm: 0o644},
		{RelPath: skillCreateRelPath, Content: string(skill), Perm: 0o644},
		{RelPath: skillCatalogueReadmeRelPath, Content: string(readme), Perm: 0o644},
		{RelPath: skillPrimeRelPath, Content: string(primeSkill), Perm: 0o644},
		{RelPath: skillCompareRelPath, Content: string(compareSkill), Perm: 0o644},
		{RelPath: skillExecuteRelPath, Content: string(executeSkill), Perm: 0o644},
	}, nil
}

// ValidPresets returns the list of valid preset names.
func ValidPresets() []string {
	return []string{PresetManual, PresetBats, PresetPlaywright}
}

// IsValidPreset returns true if the given name is a valid preset.
func IsValidPreset(name string) bool {
	for _, p := range ValidPresets() {
		if p == name {
			return true
		}
	}
	return false
}

// yamlSafeString escapes a string for safe inclusion in a YAML double-quoted value.
// It escapes backslashes and double quotes to prevent YAML injection.
func yamlSafeString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

// configForPreset returns the config content for the given preset.
// ENH-128: presets are loaded from embedded .yaml files instead of compiled Go strings.
func configForPreset(name, repo, preset string) string {
	content, err := loadPreset(preset, name, repo)
	if err != nil {
		// Fallback should never happen with valid preset names (validated upstream).
		// Return a minimal valid config to prevent panic.
		return fmt.Sprintf("project:\n  name: \"%s\"\n  repo: \"%s\"\n", yamlSafeString(name), yamlSafeString(repo))
	}
	return content
}

// TestcaseTemplateMD is the day-one TC skeleton template with placeholders.
// ENH-161: written to disk by gtms init. BuiltinCreate reads this file at
// runtime; its fallback shape in adapter/builtin_action.go must match.
//
// Placeholders: ${TESTCASE_ID}, ${TITLE}, ${REQUIREMENT}, ${CREATED}
const TestcaseTemplateMD = `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${TESTCASE_ID}
title: "${TITLE}"
requirement: ${REQUIREMENT}
priority: Medium
created: ${CREATED}
---

## Test Objective


## Preconditions

-

## Test Data

-

## Test Steps

1.
   - Expected observation:

## Expected Final Outcome

-

## Postconditions

-

## Notes

`

// BATSAutomateTemplate is the parameterised BATS automate skeleton template
// with ${TESTCASE_ID} and ${PROJECT_ROOT_DEPTH} placeholders. ENH-162:
// this is the single source of truth -- the scaffold writes it to disk as
// gtms/automation/templates/bats.template.bats, and the adapter falls back
// to it when the file is missing. adapter/framework_support.go references
// this const via BATSSupport.FallbackContent().
//
// BUG-202: the shipped skeleton is self-contained. Earlier releases loaded
// test/test_helper/common-setup.bash in setup_file and called _common_setup
// from setup, but the bats preset never scaffolds that helper, so on a fresh
// project setup_file failed and every first automated test recorded fail. The
// helper load, the _common_setup call, and the empty setup()/teardown() blocks
// were removed. setup_file is kept, reduced to exporting PROJECT_ROOT -- a
// framework-neutral capability that keeps ${PROJECT_ROOT_DEPTH} meaningful.
const BATSAutomateTemplate = `#!/usr/bin/env bats

# Auto-generated by gtms automate --adapter agent-automate
# Test case: ${TESTCASE_ID}

setup_file() {
    export PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/${PROJECT_ROOT_DEPTH}" && pwd)"
}

@test "${TESTCASE_ID}: <describe what this test validates>" {
    # TODO: fill in the test body
    skip "skeleton -- not yet implemented"
}
`

// batsAutomateTemplateV040 is the exact BATSAutomateTemplate body shipped in
// v0.3.0 through v0.4.0 (byte-identical in every release since ENH-162). The
// gtms init --force upgrade path recognises a project still holding this
// pre-BUG-202 body as a pristine older copy safe to refresh in place with the
// self-contained skeleton above; see batsAutomateTemplatePriorVersions. Do not
// edit this const: it is a frozen fingerprint, not a live template.
const batsAutomateTemplateV040 = `#!/usr/bin/env bats

# Auto-generated by gtms automate --adapter agent-automate
# Test case: ${TESTCASE_ID}

setup_file() {
    export PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/${PROJECT_ROOT_DEPTH}" && pwd)"
    load "$PROJECT_ROOT/test/test_helper/common-setup.bash"
}

setup() {
    _common_setup
}

@test "${TESTCASE_ID}: <describe what this test validates>" {
    # TODO: fill in the test body
    skip "skeleton -- not yet implemented"
}

teardown() {
    :
}
`

// PlaywrightAutomateTemplate is the parameterised Playwright automate skeleton
// template with ${TESTCASE_ID} placeholder. ENH-162: single source of truth,
// same discipline as BATSAutomateTemplate above.
const PlaywrightAutomateTemplate = `// Auto-generated by gtms automate --adapter agent-automate
// Test case: ${TESTCASE_ID}

import { test, expect } from '@playwright/test';

test('${TESTCASE_ID}: <describe what this test validates>', async ({ page }) => {
  // TODO: fill in the test body
  test.skip(true, 'skeleton -- not yet implemented');
});
`

// RESERVED FOR ENH-176 -- not wired into `gtms init` today. Under DOC-018
// Direction 2 (Retire), no shipped preset scaffolds a starter create prompt
// template; `gtms/test/prompts/create-standard.md` is user-authored. This
// constant and its keep-alive tests are kept deliberately (NOT deleted) so
// ENH-176 (ship the starter template) does not start from a blank sheet.
//
// promptCreateStandard is the starter create prompt template.
// Uses XML tags for clear semantic boundaries between instructions and data.
// For Claude Code: output format instructions go in the -p user message (command template),
// not here. This template provides task context for --append-system-prompt-file.
// For other adapters: this template IS the full prompt, so output rules are included.
// Section ordering follows LLM attention research: reference material first,
// output rules at the end (see BUG-007, ADR-001, ENH-029).
const promptCreateStandard = `<role>
You are a test case creation specialist.
</role>

<task>
Create test cases from the reference material provided below.
Reference: {reference}
</task>

<focus_area>
{focus}
</focus_area>

<source_material>
{context}
</source_material>

<quality_standards>
{guides}
</quality_standards>

<output_rules>
- Use the pre-generated test case IDs in order, one per test case: {tc_ids}
- Do NOT invent your own IDs -- use only the IDs provided above
- Each test case is a separate file block using <gtms-file name="<id>-<short-slug>.md">...</gtms-file> tags (e.g. <gtms-file name="tc-a3f72b10-login-valid.md">)
- Each file block contains a complete test case with YAML frontmatter
- Frontmatter test_case_id must match the ID used in the filename (e.g. tc-a3f72b10)
- Required frontmatter fields in this order: gtms_schema (exactly "test-case/v2"), type (exactly Test Case Spec), test_type (default Functional), test_case_id, title, requirement (use the reference value), priority, created
- You may include a brief summary before the first <gtms-file> tag
- If {tc_name} is non-empty, generate exactly one test case. Use the first ID from {tc_ids} and name the file <first-id>-{tc_name}.md (e.g. <gtms-file name="tc-a3f72b10-user-can-login.md">). Set the title: frontmatter field to a human-readable form of the name. Do not generate additional test cases.
- If {tc_name} is empty, generate one test case per distinct behavior using the IDs from {tc_ids} in order with AI-chosen slugs
- Follow the quality standards above
</output_rules>
`

// RESERVED FOR ENH-176 -- not wired into `gtms init` today (see the
// promptCreateStandard note above). The automate starter prompt template is
// user-authored under DOC-018 Direction 2; kept here for ENH-176.
//
// promptAutomateStandard is the starter automate prompt template.
// Uses XML tags for clear semantic boundaries (see ENH-029).
const promptAutomateStandard = `<role>
You are a test automation engineer.
</role>

<task>
Generate an automated test script from the test case provided below.
</task>

<test_case>
{testcase_content}
</test_case>

<framework>
{framework}
</framework>

<output_rules>
- Output using <gtms-file name="<filename>">...</gtms-file> tags
- No code fences -- raw text only
- Save the spec file to: {output_dir}
</output_rules>
`

// starterGuideContent is the default test case template guide.
const starterGuideContent = `# Test Case Template

This is the authoring reference for test cases in ` + "`gtms/test/cases/`" + `. It documents
the section structure produced by ` + "`gtms create`" + ` and the richer frontmatter
keys you can add as a TC matures from skeleton to fully-authored spec.

## Frontmatter

### What ` + "`gtms create`" + ` writes (skeleton default)

` + "```yaml" + `
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-<8-char-hex-lowercase>
title: "<slug if [name] was passed, empty otherwise>"
requirement: <reference value -- present only when --reference was passed>
priority: Medium
created: YYYY-MM-DD
---
` + "```" + `

This is the contract the skeleton create adapter emits and the pipeline reads.
` + "`test_case_id`" + ` is the join key for every downstream stage; do not change it.
` + "`priority`" + ` and ` + "`test_type`" + ` are stamped with safe defaults so the dashboard always
has something to sort and filter by; edit them as the TC matures.

` + "`test_type`" + ` is required, must be non-empty, and accepts an open vocabulary of category values.
` + "`Functional`" + ` is the default when a producer has no category input; it is a default, not the complete list of allowed values.

### Recommended additions when authoring a richer spec

When you grow a test case beyond the skeleton -- by hand or via an AI adapter --
this header line gives reviewers a one-glance summary; rewrite the stamped
` + "`title`" + ` slug into a full sentence as soon as the behaviour is clear:

` + "```yaml" + `
title: "<Action> should <expected outcome> when <condition>"
` + "```" + `

` + "`priority`" + ` accepts the following range; the skeleton default is a safe starting point:

` + "```yaml" + `
priority: High | Medium | Low
` + "```" + `

These additions are optional. Nothing in the pipeline requires them beyond the
defaults the stamper already writes; rewrite them when they earn their keep.

## Test Objective

State what specific behaviour this test case verifies and why it matters.
One test case should cover one behaviour -- if you need an "and" in the
objective, split into separate test cases.

## Preconditions

List every condition that must be true before Step 1 begins. Include
environment state, user authentication, data that must already exist,
and configuration settings.

## Test Data

Provide exact values used during execution. Avoid placeholders like
"valid email" -- instead use a concrete value such as "user@example.com".
Include both valid and boundary data where relevant.

## Test Steps

Each step is one atomic action with an expected observation. Use the
format:

` + "```" + `
1. Perform <action>
   - Expected observation: <what should happen>
` + "```" + `

Steps must be unambiguous -- another tester should produce the same
result by following them exactly.

## Expected Final Outcome

Describe the overall success criteria after all steps complete. This is
the definitive pass/fail signal: if this outcome is observed, the test
passes.

## Postconditions

Document the expected system state after the test. Include any cleanup
that should happen or side-effects the tester should be aware of.

## Notes

Optional section for context, edge cases to consider, links to
related test cases, or known issues.

## Principles

- One test case per specific behavior
- Steps must be atomic and unambiguous
- Expected results must be specific and verifiable
- Use exact values, not ranges or placeholders
- Link back to the source requirement
`

// RESERVED FOR ENH-176 -- not written by `gtms init` today. Under DOC-018
// Direction 2 this README is not scaffolded; its directory tree still shows the
// pre-ENH-164/165 layout (prompts/ and guides/ nested under gtms/test/cases/)
// and must be corrected to the real ENH-165 layout as part of ENH-176 before it
// ships. Kept here (NOT deleted) so ENH-176 can revise and wire it.
//
// testCasesReadme is the README for the gtms/test/cases/ directory.
// It explains how prompts, guides, config, and the directory structure work together.
// Serves as both user documentation and AI context for tools helping develop the test creation process.
const testCasesReadme = `# Test Cases

This directory contains test cases created by GTMS and the supporting files that control how they are generated.

## Directory Structure

` + "```" + `
gtms/test/cases/
  prompts/
    create-standard.md    -- Prompt template: instructions for the AI adapter
  guides/
    gtms-test-case-authoring-guide.md -- Quality standards embedded into every prompt
  tc-*.md                 -- Generated test case files
` + "```" + `

## How Test Case Creation Works

When you run ` + "`gtms create <folder>`" + `, GTMS assembles a prompt and sends it to the configured adapter:

1. GTMS reads the **prompt template** (` + "`prompts/create-standard.md`" + `)
2. GTMS reads all ` + "`.md`" + ` files from the **guides directory** (` + "`guides/`" + `)
3. GTMS substitutes template variables (` + "`{reference}`" + `, ` + "`{guides}`" + `, ` + "`{context}`" + `, ` + "`{focus}`" + `)
4. The assembled prompt is written to ` + "`.gtms/tmp/{task-id}-prompt.md`" + `
5. The adapter receives the prompt via file path (` + "`{prompt_file}`" + `) and/or stdin

## Config Connection

The ` + "`gtms.config`" + ` adapter entry ties everything together:

` + "```yaml" + `
adapters:
  create:
    local-claude:
      mode: sync
      prompt-template: gtms/test/prompts/create-standard.md    # <- prompt template
      guide-dir: gtms/test/guides/                              # <- quality standards
      command: 'claude -p "..." --append-system-prompt-file {prompt_file} --allowedTools ""'
` + "```" + `

## Prompt Template

The prompt template (` + "`prompts/create-standard.md`" + `) controls what the AI adapter does. It uses ` + "`{variable}`" + ` placeholders that GTMS substitutes before sending to the adapter.

### Variables Available

| Variable | Size | Description |
|----------|------|-------------|
| ` + "`{reference}`" + ` | Short | The --reference flag value passed to ` + "`gtms create`" + ` |
| ` + "`{focus}`" + ` | Short | Value of ` + "`--focus`" + ` flag (scope within source) |
| ` + "`{context}`" + ` | **Unbounded** | Content of ` + "`--context-file`" + ` (can be thousands of lines) |
| ` + "`{guides}`" + ` | **Unbounded** | All guide files, each XML-wrapped (can be hundreds of lines) |

### Section Ordering Rules

Template ordering affects AI output quality. LLMs attend most strongly to the beginning and end of the prompt, with degraded attention for content in the middle.

**Rule: Put unbounded content in the middle. Put output format instructions at the end.**

The shipped templates use XML tags (` + "`<role>`" + `, ` + "`<task>`" + `, ` + "`<source_material>`" + `, ` + "`<output_rules>`" + `, etc.) to provide unambiguous semantic boundaries that survive attention degradation. The ordering principle still applies within the XML structure:

` + "```" + `
<role>           <- Short: role definition
<task>           <- Short: target and action
<focus_area>     <- Short: {focus}
<source_material><- UNBOUNDED: {context}
<quality_standards><- UNBOUNDED: {guides}
<output_rules>   <- CRITICAL: at the END
` + "```" + `

If you move output instructions before ` + "`{guides}`" + ` or ` + "`{context}`" + `, the AI may ignore them when those sections expand to thousands of lines.

## Guides

Guide files in ` + "`guides/`" + ` define quality standards that are embedded into every prompt via the ` + "`{guides}`" + ` variable. GTMS reads all ` + "`.md`" + ` files alphabetically and wraps each in ` + "`<guide name=\"...\">` XML tags" + ` for clear boundaries.

To add more quality standards, create additional ` + "`.md`" + ` files in ` + "`guides/`" + `. They are picked up automatically.

## Output Format

The adapter must output test cases using XML-tagged file blocks:

` + "```" + `
<gtms-file name="tc-a3f72b10-login-valid.md">
---
test_case_id: tc-a3f72b10
title: "Login should succeed with valid credentials"
...
---
(test case content)
</gtms-file>

<gtms-file name="tc-b4e8c210-login-invalid.md">
...
</gtms-file>
` + "```" + `

GTMS streams stdout and writes each file to ` + "`gtms/test/cases/`" + ` as it completes. If no ` + "`<gtms-file>`" + ` tags are found, the output is captured as a summary but no test case files are created.
`

// adapterStubScript returns a stub adapter script for the given adapter name and command.
func adapterStubScript(adapterName, command string) string {
	return fmt.Sprintf(`#!/bin/sh
# Stub adapter script for %s
# Replace this with your GitHub Actions / API integration.
#
# Available environment variables:
#   GTMS_TASK_ID, GTMS_COMMAND, GTMS_REFERENCE, GTMS_TESTCASE,
#   GTMS_TESTCASE_CONTENT, GTMS_OUTPUT_DIR, GTMS_ARTEFACT_FILE, GTMS_TESTCASE_FILE,
#   GTMS_PROMPT_TEMPLATE,
#   GTMS_BRANCH, GTMS_REPO, GTMS_PROJECT_ROOT, GTMS_WORK_DIR,
#   GTMS_RESULT_FILE, GTMS_FOCUS, GTMS_CONTEXT, GTMS_CONTEXT_FILE,
#   GTMS_GUIDES, GTMS_PROMPT_FILE
#
# To report results, write YAML to $GTMS_RESULT_FILE with at minimum:
#   status: complete (or error)
#   result: pass (or fail/skip/error -- required when status: complete)
#   artefact: "path/to/output"
# Quote the artefact path and escape it for YAML (BUG-215): an unquoted path
# containing " #" (a legal folder name such as "qa #1") is read as a comment and
# truncated. The scaffolded scripts wrap it as: artefact: "$(yaml_escape "$VAR")".

echo "STUB: %s adapter not yet implemented" >&2
exit 1
`, adapterName, adapterName)
}

// adapterStatusStubScript returns a stub status-check script for the given adapter name.
func adapterStatusStubScript(adapterName string) string {
	return fmt.Sprintf(`#!/bin/sh
# Stub status-check script for %s
# Replace this with your GitHub Actions / API status check.
#
# Available environment variables:
#   GTMS_TASK_ID, GTMS_RESULT_FILE
#
# Read the result file and check if the async operation has completed.
# Update $GTMS_RESULT_FILE with the current status.

echo "STUB: %s status check not yet implemented" >&2
exit 1
`, adapterName, adapterName)
}

// DefaultGuidanceYAML is the default content for .gtms/guidance.yaml.
// Teams can customise this file to add workflow-specific guidance.
// The "Next:" header is printed by Go code; this file contains only the body lines.
const DefaultGuidanceYAML = `init: |
  gtms init --demo               -- seed demo data for learning the pipeline
  or
  gtms create <folder>           -- create a test case skeleton to fill in

create: |
  gtms status <folder>           -- see your test cases in the pipeline
  or
  gtms prime <tc-id> --framework manual   -- stamp a manual result template
  Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template

prime: |
  gtms execute <tc-id> --adapter manual-execute  -- record the manual test result
  gtms status <tc-id>                            -- see detail for this test case

automate: |
  gtms execute <tc-id>           -- run the automated test
  gtms status <tc-id>            -- see detail for this test case

execute: |
  gtms status                    -- see the pipeline dashboard
  gtms gaps                      -- check for coverage gaps
`

// agentCreateScript is the Tier 2 create adapter script for agent workflows.
// ENH-160: renamed from agentSkeletonScript. ENH-161: template-driven --
// reads role-specific template from GTMS_TEMPLATE_FILE, falls back to heredoc.
const agentCreateScript = `#!/bin/sh
# agent-create-script.sh -- Tier 2 sync adapter for agent test case creation.
#
# To customise the test case shape, edit your role's template at:
#   gtms/test/templates/agent-testcase.template.md
# To customise the stamping behaviour, edit this script.
# To activate: set defaults.create to agent-create-script in gtms.config.

set -e

# GTMS provides these environment variables:
#   GTMS_OUTPUT_DIR      -- where to write the test case file
#   GTMS_TC_IDS          -- comma-separated list of pre-generated test case IDs
#   GTMS_REFERENCE       -- the --reference flag value (may be empty)
#   GTMS_RESULT_FILE     -- path to the handoff contract YAML
#   GTMS_TASK_ID         -- unique task identifier
#   GTMS_TEMPLATE_FILE   -- path to the role-specific testcase template

if [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_OUTPUT_DIR not set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

# Take the first ID from the comma-separated list
ID=$(echo "$GTMS_TC_IDS" | cut -d',' -f1)

if [ -z "$ID" ]; then
  echo "ERROR: GTMS_TC_IDS not set or empty" >&2
  exit 1
fi

# Build filename -- include name slug if provided
if [ -n "$GTMS_TC_NAME" ]; then
  OUTFILE="$GTMS_OUTPUT_DIR/${ID}-${GTMS_TC_NAME}.md"
  NAME_VALUE="${GTMS_TC_NAME}"
else
  OUTFILE="$GTMS_OUTPUT_DIR/${ID}.md"
  NAME_VALUE=""
fi

# escape_sed: Escape sed-replacement specials (\ & |) in values.
escape_sed() { printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'; }

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# yaml_quoted_or_empty: For non-empty input, print a complete YAML double-quoted
# scalar (carrying its own quotes). For empty input, print nothing. Mirrors the
# Go-side yamlQuotedScalarOrEmpty helper so the substituted value either lands
# as a properly-quoted scalar in an unquoted placeholder context (e.g. the
# requirement line in the testcase template) or leaves the value position bare.
yaml_quoted_or_empty() {
  if [ -z "$1" ]; then
    printf ''
  else
    printf '"%s"' "$(yaml_escape "$1")"
  fi
}

# Prepare substitution values
ID_E=$(escape_sed "$ID")
NAME_E=$(escape_sed "$NAME_VALUE")
REF_E=$(escape_sed "$(yaml_quoted_or_empty "$GTMS_REFERENCE")")
DATE_E=$(escape_sed "$(date +%Y-%m-%d)")

# ENH-161: Read template from GTMS_TEMPLATE_FILE; fall back to heredoc if missing.
if [ -n "$GTMS_TEMPLATE_FILE" ] && [ -f "$GTMS_TEMPLATE_FILE" ]; then
  sed \
    -e "s|\${TESTCASE_ID}|${ID_E}|g" \
    -e "s|\${TITLE}|${NAME_E}|g" \
    -e "s|\${REQUIREMENT}|${REF_E}|g" \
    -e "s|\${CREATED}|${DATE_E}|g" \
    "$GTMS_TEMPLATE_FILE" > "$OUTFILE"
else
  if [ -n "$GTMS_TEMPLATE_FILE" ]; then
    echo "warning: create template not found: $GTMS_TEMPLATE_FILE -- using built-in default" >&2
  fi
  # Fallback: inline heredoc (day-one shape). REF_VALUE emits a properly-quoted
  # YAML scalar when --reference is set, or an empty value when empty -- matching
  # the substitution semantics of the template-read path above.
  if [ -n "$GTMS_REFERENCE" ]; then
    REF_VALUE="\"$(yaml_escape "$GTMS_REFERENCE")\""
  else
    REF_VALUE=""
  fi
cat > "$OUTFILE" <<TCEOF
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${ID}
title: "${NAME_VALUE}"
requirement: ${REF_VALUE}
priority: Medium
created: $(date +%Y-%m-%d)
---

## Test Objective


## Preconditions

-

## Test Data

-

## Test Steps

1.
   - Expected observation:

## Expected Final Outcome

-

## Postconditions

-

## Notes

TCEOF
fi

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: create
target: $(basename "$GTMS_OUTPUT_DIR")
adapter: agent-create-script
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$OUTFILE")"
summary: "Created agent-create-script test case ${ID}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Created agent-create-script test case: ${OUTFILE}"
` + ""

// manualCreateScript is the Tier 2 create adapter script shipped by gtms init.
// ENH-160: renamed from skeletonCreateScript. ENH-161: template-driven --
// reads role-specific template from GTMS_TEMPLATE_FILE, falls back to heredoc.
// Uses GTMS_OUTPUT_DIR, GTMS_TC_IDS, GTMS_REFERENCE, GTMS_RESULT_FILE, GTMS_TASK_ID,
// GTMS_TEMPLATE_FILE.
const manualCreateScript = `#!/bin/sh
# manual-create-script.sh -- Tier 2 sync adapter for manual test case creation.
#
# To customise the test case shape, edit your role's template at:
#   gtms/test/templates/manual-testcase.template.md
# To customise the stamping behaviour, edit this script.

set -e

# GTMS provides these environment variables:
#   GTMS_OUTPUT_DIR      -- where to write the test case file
#   GTMS_TC_IDS          -- comma-separated list of pre-generated test case IDs
#   GTMS_REFERENCE       -- the --reference flag value (may be empty)
#   GTMS_RESULT_FILE     -- path to the handoff contract YAML
#   GTMS_TASK_ID         -- unique task identifier
#   GTMS_TEMPLATE_FILE   -- path to the role-specific testcase template

if [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_OUTPUT_DIR not set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

# Take the first ID from the comma-separated list
ID=$(echo "$GTMS_TC_IDS" | cut -d',' -f1)

if [ -z "$ID" ]; then
  echo "ERROR: GTMS_TC_IDS not set or empty" >&2
  exit 1
fi

# Build filename -- include name slug if provided
if [ -n "$GTMS_TC_NAME" ]; then
  OUTFILE="$GTMS_OUTPUT_DIR/${ID}-${GTMS_TC_NAME}.md"
  NAME_VALUE="${GTMS_TC_NAME}"
else
  OUTFILE="$GTMS_OUTPUT_DIR/${ID}.md"
  NAME_VALUE=""
fi

# escape_sed: Escape sed-replacement specials (\ & |) in values.
escape_sed() { printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'; }

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# yaml_quoted_or_empty: For non-empty input, print a complete YAML double-quoted
# scalar (carrying its own quotes). For empty input, print nothing. Mirrors the
# Go-side yamlQuotedScalarOrEmpty helper so the substituted value either lands
# as a properly-quoted scalar in an unquoted placeholder context (e.g. the
# requirement line in the testcase template) or leaves the value position bare.
yaml_quoted_or_empty() {
  if [ -z "$1" ]; then
    printf ''
  else
    printf '"%s"' "$(yaml_escape "$1")"
  fi
}

# Prepare substitution values
ID_E=$(escape_sed "$ID")
NAME_E=$(escape_sed "$NAME_VALUE")
REF_E=$(escape_sed "$(yaml_quoted_or_empty "$GTMS_REFERENCE")")
DATE_E=$(escape_sed "$(date +%Y-%m-%d)")

# ENH-161: Read template from GTMS_TEMPLATE_FILE; fall back to heredoc if missing.
if [ -n "$GTMS_TEMPLATE_FILE" ] && [ -f "$GTMS_TEMPLATE_FILE" ]; then
  sed \
    -e "s|\${TESTCASE_ID}|${ID_E}|g" \
    -e "s|\${TITLE}|${NAME_E}|g" \
    -e "s|\${REQUIREMENT}|${REF_E}|g" \
    -e "s|\${CREATED}|${DATE_E}|g" \
    "$GTMS_TEMPLATE_FILE" > "$OUTFILE"
else
  if [ -n "$GTMS_TEMPLATE_FILE" ]; then
    echo "warning: create template not found: $GTMS_TEMPLATE_FILE -- using built-in default" >&2
  fi
  # Fallback: inline heredoc (day-one shape). REF_VALUE emits a properly-quoted
  # YAML scalar when --reference is set, or an empty value when empty -- matching
  # the substitution semantics of the template-read path above.
  if [ -n "$GTMS_REFERENCE" ]; then
    REF_VALUE="\"$(yaml_escape "$GTMS_REFERENCE")\""
  else
    REF_VALUE=""
  fi
cat > "$OUTFILE" <<TCEOF
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${ID}
title: "${NAME_VALUE}"
requirement: ${REF_VALUE}
priority: Medium
created: $(date +%Y-%m-%d)
---

## Test Objective


## Preconditions

-

## Test Data

-

## Test Steps

1.
   - Expected observation:

## Expected Final Outcome

-

## Postconditions

-

## Notes

TCEOF
fi

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: create
target: $(basename "$GTMS_OUTPUT_DIR")
adapter: manual-create-script
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$OUTFILE")"
summary: "Created manual-create-script test case ${ID}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Created manual-create-script test case: ${OUTFILE}"
`

// demoLoginRequirement is the sample requirement document for the demo.
const demoLoginRequirement = `# Login Feature

## Overview

A login page that allows users to authenticate with email and password.

## Requirements

### REQ-LOGIN-001: Valid Login

Users must be able to log in with a valid email address and password. On successful authentication, the user should be redirected to the dashboard.

**Acceptance criteria:**
- Email field accepts valid email format
- Password field is masked
- Successful login redirects to /dashboard
- A session token is stored

### REQ-LOGIN-002: Invalid Credentials

When a user enters an incorrect password, the system should display an error message without revealing whether the email exists.

**Acceptance criteria:**
- Error message: "Invalid email or password"
- No account enumeration (same message for wrong email and wrong password)
- Failed attempt is logged
- User remains on the login page

### REQ-LOGIN-003: Empty Field Validation

The login form must validate that both email and password fields are filled before submission.

**Acceptance criteria:**
- Empty email shows: "Email is required"
- Empty password shows: "Password is required"
- Form is not submitted until both fields have values
- Validation messages appear inline next to the relevant field
`

// demoCreateScript is the Tier 2 create adapter script for the demo.
// It reads GTMS_OUTPUT_DIR and GTMS_TC_IDS, writes 3 pre-baked test case files.
const demoCreateScript = `#!/bin/sh
# Demo create adapter -- writes 3 pre-baked test cases using GTMS-generated IDs.
# This is a working example of a Tier 2 (script) adapter.

set -e

# GTMS provides these environment variables:
#   GTMS_OUTPUT_DIR   -- where to write test case files
#   GTMS_TC_IDS       -- comma-separated list of pre-generated test case IDs
#   GTMS_RESULT_FILE  -- path to the handoff contract YAML
#                       (e.g. .gtms/results/task-{id}.handoff.yaml)

if [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_OUTPUT_DIR not set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

# Split TC IDs into an array
IFS=',' read -r ID1 ID2 ID3 REST <<EOF
$GTMS_TC_IDS
EOF

# Test case 1: Valid login
if [ -n "$ID1" ]; then
cat > "$GTMS_OUTPUT_DIR/${ID1}-login-valid-credentials.md" <<TCEOF
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${ID1}
title: "Valid login succeeds with correct credentials"
requirement: _demo
priority: High
created: $(date +%Y-%m-%d)
---

## Test Objective
Verify that a user can log in with valid email and password and is redirected to the dashboard.

## Preconditions
- User account exists with email "user@example.com" and password "SecurePass123"
- User is on the login page

## Test Data
- Email: user@example.com
- Password: SecurePass123

## Test Steps
1. Enter "user@example.com" in the email field
   - Expected: Email is accepted
2. Enter "SecurePass123" in the password field
   - Expected: Password is masked
3. Click the "Log In" button
   - Expected: Form is submitted

## Expected Final Outcome
- User is redirected to /dashboard
- A session token is stored
- Welcome message displays the user's name

## Postconditions
- User session is active
- Login event is recorded in audit log
TCEOF
fi

# Test case 2: Invalid password
if [ -n "$ID2" ]; then
cat > "$GTMS_OUTPUT_DIR/${ID2}-login-invalid-password.md" <<TCEOF
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${ID2}
title: "Invalid password is rejected with error message"
requirement: _demo
priority: High
created: $(date +%Y-%m-%d)
---

## Test Objective
Verify that an incorrect password displays a generic error message without revealing account existence.

## Preconditions
- User account exists with email "user@example.com"
- User is on the login page

## Test Data
- Email: user@example.com
- Password: WrongPassword99

## Test Steps
1. Enter "user@example.com" in the email field
   - Expected: Email is accepted
2. Enter "WrongPassword99" in the password field
   - Expected: Password is masked
3. Click the "Log In" button
   - Expected: Form is submitted

## Expected Final Outcome
- Error message displays: "Invalid email or password"
- User remains on the login page
- No session token is created

## Postconditions
- Failed login attempt is logged
- Account is not locked (first failed attempt)
TCEOF
fi

# Test case 3: Empty fields
if [ -n "$ID3" ]; then
cat > "$GTMS_OUTPUT_DIR/${ID3}-login-empty-fields.md" <<TCEOF
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: ${ID3}
title: "Empty fields show validation errors"
requirement: _demo
priority: Medium
created: $(date +%Y-%m-%d)
---

## Test Objective
Verify that submitting the login form with empty fields shows inline validation errors.

## Preconditions
- User is on the login page
- Both email and password fields are empty

## Test Data
- Email: (empty)
- Password: (empty)

## Test Steps
1. Leave the email field empty
   - Expected: No error yet (validation on submit)
2. Leave the password field empty
   - Expected: No error yet (validation on submit)
3. Click the "Log In" button
   - Expected: Form validation triggers

## Expected Final Outcome
- Email field shows: "Email is required"
- Password field shows: "Password is required"
- Form is not submitted to the server
- Validation messages appear inline next to each field

## Postconditions
- No network request was made
- User remains on the login page
TCEOF
fi

# Count files created
FILE_COUNT=$(ls "$GTMS_OUTPUT_DIR"/*.md 2>/dev/null | wc -l)

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# BUG-215: a path containing " #", a quote, a backslash or a colon-space must not
# break the handoff YAML (YAML reads " #" as a comment); wrap and escape.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: create
target: _demo
adapter: demo
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$GTMS_OUTPUT_DIR")"
summary: "Created ${FILE_COUNT} demo test cases"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Created ${FILE_COUNT} demo test cases in ${GTMS_OUTPUT_DIR}"
`

// demoAutomateShScript is the Tier 2 automate adapter that generates .sh test scripts.
const demoAutomateShScript = `#!/bin/sh
# Demo automate adapter (sh) -- generates a .sh test script from a test case.
# This is a working example of a Tier 2 (script) adapter.

set -e

# GTMS provides these environment variables:
#   GTMS_TESTCASE      -- the test case ID (e.g. tc-a3f72b10)
#   GTMS_OUTPUT_DIR    -- where to write the automation script
#   GTMS_RESULT_FILE   -- path to the handoff contract YAML
#                        (e.g. .gtms/results/task-{id}.handoff.yaml)

if [ -z "$GTMS_TESTCASE" ] || [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_TESTCASE and GTMS_OUTPUT_DIR must be set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

SPEC_FILE="$GTMS_OUTPUT_DIR/${GTMS_TESTCASE}-test.sh"

cat > "$SPEC_FILE" <<SPECEOF
#!/bin/sh
# Auto-generated test script for ${GTMS_TESTCASE}
# Run with: sh ${SPEC_FILE}

echo "PASS: ${GTMS_TESTCASE}"
exit 0
SPECEOF

chmod +x "$SPEC_FILE"

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# BUG-215: a path containing " #", a quote, a backslash or a colon-space must not
# break the handoff YAML (YAML reads " #" as a comment); wrap and escape.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: demo-sh
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$SPEC_FILE")"
summary: "Generated sh test script for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Generated test script: ${SPEC_FILE}"
`

// demoAutomateCmdScript is the Tier 2 automate adapter that generates .cmd test scripts.
const demoAutomateCmdScript = `#!/bin/sh
# Demo automate adapter (cmd) -- generates a .cmd test script from a test case.
# The adapter itself is .sh (Tier 2 requires POSIX shell), but its output is .cmd.

set -e

if [ -z "$GTMS_TESTCASE" ] || [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_TESTCASE and GTMS_OUTPUT_DIR must be set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

SPEC_FILE="$GTMS_OUTPUT_DIR/${GTMS_TESTCASE}-test.cmd"

# Write a Windows batch file
printf '@echo off\r\nREM Auto-generated test script for %s\r\necho PASS: %s\r\nexit /b 0\r\n' "$GTMS_TESTCASE" "$GTMS_TESTCASE" > "$SPEC_FILE"

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# BUG-215: a path containing " #", a quote, a backslash or a colon-space must not
# break the handoff YAML (YAML reads " #" as a comment); wrap and escape.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: demo-cmd
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$SPEC_FILE")"
summary: "Generated cmd test script for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Generated test script: ${SPEC_FILE}"
`

// demoGuidanceInit is the demo-specific guidance for the init command.
// Replaces the default init guidance when --demo is used.
const demoGuidanceInit = `cat _demo/login-feature.md              -- read the sample requirement
gtms create --adapter demo _demo --context-file _demo/login-feature.md
`

// demoGuidanceCreate is the demo-specific guidance for the create command.
const demoGuidanceCreate = `gtms status _demo                -- see the pipeline dashboard
gtms automate --adapter demo-sh <tc-id>  -- automate a test case (or demo-cmd on Windows)
`

// demoGuidanceAutomate is the demo-specific guidance for the automate command.
const demoGuidanceAutomate = `gtms execute --adapter <same-adapter> <tc-id>  -- use the same adapter you automated with
gtms status _demo                              -- check progress
`

// demoGuidanceExecute is the demo-specific guidance for the execute command.
const demoGuidanceExecute = `gtms status _demo              -- see the pipeline dashboard
gtms gaps _demo                -- check for coverage gaps
gtms map _demo                 -- see the traceability map
`

// demoBridgeGuide is the getting-started-with-ai.md bridge document.
const demoBridgeGuide = `# Getting Started with AI Test Automation

You have completed the GTMS demo pipeline! Here is what happened:

1. **CREATE** -- An adapter generated test cases from a requirement document
2. **AUTOMATE** -- An adapter generated executable test scripts from test cases
3. **EXECUTE** -- GTMS ran the test scripts and recorded results

## What Next?

The demo used simple shell scripts as adapters. In a real project, you would
connect AI coding tools (Claude, GitHub Copilot, etc.) as adapters:

- **Create adapters** use AI to generate test cases from requirements
- **Automate adapters** use AI to generate test scripts (Playwright, Cypress, etc.)
- **Execute adapters** run test frameworks and capture results

## Setting Up Real Adapters

1. Choose a preset: ` + "`gtms init --preset manual`" + ` or ` + "`gtms init --preset bats`" + `
2. Or configure adapters manually in ` + "`gtms.config`" + `
3. See the adapter guide: https://github.com/aitestmanagement/gtms-cli#adapters

## Cleaning Up Demo Data

To remove demo artifacts:
` + "```" + `
rm -rf _demo/
rm -rf gtms/test/cases/_demo/
rm -rf gtms/automation/specs/demo-sh/
rm -rf gtms/automation/specs/demo-cmd/
` + "```" + `

Then remove the demo adapter entries from ` + "`gtms.config`" + ` and set ` + "`demo_seeded: false`" + `.
`

// batsRunnerScript is the local Tier 2 BATS execute adapter shipped by gtms init.
// ENH-127: Replaces the Tier 1 command: bats {artefact_file} default.
// The adapter classifies skip status itself via the shared TAP helper.
//
// BUG-072: this constant must mirror adapters/bats-runner.sh byte-for-byte --
// tc-798bac31 enforces that with `diff -u`. The Go concat workaround below
// embeds the in-tree script's literal backticks (which a backtick-delimited
// raw string can't contain directly).
const batsRunnerScript = `#!/bin/sh
# bats-runner.sh -- Tier 2 sync execute adapter for local BATS runs.
#
# ENH-127: Replaces the Tier 1 ` + "`command: bats {artefact_file}`" + ` default.
# The adapter classifies skip status itself via the shared TAP helper
# instead of relying on core GTMS (classifyBATSSkip was removed).
#
# Receives: GTMS_ARTEFACT_FILE, GTMS_RESULT_FILE, GTMS_TASK_ID (plus others via Tier 2 env)
# GTMS_RESULT_FILE points at .gtms/results/{task-id}.handoff.yaml -- the
# adapter writes its outcome there as YAML (status/summary/log/completed).

set -e

# --- Source shared TAP classifier ---
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
. "$SCRIPT_DIR/lib/bats-tap.sh"

# --- Scrub leaked BATS_* env from any enclosing bats run ---
# When ` + "`gtms execute`" + ` is invoked from inside a bats test (common during
# dogfood / acceptance suites), the parent bats prepends its internal
# $BATS_LIBEXEC to PATH and exports BATS_* vars. PATH lookup then resolves
# ` + "`bats`" + ` to the libexec entry script, which expects helpers that only the
# user-facing wrapper sources -- invoking it directly fails with errors like
# "bats_readlinkf: command not found". Strip libexec entries from PATH and
# unset BATS_* before running our own bats so we always go through the
# wrapper.
unset BATS_LIBEXEC BATS_ROOT BATS_CWD BATS_TMPDIR BATS_ROOT_PID BATS_VERSION
PATH=$(printf '%s' "$PATH" | tr ':' '\n' | grep -vE '/libexec/bats-core/?$' | tr '\n' ':' | sed 's/:$//')
export PATH

# --- Run BATS locally ---
set +e
OUTPUT=$(bats "$GTMS_ARTEFACT_FILE" 2>&1)
EXIT_CODE=$?
set -e

# --- Classify result ---
# Check for a TAP plan line to detect whether bats ran at all.
HAS_PLAN=0
if echo "${OUTPUT}" | grep -Eq '^1\.\.[0-9]+$'; then
    HAS_PLAN=1
fi

if [ "${HAS_PLAN}" = "0" ]; then
    # No TAP plan line -- bats itself couldn't run or produced garbage
    STATUS="error"
    RESULT=""
    SUMMARY="Malformed or missing TAP output (exit ${EXIT_CODE})"
else
    # Valid TAP -- classify via shared helper
    CLASSIFIED=$(echo "${OUTPUT}" | classify_bats_status)
    case "$CLASSIFIED" in
        pass)
            STATUS="complete"
            RESULT="pass"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SUMMARY="All ${PASS_COUNT} tests passed"
            ;;
        fail)
            STATUS="complete"
            RESULT="fail"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            FAIL_COUNT=$(echo "${OUTPUT}" | grep -Ec '^not ok ' || true)
            SUMMARY="${PASS_COUNT} passed, ${FAIL_COUNT} failed"
            ;;
        skipped)
            STATUS="complete"
            RESULT="skip"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SKIP_COUNT=$(echo "${OUTPUT}" | count_bats_skips)
            PASS_ONLY=$((PASS_COUNT - SKIP_COUNT))
            if [ "$PASS_ONLY" -eq 0 ]; then
                SUMMARY="All ${SKIP_COUNT} tests skipped"
            else
                SUMMARY="${PASS_ONLY} passed, ${SKIP_COUNT} skipped"
            fi
            ;;
        error)
            STATUS="error"
            RESULT=""
            SUMMARY="No test results found in TAP output (exit ${EXIT_CODE})"
            ;;
    esac
fi

# --- Update result contract ---
# ENH-130: orthogonal contract -- status carries adapter state, result carries test outcome.
# Only include result: field when RESULT is non-empty (omit for error/no-outcome cases).
if [ -n "${RESULT}" ]; then
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: "${SUMMARY}"
log: |2
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
else
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
summary: "${SUMMARY}"
log: |2
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
fi

# Echo summary to stdout for GTMS CLI output
echo "${OUTPUT}"

# Exit 0 for complete (adapter ran successfully), 1 for error (adapter broke)
if [ "${STATUS}" = "complete" ]; then
    exit 0
else
    exit 1
fi
`

// batsRunnerScriptPreBUG196 is the exact bats runner body shipped unchanged
// from v0.3.0 through v0.3.2 (and on integration up to the BUG-196 fix). It
// writes the fragile bare `log: |` block. It is retained verbatim so the
// gtms init --force upgrade path (installPresetAssets) can recognise a
// pristine pre-BUG-196 copy in an existing project and refresh it in place.
// Do NOT edit this string; it is a fingerprint of shipped bytes, not live
// code, and deliberately keeps the bare `log: |` rather than `log: |2`
// (BUG-196).
const batsRunnerScriptPreBUG196 = `#!/bin/sh
# bats-runner.sh -- Tier 2 sync execute adapter for local BATS runs.
#
# ENH-127: Replaces the Tier 1 ` + "`command: bats {artefact_file}`" + ` default.
# The adapter classifies skip status itself via the shared TAP helper
# instead of relying on core GTMS (classifyBATSSkip was removed).
#
# Receives: GTMS_ARTEFACT_FILE, GTMS_RESULT_FILE, GTMS_TASK_ID (plus others via Tier 2 env)
# GTMS_RESULT_FILE points at .gtms/results/{task-id}.handoff.yaml -- the
# adapter writes its outcome there as YAML (status/summary/log/completed).

set -e

# --- Source shared TAP classifier ---
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
. "$SCRIPT_DIR/lib/bats-tap.sh"

# --- Scrub leaked BATS_* env from any enclosing bats run ---
# When ` + "`gtms execute`" + ` is invoked from inside a bats test (common during
# dogfood / acceptance suites), the parent bats prepends its internal
# $BATS_LIBEXEC to PATH and exports BATS_* vars. PATH lookup then resolves
# ` + "`bats`" + ` to the libexec entry script, which expects helpers that only the
# user-facing wrapper sources -- invoking it directly fails with errors like
# "bats_readlinkf: command not found". Strip libexec entries from PATH and
# unset BATS_* before running our own bats so we always go through the
# wrapper.
unset BATS_LIBEXEC BATS_ROOT BATS_CWD BATS_TMPDIR BATS_ROOT_PID BATS_VERSION
PATH=$(printf '%s' "$PATH" | tr ':' '\n' | grep -vE '/libexec/bats-core/?$' | tr '\n' ':' | sed 's/:$//')
export PATH

# --- Run BATS locally ---
set +e
OUTPUT=$(bats "$GTMS_ARTEFACT_FILE" 2>&1)
EXIT_CODE=$?
set -e

# --- Classify result ---
# Check for a TAP plan line to detect whether bats ran at all.
HAS_PLAN=0
if echo "${OUTPUT}" | grep -Eq '^1\.\.[0-9]+$'; then
    HAS_PLAN=1
fi

if [ "${HAS_PLAN}" = "0" ]; then
    # No TAP plan line -- bats itself couldn't run or produced garbage
    STATUS="error"
    RESULT=""
    SUMMARY="Malformed or missing TAP output (exit ${EXIT_CODE})"
else
    # Valid TAP -- classify via shared helper
    CLASSIFIED=$(echo "${OUTPUT}" | classify_bats_status)
    case "$CLASSIFIED" in
        pass)
            STATUS="complete"
            RESULT="pass"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SUMMARY="All ${PASS_COUNT} tests passed"
            ;;
        fail)
            STATUS="complete"
            RESULT="fail"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            FAIL_COUNT=$(echo "${OUTPUT}" | grep -Ec '^not ok ' || true)
            SUMMARY="${PASS_COUNT} passed, ${FAIL_COUNT} failed"
            ;;
        skipped)
            STATUS="complete"
            RESULT="skip"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SKIP_COUNT=$(echo "${OUTPUT}" | grep -Eci '^ok .* # skip' || true)
            PASS_ONLY=$((PASS_COUNT - SKIP_COUNT))
            if [ "$PASS_ONLY" -eq 0 ]; then
                SUMMARY="All ${SKIP_COUNT} tests skipped"
            else
                SUMMARY="${PASS_ONLY} passed, ${SKIP_COUNT} skipped"
            fi
            ;;
        error)
            STATUS="error"
            RESULT=""
            SUMMARY="No test results found in TAP output (exit ${EXIT_CODE})"
            ;;
    esac
fi

# --- Update result contract ---
# ENH-130: orthogonal contract -- status carries adapter state, result carries test outcome.
# Only include result: field when RESULT is non-empty (omit for error/no-outcome cases).
if [ -n "${RESULT}" ]; then
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: "${SUMMARY}"
log: |
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
else
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
summary: "${SUMMARY}"
log: |
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
fi

# Echo summary to stdout for GTMS CLI output
echo "${OUTPUT}"

# Exit 0 for complete (adapter ran successfully), 1 for error (adapter broke)
if [ "${STATUS}" = "complete" ]; then
    exit 0
else
    exit 1
fi
`

// manualResultTemplate is the four-section YAML template for manual test results.
// Uses ${VAR} placeholders that the manual-prime adapter substitutes via sed.
// ENH-132: CON-020 Decision 3 -- no inline value-hint comments on field lines
// (those collide with ENH-E snippet expansion).
// BUG-077: four sections (GTMS contract -> OVERALL RESULT -> Optional metadata -> Steps).
// Result snippets are value-first; step snippets expand under `steps:`.
const manualResultTemplate = `# yaml-language-server: $schema=../../schemas/manual-result.schema.json
# -- GTMS contract (do not edit) ------------------------------------------
test_case_id: ${TESTCASE}
test_case_hash: ${TESTCASE_HASH}
framework: manual

# -- OVERALL RESULT -------------------------------------------------------
result:

# -- Optional metadata ----------------------------------------------------
title: "${TC_TITLE}"
requirement: "${TC_REQUIREMENT}"
priority: "${TC_PRIORITY}"
test_type: "${TEST_TYPE}"
branch: ${BRANCH}

# -- Steps (optional) -----------------------------------------------------
steps:
`

// AgentResultTemplateYAML is the day-one agent result template content.
// ENH-161: byte-identical to manualResultTemplate on day one. Separate
// constant for the scaffold to write to agent-result.template.yaml.
// The divergence is in the file (two files), not the content.
const AgentResultTemplateYAML = manualResultTemplate

// manualResultSchema is the JSON Schema for manual-result.schema.json.
// ENH-132/ENH-142: Requires test_case_id, test_case_hash, framework, result.
// BUG-077: enumerates snippet-emitted fields (steps, executed_by, executed_at,
// defect, skip_reason). result type relaxed to accept null so freshly-stamped
// templates (bare `result:` key) are schema-valid in the editor.
// Allows additional user fields (additionalProperties: true per CON-020 Decision 11).
const manualResultSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "GTMS Manual Test Result",
  "description": "Schema for user-authored manual test result files.",
  "type": "object",
  "required": ["test_case_id", "test_case_hash", "framework", "result"],
  "properties": {
    "test_case_id": {
      "type": "string",
      "pattern": "^tc-[a-f0-9]{8}$",
      "description": "GTMS contract: test case identifier"
    },
    "test_case_hash": {
      "type": "string",
      "pattern": "^[a-f0-9]{16}$",
      "description": "GTMS contract: SHA-256 hash of the test case file content at prime time (16 hex chars)"
    },
    "framework": {
      "type": "string",
      "const": "manual",
      "description": "GTMS contract: test framework identifier"
    },
    "result": {
      "type": ["string", "null"],
      "enum": ["pass", "fail", "skip", null],
      "description": "REQUIRED: test outcome recorded by the tester (null while freshly stamped)"
    },
    "title": {
      "type": "string",
      "description": "Optional metadata: test case title snapshot at prime time"
    },
    "requirement": {
      "type": "string",
      "description": "Optional metadata: requirement reference snapshot at prime time"
    },
    "priority": {
      "type": "string",
      "description": "Optional metadata: test case priority snapshot at prime time"
    },
    "test_type": {
      "type": "string",
      "description": "Optional metadata: test case category snapshot at prime time"
    },
    "branch": {
      "type": "string",
      "description": "Optional metadata: git branch at prime time"
    },
    "run": {
      "type": "string",
      "pattern": "^[a-z0-9][a-z0-9._-]{0,63}$",
      "description": "Optional: the run label this result belongs to (ENH-240 --run); 1-64 chars, lower-case letters, digits, dot, hyphen, underscore, starting with a letter or digit"
    },
    "executed_by": {
      "type": "string",
      "description": "Identity that recorded the result (stamped by gtms-pass/fail/skip snippet)"
    },
    "executed_at": {
      "type": "string",
      "description": "Timestamp when the result was recorded -- ISO 8601 local time, no timezone enforcement"
    },
    "defect": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Defect identifiers linked to a fail result (e.g. JIRA ticket IDs)"
    },
    "skip_reason": {
      "type": "string",
      "description": "Reason for skipping the test (paired with result: skip)"
    },
    "steps": {
      "type": ["array", "null"],
      "description": "Optional step-level results (null while freshly stamped)",
      "items": {
        "type": "object",
        "properties": {
          "step": {
            "type": "string",
            "description": "Step identifier"
          },
          "name": {
            "type": "string",
            "description": "Step description"
          },
          "status": {
            "type": "string",
            "enum": ["pass", "fail", "skip"],
            "description": "Step outcome"
          },
          "notes": {
            "type": "string",
            "description": "Observations for this step"
          },
          "defect": {
            "type": "array",
            "items": { "type": "string" },
            "description": "Defect identifiers linked to a failing step"
          }
        },
        "required": ["step", "name", "status"]
      }
    }
  },
  "additionalProperties": true
}
`

// manualPrimeScript is the Tier 2 sync adapter for manual test result preparation.
// ENH-160: renamed from manual-prime.sh to manual-prime-script.sh. Adapter
// identity updated from "manual-prime" to "manual-prime-script".
// ENH-132: stamps one blank manual result template for the given test case.
const manualPrimeScript = `#!/bin/sh
# manual-prime-script.sh -- Tier 2 sync adapter for manual test result preparation.
# Stamps one blank manual result template for the given test case.
#
# Receives: GTMS_TESTCASE, GTMS_TESTCASE_HASH, GTMS_TEMPLATE_FILE,
#           GTMS_OUTPUT_FILE, GTMS_BRANCH, GTMS_RESULT_FILE, GTMS_TASK_ID,
#           GTMS_FORCE, GTMS_TC_TITLE, GTMS_TC_REQUIREMENT,
#           GTMS_TC_PRIORITY, GTMS_TEST_TYPE

set -e

# Validate required env vars
for var in GTMS_TESTCASE GTMS_TESTCASE_HASH GTMS_TEMPLATE_FILE GTMS_OUTPUT_FILE GTMS_BRANCH GTMS_RESULT_FILE GTMS_TASK_ID; do
  eval "val=\$$var"
  if [ -z "$val" ]; then
    echo "ERROR: $var not set" >&2
    exit 1
  fi
done

# Safety: refuse to overwrite existing result file unless --force
if [ -f "$GTMS_OUTPUT_FILE" ] && [ "$GTMS_FORCE" != "true" ]; then
  echo "Manual result file already exists: $GTMS_OUTPUT_FILE" >&2
  echo "Use --force to overwrite, or delete the file manually." >&2
  exit 1
fi

# Ensure output directory exists
mkdir -p "$(dirname "$GTMS_OUTPUT_FILE")"

# Stamp result from template with variable substitution.
# escape_sed: Escape sed-replacement specials (\ & |) in values so branch names
# containing those characters do not corrupt the substitution.
escape_sed() { printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'; }

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# Escapes backslash, double-quote, tab, CR, and embedded newlines (folded/literal
# scalars in TC frontmatter can legally produce multi-line strings). Output is
# always single-line so the downstream sed pipeline cannot split on a raw \n.
# Must be applied BEFORE escape_sed so the YAML escape sequences survive sed
# insertion.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

TESTCASE_E=$(escape_sed "$GTMS_TESTCASE")
TESTCASE_HASH_E=$(escape_sed "$GTMS_TESTCASE_HASH")
BRANCH_E=$(escape_sed "$GTMS_BRANCH")

# Snapshot fields: yaml_escape first (\ -> \\, " -> \"), then escape_sed.
TC_TITLE_E=$(escape_sed "$(yaml_escape "$GTMS_TC_TITLE")")
TC_REQUIREMENT_E=$(escape_sed "$(yaml_escape "$GTMS_TC_REQUIREMENT")")
TC_PRIORITY_E=$(escape_sed "$(yaml_escape "$GTMS_TC_PRIORITY")")
TEST_TYPE_E=$(escape_sed "$(yaml_escape "$GTMS_TEST_TYPE")")

# ENH-161: Check template exists; fall back to inline heredoc if missing.
if [ -f "$GTMS_TEMPLATE_FILE" ]; then
  sed \
    -e "s|\${TESTCASE}|${TESTCASE_E}|g" \
    -e "s|\${TESTCASE_HASH}|${TESTCASE_HASH_E}|g" \
    -e "s|\${BRANCH}|${BRANCH_E}|g" \
    -e "s|\${TC_TITLE}|${TC_TITLE_E}|g" \
    -e "s|\${TC_REQUIREMENT}|${TC_REQUIREMENT_E}|g" \
    -e "s|\${TC_PRIORITY}|${TC_PRIORITY_E}|g" \
    -e "s|\${TEST_TYPE}|${TEST_TYPE_E}|g" \
    "$GTMS_TEMPLATE_FILE" > "$GTMS_OUTPUT_FILE"
else
  echo "warning: prime template not found: $GTMS_TEMPLATE_FILE -- using built-in default" >&2
  # ENH-161 AC #20: byte-identical fallback output to Tier 0 manualResultTemplateFallback
  # (internal/adapter/builtin_action.go). Section-divider comments are preserved so the
  # Tier 0 / Tier 2 missing-template paths produce identical artefacts.
  cat > "$GTMS_OUTPUT_FILE" <<FALLBACKEOF
# yaml-language-server: \$schema=../../schemas/manual-result.schema.json
# -- GTMS contract (do not edit) ------------------------------------------
test_case_id: ${GTMS_TESTCASE}
test_case_hash: ${GTMS_TESTCASE_HASH}
framework: manual

# -- OVERALL RESULT -------------------------------------------------------
result:

# -- Optional metadata ----------------------------------------------------
title: "$(yaml_escape "$GTMS_TC_TITLE")"
requirement: "$(yaml_escape "$GTMS_TC_REQUIREMENT")"
priority: "$(yaml_escape "$GTMS_TC_PRIORITY")"
test_type: "$(yaml_escape "$GTMS_TEST_TYPE")"
branch: ${GTMS_BRANCH}

# -- Steps (optional) -----------------------------------------------------
steps:
FALLBACKEOF
fi

# Update handoff contract -- ENH-130 orthogonal shape
cat > "$GTMS_RESULT_FILE" <<EOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: manual-prime-script
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$GTMS_OUTPUT_FILE")"
summary: "Stamped manual result template for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Stamped manual result template: ${GTMS_OUTPUT_FILE}"
`

// agentPrimeScript is the Tier 2 sync adapter for agent test result preparation.
// ENH-160: identical to manualPrimeScript on day one, separate name for
// future agent-specific customisation. Registered as dormant slot in
// gtms.config (adapters.prime.agent-prime-script).
const agentPrimeScript = `#!/bin/sh
# agent-prime-script.sh -- Tier 2 sync adapter for agent test result preparation.
# Stamps one blank manual result template for the given test case.
# Edit this script to customise the agent prime flow.
#
# Receives: GTMS_TESTCASE, GTMS_TESTCASE_HASH, GTMS_TEMPLATE_FILE,
#           GTMS_OUTPUT_FILE, GTMS_BRANCH, GTMS_RESULT_FILE, GTMS_TASK_ID,
#           GTMS_FORCE, GTMS_TC_TITLE, GTMS_TC_REQUIREMENT,
#           GTMS_TC_PRIORITY, GTMS_TEST_TYPE

set -e

# Validate required env vars
for var in GTMS_TESTCASE GTMS_TESTCASE_HASH GTMS_TEMPLATE_FILE GTMS_OUTPUT_FILE GTMS_BRANCH GTMS_RESULT_FILE GTMS_TASK_ID; do
  eval "val=\$$var"
  if [ -z "$val" ]; then
    echo "ERROR: $var not set" >&2
    exit 1
  fi
done

# Safety: refuse to overwrite existing result file unless --force
if [ -f "$GTMS_OUTPUT_FILE" ] && [ "$GTMS_FORCE" != "true" ]; then
  echo "Manual result file already exists: $GTMS_OUTPUT_FILE" >&2
  echo "Use --force to overwrite, or delete the file manually." >&2
  exit 1
fi

# Ensure output directory exists
mkdir -p "$(dirname "$GTMS_OUTPUT_FILE")"

# Stamp result from template with variable substitution.
# escape_sed: Escape sed-replacement specials (\ & |) in values so branch names
# containing those characters do not corrupt the substitution.
escape_sed() { printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'; }

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

TESTCASE_E=$(escape_sed "$GTMS_TESTCASE")
TESTCASE_HASH_E=$(escape_sed "$GTMS_TESTCASE_HASH")
BRANCH_E=$(escape_sed "$GTMS_BRANCH")

# Snapshot fields: yaml_escape first (\ -> \\, " -> \"), then escape_sed.
TC_TITLE_E=$(escape_sed "$(yaml_escape "$GTMS_TC_TITLE")")
TC_REQUIREMENT_E=$(escape_sed "$(yaml_escape "$GTMS_TC_REQUIREMENT")")
TC_PRIORITY_E=$(escape_sed "$(yaml_escape "$GTMS_TC_PRIORITY")")
TEST_TYPE_E=$(escape_sed "$(yaml_escape "$GTMS_TEST_TYPE")")

# ENH-161: Check template exists; fall back to inline heredoc if missing.
if [ -f "$GTMS_TEMPLATE_FILE" ]; then
  sed \
    -e "s|\${TESTCASE}|${TESTCASE_E}|g" \
    -e "s|\${TESTCASE_HASH}|${TESTCASE_HASH_E}|g" \
    -e "s|\${BRANCH}|${BRANCH_E}|g" \
    -e "s|\${TC_TITLE}|${TC_TITLE_E}|g" \
    -e "s|\${TC_REQUIREMENT}|${TC_REQUIREMENT_E}|g" \
    -e "s|\${TC_PRIORITY}|${TC_PRIORITY_E}|g" \
    -e "s|\${TEST_TYPE}|${TEST_TYPE_E}|g" \
    "$GTMS_TEMPLATE_FILE" > "$GTMS_OUTPUT_FILE"
else
  echo "warning: prime template not found: $GTMS_TEMPLATE_FILE -- using built-in default" >&2
  # ENH-161 AC #20: byte-identical fallback output to Tier 0 manualResultTemplateFallback
  # (internal/adapter/builtin_action.go). Section-divider comments are preserved so the
  # Tier 0 / Tier 2 missing-template paths produce identical artefacts.
  cat > "$GTMS_OUTPUT_FILE" <<FALLBACKEOF
# yaml-language-server: \$schema=../../schemas/manual-result.schema.json
# -- GTMS contract (do not edit) ------------------------------------------
test_case_id: ${GTMS_TESTCASE}
test_case_hash: ${GTMS_TESTCASE_HASH}
framework: manual

# -- OVERALL RESULT -------------------------------------------------------
result:

# -- Optional metadata ----------------------------------------------------
title: "$(yaml_escape "$GTMS_TC_TITLE")"
requirement: "$(yaml_escape "$GTMS_TC_REQUIREMENT")"
priority: "$(yaml_escape "$GTMS_TC_PRIORITY")"
test_type: "$(yaml_escape "$GTMS_TEST_TYPE")"
branch: ${GTMS_BRANCH}

# -- Steps (optional) -----------------------------------------------------
steps:
FALLBACKEOF
fi

# Update handoff contract -- ENH-130 orthogonal shape
cat > "$GTMS_RESULT_FILE" <<EOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: agent-prime-script
mode: sync
status: complete
result: pass
artefact: "$(yaml_escape "$GTMS_OUTPUT_FILE")"
summary: "Stamped manual result template for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Stamped manual result template: ${GTMS_OUTPUT_FILE}"
`

// manualExecuteScript is the Tier 2 sync adapter for manual test result execution.
// ENH-160: renamed from manual-execute.sh to manual-execute-script.sh. Adapter
// identity updated from "manual-execute" to "manual-execute-script".
// ENH-133: reads parsed values from GTMS env vars (Go-side YAML parsing),
// computes drift diagnostics, and writes the handoff contract.
const manualExecuteScript = `#!/bin/sh
# manual-execute-script.sh -- Tier 2 sync adapter for manual test result execution.
# Reads parsed values from GTMS env vars (Go-side YAML parsing handles
# validation and field extraction), computes drift diagnostics, and writes
# the handoff contract.
#
# Receives: GTMS_TASK_ID, GTMS_TESTCASE, GTMS_TESTCASE_HASH,
#           GTMS_RESULT_TEMPLATE, GTMS_RESULT_VALUE,
#           GTMS_RESULT_TESTCASE_HASH, GTMS_RESULT_FILE

set -e

# Validate required env vars
for var in GTMS_TASK_ID GTMS_TESTCASE GTMS_TESTCASE_HASH GTMS_RESULT_TEMPLATE GTMS_RESULT_VALUE GTMS_RESULT_FILE; do
  eval "val=\$$var"
  if [ -z "$val" ]; then
    echo "ERROR: $var not set" >&2
    exit 1
  fi
done

# --- Drift detection ---
# Compare current testcase hash (GTMS_TESTCASE_HASH) with prime-time hash
# from the result file (GTMS_RESULT_TESTCASE_HASH).
if [ -n "$GTMS_RESULT_TESTCASE_HASH" ] && [ "$GTMS_TESTCASE_HASH" != "$GTMS_RESULT_TESTCASE_HASH" ]; then
  DRIFT_TIMESTAMP=$(date -u +%Y-%m-%dT%H:%M:%SZ)

  # Idempotent: remove existing drift lines before appending fresh ones.
  # Use grep -v to filter, write to temp, then move back.
  TMPFILE="${GTMS_RESULT_TEMPLATE}.tmp"
  grep -v '^drift-detected:' "$GTMS_RESULT_TEMPLATE" | \
    grep -v '^drift-detected-at:' | \
    grep -v '^test_case_hash_at_execute:' > "$TMPFILE" || true
  mv "$TMPFILE" "$GTMS_RESULT_TEMPLATE"

  # Append drift diagnostic fields
  printf '\ndrift-detected: true\n' >> "$GTMS_RESULT_TEMPLATE"
  printf 'drift-detected-at: %s\n' "$DRIFT_TIMESTAMP" >> "$GTMS_RESULT_TEMPLATE"
  printf 'test_case_hash_at_execute: %s\n' "$GTMS_TESTCASE_HASH" >> "$GTMS_RESULT_TEMPLATE"

  echo "WARN: test case has changed since prime -- drift diagnostics recorded" >&2
fi

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# BUG-215: a path containing " #", a quote, a backslash or a colon-space must not
# break the handoff YAML (YAML reads " #" as a comment); wrap and escape.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# --- Write handoff contract ---
cat > "$GTMS_RESULT_FILE" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_TESTCASE}
adapter: manual-execute-script
mode: sync
status: complete
result: ${GTMS_RESULT_VALUE}
artefact: "$(yaml_escape "$GTMS_RESULT_TEMPLATE")"
summary: "Manual execute result for ${GTMS_TESTCASE}: ${GTMS_RESULT_VALUE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Manual execute recorded: ${GTMS_TESTCASE} -> ${GTMS_RESULT_VALUE}"
`

// agentExecuteScript is the Tier 2 sync adapter for agent test result execution.
// ENH-160: identical to manualExecuteScript on day one, separate name for
// future agent-specific customisation. Registered as dormant slot in
// gtms.config (adapters.execute.agent-execute-script).
const agentExecuteScript = `#!/bin/sh
# agent-execute-script.sh -- Tier 2 sync adapter for agent test result execution.
# Reads parsed values from GTMS env vars (Go-side YAML parsing handles
# validation and field extraction), computes drift diagnostics, and writes
# the handoff contract.
#
# Receives: GTMS_TASK_ID, GTMS_TESTCASE, GTMS_TESTCASE_HASH,
#           GTMS_RESULT_TEMPLATE, GTMS_RESULT_VALUE,
#           GTMS_RESULT_TESTCASE_HASH, GTMS_RESULT_FILE

set -e

# Validate required env vars
for var in GTMS_TASK_ID GTMS_TESTCASE GTMS_TESTCASE_HASH GTMS_RESULT_TEMPLATE GTMS_RESULT_VALUE GTMS_RESULT_FILE; do
  eval "val=\$$var"
  if [ -z "$val" ]; then
    echo "ERROR: $var not set" >&2
    exit 1
  fi
done

# --- Drift detection ---
# Compare current testcase hash (GTMS_TESTCASE_HASH) with prime-time hash
# from the result file (GTMS_RESULT_TESTCASE_HASH).
if [ -n "$GTMS_RESULT_TESTCASE_HASH" ] && [ "$GTMS_TESTCASE_HASH" != "$GTMS_RESULT_TESTCASE_HASH" ]; then
  DRIFT_TIMESTAMP=$(date -u +%Y-%m-%dT%H:%M:%SZ)

  # Idempotent: remove existing drift lines before appending fresh ones.
  # Use grep -v to filter, write to temp, then move back.
  TMPFILE="${GTMS_RESULT_TEMPLATE}.tmp"
  grep -v '^drift-detected:' "$GTMS_RESULT_TEMPLATE" | \
    grep -v '^drift-detected-at:' | \
    grep -v '^test_case_hash_at_execute:' > "$TMPFILE" || true
  mv "$TMPFILE" "$GTMS_RESULT_TEMPLATE"

  # Append drift diagnostic fields
  printf '\ndrift-detected: true\n' >> "$GTMS_RESULT_TEMPLATE"
  printf 'drift-detected-at: %s\n' "$DRIFT_TIMESTAMP" >> "$GTMS_RESULT_TEMPLATE"
  printf 'test_case_hash_at_execute: %s\n' "$GTMS_TESTCASE_HASH" >> "$GTMS_RESULT_TEMPLATE"

  echo "WARN: test case has changed since prime -- drift diagnostics recorded" >&2
fi

# yaml_escape: Encode a value for safe insertion as a YAML double-quoted scalar.
# BUG-215: a path containing " #", a quote, a backslash or a colon-space must not
# break the handoff YAML (YAML reads " #" as a comment); wrap and escape.
yaml_escape() {
  printf '%s' "$1" | awk '
    {
      gsub(/\\/, "\\\\")
      gsub(/"/,  "\\\"")
      gsub(/\t/, "\\t")
      gsub(/\r/, "\\r")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

# --- Write handoff contract ---
cat > "$GTMS_RESULT_FILE" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_TESTCASE}
adapter: agent-execute-script
mode: sync
status: complete
result: ${GTMS_RESULT_VALUE}
artefact: "$(yaml_escape "$GTMS_RESULT_TEMPLATE")"
summary: "Agent execute result for ${GTMS_TESTCASE}: ${GTMS_RESULT_VALUE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Agent execute recorded: ${GTMS_TESTCASE} -> ${GTMS_RESULT_VALUE}"
`

// vscodeSettingsTemplate is the basic .vscode/settings.json for schema wiring.
// ENH-132: written only when .vscode/settings.json does not already exist.
const vscodeSettingsTemplate = `{
  "yaml.schemas": {
    "gtms/schemas/manual-result.schema.json": "gtms/manual/records/*.result.yaml"
  }
}
`

// vscodeExtensionsTemplate is the .vscode/extensions.json with Red Hat YAML recommendation.
// ENH-132: written only when .vscode/extensions.json does not already exist.
const vscodeExtensionsTemplate = `{
  "recommendations": [
    "redhat.vscode-yaml"
  ]
}
`

// batsTapHelper is the shared TAP classifier sourced by BATS execute adapters.
// ENH-127: Provides classify_bats_status. ENH-126: mixed pass+skip -> skipped.
const batsTapHelper = `#!/bin/sh
# bats-tap.sh -- shared TAP classifier for BATS execute adapters.
#
# ENH-127: Moved from internal/adapter/invoker.go (classifyBATSSkip) into a
# sourced shell helper so every BATS adapter classifies skip status itself
# instead of relying on core GTMS.
#
# Usage:
#   . "$(dirname "$0")/lib/bats-tap.sh"
#   STATUS=$(echo "$TAP_OUTPUT" | classify_bats_status)
#   SKIPS=$(echo "$TAP_OUTPUT" | count_bats_skips)
#
# classify_bats_status reads TAP output from stdin and prints one of:
#   pass     -- at least one result line, not all skips, no failures
#   fail     -- at least one "not ok" result line
#   skipped  -- every TAP result line is a skip (>=1 skip, zero passes, zero fails)
#   error    -- no TAP result lines found at all
#
# Semantic parity with the deleted Go function classifyBATSSkip (ENH-094):
#   - any "not ok" line                           -> fail
#   - every result line carries the skip marker (>=1) -> skipped  (all-skip rule)
#   - all-pass with no skips                      -> pass
#   - mixed pass+skip (>=1 pass, >=1 skip)        -> skipped   (ENH-126: any skip demotes)
#   - no result lines at all                      -> error
#
# BUG-197 (Owner Decision, option 1): an "ok" line is a skip when, and only when,
# it carries the skip marker -- a space, then "#", then a space, then the word
# "skip" in any letter case, then either the end of the line or a space. Whatever
# follows the marker is the reason. A titleless skip line is "ok 10 # skip" (the
# space comes from after the test number). This is the single rule; both
# classify_bats_status and count_bats_skips apply it, so a runner's result and its
# skip count can never disagree. Known leftover case: a passing test whose title
# itself ends with, or contains, the marker in that exact form (e.g. "plain title
# ends with # skip") is still read as a skip -- the TAP text cannot tell it from a
# real skip with no reason. Quote the text ('# skip') or reword the title to avoid
# it.

# _bats_ok_line_is_skip returns 0 iff its argument -- a TAP line already known to
# start with "ok " -- carries the BUG-197 skip marker.
_bats_ok_line_is_skip() {
    printf '%s\n' "$1" | grep -Eqi ' # skip( |$)'
}

classify_bats_status() {
    local result_lines=0
    local skip_lines=0
    local fail_lines=0

    while IFS= read -r line; do
        # Check for "not ok" first (fail).
        case "$line" in
            "not ok "*)
                result_lines=$((result_lines + 1))
                fail_lines=$((fail_lines + 1))
                ;;
            "ok "*)
                result_lines=$((result_lines + 1))
                if _bats_ok_line_is_skip "$line"; then
                    skip_lines=$((skip_lines + 1))
                fi
                ;;
        esac
    done

    if [ "$result_lines" -eq 0 ]; then
        echo "error"
    elif [ "$fail_lines" -gt 0 ]; then
        echo "fail"
    elif [ "$skip_lines" -gt 0 ]; then
        # ENH-126: any skip without fail demotes to skipped (mixed pass+skip)
        echo "skipped"
    else
        echo "pass"
    fi
}

# count_bats_skips reads TAP output from stdin and prints the number of "ok"
# result lines that carry the skip marker, by the one rule above. Runners take
# their summary skip count from this so the result and the summary always agree
# (BUG-197).
count_bats_skips() {
    local skips=0
    local line

    while IFS= read -r line; do
        case "$line" in
            "ok "*)
                if _bats_ok_line_is_skip "$line"; then
                    skips=$((skips + 1))
                fi
                ;;
        esac
    done

    echo "$skips"
}
`

// playwrightRunnerScript is the local Tier 2 Playwright execute adapter shipped
// by gtms init --preset playwright. It runs a single TC-specific .spec.ts file
// via npx playwright test and classifies the outcome from Playwright's
// structured JSON reporter, NOT the process exit code.
//
// BUG-189: Playwright exits 0 when a run contains no failures -- INCLUDING a run
// where every selected test was skipped (e.g. the untouched gtms automate
// skeleton, which stamps test.skip(true, 'skeleton -- not yet implemented')).
// The previous runner mapped every zero exit to result: pass, so an all-skipped
// run was recorded as a passing test. The exit code therefore cannot decide the
// outcome. This runner reads the JSON reporter's stats counters and top-level
// errors array instead, and FAILS CLOSED to status: error when the document is
// missing, malformed, or an unrecognised shape (GTMS neither installs nor pins
// the project's Playwright version). Aggregate policy follows ENH-126: failure
// wins; otherwise any skip demotes the aggregate to skip; otherwise pass.
//
// REV-165: the classifier is structured parsing through node, not a handwritten
// shell/awk scanner. Node is necessarily present in any project that can run
// Playwright, so depending on it is safe, and it closes three review findings at
// the root rather than patching each one:
//
//   - truncation (CODEX-002): JSON.parse rejects an incomplete document
//     outright, so a report truncated after the stats block can no longer yield
//     counters that classify as a pass;
//   - quadratic runtime (CLAUDE-001): the old awk scanner accumulated the whole
//     document line by line, which is O(n^2) under mawk (the Debian/Ubuntu
//     default awk) -- 4 MB took ~2 minutes, and a large enough report blew the
//     30-minute sync timeout and turned a PASSING run into status: error;
//   - interruption shape (CODEX-001): Playwright derives stats.skipped from
//     test.outcome(), which folds an all-interrupted test into "skipped", and
//     its JSON reporter does not serialise the full-run status. The only
//     evidence of an interruption is the nested results[].status, which is
//     trivial to inspect once the document is a real object.
//
// There is deliberately NO shell-side JSON fallback: a second parser would be a
// second set of bugs. If node is absent, exits non-zero, or returns anything but
// the expected fixed record, the runner fails closed to status: error.
//
// BUG-111: still deliberately skeletal -- one TC-specific .spec.ts file, no
// ENH-152 append mode or shared-file selection.
const playwrightRunnerScript = `#!/bin/sh
# playwright-runner.sh -- Tier 2 sync execute adapter for local Playwright runs.
# Runs a single TC-specific .spec.ts file via npx playwright test and classifies
# the outcome from Playwright's structured JSON reporter (BUG-189), never from
# the process exit code. Deliberately skeletal (BUG-111): one .spec.ts per run.

set -e

# yaml_sq -- emit $1 as the BODY of a YAML single-quoted scalar.
#
# REV-165 (CLAUDE-002 / CODEX-005): the summary used to be interpolated into a
# DOUBLE-quoted YAML scalar after stripping double quotes but not backslashes.
# A Playwright error naming a Windows path (C:\Users\...) then produced YAML
# escapes such as \U, and yaml.v3 rejected the WHOLE document -- status, result,
# log and completed were all lost, not just the summary. A single-quoted scalar
# has NO escape sequences at all, so a backslash is an ordinary character and the
# operator keeps the path they need. The only thing that needs handling is an
# embedded single quote, which YAML doubles.
yaml_sq() {
  printf '%s' "$1" | tr '\n\r\t' '   ' | sed "s/'/''/g"
}

# --- Check tooling ---
# Both npx (to run Playwright) and node (to parse its JSON report) are required.
# Any project able to run Playwright already has both.
if ! command -v npx >/dev/null 2>&1 || ! command -v node >/dev/null 2>&1; then
  # BUG-111 AC #15/#30: actionable diagnostic on missing local Node/Playwright
  # tooling. The summary is duplicated in the result contract so it surfaces
  # via formatExecuteOutput when the adapter exits with status: error -- the
  # adapter's own stderr stream is captured but not threaded through to the
  # parent gtms process today.
  DIAG="Playwright or Node not found -- gtms init does not install Node, Playwright, browsers, or third-party tooling. Install Node and run 'npx playwright install', then re-run."
  echo "$DIAG" >&2
  cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: error
summary: '$(yaml_sq "${DIAG}")'
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
  exit 1
fi

# --- Run playwright test with a structured JSON reporter ---
# list -> stdout (human-readable log, preserved for operator diagnosis);
# json -> a file (the authoritative document the classifier reads).
# BUG-189: PLAYWRIGHT_JSON_OUTPUT_NAME routes the json reporter to a file so the
# human log survives AND the machine document drives classification. No mktemp:
# tc-12c9a997 runs this under a minimal PATH whose allowlist excludes mktemp.
PW_JSON="${GTMS_RESULT_FILE}.pw.json"
# .cjs, not .js: a project whose package.json declares "type": "module" would
# otherwise have node load this as an ES module and reject its require().
PW_JS="${GTMS_RESULT_FILE}.pw-classify.cjs"
rm -f "${PW_JSON}" "${PW_JS}"
trap 'rm -f "${PW_JSON}" "${PW_JS}"' EXIT

# The classifier. Reads Playwright's JSON report and prints ONE fixed nine-line
# record on stdout, which the shell below reads positionally. Structured parsing
# is the whole point: a truncated, malformed or unexpected document can never
# produce counters, and nested per-test statuses are directly inspectable.
cat > "${PW_JS}" <<'GTMS_PW_CLASSIFY'
'use strict';
// GTMS Playwright result classifier (BUG-189, hardened by REV-165).
//
// Output contract -- exactly nine lines, always in this order:
//   1 GTMSPW1            fixed sentinel; the shell refuses anything else
//   2 verdict            ok | badread | badjson | badshape
//   3 stats.expected     integer (0 unless verdict is ok)
//   4 stats.unexpected   integer
//   5 stats.skipped      integer
//   6 stats.flaky        integer
//   7 interrupted        count of per-test results serialised as "interrupted"
//   8 errorsPresent      1 if the TOP-LEVEL errors array is non-empty, else 0
//   9 message            first top-level error message, or the parse diagnostic
//
// Exit status is 0 on every handled verdict. A non-zero exit means the
// classifier itself broke, and the shell fails closed on that too.
var fs = require('fs');

function clean(s) {
  if (typeof s !== 'string') { return ''; }
  var out = s.replace(/[\u0000-\u001f\u007f]+/g, ' ').replace(/[ ]+/g, ' ').trim();
  if (out.length > 400) { out = out.slice(0, 400); }
  return out;
}

function emit(verdict, stats, interrupted, errorsPresent, message) {
  process.stdout.write([
    'GTMSPW1',
    verdict,
    String(stats.expected),
    String(stats.unexpected),
    String(stats.skipped),
    String(stats.flaky),
    String(interrupted),
    String(errorsPresent),
    clean(message)
  ].join('\n') + '\n');
  process.exit(0);
}

var ZERO = { expected: 0, unexpected: 0, skipped: 0, flaky: 0 };

var raw;
try {
  raw = fs.readFileSync(process.argv[2], 'utf8');
} catch (e) {
  emit('badread', ZERO, 0, 0, (e && e.message) || 'result document could not be read');
}

var doc;
try {
  doc = JSON.parse(raw);
} catch (e) {
  // A document truncated anywhere -- including immediately after a complete
  // "stats" block, which the old shell guard accepted -- lands here.
  emit('badjson', ZERO, 0, 0, (e && e.message) || 'result document is not valid JSON');
}

// Parsing successfully proves the bytes are JSON. It does NOT prove they are a
// Playwright report, so every container and counter is type- and range-checked
// before any of it is trusted. A syntactically valid document with
// "skipped": "3", "skipped": -1, a missing counter, or a nested status nobody
// recognises reaches the unrecognised-shape branch -- never the classifier.
if (doc === null || typeof doc !== 'object' || Array.isArray(doc)) {
  emit('badshape', ZERO, 0, 0, 'result document is not a JSON object');
}
if (!Array.isArray(doc.errors)) {
  emit('badshape', ZERO, 0, 0, 'result document has no top-level "errors" array');
}
var st = doc.stats;
if (st === null || typeof st !== 'object' || Array.isArray(st)) {
  emit('badshape', ZERO, 0, 0, 'result document has no "stats" block');
}

var KEYS = ['expected', 'unexpected', 'skipped', 'flaky'];
var stats = {};
for (var i = 0; i < KEYS.length; i++) {
  var v = st[KEYS[i]];
  if (typeof v !== 'number' || !isFinite(v) || Math.floor(v) !== v || v < 0) {
    emit('badshape', ZERO, 0, 0, 'stats.' + KEYS[i] + ' is not a non-negative integer');
  }
  stats[KEYS[i]] = v;
}
if (!Array.isArray(doc.suites)) {
  emit('badshape', ZERO, 0, 0, 'result document has no top-level "suites" array');
}

var errorsPresent = doc.errors.length > 0 ? 1 : 0;
var message = '';
if (errorsPresent) {
  var first = doc.errors[0];
  if (typeof first === 'string') {
    message = first;
  } else if (first && typeof first === 'object') {
    if (typeof first.message === 'string') { message = first.message; }
    else if (typeof first.stack === 'string') { message = first.stack; }
  }
}

// CODEX-001: count per-test results serialised as "interrupted". Playwright
// derives the top-level skipped tally from test.outcome(), which groups an
// all-interrupted test under "skipped", and the JSON reporter omits the
// full-run status. So a real interruption arrives as skipped > 0 with an EMPTY
// top-level errors array -- indistinguishable from a clean skip unless the
// nested statuses are inspected.
//
// An unrecognised nested status is NOT treated as benign: that is precisely how
// the interrupted case slipped through in the first place. Anything outside the
// known vocabularies fails closed to the unrecognised-shape branch.
var TEST_OUTCOMES = {
  expected: 1, unexpected: 1, flaky: 1, skipped: 1, interrupted: 1
};
var RESULT_STATUSES = {
  passed: 1, failed: 1, timedOut: 1, skipped: 1, interrupted: 1
};
var interrupted = 0;

function walkSuites(suites, where) {
  if (!Array.isArray(suites)) {
    emit('badshape', ZERO, 0, 0, where + ' is not an array');
  }
  for (var a = 0; a < suites.length; a++) {
    var suite = suites[a];
    if (suite === null || typeof suite !== 'object' || Array.isArray(suite)) {
      emit('badshape', ZERO, 0, 0, where + '[' + a + '] is not an object');
    }
    if (suite.suites !== undefined) {
      walkSuites(suite.suites, where + '[' + a + '].suites');
    }
    if (suite.specs === undefined) { continue; }
    if (!Array.isArray(suite.specs)) {
      emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs is not an array');
    }
    for (var b = 0; b < suite.specs.length; b++) {
      var spec = suite.specs[b];
      if (spec === null || typeof spec !== 'object' || Array.isArray(spec)) {
        emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs[' + b + '] is not an object');
      }
      if (spec.tests === undefined) { continue; }
      if (!Array.isArray(spec.tests)) {
        emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs[' + b + '].tests is not an array');
      }
      for (var c = 0; c < spec.tests.length; c++) {
        var test = spec.tests[c];
        if (test === null || typeof test !== 'object' || Array.isArray(test)) {
          emit('badshape', ZERO, 0, 0, 'a serialised test entry is not an object');
        }
        if (typeof test.status !== 'string' || TEST_OUTCOMES[test.status] !== 1) {
          emit('badshape', ZERO, 0, 0, 'unrecognised test outcome ' + JSON.stringify(test.status));
        }
        if (!Array.isArray(test.results)) {
          emit('badshape', ZERO, 0, 0, 'a serialised test entry has no "results" array');
        }
        var sawInterrupt = test.status === 'interrupted';
        for (var d = 0; d < test.results.length; d++) {
          var res = test.results[d];
          if (res === null || typeof res !== 'object' || Array.isArray(res)) {
            emit('badshape', ZERO, 0, 0, 'a serialised test result is not an object');
          }
          if (typeof res.status !== 'string' || RESULT_STATUSES[res.status] !== 1) {
            emit('badshape', ZERO, 0, 0, 'unrecognised test result status ' + JSON.stringify(res.status));
          }
          if (res.status === 'interrupted') { sawInterrupt = true; }
        }
        if (sawInterrupt) { interrupted++; }
      }
    }
  }
}
walkSuites(doc.suites, 'suites');

emit('ok', stats, interrupted, errorsPresent, message);
GTMS_PW_CLASSIFY

set +e
OUTPUT=$(PLAYWRIGHT_JSON_OUTPUT_NAME="${PW_JSON}" npx playwright test "${GTMS_ARTEFACT_FILE}" --reporter=list,json 2>&1)
EXIT_CODE=$?
# Deliberately stay in +e for classification: extraction pipelines that match
# nothing exit non-zero, and that must not abort the script before it can record
# an error outcome. set -e is restored before the contract is persisted.

# --- Classify from the JSON document (exit code is deliberately ignored) ---
STATUS=""
RESULT=""
SUMMARY=""

classify() {
  # 1. Missing or empty result document.
  if [ ! -s "${PW_JSON}" ]; then
    STATUS="error"
    SUMMARY="Playwright result document not found (exit ${EXIT_CODE}); cannot classify outcome"
    return
  fi

  SCAN=$(node "${PW_JS}" "${PW_JSON}" 2>/dev/null)
  NODE_EXIT=$?

  # 2. The classifier itself failed, or returned something that is not its
  #    contract. Fail closed -- there is no second parser to fall back to.
  if [ "${NODE_EXIT}" -ne 0 ] || [ "$(printf '%s\n' "${SCAN}" | sed -n 1p)" != "GTMSPW1" ]; then
    STATUS="error"
    SUMMARY="Playwright result document could not be classified (exit ${EXIT_CODE}); the JSON classifier failed or returned an unexpected record"
    return
  fi

  VERDICT=$(printf '%s\n' "${SCAN}" | sed -n 2p)
  EXPECTED=$(printf '%s\n' "${SCAN}" | sed -n 3p)
  UNEXPECTED=$(printf '%s\n' "${SCAN}" | sed -n 4p)
  SKIPPED=$(printf '%s\n' "${SCAN}" | sed -n 5p)
  FLAKY=$(printf '%s\n' "${SCAN}" | sed -n 6p)
  INTERRUPTED=$(printf '%s\n' "${SCAN}" | sed -n 7p)
  ERRORS_PRESENT=$(printf '%s\n' "${SCAN}" | sed -n 8p)
  ERROR_MSG=$(printf '%s\n' "${SCAN}" | sed -n 9p)

  case "${VERDICT}" in
    ok)
      :
      ;;
    badread)
      STATUS="error"
      SUMMARY="Playwright result document not found (exit ${EXIT_CODE}); cannot classify outcome"
      return
      ;;
    badjson)
      # 3. Not valid JSON -> malformed / unreadable. A document truncated at ANY
      #    point, including one that still begins with { and ends with }, is
      #    rejected here rather than yielding counters (CODEX-002).
      STATUS="error"
      if [ -n "${ERROR_MSG}" ]; then
        SUMMARY="Malformed or unreadable Playwright result document (exit ${EXIT_CODE}): ${ERROR_MSG}"
      else
        SUMMARY="Malformed or unreadable Playwright result document (exit ${EXIT_CODE})"
      fi
      return
      ;;
    badshape)
      # 4. Valid JSON the runner does not recognise -- e.g. a Playwright version
      #    whose reporter schema differs. GTMS neither installs nor pins it.
      STATUS="error"
      SUMMARY="Unrecognised Playwright reporter shape (exit ${EXIT_CODE}); expected a stats block with expected/unexpected/skipped/flaky counters"
      return
      ;;
    *)
      STATUS="error"
      SUMMARY="Playwright result document could not be classified (exit ${EXIT_CODE}); the JSON classifier returned an unknown verdict"
      return
      ;;
  esac

  # Defensive: the contract says these are integers, but never do arithmetic on
  # an unverified string.
  if [ -z "${EXPECTED}" ] || [ -z "${UNEXPECTED}" ] || [ -z "${SKIPPED}" ] || [ -z "${FLAKY}" ] || [ -z "${INTERRUPTED}" ] || [ -z "${ERRORS_PRESENT}" ]; then
    STATUS="error"
    SUMMARY="Unrecognised Playwright reporter shape (exit ${EXIT_CODE}); expected a stats block with expected/unexpected/skipped/flaky counters"
    return
  fi

  TOTAL=$((EXPECTED + UNEXPECTED + SKIPPED + FLAKY))

  # 5. Interruption (REV-165 / CODEX-001). This MUST be tested before the
  #    aggregate branches: Playwright folds an all-interrupted test into the
  #    skipped tally and reports no top-level error, so an interrupted run is
  #    otherwise indistinguishable from a clean skip. An interrupted run did not
  #    resolve the tests it selected, so any outcome inferred from it is a guess.
  if [ "${INTERRUPTED}" -gt 0 ]; then
    STATUS="error"
    SUMMARY="Playwright run was interrupted (exit ${EXIT_CODE}); ${INTERRUPTED} test result(s) did not resolve, so no test outcome was recorded"
    return
  fi

  # Does Playwright itself report that no tests were found? (its own phrasing).
  # CLAUDE-003: ERE alternation, not the GNU-only BRE \| -- BSD/macOS grep
  # treats \| as a literal and the clause would never fire there.
  NO_TESTS=0
  if { cat "${PW_JSON}"; printf '%s\n' "${OUTPUT}"; } | grep -qiE 'no tests found|found no tests|did not match any tests'; then
    NO_TESTS=1
  fi

  # 6. Zero discovery: nothing ran, and either there were no errors or the error
  #    is Playwright's own no-tests error. Distinct from a runner failure.
  if [ "${TOTAL}" -eq 0 ] && { [ "${ERRORS_PRESENT}" -eq 0 ] || [ "${NO_TESTS}" -eq 1 ]; }; then
    STATUS="error"
    SUMMARY="Playwright discovered no tests (exit ${EXIT_CODE}); nothing was executed"
    return
  fi

  # 7. A readable document reporting a runner or configuration failure. Name
  #    what the document actually reported -- a browser that would not launch and
  #    a run cut short by a global timeout are the same status but very different
  #    problems, and an operator should not have to re-run to tell them apart.
  if [ "${ERRORS_PRESENT}" -eq 1 ]; then
    STATUS="error"
    if [ -n "${ERROR_MSG}" ]; then
      SUMMARY="Playwright reported a runner or configuration error (exit ${EXIT_CODE}): ${ERROR_MSG}"
    else
      SUMMARY="Playwright reported a runner or configuration error (exit ${EXIT_CODE}); the run did not produce a test outcome"
    fi
    return
  fi

  # 8. Zero discovery with an empty errors array not already handled (defensive).
  if [ "${TOTAL}" -eq 0 ]; then
    STATUS="error"
    SUMMARY="Playwright discovered no tests (exit ${EXIT_CODE}); nothing was executed"
    return
  fi

  # 9. Failure wins over everything (assertion failures and timeouts both land
  #    in unexpected).
  if [ "${UNEXPECTED}" -gt 0 ]; then
    STATUS="complete"
    RESULT="fail"
    if [ "${SKIPPED}" -gt 0 ]; then
      SUMMARY="Playwright: ${EXPECTED} passed, ${UNEXPECTED} failed, ${SKIPPED} skipped"
    else
      SUMMARY="Playwright: ${EXPECTED} passed, ${UNEXPECTED} failed"
    fi
    return
  fi

  # 10. ENH-126: any skip without a failure demotes the aggregate to skip. This
  #     covers the all-skipped skeleton, an all-runtime-skip run, and mixed
  #     pass+skip. flaky-without-failure counts toward the passed tally here.
  if [ "${SKIPPED}" -gt 0 ]; then
    STATUS="complete"
    RESULT="skip"
    PASSED=$((EXPECTED + FLAKY))
    if [ "${PASSED}" -eq 0 ]; then
      SUMMARY="Playwright: all ${SKIPPED} skipped"
    else
      SUMMARY="Playwright: ${PASSED} passed, ${SKIPPED} skipped"
    fi
    return
  fi

  # 11. Genuine pass (expected-failure that failed as expected also lands here;
  #     an unexpectedly passing expected-failure counts in unexpected -> branch 9).
  STATUS="complete"
  RESULT="pass"
  if [ "${FLAKY}" -gt 0 ]; then
    SUMMARY="Playwright: ${EXPECTED} passed, ${FLAKY} flaky"
  else
    SUMMARY="Playwright: ${EXPECTED} passed"
  fi
}

classify

# --- Write handoff contract ---
# ENH-130: status carries adapter state, result carries the test outcome. Omit
# the result: key entirely on error (no outcome to report), mirroring bats-runner.
COMPLETED=$(date -u +%Y-%m-%dT%H:%M:%SZ)
LOG_BODY=$(echo "${OUTPUT}" | sed 's/^/  /')
SUMMARY_YAML=$(yaml_sq "${SUMMARY}")

# REV-165 (CODEX-006): classification ran under set +e; the previous runner
# never restored strict mode, so a FAILED contract write -- a full disk is the
# obvious trigger -- left the pre-created non-terminal handoff in place while the
# script still reached exit 0. A readable non-terminal contract falls through
# to exit-code handling (BUG-191), and exit 0 there records a PASS. Restore
# strict mode AND check the write explicitly, so a masked write can never become
# a false green.
set -e

write_contract() {
  if [ -n "${RESULT}" ]; then
    cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: '${SUMMARY_YAML}'
log: |2
${LOG_BODY}
completed: ${COMPLETED}
EOF
  else
    cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: ${STATUS}
summary: '${SUMMARY_YAML}'
log: |2
${LOG_BODY}
completed: ${COMPLETED}
EOF
  fi
}

if ! write_contract; then
  echo "playwright-runner: failed to write the result contract at ${GTMS_RESULT_FILE}" >&2
  exit 1
fi
# Read back the one line that makes the contract terminal. A write that reported
# success but landed short still exits non-zero rather than falling through.
if ! grep -q "^status: ${STATUS}$" "${GTMS_RESULT_FILE}"; then
  echo "playwright-runner: result contract at ${GTMS_RESULT_FILE} is incomplete after writing" >&2
  exit 1
fi

echo "${OUTPUT}"

# ENH-130: a clean adapter run with a failing/skipped test outcome is exit 0;
# only an adapter-level error exits non-zero. The invoker routes the task bucket
# from the contract status regardless, but keep the process exit honest.
if [ "${STATUS}" = "error" ]; then
  exit 1
fi
exit 0
`

// playwrightRunnerScriptV1 is the exact pre-BUG-189 Playwright runner: it
// classified solely from the process exit code and mapped every zero exit to
// result: pass. It is retained verbatim so the gtms init --force upgrade path
// (installPresetAssets) can recognise a pristine pre-fix copy in an existing
// project and refresh it in place. Do NOT edit this string; it is a fingerprint
// of shipped bytes, not live code.
const playwrightRunnerScriptV1 = `#!/bin/sh
# playwright-runner.sh -- Tier 2 sync execute adapter for local Playwright runs.
# Runs a single TC-specific .spec.ts file via npx playwright test.
# BUG-111: deliberately skeletal -- does not implement ENH-152 append mode,
# shared-file selection, or JUnit parsing.

set -e

# --- Check tooling ---
if ! command -v npx >/dev/null 2>&1; then
  # BUG-111 AC #15/#30: actionable diagnostic on missing local Node/Playwright
  # tooling. The summary is duplicated in the result contract so it surfaces
  # via formatExecuteOutput when the adapter exits with status: error -- the
  # adapter's own stderr stream is captured but not threaded through to the
  # parent gtms process today.
  DIAG="Playwright or Node not found -- gtms init does not install Node, Playwright, browsers, or third-party tooling. Install Node and run 'npx playwright install', then re-run."
  echo "$DIAG" >&2
  cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: error
summary: "${DIAG}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
  exit 1
fi

# --- Run playwright test ---
set +e
OUTPUT=$(npx playwright test "${GTMS_ARTEFACT_FILE}" 2>&1)
EXIT_CODE=$?
set -e

# --- Classify result (simple exit-code mapping) ---
if [ "$EXIT_CODE" -eq 0 ]; then
  STATUS="complete"
  RESULT="pass"
  SUMMARY="Playwright test passed"
else
  STATUS="complete"
  RESULT="fail"
  SUMMARY="Playwright test failed (exit ${EXIT_CODE})"
fi

# --- Write handoff contract ---
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: "${SUMMARY}"
log: |
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "${OUTPUT}"
exit 0
`

// playwrightRunnerScriptV2 is the exact post-BUG-189, pre-BUG-196 Playwright
// runner body: it classifies from the JSON reporter but still writes the
// fragile bare `log: |` block. It reached prerelease field-test builds only.
// It is retained verbatim so the gtms init --force upgrade path can recognise
// a pristine copy of that body and refresh it in place. Do NOT edit this
// string; it is a fingerprint of shipped bytes and deliberately keeps the
// bare `log: |` rather than `log: |2` (BUG-196).
const playwrightRunnerScriptV2 = `#!/bin/sh
# playwright-runner.sh -- Tier 2 sync execute adapter for local Playwright runs.
# Runs a single TC-specific .spec.ts file via npx playwright test and classifies
# the outcome from Playwright's structured JSON reporter (BUG-189), never from
# the process exit code. Deliberately skeletal (BUG-111): one .spec.ts per run.

set -e

# yaml_sq -- emit $1 as the BODY of a YAML single-quoted scalar.
#
# REV-165 (CLAUDE-002 / CODEX-005): the summary used to be interpolated into a
# DOUBLE-quoted YAML scalar after stripping double quotes but not backslashes.
# A Playwright error naming a Windows path (C:\Users\...) then produced YAML
# escapes such as \U, and yaml.v3 rejected the WHOLE document -- status, result,
# log and completed were all lost, not just the summary. A single-quoted scalar
# has NO escape sequences at all, so a backslash is an ordinary character and the
# operator keeps the path they need. The only thing that needs handling is an
# embedded single quote, which YAML doubles.
yaml_sq() {
  printf '%s' "$1" | tr '\n\r\t' '   ' | sed "s/'/''/g"
}

# --- Check tooling ---
# Both npx (to run Playwright) and node (to parse its JSON report) are required.
# Any project able to run Playwright already has both.
if ! command -v npx >/dev/null 2>&1 || ! command -v node >/dev/null 2>&1; then
  # BUG-111 AC #15/#30: actionable diagnostic on missing local Node/Playwright
  # tooling. The summary is duplicated in the result contract so it surfaces
  # via formatExecuteOutput when the adapter exits with status: error -- the
  # adapter's own stderr stream is captured but not threaded through to the
  # parent gtms process today.
  DIAG="Playwright or Node not found -- gtms init does not install Node, Playwright, browsers, or third-party tooling. Install Node and run 'npx playwright install', then re-run."
  echo "$DIAG" >&2
  cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: error
summary: '$(yaml_sq "${DIAG}")'
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
  exit 1
fi

# --- Run playwright test with a structured JSON reporter ---
# list -> stdout (human-readable log, preserved for operator diagnosis);
# json -> a file (the authoritative document the classifier reads).
# BUG-189: PLAYWRIGHT_JSON_OUTPUT_NAME routes the json reporter to a file so the
# human log survives AND the machine document drives classification. No mktemp:
# tc-12c9a997 runs this under a minimal PATH whose allowlist excludes mktemp.
PW_JSON="${GTMS_RESULT_FILE}.pw.json"
# .cjs, not .js: a project whose package.json declares "type": "module" would
# otherwise have node load this as an ES module and reject its require().
PW_JS="${GTMS_RESULT_FILE}.pw-classify.cjs"
rm -f "${PW_JSON}" "${PW_JS}"
trap 'rm -f "${PW_JSON}" "${PW_JS}"' EXIT

# The classifier. Reads Playwright's JSON report and prints ONE fixed nine-line
# record on stdout, which the shell below reads positionally. Structured parsing
# is the whole point: a truncated, malformed or unexpected document can never
# produce counters, and nested per-test statuses are directly inspectable.
cat > "${PW_JS}" <<'GTMS_PW_CLASSIFY'
'use strict';
// GTMS Playwright result classifier (BUG-189, hardened by REV-165).
//
// Output contract -- exactly nine lines, always in this order:
//   1 GTMSPW1            fixed sentinel; the shell refuses anything else
//   2 verdict            ok | badread | badjson | badshape
//   3 stats.expected     integer (0 unless verdict is ok)
//   4 stats.unexpected   integer
//   5 stats.skipped      integer
//   6 stats.flaky        integer
//   7 interrupted        count of per-test results serialised as "interrupted"
//   8 errorsPresent      1 if the TOP-LEVEL errors array is non-empty, else 0
//   9 message            first top-level error message, or the parse diagnostic
//
// Exit status is 0 on every handled verdict. A non-zero exit means the
// classifier itself broke, and the shell fails closed on that too.
var fs = require('fs');

function clean(s) {
  if (typeof s !== 'string') { return ''; }
  var out = s.replace(/[\u0000-\u001f\u007f]+/g, ' ').replace(/[ ]+/g, ' ').trim();
  if (out.length > 400) { out = out.slice(0, 400); }
  return out;
}

function emit(verdict, stats, interrupted, errorsPresent, message) {
  process.stdout.write([
    'GTMSPW1',
    verdict,
    String(stats.expected),
    String(stats.unexpected),
    String(stats.skipped),
    String(stats.flaky),
    String(interrupted),
    String(errorsPresent),
    clean(message)
  ].join('\n') + '\n');
  process.exit(0);
}

var ZERO = { expected: 0, unexpected: 0, skipped: 0, flaky: 0 };

var raw;
try {
  raw = fs.readFileSync(process.argv[2], 'utf8');
} catch (e) {
  emit('badread', ZERO, 0, 0, (e && e.message) || 'result document could not be read');
}

var doc;
try {
  doc = JSON.parse(raw);
} catch (e) {
  // A document truncated anywhere -- including immediately after a complete
  // "stats" block, which the old shell guard accepted -- lands here.
  emit('badjson', ZERO, 0, 0, (e && e.message) || 'result document is not valid JSON');
}

// Parsing successfully proves the bytes are JSON. It does NOT prove they are a
// Playwright report, so every container and counter is type- and range-checked
// before any of it is trusted. A syntactically valid document with
// "skipped": "3", "skipped": -1, a missing counter, or a nested status nobody
// recognises reaches the unrecognised-shape branch -- never the classifier.
if (doc === null || typeof doc !== 'object' || Array.isArray(doc)) {
  emit('badshape', ZERO, 0, 0, 'result document is not a JSON object');
}
if (!Array.isArray(doc.errors)) {
  emit('badshape', ZERO, 0, 0, 'result document has no top-level "errors" array');
}
var st = doc.stats;
if (st === null || typeof st !== 'object' || Array.isArray(st)) {
  emit('badshape', ZERO, 0, 0, 'result document has no "stats" block');
}

var KEYS = ['expected', 'unexpected', 'skipped', 'flaky'];
var stats = {};
for (var i = 0; i < KEYS.length; i++) {
  var v = st[KEYS[i]];
  if (typeof v !== 'number' || !isFinite(v) || Math.floor(v) !== v || v < 0) {
    emit('badshape', ZERO, 0, 0, 'stats.' + KEYS[i] + ' is not a non-negative integer');
  }
  stats[KEYS[i]] = v;
}
if (!Array.isArray(doc.suites)) {
  emit('badshape', ZERO, 0, 0, 'result document has no top-level "suites" array');
}

var errorsPresent = doc.errors.length > 0 ? 1 : 0;
var message = '';
if (errorsPresent) {
  var first = doc.errors[0];
  if (typeof first === 'string') {
    message = first;
  } else if (first && typeof first === 'object') {
    if (typeof first.message === 'string') { message = first.message; }
    else if (typeof first.stack === 'string') { message = first.stack; }
  }
}

// CODEX-001: count per-test results serialised as "interrupted". Playwright
// derives the top-level skipped tally from test.outcome(), which groups an
// all-interrupted test under "skipped", and the JSON reporter omits the
// full-run status. So a real interruption arrives as skipped > 0 with an EMPTY
// top-level errors array -- indistinguishable from a clean skip unless the
// nested statuses are inspected.
//
// An unrecognised nested status is NOT treated as benign: that is precisely how
// the interrupted case slipped through in the first place. Anything outside the
// known vocabularies fails closed to the unrecognised-shape branch.
var TEST_OUTCOMES = {
  expected: 1, unexpected: 1, flaky: 1, skipped: 1, interrupted: 1
};
var RESULT_STATUSES = {
  passed: 1, failed: 1, timedOut: 1, skipped: 1, interrupted: 1
};
var interrupted = 0;

function walkSuites(suites, where) {
  if (!Array.isArray(suites)) {
    emit('badshape', ZERO, 0, 0, where + ' is not an array');
  }
  for (var a = 0; a < suites.length; a++) {
    var suite = suites[a];
    if (suite === null || typeof suite !== 'object' || Array.isArray(suite)) {
      emit('badshape', ZERO, 0, 0, where + '[' + a + '] is not an object');
    }
    if (suite.suites !== undefined) {
      walkSuites(suite.suites, where + '[' + a + '].suites');
    }
    if (suite.specs === undefined) { continue; }
    if (!Array.isArray(suite.specs)) {
      emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs is not an array');
    }
    for (var b = 0; b < suite.specs.length; b++) {
      var spec = suite.specs[b];
      if (spec === null || typeof spec !== 'object' || Array.isArray(spec)) {
        emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs[' + b + '] is not an object');
      }
      if (spec.tests === undefined) { continue; }
      if (!Array.isArray(spec.tests)) {
        emit('badshape', ZERO, 0, 0, where + '[' + a + '].specs[' + b + '].tests is not an array');
      }
      for (var c = 0; c < spec.tests.length; c++) {
        var test = spec.tests[c];
        if (test === null || typeof test !== 'object' || Array.isArray(test)) {
          emit('badshape', ZERO, 0, 0, 'a serialised test entry is not an object');
        }
        if (typeof test.status !== 'string' || TEST_OUTCOMES[test.status] !== 1) {
          emit('badshape', ZERO, 0, 0, 'unrecognised test outcome ' + JSON.stringify(test.status));
        }
        if (!Array.isArray(test.results)) {
          emit('badshape', ZERO, 0, 0, 'a serialised test entry has no "results" array');
        }
        var sawInterrupt = test.status === 'interrupted';
        for (var d = 0; d < test.results.length; d++) {
          var res = test.results[d];
          if (res === null || typeof res !== 'object' || Array.isArray(res)) {
            emit('badshape', ZERO, 0, 0, 'a serialised test result is not an object');
          }
          if (typeof res.status !== 'string' || RESULT_STATUSES[res.status] !== 1) {
            emit('badshape', ZERO, 0, 0, 'unrecognised test result status ' + JSON.stringify(res.status));
          }
          if (res.status === 'interrupted') { sawInterrupt = true; }
        }
        if (sawInterrupt) { interrupted++; }
      }
    }
  }
}
walkSuites(doc.suites, 'suites');

emit('ok', stats, interrupted, errorsPresent, message);
GTMS_PW_CLASSIFY

set +e
OUTPUT=$(PLAYWRIGHT_JSON_OUTPUT_NAME="${PW_JSON}" npx playwright test "${GTMS_ARTEFACT_FILE}" --reporter=list,json 2>&1)
EXIT_CODE=$?
# Deliberately stay in +e for classification: extraction pipelines that match
# nothing exit non-zero, and that must not abort the script before it can record
# an error outcome. set -e is restored before the contract is persisted.

# --- Classify from the JSON document (exit code is deliberately ignored) ---
STATUS=""
RESULT=""
SUMMARY=""

classify() {
  # 1. Missing or empty result document.
  if [ ! -s "${PW_JSON}" ]; then
    STATUS="error"
    SUMMARY="Playwright result document not found (exit ${EXIT_CODE}); cannot classify outcome"
    return
  fi

  SCAN=$(node "${PW_JS}" "${PW_JSON}" 2>/dev/null)
  NODE_EXIT=$?

  # 2. The classifier itself failed, or returned something that is not its
  #    contract. Fail closed -- there is no second parser to fall back to.
  if [ "${NODE_EXIT}" -ne 0 ] || [ "$(printf '%s\n' "${SCAN}" | sed -n 1p)" != "GTMSPW1" ]; then
    STATUS="error"
    SUMMARY="Playwright result document could not be classified (exit ${EXIT_CODE}); the JSON classifier failed or returned an unexpected record"
    return
  fi

  VERDICT=$(printf '%s\n' "${SCAN}" | sed -n 2p)
  EXPECTED=$(printf '%s\n' "${SCAN}" | sed -n 3p)
  UNEXPECTED=$(printf '%s\n' "${SCAN}" | sed -n 4p)
  SKIPPED=$(printf '%s\n' "${SCAN}" | sed -n 5p)
  FLAKY=$(printf '%s\n' "${SCAN}" | sed -n 6p)
  INTERRUPTED=$(printf '%s\n' "${SCAN}" | sed -n 7p)
  ERRORS_PRESENT=$(printf '%s\n' "${SCAN}" | sed -n 8p)
  ERROR_MSG=$(printf '%s\n' "${SCAN}" | sed -n 9p)

  case "${VERDICT}" in
    ok)
      :
      ;;
    badread)
      STATUS="error"
      SUMMARY="Playwright result document not found (exit ${EXIT_CODE}); cannot classify outcome"
      return
      ;;
    badjson)
      # 3. Not valid JSON -> malformed / unreadable. A document truncated at ANY
      #    point, including one that still begins with { and ends with }, is
      #    rejected here rather than yielding counters (CODEX-002).
      STATUS="error"
      if [ -n "${ERROR_MSG}" ]; then
        SUMMARY="Malformed or unreadable Playwright result document (exit ${EXIT_CODE}): ${ERROR_MSG}"
      else
        SUMMARY="Malformed or unreadable Playwright result document (exit ${EXIT_CODE})"
      fi
      return
      ;;
    badshape)
      # 4. Valid JSON the runner does not recognise -- e.g. a Playwright version
      #    whose reporter schema differs. GTMS neither installs nor pins it.
      STATUS="error"
      SUMMARY="Unrecognised Playwright reporter shape (exit ${EXIT_CODE}); expected a stats block with expected/unexpected/skipped/flaky counters"
      return
      ;;
    *)
      STATUS="error"
      SUMMARY="Playwright result document could not be classified (exit ${EXIT_CODE}); the JSON classifier returned an unknown verdict"
      return
      ;;
  esac

  # Defensive: the contract says these are integers, but never do arithmetic on
  # an unverified string.
  if [ -z "${EXPECTED}" ] || [ -z "${UNEXPECTED}" ] || [ -z "${SKIPPED}" ] || [ -z "${FLAKY}" ] || [ -z "${INTERRUPTED}" ] || [ -z "${ERRORS_PRESENT}" ]; then
    STATUS="error"
    SUMMARY="Unrecognised Playwright reporter shape (exit ${EXIT_CODE}); expected a stats block with expected/unexpected/skipped/flaky counters"
    return
  fi

  TOTAL=$((EXPECTED + UNEXPECTED + SKIPPED + FLAKY))

  # 5. Interruption (REV-165 / CODEX-001). This MUST be tested before the
  #    aggregate branches: Playwright folds an all-interrupted test into the
  #    skipped tally and reports no top-level error, so an interrupted run is
  #    otherwise indistinguishable from a clean skip. An interrupted run did not
  #    resolve the tests it selected, so any outcome inferred from it is a guess.
  if [ "${INTERRUPTED}" -gt 0 ]; then
    STATUS="error"
    SUMMARY="Playwright run was interrupted (exit ${EXIT_CODE}); ${INTERRUPTED} test result(s) did not resolve, so no test outcome was recorded"
    return
  fi

  # Does Playwright itself report that no tests were found? (its own phrasing).
  # CLAUDE-003: ERE alternation, not the GNU-only BRE \| -- BSD/macOS grep
  # treats \| as a literal and the clause would never fire there.
  NO_TESTS=0
  if { cat "${PW_JSON}"; printf '%s\n' "${OUTPUT}"; } | grep -qiE 'no tests found|found no tests|did not match any tests'; then
    NO_TESTS=1
  fi

  # 6. Zero discovery: nothing ran, and either there were no errors or the error
  #    is Playwright's own no-tests error. Distinct from a runner failure.
  if [ "${TOTAL}" -eq 0 ] && { [ "${ERRORS_PRESENT}" -eq 0 ] || [ "${NO_TESTS}" -eq 1 ]; }; then
    STATUS="error"
    SUMMARY="Playwright discovered no tests (exit ${EXIT_CODE}); nothing was executed"
    return
  fi

  # 7. A readable document reporting a runner or configuration failure. Name
  #    what the document actually reported -- a browser that would not launch and
  #    a run cut short by a global timeout are the same status but very different
  #    problems, and an operator should not have to re-run to tell them apart.
  if [ "${ERRORS_PRESENT}" -eq 1 ]; then
    STATUS="error"
    if [ -n "${ERROR_MSG}" ]; then
      SUMMARY="Playwright reported a runner or configuration error (exit ${EXIT_CODE}): ${ERROR_MSG}"
    else
      SUMMARY="Playwright reported a runner or configuration error (exit ${EXIT_CODE}); the run did not produce a test outcome"
    fi
    return
  fi

  # 8. Zero discovery with an empty errors array not already handled (defensive).
  if [ "${TOTAL}" -eq 0 ]; then
    STATUS="error"
    SUMMARY="Playwright discovered no tests (exit ${EXIT_CODE}); nothing was executed"
    return
  fi

  # 9. Failure wins over everything (assertion failures and timeouts both land
  #    in unexpected).
  if [ "${UNEXPECTED}" -gt 0 ]; then
    STATUS="complete"
    RESULT="fail"
    if [ "${SKIPPED}" -gt 0 ]; then
      SUMMARY="Playwright: ${EXPECTED} passed, ${UNEXPECTED} failed, ${SKIPPED} skipped"
    else
      SUMMARY="Playwright: ${EXPECTED} passed, ${UNEXPECTED} failed"
    fi
    return
  fi

  # 10. ENH-126: any skip without a failure demotes the aggregate to skip. This
  #     covers the all-skipped skeleton, an all-runtime-skip run, and mixed
  #     pass+skip. flaky-without-failure counts toward the passed tally here.
  if [ "${SKIPPED}" -gt 0 ]; then
    STATUS="complete"
    RESULT="skip"
    PASSED=$((EXPECTED + FLAKY))
    if [ "${PASSED}" -eq 0 ]; then
      SUMMARY="Playwright: all ${SKIPPED} skipped"
    else
      SUMMARY="Playwright: ${PASSED} passed, ${SKIPPED} skipped"
    fi
    return
  fi

  # 11. Genuine pass (expected-failure that failed as expected also lands here;
  #     an unexpectedly passing expected-failure counts in unexpected -> branch 9).
  STATUS="complete"
  RESULT="pass"
  if [ "${FLAKY}" -gt 0 ]; then
    SUMMARY="Playwright: ${EXPECTED} passed, ${FLAKY} flaky"
  else
    SUMMARY="Playwright: ${EXPECTED} passed"
  fi
}

classify

# --- Write handoff contract ---
# ENH-130: status carries adapter state, result carries the test outcome. Omit
# the result: key entirely on error (no outcome to report), mirroring bats-runner.
COMPLETED=$(date -u +%Y-%m-%dT%H:%M:%SZ)
LOG_BODY=$(echo "${OUTPUT}" | sed 's/^/  /')
SUMMARY_YAML=$(yaml_sq "${SUMMARY}")

# REV-165 (CODEX-006): classification ran under set +e; the previous runner
# never restored strict mode, so a FAILED contract write -- a full disk is the
# obvious trigger -- left the pre-created non-terminal handoff in place while the
# script still reached exit 0. A readable non-terminal contract falls through
# to exit-code handling (BUG-191), and exit 0 there records a PASS. Restore
# strict mode AND check the write explicitly, so a masked write can never become
# a false green.
set -e

write_contract() {
  if [ -n "${RESULT}" ]; then
    cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: '${SUMMARY_YAML}'
log: |
${LOG_BODY}
completed: ${COMPLETED}
EOF
  else
    cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: playwright-runner
mode: sync
status: ${STATUS}
summary: '${SUMMARY_YAML}'
log: |
${LOG_BODY}
completed: ${COMPLETED}
EOF
  fi
}

if ! write_contract; then
  echo "playwright-runner: failed to write the result contract at ${GTMS_RESULT_FILE}" >&2
  exit 1
fi
# Read back the one line that makes the contract terminal. A write that reported
# success but landed short still exits non-zero rather than falling through.
if ! grep -q "^status: ${STATUS}$" "${GTMS_RESULT_FILE}"; then
  echo "playwright-runner: result contract at ${GTMS_RESULT_FILE} is incomplete after writing" >&2
  exit 1
fi

echo "${OUTPUT}"

# ENH-130: a clean adapter run with a failing/skipped test outcome is exit 0;
# only an adapter-level error exits non-zero. The invoker routes the task bucket
# from the contract status regardless, but keep the process exit honest.
if [ "${STATUS}" = "error" ]; then
  exit 1
fi
exit 0
`

// playwrightRunnerScriptPriorVersions lists known, byte-exact shipped contents
// of gtms/adapters/playwright-runner.sh that predate the current version. The
// gtms init --force upgrade path treats an on-disk runner that matches any entry
// here as a pristine GTMS-shipped copy safe to overwrite in place; anything else
// that differs from the current content is treated as user-modified and gets a
// companion file rather than being clobbered (BUG-189, tc-65df1eb5).
//
// BUG-196: playwrightRunnerScriptV2 is the post-BUG-189, pre-BUG-196 body; it is
// added here so a pristine copy carrying the fragile bare `log: |` block is
// refreshed in place to the corrected `log: |2` body (tc-9c62955d).
var playwrightRunnerScriptPriorVersions = []string{playwrightRunnerScriptV1, playwrightRunnerScriptV2}

// batsRunnerScriptPriorVersions lists known, byte-exact shipped contents of
// gtms/adapters/bats-runner.sh that predate the current version. BUG-196 made
// the bats runner upgradeable through gtms init --force: a project carrying the
// pre-BUG-196 body (shipped v0.3.0 through v0.3.2, with the fragile bare
// `log: |` block) is refreshed in place to the corrected `log: |2` body
// (tc-e6f5f22e). The v0.2.0 `#!/bin/bash` body is deliberately NOT listed here:
// it is treated as user-modified and kept with a `.gtms-new` companion
// (tc-55884862).
var batsRunnerScriptPriorVersions = []string{batsRunnerScriptPreBUG196}

// batsAutomateTemplatePriorVersions lists known, byte-exact shipped contents of
// gtms/automation/templates/bats.template.bats that predate the current version.
// BUG-202 made the bats automate skeleton self-contained; a project carrying the
// v0.3.0-v0.4.0 body (which loads test/test_helper/common-setup.bash and calls
// _common_setup) is refreshed in place to the current helper-free body by
// gtms init --force --preset bats. Upgrading the binary alone does not fix such a
// project, because its own copy of this template overrides the built-in skeleton.
var batsAutomateTemplatePriorVersions = []string{batsAutomateTemplateV040}

// tasksReadmeContent is the warning file placed at gtms/tasks/.README.md.
// ENH-135: Signals that the tasks directory is GTMS-managed state.
const tasksReadmeContent = `GTMS-managed state -- do not edit by hand. See PROCESS.md for the task lifecycle.
`

// vscodeGtmsSnippets is the VSCode snippet library for manual result authoring.
// ENH-135: Reverses BUG-027 Finding 1 -- snippets are appropriate now that
// manual result files are hand-edited YAML (CON-020), not skeleton-generated.
// BUG-077: result snippets are value-first (template owns the `result:` key);
// step snippets carry two-space indentation; `defect:` is a YAML list.
//
// Frontmatter result snippets: gtms-pass, gtms-fail, gtms-skip
// Body step-result snippets: gtms-step-pass, gtms-step-fail, gtms-step-skip
const vscodeGtmsSnippets = `{
  // GTMS manual result snippets -- expand in --manual.result.yaml files
  // under gtms/manual/records/.
  // BUG-027 originally removed snippets for skeleton TC files.
  // CON-020 reverses this: manual result files are hand-edited YAML,
  // so snippet support is appropriate for the result-file authoring flow.
  // BUG-077: result snippets are value-first; step snippets two-space indented.

  "gtms-pass": {
    "prefix": "gtms-pass",
    "scope": "yaml",
    "description": "Record a PASS result -- expand after 'result: '",
    "body": [
      "pass",
      "executed_by: ${1:tester}",
      "executed_at: $CURRENT_YEAR-$CURRENT_MONTH-${CURRENT_DATE}T$CURRENT_HOUR:$CURRENT_MINUTE:$CURRENT_SECOND"
    ]
  },
  "gtms-fail": {
    "prefix": "gtms-fail",
    "scope": "yaml",
    "description": "Record a FAIL result -- expand after 'result: '",
    "body": [
      "fail",
      "executed_by: ${1:tester}",
      "executed_at: $CURRENT_YEAR-$CURRENT_MONTH-${CURRENT_DATE}T$CURRENT_HOUR:$CURRENT_MINUTE:$CURRENT_SECOND",
      "defect:",
      "  - ${2:JIRA-XXX}"
    ]
  },
  "gtms-skip": {
    "prefix": "gtms-skip",
    "scope": "yaml",
    "description": "Record a SKIP result -- expand after 'result: '",
    "body": [
      "skip",
      "executed_by: ${1:tester}",
      "executed_at: $CURRENT_YEAR-$CURRENT_MONTH-${CURRENT_DATE}T$CURRENT_HOUR:$CURRENT_MINUTE:$CURRENT_SECOND",
      "skip_reason: ${2:reason}"
    ]
  },
  "gtms-step-pass": {
    "prefix": "gtms-step-pass",
    "scope": "yaml",
    "description": "Add a passing step under the steps: section -- expand on a blank line below steps:",
    "body": [
      "  - step: ${1:step-id}",
      "    name: ${2:Step description}",
      "    status: pass",
      "    notes: ${3:Observed expected behaviour}"
    ]
  },
  "gtms-step-fail": {
    "prefix": "gtms-step-fail",
    "scope": "yaml",
    "description": "Add a failing step under the steps: section -- expand on a blank line below steps:",
    "body": [
      "  - step: ${1:step-id}",
      "    name: ${2:Step description}",
      "    status: fail",
      "    notes: ${3:What went wrong}",
      "    defect:",
      "      - ${4:JIRA-XXX}"
    ]
  },
  "gtms-step-skip": {
    "prefix": "gtms-step-skip",
    "scope": "yaml",
    "description": "Add a skipped step under the steps: section -- expand on a blank line below steps:",
    "body": [
      "  - step: ${1:step-id}",
      "    name: ${2:Step description}",
      "    status: skip",
      "    notes: ${3:Why this step was skipped}"
    ]
  }
}
`
