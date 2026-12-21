package cli

import (
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// BUG-252: the "Next:" hint after `gtms prime` and `gtms create` follows the adapter that
// ran (and, for prime, the --run label), instead of a single static block chosen by command
// name. A user-edited guidance block is printed verbatim; a block whose text GTMS shipped is
// re-worked here. See the BUG-252 Owner Decisions for the governing contract.

// The person/manual prime lines, kept byte for byte as earlier builds printed them so that a
// person's prime with no run is unchanged (BUG-252 Decision 1, AC5). ASCII (Decision 7).
const (
	primeManualExecuteLine = "gtms execute <tc-id> --adapter manual-execute  -- record the manual test result"
	primeManualStatusLine  = "gtms status <tc-id>                            -- see detail for this test case"
)

// The create block's fixed first two lines (BUG-252 Decision 5: left as they are).
const createStatusLine = "gtms status <folder>           -- see your test cases in the pipeline"

// classifyPrime maps a prime adapter name to the execute adapter named in the hint and the
// body/hint wording class (BUG-252 Decision 1). GTMS does not guess the partner of a prime
// adapter it does not know, so any other name is "own" with a literal <execute-adapter>
// placeholder. The mapping is on the adapter NAME, not its framework.
func classifyPrime(adapter string) (execAdapter, kind string) {
	switch adapter {
	case "agent-prime", "agent-prime-script":
		return "agent-execute", "agent"
	case "manual-prime", "manual-prime-script":
		return "manual-execute", "manual"
	default:
		return "<execute-adapter>", "own"
	}
}

// isAgentCreate reports whether a create adapter is one of GTMS's agent create adapters.
func isAgentCreate(adapter string) bool {
	return adapter == "agent-create" || adapter == "agent-create-script"
}

// buildPrimeHint builds the worked-out prime "Next:" body for the adapter that ran and the
// run it was given (BUG-252 Decisions 1-3). The environment is never repeated (Decision 2).
func buildPrimeHint(adapter, run string) string {
	execAdapter, kind := classifyPrime(adapter)

	// Person's prime with no run: byte for byte as before (Decision 1, AC5).
	if kind == "manual" && run == "" {
		return primeManualExecuteLine + "\n" + primeManualStatusLine
	}

	runPart := ""
	if run != "" {
		runPart = " --run " + run
	}

	execCmd := "gtms execute <tc-id> --adapter " + execAdapter + runPart
	var comment string
	switch kind {
	case "agent":
		// Decision 3: a literal placeholder for the agent's name; a value given to
		// `gtms prime --executed-by` is NOT echoed here.
		execCmd += ` --executed-by "<name>"`
		comment = "record the agent's result"
	case "manual":
		comment = "record the manual test result"
	default:
		comment = "record the result"
	}
	statusCmd := "gtms status <tc-id>" + runPart
	// TR-001: column-align the `--` of the two lines, two spaces after the longer command,
	// as the person's no-run block and the record's Expected Behaviour show. The comparison
	// in the ten specs collapses runs of spaces, so this is cosmetic there.
	return alignTwoLineHint(execCmd, "-- "+comment, statusCmd, "-- see detail for this test case")
}

// alignTwoLineHint joins two "command  -- comment" lines so their `--` columns line up: the
// longer command gets two trailing spaces before its comment, the shorter one is padded to
// the same column.
func alignTwoLineHint(cmd1, comment1, cmd2, comment2 string) string {
	dashCol := len(cmd1)
	if len(cmd2) > dashCol {
		dashCol = len(cmd2)
	}
	dashCol += 2
	line1 := cmd1 + strings.Repeat(" ", dashCol-len(cmd1)) + comment1
	line2 := cmd2 + strings.Repeat(" ", dashCol-len(cmd2)) + comment2
	return line1 + "\n" + line2
}

// The create block's third line on a project whose automate default is for a script
// framework (BUG-276 Decisions 2 and 3): the words of the status hint, with its `--` under
// the `--` of createStatusLine (ten spaces after `<tc-id>`). ASCII.
const createAutomateLine = "gtms automate <tc-id>          -- automate a test case"

// createHintNamesAutomate reports whether the create block should offer `gtms automate`
// (BUG-276 Decision 1): only when defaults.automate is set, is not `manual-prime`, and the
// framework of the adapter it names is not `manual` (no framework, and no entry, count as
// not manual). In every other case -- no configuration, no automate default, a manual
// automate default -- the block is what it was before. This is the half of
// shouldRewriteToPrime that applies when an automate default is set; its rules for a
// project with no automate default are deliberately not used here.
func createHintNamesAutomate() bool {
	cfg := GetConfig()
	if cfg == nil {
		return false
	}
	automateDefault := cfg.Defaults["automate"]
	if automateDefault == "" || automateDefault == "manual-prime" {
		return false
	}
	return config.DefaultFramework(cfg) != "manual"
}

// buildCreateHint builds the worked-out create "Next:" body for the adapter that ran
// (BUG-252 Decision 5). tip is the create block's Tip line carried from the project's
// guidance file (empty for the agent path and when the file has none; the built-in text
// never had one).
//
// BUG-276: on a project whose automate default is for a script framework, every create
// adapter gets the automate line instead of a prime line (Decision 4). The Tip keeps
// BUG-252's rule: carried for a create adapter that is not an agent one, none after an
// agent create (Decision 5).
func buildCreateHint(adapter, tip string) string {
	lines := []string{createStatusLine, "or"}
	if createHintNamesAutomate() {
		lines = append(lines, createAutomateLine)
		if !isAgentCreate(adapter) && tip != "" {
			lines = append(lines, tip)
		}
		return strings.Join(lines, "\n")
	}
	if isAgentCreate(adapter) {
		lines = append(lines,
			`gtms prime <tc-id> --adapter agent-prime --run <name>  -- stamp an agent result template`)
	} else {
		// TR-001 / Decision 7: the person line matches the scaffolded create line exactly
		// (three spaces before `--`), so the no-file hint is byte-identical to the shipped
		// file's block apart from the Tip line.
		lines = append(lines,
			"gtms prime <tc-id> --framework manual   -- stamp a manual result template")
		if tip != "" {
			lines = append(lines, tip)
		}
	}
	return strings.Join(lines, "\n")
}

// primeNextBody returns the "Next:" body to print after a prime. If the project's guidance
// file has a `prime` block the user edited (not shipped text), it is returned verbatim
// (BUG-252 Decision 6); otherwise the adapter-aware hint is worked out.
func primeNextBody(projectRoot, adapter, run string) string {
	if raw, present := config.RawGuidanceBlock(projectRoot, "prime"); present && !config.IsShippedPrimeText(raw) {
		return raw
	}
	return buildPrimeHint(adapter, run)
}

// createNextBody returns the "Next:" body to print after a create. An edited `create` block
// is returned verbatim; otherwise the adapter-aware hint is worked out, carrying forward the
// file's Tip line for the person/own path when the file has one (BUG-252 Decisions 5 and 6).
// The edited-block check stays first, ahead of any look at the configuration (BUG-276), so
// an edited block and `create: ""` return exactly as before.
func createNextBody(projectRoot, adapter string) string {
	raw, present := config.RawGuidanceBlock(projectRoot, "create")
	if present && !config.IsShippedCreateText(raw, layout.ParentDir()) {
		return raw
	}
	tip := ""
	if present {
		tip = extractTipLine(raw)
	}
	return buildCreateHint(adapter, tip)
}

// extractTipLine returns the first "Tip:" line of a guidance block, with CRLF and trailing
// whitespace stripped, or "" if there is none. The line (and so its path) is carried from
// the project's file unchanged (BUG-252 Decision 5: "with the path the file gives").
func extractTipLine(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	for _, ln := range strings.Split(raw, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "Tip:") {
			return strings.TrimRight(ln, " \t")
		}
	}
	return ""
}
