package scaffold

// ENH-237: record and detect the project preset for init refresh.
//
// This file is the single source of truth for working out which preset a project
// uses on a route that needs it (R3 `--force --preset`, R4 `--force --demo`, bare
// `gtms init --force`, and the read-only plain `gtms init`). It reads the recorded
// `project.preset` field (OD1), detects the preset from the project shape when the
// field is absent (OD3), and reconciles the result with a `--preset` flag (OD4/OD6).
//
// Only `gtms init` calls this. Every other command ignores `project.preset`, which is
// why nothing here touches the config loader and why a bad value never blocks daily
// work (OD1/OD13). Reading and detection are pure/read-only; the field is written back
// through the merge engine (mergeFlags.presetWriteBack).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"gopkg.in/yaml.v3"
)

// PresetSource* record where a resolved preset came from, for the OD12 output line.
const (
	PresetSourcePassed   = "passed"   // --preset on a fresh init: no source line
	PresetSourceRecorded = "recorded" // read from project.preset
	PresetSourceDetected = "detected" // inferred from the project shape
)

// presetSource* are the internal aliases used below.
const (
	presetSourcePassed   = PresetSourcePassed
	presetSourceRecorded = PresetSourceRecorded
	presetSourceDetected = PresetSourceDetected
)

// builtinManualExecuteAdapters are the Tier 0 execute built-ins that count as a manual
// adapter for OD3 signal 3 (a manual answer needs defaults.execute to name a manual
// adapter). A configured adapter with `framework: manual` also counts (checked separately).
var builtinManualExecuteAdapters = map[string]bool{
	"manual-execute": true,
	"agent-execute":  true,
}

