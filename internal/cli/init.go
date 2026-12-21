package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/git"
	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/scaffold"
)

// newInitCmd builds the 'gtms init' command.
func newInitCmd() *cobra.Command {
	var nameFlag string
	var repoFlag string
	var presetFlag string
	var presetsFlag bool
	var forceFlag bool
	var guidanceOffFlag bool
	var guidanceOnFlag bool
	var demoFlag bool

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialise a GTMS project in the current directory",
		Long: `Initialise a GTMS project by creating the required directory structure,
generating a gtms.config file, updating .gitignore, and setting up adapter
support for the chosen workflow preset.

Each preset is a workflow bundle that configures command routes, adapter names,
framework labels, and installed support assets.

Available presets:
  manual       Manual testing with result templates and schema validation
  bats         BATS shell testing with local runner and TAP classification
  playwright   Playwright browser testing with local TC-specific spec execution

Plain 'gtms init' in a repository with no GTMS project scaffolds the 'manual'
default preset (the beginner-friendly path). In an already-initialised project
it changes nothing and names the project's preset (recorded in gtms.config, or
detected from its shape) plus the refresh command. Use '--presets' to list
presets without scaffolding in either case.

GTMS records the preset it created a project with in gtms.config as
project.preset, so a refresh needs no remembering. A project created before this
was added has its preset detected from its shape on refresh and recorded then.

Examples:
  gtms init                          -- scaffold with the manual default preset (no existing gtms.config)
  gtms init --presets                -- list available presets without scaffolding
  gtms init --preset manual          -- manual-only testing workflow
  gtms init --preset bats            -- BATS shell testing with local runner
  gtms init --preset playwright      -- Playwright browser testing
  gtms init --name "My Project"      -- specify project name (default: directory name)
  gtms init --force                  -- refresh the current project with its recorded or detected preset
  gtms init --force --preset bats    -- refresh a bats project, including a pristine bats-runner.sh shipped by v0.3.0 to
                                        v0.4.1 and the TAP classifier bats-tap.sh shipped by v0.3.0 to v0.4.1; the
                                        v0.2.0 runner and classifier are not recognised, so a v0.2.0 project keeps both
                                        and gets the corrected files beside them (as .gtms-new) to apply by hand; and the
                                        BATS template gtms/automation/templates/bats.template.bats; a --preset that
                                        differs from the project's known preset is refused
  gtms init --force --preset playwright -- refresh a playwright project, including a pristine older playwright-runner.sh
  gtms init --force --demo           -- refresh a demo project, including the three demo scripts under _demo/adapters/
  gtms init --demo                   -- seed demo data for learning the pipeline
  gtms init --guidance-off           -- disable post-command guidance messages
  gtms init --guidance-on            -- re-enable post-command guidance messages

Refreshing an existing project ('gtms init --force', with or without --preset,
or '--force --demo'; GTMS uses the project's recorded or detected preset, so you
need not name it):
  - Your gtms.config is kept and merged: only keys that are genuinely new are
    added, and every other byte (your adapters, changed defaults, comments,
    unknown keys, line endings) is left exactly as you wrote it. A key GTMS
    shipped before and you removed is treated as deleted on purpose and is not
    added back.
  - A backup is written only when the merge changes gtms.config: the previous
    file is saved to gtms.config.bak (then gtms.config.bak.2, ...), no earlier
    backup is overwritten, and init names the backup it wrote. A refresh that
    changes nothing writes no backup. A gtms.config that cannot be read or fails
    validation, or that is a symlink or other non-regular file, is refused before
    anything changes; rename it if you want a fresh config.
  - Upgradeable scaffold files: both test case templates, both result
    templates, the six create, prime and execute scripts (manual and agent),
    the authoring guide, the result schema, the gtms-tests-create,
    gtms-tests-prime, gtms-tests-execute and gtms-compare skills and the
    skills README (every preset and --demo);
    the runner and the TAP
    classifier gtms/adapters/lib/bats-tap.sh (bats), the runner (playwright);
    the BATS template (bats only); the three demo scripts
    _demo/adapters/create-demo.sh, automate-demo-sh.sh and
    automate-demo-cmd.sh (--demo).
  - A pristine older shipped copy is upgraded in place. A current copy is
    left unchanged (the --preset route lists it under 'Skipped (already
    exist):'). An edited or unrecognised copy is left untouched, and the
    shipped version is written beside it as <file>.gtms-new (or the next free
    <file>.gtms-new.N). Line endings (CRLF or LF) do not affect the comparison.
  - The bats runner depends on the TAP classifier, so the classifier is
    refreshed first and the runner is upgraded or installed only when the
    classifier is then current. When it is not (you kept an edited
    classifier, for example), an older or missing runner is left as it is
    and the shipped runner is written as a .gtms-new companion to apply
    after the classifier's; a runner that is already current is left
    unchanged, with no companion.
  - Missing scaffold files, such as a new starter skill, are added. Other
    existing files are left as they are.
  - A renamed GTMS folder is refreshed in place.
Bare 'gtms init --force' in an existing project refreshes it with the recorded
or detected preset (the same as naming that preset with --preset).

Preset switching is not supported in-place: a '--preset' that differs from the
project's known preset is refused before any change. To choose a different
preset for an existing project, remove gtms.config and generated scaffold
assets, then re-run init.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("could not determine working directory: %w", err)
			}

			// Validate: git repo required, and git must be runnable (ENH-189)
			if err := requireGitRepo(ctx, cwd, notARepoHintInit); err != nil {
				return err
			}

			// Validate: mutual exclusion of guidance flags
			if guidanceOffFlag && guidanceOnFlag {
				output.Errorf("Cannot use --guidance-off and --guidance-on together.",
					"Use one or the other.")
				return output.AsDisplayed(fmt.Errorf("--guidance-off and --guidance-on are mutually exclusive"))
			}

			// Validate: --demo and --preset are mutually exclusive
			if demoFlag && presetFlag != "" {
				output.Errorf("Cannot use --demo with --preset.",
					"Demo provides its own adapters.")
				return output.AsDisplayed(fmt.Errorf("--demo and --preset are mutually exclusive"))
			}

			// Handle guidance toggle on existing config (before the "already exists" guard)
			// Only return early if --demo is NOT also set; when --demo is set,
			// guidance-off is handled inside the demo flow instead.
			//
			// The guidance flags are config toggles on an existing project, not
			// project-creation flags. They work from any subdirectory -- if cwd
			// has no gtms.config, walk ancestors to find the project root.
			configPath := filepath.Join(cwd, "gtms.config")

			// ENH-237: preset resolution carried from the bare-`--force` branch into
			// the normal scaffold path below, so resolution happens exactly once.
			presetResolved := false
			presetWriteBack := false
			presetSource := scaffold.PresetSourcePassed
			presetSourceDetail := ""
			presetConflictNote := ""

			if (guidanceOffFlag || guidanceOnFlag) && !demoFlag {
				if presetFlag != "" {
					// guidance flags with --preset: proceed to scaffolding, apply guidance after
				} else {
					targetConfig := ""
					if _, err := os.Stat(configPath); err == nil {
						targetConfig = configPath
					} else if ancestorRoot, err := config.FindProjectRoot(cwd); err == nil {
						targetConfig = filepath.Join(ancestorRoot, "gtms.config")
					}
					if targetConfig != "" {
						// ENH-238 OD13/AC32: flip only the guidance value as a
						// byte-preserving merge (comments, key order and unknown keys
						// kept), refusing a broken config with the rename hint, and
						// writing no backup.
						if err := scaffold.ApplyGuidanceToggle(targetConfig, !guidanceOffFlag); err != nil {
							output.Errorf(err.Error(), "")
							return output.AsDisplayed(err)
						}
						// Include the path in the success message when the
						// updated config is not in cwd, so users know which
						// project was modified.
						pathHint := ""
						targetDir := filepath.Dir(targetConfig)
						if !strings.EqualFold(filepath.Clean(targetDir), filepath.Clean(cwd)) {
							pathHint = fmt.Sprintf(" for %s", targetDir)
						}
						if guidanceOffFlag {
							fmt.Fprintf(os.Stderr, "%s Guidance messages disabled%s.\n", output.IconComplete, pathHint)
						} else {
							fmt.Fprintf(os.Stderr, "%s Guidance messages enabled%s.\n", output.IconComplete, pathHint)
						}
						return nil
					}
					// No config anywhere -- guidance flags require an existing project.
					output.Errorf(
						"--guidance-off/--guidance-on requires an existing GTMS project, but none was found in this directory or any ancestor.",
						"Run 'gtms init --preset <name>' first to scaffold a project, or cd into an existing project.",
					)
					return output.AsDisplayed(fmt.Errorf("guidance flag requires an existing GTMS project"))
				}
			}

			// S4: detect flat v0.1.0 layout -- structural migration guard.
			// This fires regardless of --force, --demo, --preset, or plain init
			// because flat + nested coexistence is always a broken state.
			if flatDirs := detectFlatLayout(cwd); len(flatDirs) > 0 {
				msg, hint := flatLayoutErrorMessage(flatDirs, runtime.GOOS)
				output.Errorf(msg, hint)
				return output.AsDisplayed(fmt.Errorf("flat v0.1.0 layout detected"))
			}

			// BUG-111 (post-merge revision): preset visibility lives in two
			// places now:
			//   - `gtms init --presets`                        -> list and exit, never scaffold.
			//   - plain `gtms init` / `--force` in existing project -> list + re-init recipe hint, no mutation.
			// Plain `gtms init` / `--force` in an empty repo falls THROUGH this
			// branch and scaffolds the manual default preset below (the
			// beginner-friendly path -- AC #5 / #26 / #27 post-merge revision).
			//
			// Guards: --demo, --preset, and guidance-only invocations have
			// already returned above; this block fires only for plain init,
			// --force-only, and --presets.
			if presetsFlag || (presetFlag == "" && !demoFlag && !guidanceOffFlag && !guidanceOnFlag) {
				// Check whether gtms.config exists in THIS directory. The
				// ancestor case (no cwd config, but a parent has one) must
				// fall through to the nested-project guard below; reporting
				// "already initialized" from a nested dir would mask the
				// "scaffolding inside another project" footgun.
				existingProject := false
				if _, err := os.Stat(configPath); err == nil {
					existingProject = true
				}

				// --presets always lists and exits without mutation, whether
				// the cwd is the project root or empty.
				if presetsFlag {
					printPresetList(os.Stderr)
					return nil
				}

				if existingProject {
					// ENH-237 OD5: resolve the project's preset (recorded or detected).
					res, rErr := scaffold.ResolvePresetForInit(cwd, "")
					if !forceFlag {
						// Plain `gtms init` never refuses an existing project (OD5,
						// CLAUDE-001): a resolution error (broken, invalid or non-regular
						// gtms.config, or an unresolvable parent) is reported
						// informationally; the command changes nothing and exits 0.
						printPlainInitPresetMessage(cwd, res, rErr)
						return nil
					}
					// Bare `gtms init --force` refreshes with the recorded or detected
					// preset, exactly as `--force --preset <that>` would (OD5). A read
					// failure, or a detection that cannot decide, is refused (OD4/OD6).
					if rErr != nil {
						output.Errorf(rErr.Error(), "")
						return output.AsDisplayed(rErr)
					}
					if refErr := res.RefusalError(false); refErr != nil {
						output.Errorf(refErr.Error(), "")
						return output.AsDisplayed(refErr)
					}
					presetFlag = res.Preset
					presetResolved = true
					presetWriteBack = res.WriteBack
					presetSource = res.Source
					presetSourceDetail = res.SourceDetail
					presetConflictNote = res.ConflictNote
					// Fall through to the normal scaffold path below.
				} else {
					// Plain init / --force in an empty repo: scaffold the manual
					// default preset (the nested-project guard below still fires for
					// the ancestor case before any scaffolding happens).
					presetFlag = scaffold.PresetManual
				}
			}

			// ENH-238 flag inputs shared by the merge routes.
			var guidanceSet *bool
			if guidanceOffFlag || guidanceOnFlag {
				v := !guidanceOffFlag
				guidanceSet = &v
			}
			var nameOverride *string
			if nameFlag != "" {
				nameOverride = &nameFlag
			}
			var repoOverride *string
			if repoFlag != "" {
				repoOverride = &repoFlag
			}

			// Handle --demo flag (before the "already exists" guard)
			if demoFlag {
				configExists := false
				if _, err := os.Stat(configPath); err == nil {
					configExists = true
				}

				if configExists && !forceFlag {
					// Config exists -- check idempotency, then merge demo data. ENH-238
					// decision 31: refuse a broken config with the rename hint before the
					// guidance refresh (already-seeded) or the demo merge (never-seeded).
					cfg, err := config.LoadFromFile(configPath)
					if err != nil {
						err = scaffold.ConfigRefusalError(err)
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}
					if cfg.DemoSeeded {
						// BUG-213 Owner Decision 1: validate the active parent and refresh
						// guidance through the containment-aware path. A linked active
						// parent exits non-zero before any mutation; a withheld guidance
						// update (an unsafe guidance file) warns and is NOT reported as
						// refreshed.
						modified, warn, uErr := scaffold.UpdateDemoGuidance(cwd)
						if uErr != nil {
							output.Errorf(uErr.Error(), "")
							return output.AsDisplayed(uErr)
						}
						if warn != "" {
							fmt.Fprintf(os.Stderr, "%s %s\n", output.IconWarning, warn)
						}
						msg := "Demo data already seeded."
						if modified {
							msg += " Guidance refreshed."
						}
						fmt.Fprintf(os.Stderr, "%s\nTo re-seed files, delete _demo/ and set demo_seeded: false in gtms.config.\n", msg)
						return nil
					}
					// Never-seeded existing project: merge only the demo entries +
					// demo_seeded (and a guidance flag) via the single DemoSeed write
					// (OD10/OD12). Preset keys are not refreshed on this route.
					demoResult, err := scaffold.DemoSeed(cwd, scaffold.DemoOptions{
						Force:       false,
						GuidanceSet: guidanceSet,
						// No Init runs on this route, so DemoSeed's backup path must
						// emit the unsafe-.gitignore warning itself (AC26/OD12).
						GeneralGitignoreRan: false,
					})
					if err != nil {
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}
					// Existing-config demo-merge: no fresh inference happened here, so
					// no project completion banner is printed (unchanged pre-ENH-190).
					// No Init ran, so there are no Init notes/warnings to surface.
					formatDemoOutput(cwd, "", "", false, "", "", "", nil, demoResult, !guidanceOffFlag)
					return nil
				}

				if !configExists || forceFlag {
					// No config (fresh) or --force -- scaffold with the manual preset, then
					// let DemoSeed perform the single config write (OD11: at most one
					// backup for the whole run, so Init defers all config work).
					name := nameFlag
					if name == "" {
						name = filepath.Base(cwd)
					}
					repo := repoFlag
					if repo == "" {
						repo = git.InferRepo(ctx, cwd, config.NoOriginRepo)
					}

					// Warn if not at git root
					gitRoot, grErr := git.ProjectRoot(ctx, cwd)
					if grErr == nil {
						cwdClean := filepath.Clean(cwd)
						rootClean := filepath.Clean(gitRoot)
						if !strings.EqualFold(cwdClean, rootClean) {
							fmt.Fprintf(os.Stderr, "%s You are not at the git repository root. GTMS will be initialised here, not at %s.\n",
								output.IconWarning, rootClean)
						}
					}

					// ENH-237 OD9: on --force --demo over an EXISTING project (R4), refresh
					// with the project's OWN preset (recorded or detected), not manual --
					// scaffold folders, runner assets, the config merge and the notes all
					// use it. --demo cannot take --preset, so resolution runs with no flag;
					// a project detection cannot decide is refused before any change, with
					// the two-command recovery (OD4). A fresh --demo (no config) keeps the
					// manual preset and records project.preset: manual (R2).
					demoPreset := scaffold.PresetManual
					demoWriteBack := false
					demoPresetSource := scaffold.PresetSourcePassed
					demoPresetSourceDetail := ""
					if configExists {
						res, rErr := scaffold.ResolvePresetForInit(cwd, "")
						if rErr != nil {
							output.Errorf(rErr.Error(), "")
							return output.AsDisplayed(rErr)
						}
						if refErr := res.RefusalError(true); refErr != nil {
							output.Errorf(refErr.Error(), "")
							return output.AsDisplayed(refErr)
						}
						demoPreset = res.Preset
						demoWriteBack = res.WriteBack
						// CODEX-002: carry the full resolution into the demo output so R4
						// renders the Preset line and the OD12 source line (detected/recorded,
						// or proposed on the companion route).
						demoPresetSource = res.Source
						demoPresetSourceDetail = res.SourceDetail
					}

					// BUG-227 Decision 2 (defect fix): on --force --demo over an EXISTING
					// config, Init below scaffolds folders, .gitignore and assets before
					// DemoSeed runs the config merge. Plan the merge first, so an unmergeable
					// shape refuses BEFORE Init writes anything -- the whole run then changes
					// nothing on disk. A fresh project (no config) cannot refuse, so this is
					// only needed when a config already exists.
					if configExists {
						if err := scaffold.PreflightDemoMerge(cwd, scaffold.DemoOptions{
							Force:           forceFlag,
							Name:            name,
							Repo:            repo,
							NameOverride:    nameOverride,
							RepoOverride:    repoOverride,
							GuidanceSet:     guidanceSet,
							Preset:          demoPreset,
							WriteBackPreset: demoWriteBack,
						}); err != nil {
							output.Errorf(err.Error(), "")
							return output.AsDisplayed(err)
						}
					}

					initOpts := scaffold.Options{
						ProjectRoot: cwd,
						Name:        name,
						Repo:        repo,
						// ENH-237 OD9: the demo refresh scaffolds the project's own preset
						// (recorded or detected); a fresh demo uses manual. Runner assets
						// for a bats/playwright project are restored by this Init; demo also
						// brings its own _demo/adapters/ scripts.
						Preset:      demoPreset,
						Force:       forceFlag,
						DeferConfig: true, // DemoSeed writes the single config
					}
					initResult, err := scaffold.Init(initOpts)
					if err != nil {
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}

					demoResult, err := scaffold.DemoSeed(cwd, scaffold.DemoOptions{
						Force:           forceFlag,
						Name:            name,
						Repo:            repo,
						NameOverride:    nameOverride,
						RepoOverride:    repoOverride,
						GuidanceSet:     guidanceSet,
						Preset:          demoPreset,
						WriteBackPreset: demoWriteBack,
						// Init ran just above (fresh / --force --demo), so it already
						// emitted the one unsafe-.gitignore warning; DemoSeed stays silent.
						GeneralGitignoreRan: true,
					})
					if err != nil {
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}
					// Fresh init+demo: show the same completion banner and no-origin
					// guidance as normal init, reflecting the just-inferred repo value.
					// An existing --force --demo shows no fresh banner. Init's scaffold
					// upgrade notes and .gitignore / containment warnings are surfaced
					// via initResult (the config backup lives on demoResult now).
					showProject := !configExists
					formatDemoOutput(cwd, name, repo, showProject, demoPreset, demoPresetSource, demoPresetSourceDetail, initResult, demoResult, !guidanceOffFlag)
					return nil
				}
			}

			// (S4 detection hoisted above --demo/--force branches)

			// Validate: no existing config unless --force
			if _, err := os.Stat(configPath); err == nil && !forceFlag {
				output.Errorf("gtms.config already exists in this directory.",
					"Use --force to merge new keys into the existing config (your file is kept), or edit it directly.")
				return output.AsDisplayed(fmt.Errorf("gtms.config already exists"))
			}

			// Validate: no ancestor GTMS project unless --force
			if ancestorRoot, err := config.FindProjectRoot(cwd); err == nil && !forceFlag {
				cwdAbs := filepath.Clean(cwd)
				ancestorClean := filepath.Clean(ancestorRoot)
				if !strings.EqualFold(cwdAbs, ancestorClean) {
					output.Errorf(
						fmt.Sprintf("A GTMS project already exists at %s.", ancestorClean),
						"Use --force to create a nested project, or run 'gtms init' from the project root.",
					)
					return output.AsDisplayed(fmt.Errorf("ancestor GTMS project exists at %s", ancestorClean))
				}
			}

			// Validate: warn if not at git root
			gitRoot, err := git.ProjectRoot(ctx, cwd)
			if err == nil {
				// Normalise paths for comparison
				cwdClean := filepath.Clean(cwd)
				rootClean := filepath.Clean(gitRoot)
				if !strings.EqualFold(cwdClean, rootClean) {
					fmt.Fprintf(os.Stderr, "%s You are not at the git repository root. GTMS will be initialised here, not at %s.\n",
						output.IconWarning, rootClean)
				}
			}

			// Validate preset
			if !scaffold.IsValidPreset(presetFlag) {
				output.Errorf(
					fmt.Sprintf("Unknown preset '%s'.", presetFlag),
					fmt.Sprintf("Valid presets: %s", strings.Join(scaffold.ValidPresets(), ", ")),
				)
				return output.AsDisplayed(fmt.Errorf("unknown preset '%s'", presetFlag))
			}

			// ENH-237: on `gtms init --force --preset <p>` over an EXISTING config (R3),
			// resolve the project's preset before any change so a mismatched --preset
			// (OD6) or an invalid recorded value (OD1) is refused up front, and a project
			// without the field records the resolved preset (OD2). The bare-`--force`
			// branch already resolved (presetResolved); a fresh route (no config) does not
			// resolve -- it records the field through the whole-config write.
			if !presetResolved {
				if _, statErr := os.Stat(configPath); statErr == nil && forceFlag {
					res, rErr := scaffold.ResolvePresetForInit(cwd, presetFlag)
					if rErr != nil {
						output.Errorf(rErr.Error(), "")
						return output.AsDisplayed(rErr)
					}
					if refErr := res.RefusalError(false); refErr != nil {
						output.Errorf(refErr.Error(), "")
						return output.AsDisplayed(refErr)
					}
					presetFlag = res.Preset
					presetWriteBack = res.WriteBack
					presetSource = res.Source
					presetSourceDetail = res.SourceDetail
					presetConflictNote = res.ConflictNote
				}
			}

			// Infer defaults
			name := nameFlag
			if name == "" {
				name = filepath.Base(cwd)
			}

			repo := repoFlag
			if repo == "" {
				repo = git.InferRepo(ctx, cwd, config.NoOriginRepo)
			}

			// Run scaffolding. ENH-238: the guidance flag and any --name/--repo
			// override are folded into Init's single config write (OD8/OD13); an
			// existing config under --force is merged, not rewritten.
			opts := scaffold.Options{
				ProjectRoot:     cwd,
				Name:            name,
				Repo:            repo,
				Preset:          presetFlag,
				Force:           forceFlag,
				NameOverride:    nameOverride,
				RepoOverride:    repoOverride,
				GuidanceSet:     guidanceSet,
				WriteBackPreset: presetWriteBack,
				PresetSource:    presetSource,
			}

			result, err := scaffold.Init(opts)
			if err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}

			// ENH-237 OD4: when --preset settled a detection conflict, print it as a note.
			if presetConflictNote != "" {
				fmt.Fprintf(os.Stderr, "  Note: %s\n", presetConflictNote)
			}

			// Determine guidance state for this output
			isGuidanceEnabled := !guidanceOffFlag

			// Print success output
			formatInitOutput(cwd, name, repo, presetFlag, presetSource, presetSourceDetail, result, isGuidanceEnabled)

			return nil
		},
	}

	cmd.Flags().StringVar(&nameFlag, "name", "", "Project name (default: directory name)")
	cmd.Flags().StringVar(&repoFlag, "repo", "", "Repository path, e.g. org/repo (default: inferred from the origin remote; stores no-origin-remote when origin is unavailable)")
	cmd.Flags().StringVar(&presetFlag, "preset", "", "Workflow preset: manual, bats, playwright")
	cmd.Flags().BoolVar(&presetsFlag, "presets", false, "List available presets and exit")
	cmd.Flags().BoolVar(&forceFlag, "force", false, "Merge new keys into an existing gtms.config (your file is kept; a backup is written only when the merge changes it, as gtms.config.bak, .bak.2, ...) or allow nested project creation; in an existing project also upgrade pristine recognised older shipped scaffold files, per route: every route refreshes the common files, which include the six create, prime and execute scripts; --preset bats adds bats-runner.sh and the TAP classifier bats-tap.sh (both recognised for v0.3.0 to v0.4.1; the v0.2.0 runner and classifier are not recognised, so a v0.2.0 project keeps both and the corrected files are written beside them to apply by hand) and the BATS template; --preset playwright adds playwright-runner.sh; --demo adds the three demo scripts under _demo/adapters/ (create-demo.sh, automate-demo-sh.sh, automate-demo-cmd.sh) and no BATS or Playwright files (a current file is skipped; an edited or unrecognised one is kept, the shipped version written beside it as .gtms-new)")
	cmd.Flags().BoolVar(&guidanceOffFlag, "guidance-off", false, "Disable post-command guidance messages (updates gtms.config)")
	cmd.Flags().BoolVar(&guidanceOnFlag, "guidance-on", false, "Re-enable post-command guidance messages (updates gtms.config)")
	cmd.Flags().BoolVar(&demoFlag, "demo", false, "Seed demo data for learning the GTMS pipeline (not combinable with --preset)")

	return cmd
}

// printPresetList writes the preset listing to the given writer.
func printPresetList(w *os.File) {
	fmt.Fprintf(w, "Available presets:\n\n")
	for _, name := range scaffold.ValidPresets() {
		desc := scaffold.PresetDescriptions[name]
		fmt.Fprintf(w, "  %-12s %s\n", name, desc)
	}
	fmt.Fprintf(w, "\nUsage:\n")
	fmt.Fprintf(w, "  gtms init --preset <name>     Scaffold a GTMS project with the named preset\n")
}

// presetSourceLine returns the ENH-237 OD12 indented line that follows the exact
// `Preset:` line, or "" for a fresh passed preset (no line). A detected preset that was
// merged in place says it is now recorded; one that could only go to the companion says
// it is proposed there and must NOT say "recorded" (AC16).
func presetSourceLine(presetSource, detail, companion string) string {
	// A preset settled by an explicit --preset (a conflict or undetectable project) was
	// passed, not detected, so OD12 says the line must not claim "detected".
	passed := detail == "set by --preset"
	parenthetical := ""
	if detail != "" {
		parenthetical = " (" + detail + ")"
	}
	switch presetSource {
	case scaffold.PresetSourceDetected:
		if companion != "" {
			if passed {
				return fmt.Sprintf("project.preset is proposed in %s.", companion)
			}
			return fmt.Sprintf("Detected from gtms.config%s; project.preset is proposed in %s.", parenthetical, companion)
		}
		if passed {
			return "Now recorded as project.preset (set by --preset)."
		}
		return fmt.Sprintf("Detected from gtms.config%s; now recorded as project.preset.", parenthetical)
	case scaffold.PresetSourceRecorded:
		return "Recorded in gtms.config."
	default:
		return ""
	}
}

// printPlainInitPresetMessage prints the plain `gtms init` message for an existing
// project (ENH-237 OD5/OD12). It never refuses: it names the preset and the refresh
// command, or says the preset cannot be told, or names an invalid field value, then
// keeps the re-init recipe and the agent-snippet CTA. Everything is written to stderr
// so stdout stays clean on this no-mutation path.
func printPlainInitPresetMessage(cwd string, res scaffold.PresetResolution, resErr error) {
	switch {
	case resErr != nil:
		// CLAUDE-001: a read/parse/validation/parent failure must not make plain init
		// exit non-zero. Report it informationally and keep going (exit 0, no mutation).
		fmt.Fprintf(os.Stderr, "This project is already initialized.\n\n")
		fmt.Fprintf(os.Stderr, "The project's preset could not be determined: %s\n", resErr.Error())
	case res.Decided():
		fmt.Fprintf(os.Stderr, "This project is already initialized (preset: %s).\n\n", res.Preset)
		fmt.Fprintf(os.Stderr, "Run 'gtms init --force' to refresh it.\n")
	default:
		// Undecided (invalid value, conflict or undetectable): reuse the OD12 refusal
		// text as an informational message, so the user gets the same recovery command.
		fmt.Fprintf(os.Stderr, "This project is already initialized.\n\n")
		if refErr := res.RefusalError(false); refErr != nil {
			fmt.Fprintf(os.Stderr, "%s\n", refErr.Error())
		}
	}
	fmt.Fprintf(os.Stderr, "\nTo choose a different preset, remove gtms.config and generated scaffold assets, then re-run 'gtms init --preset <name>'.\n")
	// ENH-183 / BUG-207: name the snippet under the active GTMS folder.
	snippetParent := "gtms"
	if pn, pErr := config.FindParentDir(cwd); pErr == nil {
		snippetParent = pn
	}
	fmt.Fprintf(os.Stderr, "\n%s Wire your AI agent in: paste %s/AGENTS-SNIPPET.md into your CLAUDE.md / AGENTS.md\n", output.IconPending, snippetParent)
}

// noOriginBannerLabel is the friendly parenthetical shown in project banners in
// place of the reserved config.NoOriginRepo sentinel (ENH-190).
const noOriginBannerLabel = "no origin remote configured"

// noOriginGuidance is the one-time actionable line printed by both init paths
// (normal and fresh --demo) when the no-origin sentinel is selected (ENH-190).
// It is init-only: it must never appear on later --verbose runs, nor when a real
// origin was inferred or an explicit --repo was supplied.
const noOriginGuidance = "Set project.repo to org/repo after configuring an origin remote."

// repoBannerLabel renders a stored repo value for a user-facing "(...)" project
// banner, translating the reserved no-origin sentinel to friendly prose so the
// raw sentinel never leaks to the user (ENH-190).
func repoBannerLabel(repo string) string {
	if config.IsNoOriginRepo(repo) {
		return noOriginBannerLabel
	}
	return repo
}

// printProjectCompletionBanner prints the "Project: {name} ({repo})" completion
// line to stdout, translating the no-origin sentinel and emitting the one-time
// init guidance only when the sentinel is in effect (ENH-190).
func printProjectCompletionBanner(name, repo string) {
	fmt.Printf("Project: %s (%s)\n", name, repoBannerLabel(repo))
	if config.IsNoOriginRepo(repo) {
		fmt.Printf("%s\n", noOriginGuidance)
	}
}

// formatInitOutput prints the success summary after initialisation.
func formatInitOutput(root, name, repo, preset, presetSource, presetSourceDetail string, result *scaffold.Result, guidanceEnabled bool) {
	// AC #26: Preset: <name> within first three output lines, exact match
	// (BUG-111 specs tc-0283b006, tc-a575fc7a, tc-dbf2bec3 all require a line
	// that exactly matches "Preset: <name>", no leading indent).
	fmt.Printf("%s GTMS initialised in %s\n", output.IconComplete, root)
	fmt.Printf("Preset: %s\n", preset)
	// ENH-237 OD12/AC20: an indented source line directly after the exact Preset:
	// line says where the preset came from when it was recorded or detected. A fresh
	// init with a passed --preset prints no such line.
	if line := presetSourceLine(presetSource, presetSourceDetail, result.ConfigCompanion); line != "" {
		fmt.Printf("    %s\n", line)
	}
	printProjectCompletionBanner(name, repo)
	fmt.Println()

	// S3 awareness: when items were restored in a pre-existing gtms/, show them first
	if len(result.FilesRestored) > 0 {
		fmt.Println("  Reconstructed:")
		for _, f := range result.FilesRestored {
			fmt.Printf("    %s\n", f)
		}
		fmt.Println()
	}

	// ENH-186: gtms/skills/, gtms/test/templates/ and gtms/AGENTS-SNIPPET.md are
	// listed here because the stderr enumeration that used to be their only
	// mention is now a count summary. They sit with the rest of the gtms/ tree
	// rather than after the .vscode entries, so the block reads in one group.
	// BUG-207: the canned banner renders the ACTIVE GTMS parent, so a renamed-folder
	// refresh reports paths under e.g. testing/ instead of a misleading gtms/.
	p := result.Parent
	if p == "" {
		p = "gtms"
	}
	// BUG-213 Owner Decision 1: the Created: banner must reflect what was
	// actually written, so a destination refused because it resolves outside the
	// project (a linked GTMS subfolder, a linked root-level folder, or a linked
	// leaf) never appears here. Each curated line is gated: a specific file line
	// prints unless that destination was refused; a directory-summary line prints
	// unless a directory under it was refused. A refused leaf does not hide a
	// directory that was created successfully. In a normal or --force run with
	// no links nothing is refused, so every line prints exactly as before.
	line := func(path, text string) {
		if !containsString(result.FilesRefused, path) {
			fmt.Printf("    %s\n", text)
		}
	}
	summary := func(dirPrefix, text string) {
		if !anyRefusedUnder(result.DirsRefused, dirPrefix) {
			fmt.Printf("    %s\n", text)
		}
	}
	fmt.Println("  Created:")
	// ENH-238 OD17: gtms.config is listed under Created: only on a fresh route;
	// an existing config that was merged is reported in the Updated block instead.
	if result.ConfigCreatedFresh {
		fmt.Println("    gtms.config")
	}
	// The active parent and its sentinel are validated contained before any
	// mutation (resolveActiveParent); if they resolved outside, init already
	// exited non-zero, so these always print on a successful run.
	fmt.Printf("    %s/ (pipeline parent directory)\n", p)
	fmt.Printf("    %s/.gtms-root (sentinel)\n", p)
	line(p+"/AGENTS-SNIPPET.md", p+"/AGENTS-SNIPPET.md")
	summary(p+"/tasks", p+"/tasks/ (5 status directories)")
	summary(p+"/test/cases", p+"/test/cases/ (with guides)")
	line(p+"/test/guides/gtms-test-case-authoring-guide.md", p+"/test/guides/gtms-test-case-authoring-guide.md")
	line(p+"/test/templates/manual-testcase.template.md", p+"/test/templates/manual-testcase.template.md")
	line(p+"/test/templates/agent-testcase.template.md", p+"/test/templates/agent-testcase.template.md")
	summary(p+"/skills", p+"/skills/ (starter agent skills)")
	summary(p+"/automation", p+"/automation/ (wiring, specs)")

	// BUG-149: Preset-conditional automate skeleton templates.
	// Driven off result.FilesCreated so manual preset (which creates nothing
	// under this prefix) prints nothing, satisfying tc-0b82d0e3 / tc-2fb023a4.
	for _, f := range result.FilesCreated {
		if strings.HasPrefix(f, p+"/automation/templates/") {
			fmt.Printf("    %s\n", f)
		}
	}

	summary(p+"/scripts", p+"/scripts/")
	summary(p+"/execution", p+"/execution/")

	// Manual scaffold entries (always created on a fresh init).
	summary(p+"/manual/records", p+"/manual/records/")
	summary(p+"/manual/templates", p+"/manual/templates/")
	line(p+"/manual/templates/manual-result.template.yaml", p+"/manual/templates/manual-result.template.yaml")
	line(p+"/manual/templates/agent-result.template.yaml", p+"/manual/templates/agent-result.template.yaml")
	summary(p+"/schemas", p+"/schemas/")
	line(p+"/schemas/manual-result.schema.json", p+"/schemas/manual-result.schema.json")
	line(p+"/tasks/.README.md", p+"/tasks/.README.md")

	// ENH-160: Common adapter scripts (both roles, renamed to *-script convention)
	line(p+"/adapters/manual-create-script.sh", p+"/adapters/manual-create-script.sh")
	line(p+"/adapters/agent-create-script.sh", p+"/adapters/agent-create-script.sh")
	line(p+"/adapters/manual-prime-script.sh", p+"/adapters/manual-prime-script.sh")
	line(p+"/adapters/agent-prime-script.sh", p+"/adapters/agent-prime-script.sh")
	line(p+"/adapters/manual-execute-script.sh", p+"/adapters/manual-execute-script.sh")
	line(p+"/adapters/agent-execute-script.sh", p+"/adapters/agent-execute-script.sh")

	// Preset-owned assets (framework runners etc.)
	commonScripts := map[string]bool{
		p + "/adapters/manual-create-script.sh":  true,
		p + "/adapters/agent-create-script.sh":   true,
		p + "/adapters/manual-prime-script.sh":   true,
		p + "/adapters/agent-prime-script.sh":    true,
		p + "/adapters/manual-execute-script.sh": true,
		p + "/adapters/agent-execute-script.sh":  true,
	}
	for _, f := range result.FilesCreated {
		if strings.HasPrefix(f, p+"/adapters/") && !commonScripts[f] {
			fmt.Printf("    %s\n", f)
		}
	}

	// VSCode entries -- print explicitly only when actually created
	for _, f := range []string{".vscode/settings.json", ".vscode/extensions.json", ".vscode/gtms.code-snippets"} {
		if containsString(result.FilesCreated, f) {
			fmt.Printf("    %s\n", f)
		}
	}

	// List companion snippet files if the companion path was taken.
	for _, f := range result.FilesCreated {
		if strings.HasPrefix(f, ".vscode/gtms-") && strings.HasSuffix(f, ".snippet") {
			fmt.Printf("    %s\n", f)
		}
	}

	// Show skipped files
	if len(result.FilesSkipped) > 0 {
		fmt.Println()
		fmt.Println("  Skipped (already exist):")
		for _, f := range result.FilesSkipped {
			fmt.Printf("    %s\n", f)
		}
	}

	// ENH-238 OD17: when an existing gtms.config was merged, report the Updated
	// block (added keys, changed values, overrides, remaps, stale notes, backup).
	printConfigMergeReport(result)

	// Show warnings (actionable; rendered with ! glyph).
	if len(result.Warnings) > 0 {
		fmt.Println()
		for _, w := range result.Warnings {
			fmt.Fprintf(os.Stderr, "%s %s\n", output.IconWarning, w)
		}
	}

	// Show informational notes (rendered with "Note:" prefix, no glyph).
	if len(result.Notes) > 0 {
		if len(result.Warnings) == 0 {
			fmt.Println()
		}
		for _, n := range result.Notes {
			fmt.Fprintf(os.Stderr, "  Note: %s\n", n)
		}
	}

	// Print guidance block
	printGuidance(os.Stderr, "init", whatHappenedInit(result), root, guidanceEnabled, nil)

	// ENH-183: Trailing CTA pointer to the agent-instructions snippet.
	// This is the absolute last line of init output -- after guidance footer --
	// so the eye lands on it. Uses IconPending (neutral glyph) to distinguish
	// from success/warning/error lines.
	// CLAUDE-001 (BUG-207): name the snippet under the active GTMS folder (result.Parent),
	// which is where Init wrote it; in a renamed project gtms/AGENTS-SNIPPET.md does not exist.
	snippetPath := p + "/AGENTS-SNIPPET.md"
	if !containsString(result.FilesRefused, snippetPath) {
		fmt.Fprintf(os.Stderr, "\n%s Wire your AI agent in: paste %s into your CLAUDE.md / AGENTS.md\n", output.IconPending, snippetPath)
	}
}

// formatDemoOutput prints the success summary after demo seeding.
//
// ENH-190: the fresh init+demo path passes showProject=true with the project
// name and inferred repo so demo initialization prints the same completion
// banner (and no-origin guidance) as normal init. The existing-config
// demo-merge path passes showProject=false: it did not run a fresh inference,
// so it prints no project banner (unchanged behaviour).
func formatDemoOutput(root, name, repo string, showProject bool, preset, presetSource, presetSourceDetail string, initResult *scaffold.Result, result *scaffold.DemoSeedResult, guidanceEnabled bool) {
	fmt.Printf("%s Demo data seeded in %s\n", output.IconComplete, root)
	fmt.Println()

	// ENH-237 OD12/AC20/CODEX-002: on --force --demo over an existing project the preset
	// was recorded or detected, so show the exact Preset line and the source line (the
	// companion route says project.preset is proposed, not recorded). A fresh --demo
	// records manual as a passed preset, so no source line prints and the demo header is
	// unchanged.
	if line := presetSourceLine(presetSource, presetSourceDetail, result.ConfigCompanion); line != "" {
		fmt.Printf("Preset: %s\n", preset)
		fmt.Printf("    %s\n", line)
		fmt.Println()
	}

	if showProject {
		printProjectCompletionBanner(name, repo)
		fmt.Println()
	}

	// CODEX-004: a fresh route always creates gtms.config, so the Created: block
	// must print when ConfigCreatedFresh even if every demo asset already existed
	// and FilesCreated is empty (fresh-route output contract).
	if result.ConfigCreatedFresh || len(result.FilesCreated) > 0 {
		fmt.Println("  Created:")
		// ENH-238 OD17: on a fresh demo gtms.config is listed under Created.
		if result.ConfigCreatedFresh {
			fmt.Println("    gtms.config")
		}
		for _, f := range result.FilesCreated {
			fmt.Printf("    %s\n", f)
		}
	}
	if len(result.FilesSkipped) > 0 {
		fmt.Println("  Skipped (already exist):")
		for _, f := range result.FilesSkipped {
			fmt.Printf("    %s\n", f)
		}
	}
	if result.GuidanceModified {
		fmt.Println("  Updated: .gtms/guidance.yaml (demo guidance)")
	}

	// ENH-238 OD17: when an existing gtms.config was merged, report the Updated
	// block (added demo keys, demo_seeded, overrides, stale notes, backup).
	printMergeReportFields(result.ConfigChanged, result.ConfigAddedKeys, result.ConfigDemoSeeded,
		result.ConfigOverrides, result.ConfigRemapped, result.ConfigStaleNotes, result.ConfigBackup)

	// Surface BOTH Init's scaffold-upgrade notes / .gitignore & containment
	// warnings (on the fresh and --force --demo routes, where Init ran) and the
	// demo create-demo.sh upgrade note / conflict warning, so a linked .gitignore
	// or an edited v0.3.x template is still explained (tc-283bc123 / tc-6cb4d49a).
	var warnings, notes []string
	if initResult != nil {
		warnings = append(warnings, initResult.Warnings...)
		notes = append(notes, initResult.Notes...)
	}
	warnings = append(warnings, result.Warnings...)
	notes = append(notes, result.Notes...)
	if len(warnings) > 0 {
		fmt.Println()
		for _, w := range warnings {
			fmt.Fprintf(os.Stderr, "%s %s\n", output.IconWarning, w)
		}
	}
	if len(notes) > 0 {
		if len(warnings) == 0 {
			fmt.Println()
		}
		for _, n := range notes {
			fmt.Fprintf(os.Stderr, "  Note: %s\n", n)
		}
	}

	// ENH-186: count-based summary instead of per-file enumeration.
	// The demo Created: block and Updated: lines above are the authoritative
	// listing; this summary names no path.
	whatHappened := fmt.Sprintf("Created %d demo files.", len(result.FilesCreated))

	printGuidance(os.Stderr, "init", whatHappened, root, guidanceEnabled, nil)
}

// printConfigMergeReport prints the ENH-238 OD17 Updated block for a scaffold
// Result (the preset routes).
func printConfigMergeReport(r *scaffold.Result) {
	printMergeReportFields(r.ConfigChanged, r.ConfigAddedKeys, r.ConfigDemoSeeded,
		r.ConfigOverrides, r.ConfigRemapped, r.ConfigStaleNotes, r.ConfigBackup)
}

// printMergeReportFields renders the OD17 "Updated: gtms.config" block and the
// OD7 stale-default notes. The block prints only when the config actually
// changed (added keys, a changed value, an override, or a remap). The stale
// notes print whenever a stale default exists, even when nothing else changed
// (decision 27), so a refresh that changes nothing still surfaces them with no
// Updated block and no backup. Only stable fragments are asserted by the specs
// (decision 28): "Updated: gtms.config", each key path, "Note:", and the backup
// file name; the surrounding wording is free.
func printMergeReportFields(changed bool, added []string, demoSeeded bool, overrides, remapped, staleNotes []string, backup string) {
	// CODEX-007: gate the Updated block strictly on the live-change flag. On the
	// unsafe/invalid fallback only a companion is written (changed=false) even
	// though the reporting fields were pre-populated, so keying off those would
	// wrongly print "Updated: gtms.config" for a run that changed nothing in place.
	// The companion path names the companion via a warning instead (OD17/AC34).
	if changed {
		fmt.Println()
		fmt.Println("  Updated: gtms.config")
		for _, k := range added {
			fmt.Printf("    added %s\n", k)
		}
		if demoSeeded {
			fmt.Println("    changed demo_seeded")
		}
		for _, o := range overrides {
			fmt.Printf("    %s\n", o)
		}
		for _, rp := range remapped {
			fmt.Printf("    remapped %s\n", rp)
		}
		if backup != "" {
			fmt.Printf("    Saved your previous gtms.config to %s before updating it.\n", backup)
		}
	}
	for _, n := range staleNotes {
		fmt.Fprintf(os.Stderr, "  Note: %s keeps a value that matches an old shipped default which has since changed; review whether you still want it.\n", n)
	}
}

// containsString reports whether s is present in slice.
func containsString(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

// anyRefusedUnder reports whether any refused directory is the directory prefix
// itself or a directory beneath it. BUG-213: the Created: banner uses it to drop
// a directory-summary line when that directory structure was refused, without
// hiding a successfully created directory merely because one leaf was refused.
func anyRefusedUnder(refused []string, prefix string) bool {
	for _, r := range refused {
		if r == prefix || strings.HasPrefix(r, prefix+"/") {
			return true
		}
	}
	return false
}

// detectFlatLayout returns the flat v0.1.0 directories present in root.
// An empty slice means no flat layout detected.
func detectFlatLayout(root string) []string {
	flatDirs := []string{"test-cases", "test-automation", "test-tasks", "test-execution"}
	var present []string
	for _, d := range flatDirs {
		if fi, err := os.Stat(filepath.Join(root, d)); err == nil && fi.IsDir() {
			present = append(present, d)
		}
	}
	return present
}

// flatToNested maps flat v0.1.0 directory names to their nested equivalents.
var flatToNested = map[string]string{
	"test-cases":      "gtms/test/cases",
	"test-automation": "gtms/automation",
	"test-tasks":      "gtms/tasks",
	"test-execution":  "gtms/execution",
}

// flatLayoutErrorMessage builds the user-facing error message and hint for S4 detection.
// goos is passed as a parameter (typically runtime.GOOS) so tests can exercise both arms.
func flatLayoutErrorMessage(presentDirs []string, goos string) (string, string) {
	msg := fmt.Sprintf("Flat v0.1.0 layout detected (%s present).",
		strings.Join(presentDirs, ", "))

	var recipe strings.Builder
	recipe.WriteString("GTMS v0.2+ uses gtms/test/cases/, gtms/automation/ etc.\n    To migrate:\n")
	for _, d := range presentDirs {
		nested := flatToNested[d]
		fmt.Fprintf(&recipe, "      git mv %s %s\n", d, nested)
	}

	if goos == "windows" {
		recipe.WriteString("      New-Item -ItemType File gtms\\.gtms-root -Force\n")
	} else {
		recipe.WriteString("      mkdir -p gtms && touch gtms/.gtms-root\n")
	}
	recipe.WriteString("    Then re-run 'gtms init'.\n")
	recipe.WriteString("    GTMS will preserve your migrated contents when you re-run init.")

	return msg, recipe.String()
}
