package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// GuidanceConfig maps command names to their "Next" body text.
type GuidanceConfig map[string]string

// LoadGuidance reads .gtms/guidance.yaml from the project root.
// If the file is missing or malformed, it returns built-in defaults.
func LoadGuidance(projectRoot string) GuidanceConfig {
	path := filepath.Join(projectRoot, ".gtms", "guidance.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultGuidance()
	}

	var cfg GuidanceConfig
	if err := yamldecode.Unmarshal(data, &cfg); err != nil {
		return DefaultGuidance()
	}

	// BUG-216: yaml.Unmarshal returns no error and leaves cfg nil for a document
	// with no content (comments only, empty file, "null", "~", whitespace only, or
	// a lone "---"). Treat that like an empty mapping so the per-key fallback below
	// fills every default instead of panicking on a write to a nil map.
	if cfg == nil {
		cfg = GuidanceConfig{}
	}

	// Per-key fallback: fill missing keys from compiled defaults so new
	// guidance keys (e.g. "prime") are available even when a user-customised
	// guidance.yaml omits them. User values win; defaults fill gaps.
	defaults := DefaultGuidance()
	for k, v := range defaults {
		if _, ok := cfg[k]; !ok {
			cfg[k] = v
		}
	}

	return cfg
}

// DefaultGuidance returns the compiled-in fallback guidance config.
//
// BUG-252 Decision 7: the built-in text is plain ASCII (`--`, never U+2014), so the
// text printed when a project has no guidance file matches the scaffolded file line for
// line, apart from the `create` block's Tip line which lives only in the scaffolded file.
// Decision 6: the `create` block says "stamp" (not "record"); only `gtms execute` records.
// For the `prime` and `create` commands the printed hint is worked out from the adapter
// that ran (see internal/cli/guidance_hints.go); these values are the built-in forms used
// for the person/manual path and are what the recogniser treats as shipped text.
func DefaultGuidance() GuidanceConfig {
	return GuidanceConfig{
		"init": "gtms init --demo               -- seed demo data for learning the pipeline\n" +
			"or\n" +
			"gtms create <folder>           -- create a test case skeleton to fill in\n",
		"create": "gtms status <folder>           -- see your test cases in the pipeline\n" +
			"or\n" +
			"gtms prime <tc-id> --framework manual   -- stamp a manual result template\n",
		"prime": "gtms execute <tc-id> --adapter manual-execute  -- record the manual test result\n" +
			"gtms status <tc-id>                            -- see detail for this test case\n",
		"automate": "gtms execute <tc-id>           -- run the automated test\n" +
			"gtms status <tc-id>            -- see detail for this test case\n",
		"execute": "gtms status                    -- see the pipeline dashboard\n" +
			"gtms gaps                      -- check for coverage gaps\n",
	}
}

