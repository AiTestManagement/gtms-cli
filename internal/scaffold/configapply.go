package scaffold

// ENH-238: applying a planned gtms.config merge. Plan-then-apply (A1): planning
// is pure (configmerge.go); this file performs the filesystem side -- the
// change-only named backup (OD11/OD12/BUG-220), the atomic perm-preserving write
// (A2/decision 24), the backup cleanup on a failed write (decision 22), and the
// OD9/decision-23 companion fallback.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// configRefusalError wraps a parse/validation failure with the OD2 rename hint.
// The wrapped cause already names gtms.config and the problem; this adds the
// recovery instruction (the word "rename" is asserted by the acceptance specs).
func configRefusalError(cause error) error {
	return fmt.Errorf("%v\n    Rename gtms.config (for example to gtms.config.broken) if you want 'gtms init' to write a fresh config.", cause)
}

// ConfigRefusalError wraps a config parse/validation failure with the OD2 rename
// hint, for CLI routes (such as the already-seeded --demo route) that validate a
// config they then act on.
func ConfigRefusalError(cause error) error { return configRefusalError(cause) }

// readRegularConfigFile reads gtms.config at path, refusing a symlink, FIFO,
// directory or any other non-regular object before reading (CODEX-001). Every init
// route that reads gtms.config (Init, DemoSeed, PreflightDemoMerge, preset
// resolution) must enforce the same boundary, so a config link is never followed
// outside the project and a FIFO never blocks the command. The refusal mirrors the
// one scaffold.Init raises.
func readRegularConfigFile(path string) ([]byte, error) {
	info, statErr := os.Lstat(path)
	if statErr != nil {
		return nil, statErr
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("gtms.config is not a regular file (%s); refusing to read it. "+
			"Replace it with a regular file and re-run", info.Mode().String())
	}
	return os.ReadFile(path)
}

// remapConfigTextForParent remaps gtms/-rooted path values in config text onto
// the active parent (BUG-207 OD2), or returns the text unchanged for the default
// layout. Shared by the fresh-write and shipped-node builders.
func remapConfigTextForParent(content, parent string) (string, error) {
	if parent != "gtms" && parent != "" {
		remapped, err := remapConfigPaths(content, parent)
		if err != nil {
			return "", fmt.Errorf("remapping gtms.config paths to parent %q: %w", parent, err)
		}
		return remapped, nil
	}
	return content, nil
}

// freshConfigText builds the whole gtms.config text for a fresh route from the
// shipped preset, remapping gtms/ paths for a renamed parent and folding in the
// guidance flag in the SAME text (OD13) so a fresh --guidance-off keeps the
// shipped comments (tc-cdacdf43).
func freshConfigText(name, repo, preset, parent string, guidanceSet *bool) (string, error) {
	content, err := remapConfigTextForParent(configForPreset(name, repo, preset), parent)
	if err != nil {
		return "", err
	}
	if guidanceSet != nil && !*guidanceSet {
		content = strings.Replace(content, "guidance: true", "guidance: false", 1)
	}
	// ENH-237 OD1/AC1/AC2/AC3: a fresh config records project.preset on the line after
	// repo:. The demo route builds its config from the manual preset text, so a fresh
	// --demo records project.preset: manual (OD9).
	withField, ferr := insertProjectPresetField([]byte(content), preset)
	if ferr != nil {
		return "", fmt.Errorf("recording project.preset: %w", ferr)
	}
	return string(withField), nil
}

// shippedConfigNodeForPreset parses the shipped preset config (remapped to the
// active parent) into its top-level node and the current defaults.<command> map,
// for the merge diff (OD5/OD6) and the OD7 stale-default comparison.
func shippedConfigNodeForPreset(name, repo, preset, parent string) (*yaml.Node, map[string]string, error) {
	content, err := remapConfigTextForParent(configForPreset(name, repo, preset), parent)
	if err != nil {
		return nil, nil, err
	}
	node, perr := parseConfigNode([]byte(content))
	if perr != nil {
		return nil, nil, fmt.Errorf("parsing shipped preset %q: %w", preset, perr)
	}
	return node, catalogueDefaults(node), nil
}

// loadConfigBytes parses + validates config bytes (OD2/OD9). Thin wrapper over
// config.LoadFromBytes so configmerge.go need not import config directly for the
// in-memory validation seam.
func loadConfigBytes(data []byte) (*config.Config, error) {
	return config.LoadFromBytes(data)
}