// resolveAliasNode follows an alias chain to the node it ultimately points at.
func resolveAliasNode(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// resolvedMappingValue returns the value node for key in a mapping, resolving the
// mapping's alias and any `<<` merge keys (OD1: anchors, aliases and merge keys
// resolved). A literal child wins over a merge-supplied one.
func resolvedMappingValue(node *yaml.Node, key string) *yaml.Node {
	node = resolveAliasNode(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	if v := mappingValue(node, key); v != nil {
		return v
	}
	for _, t := range mergeKeyTargets(node) {
		if v := resolvedMappingValue(t, key); v != nil {
			return v
		}
	}
	return nil
}

// recordedPreset reads project.preset from the user's config node (OD1), resolving
// anchors, aliases and merge keys.
//   - present=false when the field is missing, null or an empty string (treated the
//     same: "not recorded", goes to detection).
//   - invalid=true when the value is a sequence, a mapping, or a scalar that is not a
//     known preset name. desc is a human phrase naming the bad value for the message.
func recordedPreset(userNode *yaml.Node) (value string, present bool, invalid bool, desc string) {
	// CODEX-003: resolve the top-level project lookup through a top-level YAML merge
	// key too, so a config whose project (and project.preset) is inherited through a
	// top-level `<<` is read as recorded (OD1 "the loaded value ... resolved"). OD15
	// still refuses a WRITE-BACK into such a shape; this read path only reads.
	proj := resolveAliasNode(resolvedMappingValue(userNode, "project"))
	if proj == nil || proj.Kind != yaml.MappingNode {
		return "", false, false, ""
	}
	pv := resolvedMappingValue(proj, "preset")
	if pv == nil {
		return "", false, false, ""
	}
	pv = resolveAliasNode(pv)
	if pv == nil {
		return "", false, false, ""
	}
	if pv.Kind != yaml.ScalarNode {
		switch pv.Kind {
		case yaml.SequenceNode:
			return "", true, true, "a list"
		case yaml.MappingNode:
			return "", true, true, "a mapping"
		default:
			return "", true, true, "not a preset"
		}
	}
	if pv.Tag == "!!null" || pv.Value == "" {
		return "", false, false, "" // null / empty => not recorded (OD1)
	}
	if !IsValidPreset(pv.Value) {
		return pv.Value, true, true, pv.Value
	}
	return pv.Value, true, false, pv.Value
}

// presetDetection is the outcome of OD3 detection on a project without the field.
type presetDetection struct {
	candidates  []string // sorted, unique; 1 => decided, >1 => conflict, 0 => undetectable
	detail      string   // for the detected source line when exactly one fits
	disagreeMsg string   // what disagrees, for the conflict message
}

// executeRunnerFrameworks returns the runner-framework set present among the config's
// adapters.execute entries (OD3 signal 1): a subset of {"bats","playwright"}. Only
// these two frameworks count as runners; any other execute adapter (e.g. a user's
// framework: pytest adapter, or a framework: manual adapter) is not a runner signal.
func executeRunnerFrameworks(userNode *yaml.Node) map[string]bool {
	out := map[string]bool{}
	execBucket := resolvedMappingValue(resolvedMappingValue(userNode, "adapters"), "execute")
	forEachMappingEntry(execBucket, func(_ string, entry *yaml.Node) {
		fw := scalarChild(entry, "framework")
		if fw == "bats" || fw == "playwright" {
			out[fw] = true
		}
	})
	return out
}

// defaultsExecuteIsManual reports whether defaults.execute names a manual adapter
// (OD3 signal 3): the built-in manual-execute or agent-execute, or an adapters.execute
// entry configured with framework: manual.
func defaultsExecuteIsManual(userNode *yaml.Node) bool {
	defNode := resolvedMappingValue(userNode, "defaults")
	execVal := resolveAliasNode(resolvedMappingValue(defNode, "execute"))
	if execVal == nil || execVal.Kind != yaml.ScalarNode || execVal.Value == "" {
		return false
	}
	name := execVal.Value
	if builtinManualExecuteAdapters[name] {
		return true
	}
	execBucket := resolvedMappingValue(resolvedMappingValue(userNode, "adapters"), "execute")
	entry := resolveAliasNode(resolvedMappingValue(execBucket, name))
	return entry != nil && scalarChild(entry, "framework") == "manual"
}

// runnerFilesOnDisk returns the runner-file set present under <parent>/adapters/
// (OD3 signal 2): a subset of {"bats","playwright"}.
func runnerFilesOnDisk(projectRoot, parent string) map[string]bool {
	out := map[string]bool{}
	if parent == "" {
		parent = "gtms"
	}
	check := func(preset, file string) {
		if fi, err := os.Stat(filepath.Join(projectRoot, parent, "adapters", file)); err == nil && fi.Mode().IsRegular() {
			out[preset] = true
		}
	}
	check(PresetBats, "bats-runner.sh")
	check(PresetPlaywright, "playwright-runner.sh")
	return out
}

// detectPreset runs OD3 detection for a project without the field. The config signal
// decides (signal 1 + signal 3); a disk runner file whose preset is not already a
// config candidate is a disagreement that adds a candidate (signal 2). A missing file
// is not a disagreement.
func detectPreset(userNode *yaml.Node, projectRoot, parent string) presetDetection {
	configFW := executeRunnerFrameworks(userNode)
	cand := map[string]bool{}
	detail := ""
	switch len(configFW) {
	case 0:
		if defaultsExecuteIsManual(userNode) {
			cand[PresetManual] = true
			detail = "no runner adapter (manual)"
		}
		// else: no config candidate -> undetectable from config (OD3 signal 3).
	case 1:
		for fw := range configFW {
			cand[fw] = true
			detail = fw + "-runner adapter"
		}
	default:
		cand[PresetBats] = true
		cand[PresetPlaywright] = true
	}

	// Signal 2 (OD3): a disk runner file ONLY confirms or conflicts; it never creates a
	// candidate on its own. When the config gives an answer, a file whose preset is not
	// that answer is a disagreement -> a conflict candidate; a matching file confirms.
	// When the config gives no answer (undetectable), a lone runner file does not make
	// the project detectable -- it stays undetectable and the refusal names --preset
	// (orchestrator fix to logged decision 2).
	fileFW := runnerFilesOnDisk(projectRoot, parent)
	if len(cand) > 0 {
		for p := range fileFW {
			cand[p] = true
		}
	}

	candidates := make([]string, 0, len(cand))
	for p := range cand {
		candidates = append(candidates, p)
	}
	sort.Strings(candidates)

	det := presetDetection{candidates: candidates, detail: detail}
	if len(candidates) > 1 {
		det.disagreeMsg = describeConflict(configFW, fileFW)
	}
	return det
}

// describeConflict builds the human "what disagrees" phrase for a conflict message.
func describeConflict(configFW, fileFW map[string]bool) string {
	switch {
	case len(configFW) > 1:
		return "the config declares both a bats runner and a playwright runner"
	case len(fileFW) > 0 && len(configFW) <= 1:
		return "a runner file on disk does not match the config's execute adapters"
	default:
		return "the project's signals point to more than one preset"
	}
}

// PresetResolution is the reconciliation of the recorded field, detection and a
// --preset flag on a route that needs the preset. The CLI and the demo path both use
// it. A decided resolution names the preset, its source, and whether to write it back;
// an undecided one carries the refusal classification.
type PresetResolution struct {
	Preset       string // "" when undecided
	Source       string // presetSource* when decided
	WriteBack    bool   // record project.preset on this run (OD2)
	SourceDetail string // detail for the detected source line
	ConflictNote string // OD4: a note printed when --preset settles a conflict

	// Refusal classification (set only when Preset == "").
	candidates    []string
	disagreeMsg   string
	undetectable  bool
	invalidValue  string // the bad recorded value phrase (OD1)
	mismatchKnown string // known preset when --preset disagrees (OD6)
	mismatchFlag  string
}

// Decided reports whether a preset was settled (so the route may proceed).
func (r PresetResolution) Decided() bool { return r.Preset != "" }

// ResolvePresetForInit reads gtms.config at projectRoot, resolves the active parent,
// reads the recorded project.preset, detects the preset when the field is absent, and
// reconciles with presetFlag (ENH-237 R3, R4, bare --force, plain init). It is
// read-only. presetFlag is "" on the bare-force, plain-init and demo routes.
//
// A non-nil error is an IO/parse/validation failure (the config could not be read or
// is not a valid gtms.config); it is already wrapped with the OD2 rename hint where
// appropriate. A nil error with a non-decided PresetResolution is a refusal
// classification the caller turns into an error (RefusalError) or a plain-init message.
func ResolvePresetForInit(projectRoot, presetFlag string) (PresetResolution, error) {
	parent, err := resolveActiveParent(Options{ProjectRoot: projectRoot})
	if err != nil {
		return PresetResolution{}, err
	}
	// CODEX-001: Lstat + regular-file refusal before reading, the same boundary
	// scaffold.Init enforces, so a symlinked or FIFO gtms.config is never followed.
	data, rerr := readRegularConfigFile(filepath.Join(projectRoot, "gtms.config"))
	if rerr != nil {
		return PresetResolution{}, rerr
	}
	if _, verr := config.LoadFromBytes(data); verr != nil {
		return PresetResolution{}, configRefusalError(verr)
	}
	node, perr := parseConfigNode(data)
	if perr != nil {
		return PresetResolution{}, fmt.Errorf("parsing gtms.config: %w", perr)
	}
	if node == nil {
		return PresetResolution{}, fmt.Errorf("gtms.config is not a YAML mapping")
	}
	return resolvePreset(node, projectRoot, parent, presetFlag), nil
}

// resolvePreset reconciles the recorded field, detection and presetFlag for a project
// that already has a gtms.config (userNode). It is read-only. presetFlag is "" on the
// bare-force, plain-init and demo routes.
func resolvePreset(userNode *yaml.Node, projectRoot, parent, presetFlag string) PresetResolution {
	value, present, invalid, desc := recordedPreset(userNode)
	if invalid {
		return PresetResolution{invalidValue: desc}
	}
	if present {
		// A valid recorded field: the preset is known (OD2, never rewritten).
		if presetFlag != "" && presetFlag != value {
			return PresetResolution{mismatchKnown: value, mismatchFlag: presetFlag}
		}
		return PresetResolution{Preset: value, Source: presetSourceRecorded}
	}

	// Not recorded: detect (OD3) and reconcile with the flag (OD4/OD6).
	det := detectPreset(userNode, projectRoot, parent)
	switch len(det.candidates) {
	case 1:
		fit := det.candidates[0]
		if presetFlag != "" && presetFlag != fit {
			return PresetResolution{mismatchKnown: fit, mismatchFlag: presetFlag}
		}
		return PresetResolution{Preset: fit, Source: presetSourceDetected, WriteBack: true, SourceDetail: det.detail}
	case 0:
		if presetFlag != "" {
			return PresetResolution{Preset: presetFlag, Source: presetSourceDetected, WriteBack: true, SourceDetail: "set by --preset"}
		}
		return PresetResolution{undetectable: true}
	default: // conflict
		if presetFlag != "" && containsPreset(det.candidates, presetFlag) {
			return PresetResolution{
				Preset:       presetFlag,
				Source:       presetSourceDetected,
				WriteBack:    true,
				SourceDetail: "set by --preset",
				ConflictNote: fmt.Sprintf("the project's signals pointed to more than one preset (%s); --preset %s settled it.", joinPresets(det.candidates), presetFlag),
			}
		}
		return PresetResolution{candidates: det.candidates, disagreeMsg: det.disagreeMsg}
	}
}

// RefusalError returns the OD12 two-line error for an undecided resolution, or nil when
// the resolution is decided. demo=true produces the R4 two-command recovery (OD4),
// since --demo cannot take --preset.
func (r PresetResolution) RefusalError(demo bool) error {
	switch {
	case r.Decided():
		return nil
	case r.invalidValue != "":
		return fmt.Errorf("gtms.config has project.preset: %s, which is not a preset.\n    Set it to manual, bats or playwright, or delete the line to have it detected.", r.invalidValue)
	case r.mismatchKnown != "":
		return fmt.Errorf("This project's preset is %s; --preset %s differs.\n    Run 'gtms init --force' to refresh it. Switching presets is not supported yet: remove gtms.config and the generated scaffold, then run 'gtms init --preset %s'.", r.mismatchKnown, r.mismatchFlag, r.mismatchFlag)
	case len(r.candidates) > 0:
		return fmt.Errorf("Cannot tell this project's preset: %s.\n    %s", r.disagreeMsg, r.refuseRecovery(demo, r.candidates))
	default: // undetectable
		return fmt.Errorf("Cannot tell this project's preset from gtms.config.\n    %s", r.refuseRecovery(demo, ValidPresets()))
	}
}

// refuseRecovery is the second line of a conflict/undetectable refusal: the --preset
// recovery, or the two-command recovery on a demo route (OD4/OD12).
func (r PresetResolution) refuseRecovery(demo bool, presets []string) string {
	if demo {
		return fmt.Sprintf("Run 'gtms init --force --preset <%s>' to say which, then run 'gtms init --force --demo' again.", joinPresetsBar(presets))
	}
	return fmt.Sprintf("Run 'gtms init --force --preset <%s>' to say which.", joinPresetsBar(presets))
}

// --- small helpers ---

func containsPreset(list []string, p string) bool {
	for _, x := range list {
		if x == p {
			return true
		}
	}
	return false
}

func joinPresets(list []string) string {
	out := ""
	for i, p := range list {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}

func joinPresetsBar(list []string) string {
	out := ""
	for i, p := range list {
		if i > 0 {
			out += "|"
		}
		out += p
	}
	return out
}

// forEachMappingEntry calls fn once per key of the EFFECTIVE mapping, honouring YAML
// merge precedence (CODEX-004): a key defined literally in a mapping shadows the same
// key inherited through that mapping's `<<` merge key(s), and an earlier merge target
// shadows a later one. A shadowed inherited entry is never visited, so a bats runner
// inherited through `<<` but overridden by a literal manual adapter of the same name is
// not counted as a bats signal. Aliases are resolved; `<<` keys themselves are not
// emitted as entries.
func forEachMappingEntry(node *yaml.Node, fn func(name string, value *yaml.Node)) {
	seen := map[string]bool{}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		n = resolveAliasNode(n)
		if n == nil || n.Kind != yaml.MappingNode {
			return
		}
		// This level's literal keys take precedence over its own merge targets.
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Tag == "!!merge" || k.Value == "<<" {
				continue
			}
			if seen[k.Value] {
				continue
			}
			seen[k.Value] = true
			fn(k.Value, n.Content[i+1])
		}
		// Then merge targets, in declared order (earlier target wins).
		for _, t := range mergeKeyTargets(n) {
			walk(t)
		}
	}
	walk(node)
}

// scalarChild returns the string value of a scalar child key of a mapping (alias and
// merge-key resolved), or "".
func scalarChild(node *yaml.Node, key string) string {
	v := resolveAliasNode(resolvedMappingValue(node, key))
	if v == nil || v.Kind != yaml.ScalarNode {
		return ""
	}
	return v.Value
}
