package scaffold

// ENH-238 OD6/OD7: the prior-shipped-preset catalogue. OD6 only adds a key that
// is absent from EVERY earlier shipped preset config; a key GTMS shipped before
// and the user deleted is treated as deleted on purpose and never added back.
// OD7 reports (but never changes) a user value that equals an earlier shipped
// default which has since changed. Both need a frozen record of what past
// releases shipped, modelled on the byte-exact priorversions/ snapshots used by
// the BUG-203 scaffold-file upgrade path.
//
// With today's presets every key has shipped in an earlier release (the v0.4.1
// snapshots are byte-identical to the current presets), so no preset key counts
// as new -- decision 25. When a future release adds a preset key, add that
// release's snapshot here and the new key is correctly recognised as new.

import (
	"embed"
	"fmt"
	"sort"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// priorPresetsFS embeds the OD6/OD7 catalogue of past shipped preset configs.
// The files are pinned to LF via priorversions/.gitattributes (the go:embed CRLF
// trap). Placeholders {name}/{repo} are irrelevant to keys and defaults.
//
//go:embed priorversions/presets/*.yaml
var priorPresetsFS embed.FS

// presetCatalogue holds the OD6/OD7 lookup sets derived from past shipped preset
// configs.
type presetCatalogue struct {
	// keyUnits is the set of addable merge-unit key paths (OD5 granularity) that
	// have ever shipped in any catalogued preset config (OD6). Examples:
	// "adapters.execute.bats-runner", "defaults.create", "triage.values",
	// "guidance".
	keyUnits map[string]bool
	// defaults maps a command to the set of values that have ever been a shipped
	// defaults.<command> value (OD7).
	defaults map[string]map[string]bool
}

// keyEverShipped reports whether a merge-unit key path has shipped in any
// catalogued preset config (OD6).
func (c *presetCatalogue) keyEverShipped(keyPath string) bool {
	return c.keyUnits[keyPath]
}

// wasShippedDefault reports whether value has ever been a shipped
// defaults.<command> value (OD7).
func (c *presetCatalogue) wasShippedDefault(command, value string) bool {
	vals := c.defaults[command]
	if vals == nil {
		return false
	}
	return vals[value]
}

// buildPresetCatalogue parses each catalogued preset config and accumulates the
// key-unit set and the per-command default-value sets. Files is a map of a
// display name to its YAML bytes; a parse failure names the offending file.
func buildPresetCatalogue(files map[string][]byte) (*presetCatalogue, error) {
	cat := &presetCatalogue{
		keyUnits: map[string]bool{},
		defaults: map[string]map[string]bool{},
	}
	// Deterministic order for reproducible error reporting.
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		var doc yaml.Node
		if err := yamldecode.Unmarshal(files[name], &doc); err != nil {
			return nil, fmt.Errorf("parsing catalogued preset %s: %w", name, err)
		}
		if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
			continue
		}
		root := doc.Content[0]
		if root.Kind != yaml.MappingNode {
			continue
		}
		for _, ku := range catalogueKeyUnits(root) {
			cat.keyUnits[ku] = true
		}
		for cmd, val := range catalogueDefaults(root) {
			if cat.defaults[cmd] == nil {
				cat.defaults[cmd] = map[string]bool{}
			}
			cat.defaults[cmd][val] = true
		}
	}
	return cat, nil
}

// catalogueKeyUnits returns the merge-unit key paths present in one preset
// config's top-level mapping (OD5 granularity), matching the key paths the merge
// planner computes for candidate insertions.
func catalogueKeyUnits(root *yaml.Node) []string {
	var out []string
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i].Value
		val := root.Content[i+1]
		// The top-level key itself is a unit (a wholly-absent section is added
		// whole; present here means it has shipped).
		out = append(out, key)
		switch key {
		case "adapters":
			if val.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(val.Content); j += 2 {
				command := val.Content[j].Value
				cmdMap := val.Content[j+1]
				if cmdMap.Kind != yaml.MappingNode {
					continue
				}
				for k := 0; k+1 < len(cmdMap.Content); k += 2 {
					name := cmdMap.Content[k].Value
					out = append(out, "adapters."+command+"."+name)
				}
			}
		case "defaults":
			if val.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(val.Content); j += 2 {
				out = append(out, "defaults."+val.Content[j].Value)
			}
		case "triage":
			if val.Kind != yaml.MappingNode {
				continue
			}
			if mappingValue(val, "values") != nil {
				out = append(out, "triage.values")
			}
		}
	}
	return out
}