// Atomic-write seams. Tests override these to drive the failed-write and
// failed-rename paths deterministically (AC38 / decision 30).
var (
	configTempWrite = defaultConfigTempWrite
	configRename    = os.Rename
	configRemove    = os.Remove
)

// defaultConfigTempWrite writes content to a fresh same-directory temp file with
// perm and returns its path. The caller renames it over gtms.config.
func defaultConfigTempWrite(dir string, content []byte, perm os.FileMode) (string, error) {
	tmp, err := os.CreateTemp(dir, ".gtms-config-*")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		os.Remove(name)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	if err := os.Chmod(name, perm); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

// writeConfigAtomic writes content to <projectRoot>/gtms.config via a
// same-directory temp file and an atomic rename, preserving perm. On any failure
// no temp file is left behind (A2/AC21) and gtms.config is unchanged.
func writeConfigAtomic(projectRoot string, content []byte, perm os.FileMode) error {
	configPath := filepath.Join(projectRoot, "gtms.config")
	tmpName, err := configTempWrite(projectRoot, content, perm)
	if err != nil {
		return fmt.Errorf("writing gtms.config temp file: %w", err)
	}
	if err := configRename(tmpName, configPath); err != nil {
		_ = configRemove(tmpName) // no temp left behind
		return fmt.Errorf("replacing gtms.config: %w", err)
	}
	return nil
}

// liveConfigPerm returns the current perm bits of gtms.config, defaulting to
// 0644 when it cannot be read (decision 24).
func liveConfigPerm(projectRoot string) os.FileMode {
	if info, err := os.Stat(filepath.Join(projectRoot, "gtms.config")); err == nil {
		return info.Mode().Perm()
	}
	return 0o644
}

// resolveConfigCompanion decides where the merge companion goes, following BUG-227
// Owner Decision 1 and the writeCompanion pattern (scaffold.go:927-979). It is
// read-only -- the caller (applyMergePlan, the sanctioned writeFileAtomic path for the
// gtms.config companion -- BUG-213 OD5) performs any write. It scans gtms.config.gtms-new,
// then .gtms-new.2, ...:
//   - A non-existent name is a free slot: (rel, abs, true, nil) -- the caller writes here.
//   - A regular file holding exactly companionText (BYTE-EXACT, OD1) means the proposal
//     is already on disk: (rel, abs, false, nil) -- the caller writes nothing but still
//     prints the warning naming it. No new file (tc-2fe34aac).
//   - A regular file with different bytes is kept untouched and the scan advances
//     (tc-0eed8a96); the next free number gets the new proposal.
//   - A regular file that cannot be read stops the run with an error naming it.
//   - A symlink, directory or anything else at a companion name is never followed, read
//     or written through: the name counts as taken and the scan advances.
//
// The comparison is byte-exact (not EOL-insensitive): the merge keeps the user's own
// line endings, so an unchanged gtms.config yields identical bytes on every run.
func resolveConfigCompanion(projectRoot string, companionText []byte) (rel, abs string, needWrite bool, err error) {
	const base = "gtms.config.gtms-new"
	rel = base
	for n := 2; ; n++ {
		abs = filepath.Join(projectRoot, rel)
		info, statErr := os.Lstat(abs)
		if os.IsNotExist(statErr) {
			return rel, abs, true, nil // free slot: the caller writes here
		}
		if statErr != nil {
			return "", "", false, statErr
		}
		if info.Mode().IsRegular() {
			existing, readErr := os.ReadFile(abs)
			if readErr != nil {
				return "", "", false, fmt.Errorf("reading %s: %w", rel, readErr)
			}
			if bytes.Equal(existing, companionText) {
				return rel, abs, false, nil // already on disk; byte-exact (OD1)
			}
		}
		// A different regular file, a symlink, a directory or anything else: the name is
		// taken. A non-regular name is never read or written through. Advance.
		rel = fmt.Sprintf("%s.%d", base, n)
	}
}

// precheckCompanionResolvable runs the Owner Decision 1 companion scan READ-ONLY for a
// plan that will write a companion (unsafe / invalidMerged), so an unreadable regular
// gtms.config.gtms-new (or an Lstat failure) stops the run BEFORE any demo/Init write
// -- not only at apply time, after those writes (REV-303/CODEX-002). It writes nothing;
// applyMergePlan still runs the authoritative scan at write time for race safety. For a
// plan that merges in place (or is a no-op) there is no companion, so it returns nil.
func precheckCompanionResolvable(projectRoot string, plan mergePlan) error {
	if !plan.unsafe && !plan.invalidMerged {
		return nil
	}
	if _, _, _, err := resolveConfigCompanion(projectRoot, plan.companionText); err != nil {
		return fmt.Errorf("finding the gtms.config.gtms-new name: %w", err)
	}
	return nil
}

// applyMergePlan performs the filesystem side of a planned merge on an existing
// gtms.config, recording the outcome on result for OD17 output.
//
//   - unsafe (decision 23) / invalidMerged (OD9): write the merged text to the
//     next free gtms.config.gtms-new[.N], no backup, warn naming the companion;
//     the live file is untouched.
//   - changed: ensure the backup ignore rule, write ONE named backup holding the
//     pre-run config, then atomically replace gtms.config (perm preserved). On a
//     failed write/rename, remove the new backup (decision 22); if that removal
//     also fails, return an error naming the backup.
//   - unchanged: no backup, no write.
//
// writeBackup is false for the standalone guidance toggle, which changes only the
// guidance value and never writes a backup (AC32/OD13).
//
// warnUnsafeGitignore controls whether an unsafe-.gitignore warning from the
// backup path is surfaced (ENH-238 AC26/OD12): it is true only on the non-force
// `gtms init --demo` merge route, where the general ensureGitignore step did NOT
// run and would otherwise leave a symlinked .gitignore silent. On the --force
// routes it is false, because ensureGitignore already emitted the one warning.
func applyMergePlan(projectRoot string, plan mergePlan, writeBackup, warnUnsafeGitignore bool, result *Result) error {
	recordMergeReport(result, plan)

	if plan.unsafe || plan.invalidMerged {
		// CODEX-001: the companion holds the user's full config, including any secrets in
		// adapter command strings, so it must not be world-readable. Cap its bits at the
		// live config's own permission bits masked by 0600, mirroring the backup's cap
		// (so a 0600 config never yields a wider companion on POSIX).
		companionPerm := liveConfigPerm(projectRoot) & 0o600
		// BUG-227 OD1: write no new companion when an existing one already holds the same
		// bytes; the run still warns naming it. A different proposal gets the next free
		// number; no existing companion or the live file is overwritten.
		rel, abs, needWrite, err := resolveConfigCompanion(projectRoot, plan.companionText)
		if err != nil {
			return fmt.Errorf("finding the gtms.config.gtms-new name: %w", err)
		}
		if needWrite {
			if err := writeFileAtomic(abs, plan.companionText, companionPerm); err != nil {
				return fmt.Errorf("writing %s: %w", rel, err)
			}
		}
		result.ConfigCompanion = rel
		result.ConfigCompanionWritten = needWrite // BUG-229 AC10: distinguish a fresh write from an already-present identical companion
		reason := plan.unsafeReason
		if plan.invalidMerged {
			reason = "the merged gtms.config would not be valid"
		}
		if reason == "" {
			reason = "the merge could not be applied in place"
		}
		result.Warnings = append(result.Warnings,
			fmt.Sprintf("gtms.config was left unchanged because %s; the merged configuration was written to %s for you to review and apply.", reason, rel))
		return nil
	}

	if !plan.changed {
		return nil
	}

	perm := liveConfigPerm(projectRoot)

	if !writeBackup {
		// Standalone guidance toggle: single-value change, no backup (AC32).
		if err := writeConfigAtomic(projectRoot, plan.mergedText, perm); err != nil {
			return err
		}
		result.ConfigChanged = true
		return nil
	}

	// change-only backup (OD11/OD12/BUG-220)
	giWarning, err := ensureGitignoreHasConfigBak(projectRoot)
	if err != nil {
		return fmt.Errorf("updating .gitignore for config backup: %w", err)
	}
	// AC26/OD12 exception: an unsafe .gitignore is left untouched; surface the
	// "add /gtms.config.bak* by hand" warning only where the general ensureGitignore
	// step did not already warn (the non-force --demo route), so it fires exactly once.
	if giWarning != "" && warnUnsafeGitignore {
		result.Warnings = append(result.Warnings, giWarning)
	}
	backupRel, bErr := backupConfigNeverOverwrite(projectRoot)
	if bErr != nil {
		return fmt.Errorf("backing up gtms.config: %w", bErr)
	}

	if err := writeConfigAtomic(projectRoot, plan.mergedText, perm); err != nil {
		// decision 22: remove the just-written backup; if that also fails, name it.
		if backupRel != "" {
			if rmErr := configRemove(filepath.Join(projectRoot, backupRel)); rmErr != nil {
				return fmt.Errorf("%w; additionally the new backup %s could not be removed: %v", err, backupRel, rmErr)
			}
		}
		return err
	}
	result.ConfigBackup = backupRel
	result.ConfigChanged = true
	return nil
}

// ApplyGuidanceToggle performs the standalone `gtms init --guidance-off/on`
// config write as a byte-preserving merge (OD13): it refuses a broken config with
// the rename hint (OD2), inserts or flips only the guidance value, keeps every
// other byte (comments, unknown keys), writes atomically, and never writes a
// backup (AC32). configPath may be in an ancestor directory (the toggle works
// from a subdirectory).
//
// BUG-229 AC10: the toggle is the only thing this command was asked to do. When the
// requested setting really differs from the live file but the change could not be
// applied in place and was diverted to the gtms.config.gtms-new proposal file, the
// toggle did NOT happen, so this returns an error (the caller exits non-zero and
// does not print the success line). The error names the proposal file by an absolute
// path -- usable from any directory the command was run in -- and says whether this
// run wrote it or an identical one was already there. When the live file is changed in
// place, or already has the requested setting, it returns nil and the caller succeeds.
func ApplyGuidanceToggle(configPath string, guidanceOn bool) error {
	info, statErr := os.Lstat(configPath)
	if statErr != nil {
		return statErr
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("gtms.config is not a regular file (%s); refusing to modify it. "+
			"Replace it with a regular file and re-run", info.Mode().String())
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	if _, verr := config.LoadFromBytes(data); verr != nil {
		return configRefusalError(verr)
	}
	// The effective current guidance: the key's value if present, else on (the shipped
	// default). Asking for the setting it already has is a no-op the command still reports
	// as success (Owner Decision), so a diverted proposal in that case is not an error.
	currentOn := true
	if node, perr := parseConfigNode(data); perr == nil {
		if g := mappingValue(node, "guidance"); g != nil {
			var b bool
			if yamldecode.DecodeNode(g, &b) == nil {
				currentOn = b
			}
		}
	}

	g := guidanceOn
	plan, perr := planConfigMerge(data, mergeFlags{guidanceSet: &g})
	if perr != nil {
		return perr
	}
	projectRoot := filepath.Dir(configPath)
	result := &Result{}
	if aerr := applyMergePlan(projectRoot, plan, false, false, result); aerr != nil {
		return aerr
	}
	// AC10: the change was diverted to the proposal file (live file unchanged) AND it was
	// a real change the user asked for.
	if result.ConfigCompanion != "" && guidanceOn != currentOn {
		abs := filepath.Join(projectRoot, result.ConfigCompanion)
		if result.ConfigCompanionWritten {
			return fmt.Errorf("gtms.config was left unchanged because the guidance setting could not be updated in place; "+
				"the new setting was written to %s. Review it and copy it over gtms.config to apply.", abs)
		}
		return fmt.Errorf("gtms.config was left unchanged because the guidance setting could not be updated in place; "+
			"the change is already in %s from an earlier run. Review it and copy it over gtms.config to apply.", abs)
	}
	return nil
}

// recordMergeReport copies the plan's OD17 reporting fields onto result (always,
// even when nothing changed, so the OD7 stale notes still print -- decision 27).
func recordMergeReport(result *Result, plan mergePlan) {
	result.ConfigAddedKeys = append(result.ConfigAddedKeys, plan.addedKeyPaths...)
	result.ConfigStaleNotes = append(result.ConfigStaleNotes, plan.staleNotes...)
	result.ConfigOverrides = append(result.ConfigOverrides, plan.overrides...)
	result.ConfigRemapped = append(result.ConfigRemapped, plan.remappedPaths...)
	if plan.demoSeededChanged {
		result.ConfigDemoSeeded = true
	}
}
