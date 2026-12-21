package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/output"
)

// reservedFrameworkFlagsByCommand lists, per command that treats a framework as a stored
// name, the flag(s) whose value must not be the reserved word `agent` (ENH-275 Decision 10).
// gtms status and gtms map are deliberately absent: `agent` is a valid filter word there.
var reservedFrameworkFlagsByCommand = map[string][]string{
	"automate": {"framework"},
	"execute":  {"framework"},
	"prime":    {"framework"},
	"link":     {"framework"},
	"import":   {"framework"},
	"triage":   {"framework"},
	"gaps":     {"framework"},
	"compare":  {"framework-a", "framework-b"},
}

// refuseReservedFrameworkPreRun refuses `--framework agent` (and compare's --framework-a/-b)
// for the write/other commands from the ALREADY-PARSED flags, before the root persistent
// pre-run performs any filesystem migration (CODEX-001). Cobra parses flags before
// PersistentPreRunE, so the values are available here; running this before the migration
// section guarantees a refusal mutates nothing on disk (AC11/AC12). The per-command RunE
// guards remain as defense in depth.
func refuseReservedFrameworkPreRun(cmd *cobra.Command) error {
	names, ok := reservedFrameworkFlagsByCommand[cmd.Name()]
	if !ok {
		return nil
	}
	// BUG-266: collect every one of this command's framework flag(s) and refuse in ONE place,
	// so compare's two flags give a single refusal that can name both (Decisions 1-3). The seven
	// single-`--framework` commands collect one flag and keep their advice (Decision 4).
	flags := make([]reservedFrameworkFlag, 0, len(names))
	for _, flagName := range names {
		f := cmd.Flags().Lookup(flagName)
		if f == nil {
			continue
		}
		flags = append(flags, reservedFrameworkFlag{name: flagName, value: f.Value.String()})
	}
	return refuseReservedFrameworkFlags(flags...)
}

// refuseReservedFramework refuses a single --framework value that names the reserved word
// `agent` (ENH-275 Decision 10). Every write and other command treats a framework as a stored
// name, and `agent` is not a stored framework -- it is a filter word for gtms status / gtms map
// only, selecting the results an agent recorded. An agent's results are stored under the
// framework `manual`, so the message points there.
//
// It is the per-command RunE guard for the seven commands whose flag is `--framework` (automate,
// execute, prime, link, import, triage, gaps), so its advice names `--framework` (BUG-266
// Decision 4). It delegates to refuseReservedFrameworkFlags, the one place the refusal is built.
// Callers place it at an early point in RunE, before any task file, handoff, record or other
// file is written, so a refusal changes nothing on disk (AC11, AC12).
func refuseReservedFramework(value string) error {
	return refuseReservedFrameworkFlags(reservedFrameworkFlag{name: "framework", value: value})
}

// reservedFrameworkFlag pairs a framework flag's CLI name (without the leading dashes) with the
// value it was given on this invocation.
type reservedFrameworkFlag struct {
	name  string
	value string
}

// refuseReservedFrameworkFlags refuses when ANY of the given flags holds the reserved word
// `agent` (ENH-275 Decision 10; BUG-266 Decisions 1-3). It prints ONE message on stderr whose
// second line names every flag that was given the word -- so compare's two flags give a single
// refusal that can name both -- and returns a displayed error (exit 1), having printed nothing
// on stdout. It returns nil when no flag is reserved and the caller proceeds. Both the shared
// pre-run check and compare's own RunE check call it, so the two stay in step (Decision 3). The
// message is built here, not in any command file (CLAUDE.md rule 1).
func refuseReservedFrameworkFlags(flags ...reservedFrameworkFlag) error {
	var named []string
	for _, f := range flags {
		if config.IsReservedFrameworkName(f.value) {
			named = append(named, "--"+f.name)
		}
	}
	if len(named) == 0 {
		return nil
	}
	msg := "an agent's results are recorded under the framework 'manual', not 'agent'."
	output.Errorf(msg, reservedFrameworkAdvice(named))
	return output.AsDisplayed(errors.New(msg))
}

// reservedFrameworkAdvice builds the second line of the refusal, naming each flag that was given
// the reserved word (BUG-266 Decisions 1-2): "Use --framework manual to work with an agent's
// results." for one flag, and "Use --framework-a manual and --framework-b manual to work with an
// agent's results." for two. The flags arrive in their registered order, so compare always reads
// --framework-a before --framework-b whatever the CLI typing order.
func reservedFrameworkAdvice(flags []string) string {
	parts := make([]string, len(flags))
	for i, f := range flags {
		parts[i] = f + " manual"
	}
	return "Use " + strings.Join(parts, " and ") + " to work with an agent's results."
}