// catalogueDefaults returns the defaults.<command> -> value pairs in one preset
// config (OD7).
func catalogueDefaults(root *yaml.Node) map[string]string {
	out := map[string]string{}
	defaults := mappingValue(root, "defaults")
	if defaults == nil || defaults.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(defaults.Content); i += 2 {
		cmd := defaults.Content[i].Value
		valNode := defaults.Content[i+1]
		if valNode.Kind == yaml.ScalarNode {
			out[cmd] = valNode.Value
		}
	}
	return out
}

// defaultPresetCatalogue is the package-level OD6/OD7 catalogue built from EVERY
// embedded snapshot (all presets merged). It is retained for callers that are not
// preset-scoped; the merge planner uses the per-preset catalogue below (ENH-237 OD7/OD8).
var defaultPresetCatalogue = mustBuildEmbeddedCatalogue()

// activePresetCatalogue is the all-preset catalogue the merge planner falls back to
// when no preset is known (should not happen on the force routes that consult it).
// Tests may swap it to inject a controlled key-unit / default history and then restore it.
var activePresetCatalogue = defaultPresetCatalogue

// embeddedPresetCatalogues holds one catalogue per preset family (manual, bats,
// playwright), each built from ONLY that preset's embedded snapshots. ENH-237 OD7/OD8
// scope "shipped before" and the stale-default notes to the project's own preset, so a
// value that was only ever another preset's default no longer triggers a note (fixes
// BUG-227 D1). Tests may swap this map to inject a controlled per-preset history (AC14).
var embeddedPresetCatalogues = mustBuildPerPresetCatalogues()

// activePerPresetCatalogues is the per-preset catalogue registry the merge planner uses.
// A test may swap it and restore it to prove the per-preset difference (AC14).
var activePerPresetCatalogues = embeddedPresetCatalogues

// activeCatalogueForPreset returns the OD7/OD8 catalogue scoped to one preset. An
// unknown preset (e.g. a made-up test preset with no registered history) yields an
// empty catalogue, so every shipped key counts as new for it (AC14).
func activeCatalogueForPreset(preset string) *presetCatalogue {
	if preset != "" {
		if c, ok := activePerPresetCatalogues[preset]; ok {
			return c
		}
		return emptyPresetCatalogue()
	}
	// No preset known: fall back to the all-preset catalogue (pre-ENH-237 behaviour).
	return activePresetCatalogue
}

// emptyPresetCatalogue returns a catalogue with no shipped keys or defaults.
func emptyPresetCatalogue() *presetCatalogue {
	return &presetCatalogue{keyUnits: map[string]bool{}, defaults: map[string]map[string]bool{}}
}

// presetFamilyFromSnapshot extracts the preset family from a snapshot filename such
// as "bats-v0.4.1.yaml" -> "bats". It splits on the first "-v".
func presetFamilyFromSnapshot(name string) string {
	if i := strings.Index(name, "-v"); i > 0 {
		return name[:i]
	}
	return ""
}

func readEmbeddedPresetSnapshots() map[string][]byte {
	entries, err := priorPresetsFS.ReadDir("priorversions/presets")
	if err != nil {
		panic("scaffold: reading embedded preset catalogue: " + err.Error())
	}
	files := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, rerr := priorPresetsFS.ReadFile("priorversions/presets/" + e.Name())
		if rerr != nil {
			panic("scaffold: reading embedded preset catalogue file " + e.Name() + ": " + rerr.Error())
		}
		files[e.Name()] = data
	}
	return files
}

func mustBuildEmbeddedCatalogue() *presetCatalogue {
	cat, berr := buildPresetCatalogue(readEmbeddedPresetSnapshots())
	if berr != nil {
		panic("scaffold: building embedded preset catalogue: " + berr.Error())
	}
	return cat
}

// mustBuildPerPresetCatalogues groups the embedded snapshots by preset family and
// builds one catalogue per family (ENH-237 OD7/OD8).
func mustBuildPerPresetCatalogues() map[string]*presetCatalogue {
	byPreset := map[string]map[string][]byte{}
	for name, data := range readEmbeddedPresetSnapshots() {
		family := presetFamilyFromSnapshot(name)
		if family == "" {
			continue
		}
		if byPreset[family] == nil {
			byPreset[family] = map[string][]byte{}
		}
		byPreset[family][name] = data
	}
	out := map[string]*presetCatalogue{}
	for family, files := range byPreset {
		cat, err := buildPresetCatalogue(files)
		if err != nil {
			panic("scaffold: building per-preset catalogue for " + family + ": " + err.Error())
		}
		out[family] = cat
	}
	return out
}