// RawGuidanceBlock returns the user's raw text for a command key from the project's
// .gtms/guidance.yaml, and whether that key was present in the file. Unlike LoadGuidance
// it does NOT merge in compiled defaults, so the caller can tell a user-written block from
// an absent one (BUG-252 Decision 6: a block judged separately as shipped vs edited).
//
// A missing, unreadable or unparseable file, and every empty-document form BUG-216 lists
// (empty, whitespace-only, comment-only, "null", "~", "---"), all return ("", false): the
// block then behaves as no file, which the caller re-works into the adapter-aware hint.
func RawGuidanceBlock(projectRoot, command string) (string, bool) {
	path := filepath.Join(projectRoot, ".gtms", "guidance.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var cfg GuidanceConfig
	if err := yamldecode.Unmarshal(data, &cfg); err != nil {
		return "", false
	}
	if cfg == nil {
		return "", false
	}
	v, ok := cfg[command]
	return v, ok
}

// normalizeGuidanceBlock reduces a guidance block to the comparison form used by the
// shipped-text recogniser. BUG-252 Decision 6 forgives exactly four differences and NO
// others, so only those are applied here: CRLF/CR line endings become LF; a long dash
// (U+2014) becomes `--`; trailing spaces/tabs on each line are removed; and trailing empty
// lines (the YAML block scalar's final newline) are dropped.
//
// It deliberately preserves internal spacing, leading spaces and leading blank lines, and
// keeps the `<tc-id>` token literal and the whole comment intact. So a block with changed
// internal spacing, a real id in place of `<tc-id>`, or an added/changed trailing word is
// the user's and is printed verbatim (REV-403 CODEX-002; e.g. manual-prime-wording
// tc-3dc0b1f6's sentinel block, and the person-prime lines a real project renders).
func normalizeGuidanceBlock(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	out := make([]string, 0, 8)
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.ReplaceAll(ln, "\u2014", "--")
		ln = strings.TrimRight(ln, " \t")
		out = append(out, ln)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// shippedGuidanceLines returns the normalised lines of the compiled-in block for command,
// so the recogniser's expected spacing is sourced from one place (and TR-001's test keeps
// that one place byte-identical to the scaffolded file).
func shippedGuidanceLines(command string) []string {
	return normalizeGuidanceBlock(DefaultGuidance()[command])
}

// IsShippedPrimeText reports whether s is a `prime` guidance block GTMS has shipped (the one
// manual-execute two-line form, in any release since v0.2.0 -- the only differences allowed
// are those normalizeGuidanceBlock forgives). BUG-252 Decision 6; REV-403 CODEX-002.
func IsShippedPrimeText(s string) bool {
	return equalLines(normalizeGuidanceBlock(s), shippedGuidanceLines("prime"))
}

// IsShippedCreateText reports whether s is a `create` guidance block GTMS has shipped since
// v0.2.0: the built-in three lines (the person-prime line saying either "record a manual
// test result" from v0.2.0/v0.4.1 or "stamp a manual result template" from this fix), with
// an optional Tip line. The Tip's adapters folder must be `gtms` or the project's own GTMS
// folder (gtmsParent) and nothing else -- a Tip pointed anywhere else is the user's edit
// (REV-403 CODEX-001). gtmsParent is the project's current parent folder (layout.ParentDir).
func IsShippedCreateText(s, gtmsParent string) bool {
	lines := normalizeGuidanceBlock(s)
	if len(lines) != 3 && len(lines) != 4 {
		return false
	}
	base := shippedGuidanceLines("create") // the three built-in lines, with "stamp"
	if len(base) != 3 {
		return false
	}
	if lines[0] != base[0] || lines[1] != base[1] {
		return false
	}
	// The person-prime line, in this fix's "stamp" wording or the older "record" wording.
	l2record := strings.Replace(base[2],
		"-- stamp a manual result template", "-- record a manual test result", 1)
	if lines[2] != base[2] && lines[2] != l2record {
		return false
	}
	if len(lines) == 4 && !isShippedCreateTip(lines[3], gtmsParent) {
		return false
	}
	return true
}

// isShippedCreateTip reports whether line is a shipped create Tip line. The adapters folder
// is restricted to `gtms` or the project's own GTMS folder; the script is create-skeleton.sh
// (v0.2.0) or manual-create-script.sh (since). Any other prefix -- unrelated, nested,
// absolute or traversal-like -- is the user's edit (REV-403 CODEX-001).
func isShippedCreateTip(line, gtmsParent string) bool {
	folders := []string{"gtms"}
	if gtmsParent != "" && gtmsParent != "gtms" {
		folders = append(folders, gtmsParent)
	}
	for _, f := range folders {
		for _, script := range []string{"create-skeleton.sh", "manual-create-script.sh"} {
			if line == "Tip: edit "+f+"/adapters/"+script+" to customise the test case template" {
				return true
			}
		}
	}
	return false
}

// equalLines reports whether two slices of lines are identical.
func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
