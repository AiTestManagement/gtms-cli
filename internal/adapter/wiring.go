// CON-023 / ENH-145 wiring bridge for automate + link writes.
//
// This file owns two pieces glued to the adapter layer:
//
//   - ResolveCanonicalExecuteAdapter: maps (config, framework) → canonical
//     execute adapter name. Wiring records carry the EXECUTE adapter, not
//     the automate or link operation's own adapter, so a later `gtms
//     execute` reads the wiring and picks the right runner. (CON-023 Q#19.)
//
//   - WriteAutomateWiring: called at the end of a successful `gtms automate`
//     (or the manual-execute error path). Computes testcase-hash and
//     artefact-hash, resolves the canonical execute adapter, and writes a
//     six-field wiring record via internal/wiring. Replaces the legacy
//     pipeline.BuildAutomationRecord call on the automate code path.
package adapter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/fileguard"
	gitpkg "github.com/aitestmanagement/gtms-cli/internal/git"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/pipeline"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/task"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// MissingExecuteAdapterError is returned by ResolveCanonicalExecuteAdapter
// when no configured execute adapter matches the requested framework. It
// carries the requested framework and the configured execute-adapter
// inventory so a CLI caller can render command-specific guidance without
// brittle string matching (BUG-171). The adapter layer stays generic: no
// command-specific recovery text lives here (this error is shared with
// gtms link and every other canonical-resolver caller).
type MissingExecuteAdapterError struct {
	Framework  string
	Configured map[string]*config.AdapterConfig
}

// Error keeps the stable lowercase substring "no execute adapter configured
// for framework" that lower-level regression tests pin, and uses ASCII "--"
// (no em-dash) per the repo typography rule.
func (e *MissingExecuteAdapterError) Error() string {
	return fmt.Sprintf(
		"no execute adapter configured for framework %q -- add one in gtms.config under adapters.execute with `framework: %s` (configured: %s)",
		e.Framework, e.Framework, describeExecuteAdapters(e.Configured))
}

// ConfiguredAdapters renders the configured execute-adapter inventory
// ("name(framework=fw), ...") for command-specific CLI presentation.
func (e *MissingExecuteAdapterError) ConfiguredAdapters() string {
	return describeExecuteAdapters(e.Configured)
}

// ResolveCanonicalExecuteAdapter returns the canonical execute adapter name
// for the given framework, following the algorithm pinned by
// PRP-ENH-145-146-147 §"Task 4 DECISION":
//
//  1. Single-default fast path: if defaults.execute is set, points at an
//     execute adapter, and that adapter's framework matches → return it.
//  2. Framework filter: collect all execute adapters whose framework matches.
//     One match → return it. Multiple matches → prefer the project default
//     if it's in the set; otherwise return lexically-first (deterministic).
//  3. No match → error naming the framework and listing the configured
//     execute adapters.
//
// The third return value is the list of qualifying matches found during
// the framework filter; callers may surface it in a "fell back to X
// because of Y, Z also matched" diagnostic. Empty when the fast path
// succeeded or when no adapters matched.
func ResolveCanonicalExecuteAdapter(cfg *config.Config, framework string) (string, []string, error) {
	if cfg == nil {
		return "", nil, errors.New("config is required to resolve canonical execute adapter")
	}
	if framework == "" {
		return "", nil, errors.New("framework is required to resolve canonical execute adapter")
	}

	executeAdapters := cfg.Adapters["execute"]

	// Step 1: single-default fast path.
	// ENH-191: use inherent effective framework (config field, else adapter-name
	// fallback) so an adapter with empty framework: can match when its name
	// equals the requested framework. All four Mode 3 reserved names are
	// excluded -- they are dispatched by name before wiring lookup
	// (execute.go), so wiring cannot select them.
	if d := cfg.Defaults["execute"]; d != "" && !IsMode3ExecuteAdapterName(d) {
		if ac, ok := executeAdapters[d]; ok && ac != nil {
			candidateFramework := ac.Framework
			if candidateFramework == "" {
				candidateFramework = d // adapter-name fallback
			}
			if candidateFramework == framework {
				return d, nil, nil
			}
		}
	}

	// Step 2: framework filter.
	// ENH-191: inherent effective framework. Mode 3 names excluded
	// (all four -- see mode3.go).
	var matches []string
	for name, ac := range executeAdapters {
		if ac == nil {
			continue
		}
		if IsMode3ExecuteAdapterName(name) {
			continue
		}
		candidateFramework := ac.Framework
		if candidateFramework == "" {
			candidateFramework = name // adapter-name fallback
		}
		if candidateFramework == framework {
			matches = append(matches, name)
		}
	}
	sort.Strings(matches)

	switch len(matches) {
	case 0:
		return "", nil, &MissingExecuteAdapterError{Framework: framework, Configured: executeAdapters}
	case 1:
		return matches[0], nil, nil
	default:
		if d := cfg.Defaults["execute"]; d != "" {
			for _, m := range matches {
				if m == d {
					return d, matches, nil
				}
			}
		}
		// Deterministic fallback: lexically-first wins.
		return matches[0], matches, nil
	}
}

// describeExecuteAdapters renders the configured execute adapters as a
// human-readable list "name(framework=fw)" so the error diagnostic shows
// the user exactly what's available and which framework each one declares.
func describeExecuteAdapters(adapters map[string]*config.AdapterConfig) string {
	if len(adapters) == 0 {
		return "<none configured>"
	}
	names := make([]string, 0, len(adapters))
	for name := range adapters {
		names = append(names, name)
	}
	sort.Strings(names)

	out := ""
	for i, name := range names {
		fw := ""
		if ac := adapters[name]; ac != nil {
			fw = ac.Framework
		}
		if fw == "" {
			fw = "<no framework>"
		}
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%s(framework=%s)", name, fw)
	}
	return out
}

// WriteAutomateWiring is the post-`gtms automate` writer that replaces
// pipeline.BuildAutomationRecord on the wiring code path. It runs after a
// successful automate task (or the manual-execute error path) and writes a
// six-field wiring record to gtms/automation/wiring/.
//
// Inputs:
//
//   - cfg: project config, used to resolve the canonical execute adapter.
//   - tf:  the completed automate task file (carries TC ID + framework).
//   - rc:  the result contract (carries the produced artefact path).
//
// Skip conditions (return nil warnings, no error, no wiring written):
//
//   - tf.Type != "automate"               — only automate writes wiring here
//   - tf.Framework == "manual"            — manual-only TCs have no wiring
//     (CON-023 Q#12 / Edge Case 1)
//   - rc.Artefact == ""                   — skeleton / dry-run / trial-run
//     produced nothing to wire
//   - rc.Status != "complete"             — failures don't write wiring;
//     the user re-runs or triages
//
// Returns warnings the caller should surface to the user. The canonical
// adapter resolver may pick a deterministic lexical fallback when multiple
// execute adapters match the framework; in that case it returns the list
// of candidate matches and WriteAutomateWiring emits a one-line warning
// naming the chosen adapter and the competing matches so the user can
// pin a default in gtms.config if the implicit choice is wrong.
//
// Hash computation is best-effort but the wiring file's six-field
// non-empty invariant is enforced: if a hash cannot be computed (spec
// missing, artefact unreadable), an error is returned and no wiring is
// written.
// isBuiltinAutomateAdapter reports whether the adapter name is one of the
// Tier 0 built-in automate adapters that may write PendingArtefactHash
// (ENH-151). Used to scope the self-skip in WriteAutomateWiring.
func isBuiltinAutomateAdapter(name string) bool {
	return builtinActionAdapters["automate"][name]
}

// ENH-191: return value extended to (adapterName, warnings, error) so callers
// can emit the wiring-time report "Execute adapter for wiring: <name>".
func WriteAutomateWiring(projectRoot string, cfg *config.Config, tf *task.TaskFile, rc *result.ResultContract, owner *testcase.Owner) (string, []string, error) {
	if tf == nil || rc == nil {
		return "", nil, errors.New("task file and result contract are required")
	}
	if tf.Type != "automate" {
		return "", nil, nil
	}
	if tf.Framework == "" {
		return "", nil, errors.New("task file is missing framework; cannot write wiring without it")
	}
	if tf.Framework == "manual" {
		return "", nil, nil
	}
	if rc.Artefact == "" {
		return "", nil, nil
	}
	if rc.Status != "complete" {
		return "", nil, nil
	}

	// ENH-151: avoid double-writing the wiring that BuiltinAutomate just
	// wrote with PendingArtefactHash. BuiltinAutomate writes wiring
	// internally; the handleSyncResult path then calls WriteAutomateWiring
	// again via buildPipelineRecords. Without this guard, the second write
	// would overwrite pending with a real hash computed from the empty
	// skeleton — defeating the sentinel design.
	//
	// The skip is intentionally narrow: only the built-in Tier 0 automate
	// adapters (agent-automate / manual-automate) ever produce pending
	// wiring, and we additionally require the existing wiring's artefact
	// path to match the current call's artefact. A Tier 1/2 adapter run
	// that targets the same (TC, framework) — possibly at a different
	// artefact path — must write its own wiring; otherwise the wiring
	// would be stuck pointing at the stale built-in skeleton.
	if isBuiltinAutomateAdapter(tf.Adapter) {
		existing, _, findErr := wiring.Find(projectRoot, tf.Target, tf.Framework)
		if findErr == nil && existing != nil &&
			wiring.IsPendingArtefactHash(existing.ArtefactHash) &&
			existing.Artefact == filepath.ToSlash(rc.Artefact) {
			// ENH-191 AC7: the wiring-time report must fire on the Tier 0
			// built-in automate writer too. BuiltinAutomate already wrote the
			// pending wiring, so we skip the re-write (preserving the sentinel)
			// but still return the adapter it stamped so the caller's verbose
			// "Execute adapter for wiring: <name>" report is emitted. Returning
			// "" here silently dropped the report on the built-in path.
			return existing.Adapter, nil, nil
		}
	}

	// Resolve canonical execute adapter -- wiring.adapter is the runner,
	// NOT the automate adapter that produced the artefact.
	executeAdapter, matches, err := ResolveCanonicalExecuteAdapter(cfg, tf.Framework)
	if err != nil {
		return "", nil, fmt.Errorf("resolving canonical execute adapter for wiring: %w", err)
	}

	var warnings []string
	if w := CanonicalFallbackWarning(executeAdapter, matches, tf.Framework); w != "" {
		warnings = append(warnings, w)
	}

	// Compute testcase-hash from the spec the caller RESOLVED as the owner
	// (ADR-024 s5). The wiring record's testcase-hash is the drift baseline for
	// every later execute, so it has to be the hash of the exact spec this run was
	// about -- not whatever a fresh lookup of the bare id would land on.
	specAbs := testcase.OwnerAbsFor(projectRoot, owner)
	if specAbs == "" {
		return "", warnings, fmt.Errorf("resolving test case spec for wiring: no resolved owner for %s", tf.Target)
	}
	testCaseHash, err := pipeline.HashFile(specAbs)
	if err != nil {
		return "", warnings, fmt.Errorf("hashing test case spec for wiring: %w", err)
	}

	// BUG-057: containment check on the adapter-produced artefact path
	// before hashing or writing wiring. A misbehaving or hostile adapter
	// must not be able to plant a wiring record that points outside
	// projectRoot. ResolveUnderRoot normalises absolute-inside-root paths
	// to project-relative slash form; wiring never stores absolute paths.
	absArtefact, storedArtefact, safeErr := pathsafe.ResolveUnderRoot(projectRoot, rc.Artefact)
	if safeErr != nil {
		return "", warnings, fmt.Errorf("unsafe artefact path for wiring: %w", safeErr)
	}

	// Compute artefact-hash from the produced artefact.
	artefactHash, err := pipeline.HashFile(absArtefact)
	if err != nil {
		return "", warnings, fmt.Errorf("hashing artefact for wiring: %w", err)
	}

	rec := &wiring.WiringRecord{
		TestCase:     tf.Target,
		TestCaseHash: testCaseHash,
		Framework:    tf.Framework,
		Adapter:      executeAdapter,
		Artefact:     storedArtefact,
		ArtefactHash: artefactHash,
	}
	if _, err := wiring.Write(projectRoot, rec); err != nil {
		return "", warnings, err
	}
	return executeAdapter, warnings, nil
}

// CanonicalFallbackWarning renders a one-line user-facing warning when
// ResolveCanonicalExecuteAdapter picked an execute adapter from a list of
// multiple framework-matching candidates (the deterministic
// lexical-or-default fallback). Returns "" when the resolver took the
// single-default fast path or there was only one match — in those cases
// the choice is unambiguous and no warning is warranted.
//
// Exported so internal/link can emit the same wording for the link path;
// keep the diagnostic copy in one place so future tweaks don't drift
// between the two callers (CON-023 / ENH-145 review-fix).
//
// matches is the candidate list returned by ResolveCanonicalExecuteAdapter:
// empty/len==1 → no warning; len>=2 → fallback was used.
func CanonicalFallbackWarning(chosen string, matches []string, framework string) string {
	if len(matches) < 2 {
		return ""
	}
	var competing []string
	for _, m := range matches {
		if m != chosen {
			competing = append(competing, m)
		}
	}
	sort.Strings(competing)
	return fmt.Sprintf(
		"Multiple execute adapters match framework %q: wiring was written with adapter %q (also matched: %s). Pin a default in gtms.config (defaults.execute) to suppress this warning.",
		framework, chosen, strings.Join(competing, ", "))
}

// FinalizeAsyncExecuteRun converges the run label on a completed or errored ASYNCHRONOUS
// execute before the task is finalised (ENH-240 Decision 9 / AC12b / CODEX-002). GTMS owns
// the handoff run key, so an async adapter that rewrote the handoff with a run of its own
// cannot change the recorded run: the handoff's run is overwritten with the task's
// effective run (tf.Run), or the key is deleted when tf.Run is empty, and that is persisted
// to the handoff HERE -- before the task moves or any execution record is written. rc.Run
// is set to the same value so the execution record the caller writes next carries it.
//
// This is the async counterpart of the synchronous Tier 2 restore; keeping it in the
// adapter package (not the CLI) means the run-ownership rule lives in one layer.
func FinalizeAsyncExecuteRun(resultPath string, rc *result.ResultContract, tf *task.TaskFile) error {
	if tf == nil {
		return errors.New("task file is required")
	}
	// CODEX-005 (cycle 2): write the handoff ONLY when the run actually changes, decided
	// from the RAW on-disk run -- so a no-run async execute whose handoff has no run key is
	// never rewritten (and an unwritable handoff then behaves exactly as before ENH-240).
	// The write goes through PersistTerminal (BUG-209 section 9), not a bare result.Update.
	rawRun, rawIsString, present, rerr := result.RawRun(resultPath)
	if rerr == nil {
		if val, change := runUpdateIfChanged(rawRun, rawIsString, present, tf.Run); change {
			if err := PersistTerminal(resultPath, map[string]interface{}{"run": val}, nil); err != nil {
				return err
			}
		}
	} else if tf.Run != "" {
		// The handoff could not be parsed for its raw run; still record the run we own.
		if err := PersistTerminal(resultPath, map[string]interface{}{"run": tf.Run}, nil); err != nil {
			return err
		}
	}
	if rc != nil {
		rc.Run = result.RunLabel(tf.Run)
	}
	return nil
}

// FinalizeAsyncExecuteTimes applies ENH-254's two-times rule when an ASYNCHRONOUS execute
// task completes (the counterpart of the synchronous invoker reconciliation). `now` is the one
// instant GTMS takes as it completes the task: it becomes `completed` on the handoff (GTMS owns
// it, replacing whatever the status script wrote), and it is the reference for the clock
// allowance. executed_at is resolved via resolveExecuteExecutedAt: the status script's own
// executed_at wins when valid, else the --executed-at flag carried on the task (tf.ExecutedAt),
// else none. A bad status-script executed_at turns the result into status:error naming the
// field, with no executed_at stored and completed still GTMS's time; the caller's existing
// error dispatch then moves the task to error/ and writes no execution record, and
// `gtms execute status` still exits 0. With nothing to change it writes nothing.
func FinalizeAsyncExecuteTimes(resultPath string, rc *result.ResultContract, tf *task.TaskFile, now string) error {
	if rc == nil || tf == nil {
		return errors.New("result contract and task file are required")
	}
	updates := map[string]interface{}{}
	if rc.Completed != now {
		rc.Completed = now
		updates["completed"] = now
	}
	nowT, _ := time.Parse(time.RFC3339, now)
	if execAt, eerr := resolveExecuteExecutedAt(resultPath, tf, nowT); eerr != nil {
		rc.Status = "error"
		rc.Result = ""
		rc.Summary = fmt.Sprintf("adapter wrote a bad executed_at: %v", eerr)
		rc.ExecutedAt = ""
		updates["status"] = "error"
		updates["result"] = result.DeleteField
		updates["summary"] = rc.Summary
		updates["executed_at"] = result.DeleteField
	} else if execAt != "" {
		rc.ExecutedAt = result.ExecutedAtLabel(execAt)
		updates["executed_at"] = execAt
	}
	if len(updates) == 0 {
		return nil
	}
	return PersistTerminal(resultPath, updates, nil)
}

// RestoreAsyncTier2Identity puts GTMS's owned identity fields back on an ASYNCHRONOUS
// Tier 2 handoff whose status script may have replaced the contract with only
// status/result/summary (BUG-233 / Decision 2 / AC8 / AC9a). It is the async counterpart
// of the synchronous Tier 2 valid-terminal restore in invoker.go, kept in the adapter
// package so the identity-ownership rule lives in one layer.
//
// It mutates rc -- so the execution/wiring records the caller writes next read GTMS's
// values (the execution record's adapter, AC4) -- and persists the change to the handoff
// through the BUG-209 shared rule (PersistTerminal). command/task/adapter/mode/created are
// GTMS's own; target and, for a task that carries one (automate/execute), framework are put
// back whether the script left them out or wrote other values. The async path otherwise
// keeps whatever the script wrote for target and framework, so without this a status script
// could attribute a result to another test case or framework. With nothing to change it
// writes nothing (AC12), matching FinalizeAsyncExecuteRun.
func RestoreAsyncTier2Identity(resultPath string, rc *result.ResultContract, tf *task.TaskFile, command, adapterName, mode string) error {
	if rc == nil || tf == nil {
		return errors.New("result contract and task file are required")
	}
	updates := map[string]interface{}{}
	if rc.Command != command {
		rc.Command = command
		updates["command"] = command
	}
	if rc.Task != tf.ID {
		rc.Task = tf.ID
		updates["task"] = tf.ID
	}
	if rc.Adapter != adapterName {
		rc.Adapter = adapterName
		updates["adapter"] = adapterName
	}
	if rc.Mode != mode {
		rc.Mode = mode
		updates["mode"] = mode
	}
	if tf.Created != "" && rc.Created != tf.Created {
		rc.Created = tf.Created
		updates["created"] = tf.Created
	}
	if rc.Target != tf.Target {
		rc.Target = tf.Target
		updates["target"] = tf.Target
	}
	if tf.Framework != "" && rc.Framework != tf.Framework {
		rc.Framework = tf.Framework
		updates["framework"] = tf.Framework
	}
	// ENH-274 Decision 5 / AC2a / AC2c: for an async EXECUTE finalised here (possibly by
	// someone else), put the launch name back on the contract. The status script may have
	// replaced the contract with one that holds no name, or written a name of its own; either
	// way the contract ends with the name GTMS worked out at launch (tf.ExecutedBy), or has it
	// removed when none was worked out. The execution record takes the launch name from the
	// task regardless (WriteExecuteResultsFile).
	if command == "execute" {
		ReconcileExecutedBy(resultPath, rc, tf.ExecutedBy, updates)
	}
	// ENH-249 Decision 7 (CLAUDE-002 / CODEX-001): environment is GTMS-owned on execute and
	// prime. Put the effective value worked out at launch (tf.Environment) back, or remove an
	// adapter-written one when GTMS has none, so a plain status read of the async handoff agrees
	// with the committed record. The record takes it from the task regardless.
	if command == "execute" || command == "prime" {
		ReconcileEnvironment(resultPath, rc, tf.Environment, updates)
	}
	if len(updates) == 0 {
		return nil
	}
	return PersistTerminal(resultPath, updates, nil)
}

// ManualEvidenceSaveError is returned by WriteExecuteResultsFile when a manual
// result's evidence copy and its execution record cannot be saved as the
// all-or-nothing pair ENH-265 Decision 5 requires. The caller turns it into a
// HARD execute failure: the task and handoff end as an error and nothing is
// recorded. Path names the file the save failed on (project-relative when it can
// be relativised, else as given).
type ManualEvidenceSaveError struct {
	Path string
	Err  error
}

func (e *ManualEvidenceSaveError) Error() string {
	return fmt.Sprintf("could not save the manual result and its evidence (%s): %v", e.Path, e.Err)
}

func (e *ManualEvidenceSaveError) Unwrap() error { return e.Err }

// AsManualEvidenceSaveError reports whether err is (or wraps) a
// *ManualEvidenceSaveError.
func AsManualEvidenceSaveError(err error) (*ManualEvidenceSaveError, bool) {
	var me *ManualEvidenceSaveError
	if errors.As(err, &me) {
		return me, true
	}
	return nil, false
}

// failPairWriteForTest, when set, fails the paired manual-evidence write at a
// named stage ("record" or "copy") so a Go test can exercise ENH-265 AC8's
// copy-alone and record-alone failures, which the CLI cannot set up (the file
// name carries a task ID chosen during the execute).
var failPairWriteForTest func(stage string) error

// InjectPairWriteFailureForTest installs the failPairWriteForTest hook and
// returns a restore func. Test-only.
func InjectPairWriteFailureForTest(fn func(stage string) error) func() {
	prev := failPairWriteForTest
	failPairWriteForTest = fn
	return func() { failPairWriteForTest = prev }
}

// failPairRemoveForTest, when set, fails the rollback removal of the copy after a
// record-write failure, so a Go test can exercise ENH-265 CODEX-002's "removal
// failed, fold it into the error" path.
var failPairRemoveForTest func() error

// InjectPairRemoveFailureForTest installs the failPairRemoveForTest hook and
// returns a restore func. Test-only.
func InjectPairRemoveFailureForTest(fn func() error) func() {
	prev := failPairRemoveForTest
	failPairRemoveForTest = fn
	return func() { failPairRemoveForTest = prev }
}

// WriteExecuteResultsFile writes the per-test results file at
// gtms/execution/*.results.yaml (ADR-020 / CON-016 / ENH-109) after a
// successful execute. CON-023 / ENH-146 retires the legacy
// pipeline.UpdateExecutionResult's automation-record-update half — the
// execute path no longer touches wiring or any legacy record. The
// committed-state guarantee is preserved: every execute task still leaves
// a gtms/execution/*.results.yaml row.
//
// Framework is sourced from rc.Framework (stamped from the wiring record
// at result.Create time on the wiring path, or from the manual result
// template on the manual-execute path). The wiring file itself is never
// read or written here.
//
// ENH-265: when the result is a RECORDED manual result (framework manual, outcome
// pass/fail/skip, and manualCopy is the bytes GTMS read before the adapter ran),
// the execution record and a byte-identical copy of manualCopy are written as an
// all-or-nothing pair beside each other (Decision 5). If either cannot be saved,
// neither is left and a *ManualEvidenceSaveError is returned so the caller fails
// the execute. Every other result (automated, or a manual error GTMS records
// itself) keeps today's behaviour: only the execution record is written, and a
// failure is a plain error the caller soft-warns.
// It returns any warnings the caller should surface (ENH-263 / REV-391: when a
// script record cannot carry its artefact/hash because the launch-captured pair is
// unavailable, the record is still written without them and a warning is returned
// rather than the facts silently omitted -- CODEX-001).
func WriteExecuteResultsFile(projectRoot string, tf *task.TaskFile, rc *result.ResultContract, manualCopy []byte) ([]string, error) {
	return writeExecuteResultsFile(projectRoot, tf, rc, manualCopy, true)
}

// WriteImportResultsFile is the gtms import entry to the same writer. ENH-263
// Decision 6: an import does not know which test file ran, what state the code was
// in, or whether a run reported a result, so it writes NONE of the five fields this
// record adds. It is a distinct entry (rather than a flag on the public execute
// writer) so import never emits the run-facts warning; only import routes here.
func WriteImportResultsFile(projectRoot string, tf *task.TaskFile, rc *result.ResultContract) error {
	_, err := writeExecuteResultsFile(projectRoot, tf, rc, nil, false)
	return err
}

// writeExecuteResultsFile is the shared core. recordRunFacts adds the ENH-263 "what
// ran" facts (the hash, result_reported, git_commit/git_dirty); it is true for every
// real execute (sync, async finalize, recovery) and false for gtms import.
func writeExecuteResultsFile(projectRoot string, tf *task.TaskFile, rc *result.ResultContract, manualCopy []byte, recordRunFacts bool) ([]string, error) {
	if tf == nil || rc == nil {
		return nil, errors.New("task file and result contract are required")
	}
	if tf.Type != "execute" {
		return nil, nil
	}

	completedAt := rc.Completed
	if completedAt == "" {
		completedAt = time.Now().UTC().Format(time.RFC3339)
	}

	framework := rc.Framework
	if framework == "" {
		// Fallback: tf.Framework. Execute should have rc.Framework stamped
		// from wiring, but a manual-execute path with parse failure may
		// leave it empty.
		framework = tf.Framework
	}

	// ENH-240: the run label. rc.Run is GTMS's own value (stamped at contract
	// creation and re-stamped on every terminal path); tf.Run is the fallback for
	// paths where the handoff lost it. Empty -> omitted (omitempty).
	run := string(rc.Run)
	if run == "" {
		run = tf.Run
	}

	outcome := executionOutcome(rc)
	rf := &execution.ResultsFile{
		SchemaVersion: "0.1",
		TaskID:        tf.ID,
		Framework:     framework,
		Adapter:       rc.Adapter,
		Run:           run,
		// ENH-274: the name GTMS worked out at launch rides the task (tf.ExecutedBy), so the
		// committed record carries it even for an async run finalised later by someone else,
		// and even when an adapter wrote a name of its own into the result contract (an adapter
		// is not a source; it cannot touch the task). Empty -> omitted (omitempty); an import's
		// task carries none, so an import writes no name (AC5).
		ExecutedBy:  tf.ExecutedBy,
		StartedAt:   tf.Created,
		CompletedAt: completedAt,
		Artefact:    rc.Artefact,
		Results: []execution.TestResult{
			{
				TCID:       tf.Target,
				Outcome:    outcome,
				Message:    rc.Summary,
				Adapter:    rc.Adapter,            // ENH-191: populate per-row adapter
				ExecutedAt: string(rc.ExecutedAt), // ENH-254: the time the test ran (empty when none supplied)
			},
		},
	}

	// ENH-263: the small facts about what ran, for every real execute. An import
	// (recordRunFacts false) writes none of them (Decision 6).
	var warnings []string
	if recordRunFacts {
		warnings = applyRunFacts(projectRoot, tf, rc, framework, manualCopy, rf)
	}

	// ENH-265: a recorded manual result keeps a copy, saved as an all-or-nothing
	// pair with the execution record. A result GTMS records as an error (outcome
	// "error") gets no copy (Decision 3); an automated result never carries
	// manualCopy.
	if framework == "manual" && isRecordedOutcome(outcome) && manualCopy != nil {
		return warnings, writeManualEvidencePair(projectRoot, tf, rf, manualCopy)
	}

	_, err := execution.Write(projectRoot, rf)
	return warnings, err
}

// applyRunFacts fills the ENH-263 fields on rf (Decisions 8-10) and returns any
// warnings the caller should surface. It never writes to the handoff: the git values
// are read for the record only, so plain `gtms status --json`, which reads the
// handoff, is unchanged (AC17). ENH-249 adds `environment` to the same record through
// this one helper.
func applyRunFacts(projectRoot string, tf *task.TaskFile, rc *result.ResultContract, framework string, manualCopy []byte, rf *execution.ResultsFile) []string {
	var warnings []string

	// ENH-249: the environment GTMS worked out this result belongs to. Read from the
	// TASK FILE (tf.Environment, the effective value stamped at launch), never from the
	// result contract -- so the record carries GTMS's value, not whatever an adapter wrote
	// into the handoff, and it survives a background status script that replaced the whole
	// contract (mirrors ExecutedBy). Empty -> omitted (omitempty). An import's task carries
	// none (and import skips applyRunFacts entirely), so an import writes no environment.
	rf.Environment = tf.Environment

	// result_reported (Decision 9): true when the run reported pass/fail/skip/error,
	// false when it errored and reported none. On the result row, never top-level.
	reported := rc.Result != ""
	rf.Results[0].ResultReported = &reported

	// git (Decision 10): the project state when GTMS recorded the result. Prefer the
	// handoff's values -- what GTMS stamped after the adapter returned. When they are
	// absent (a background status script may have replaced the whole contract) read the
	// state now, which is still "when GTMS recorded the result". A branch is never
	// written; neither value is written when there is no commit; and git_dirty is
	// written only when the dirty state is KNOWN -- an unknown dirty state leaves
	// git_commit alone, never git_dirty: false (REV-391 CLAUDE-002).
	if rc.GitCommit != "" {
		rf.GitCommit = rc.GitCommit
		if rc.GitDirty != nil {
			d := *rc.GitDirty
			rf.GitDirty = &d
		}
	} else if commit, err := gitpkg.HeadCommit(context.Background(), projectRoot); err == nil && commit != "" {
		rf.GitCommit = commit
		if d, derr := gitDirtyOutsideGTMS(context.Background(), projectRoot); derr == nil {
			rf.GitDirty = &d
		}
	}

	// the hash (Decision 8): exactly one of the two, chosen by path; never both.
	if framework == "manual" {
		// A person's or an agent's result (the prime path): the hash of the test case
		// spec the result was recorded against, as the manual result file held it at
		// execute (the bytes in manualCopy, which is also the kept copy). The artefact
		// line stays the manual result file; there is no artefact_hash.
		if manualCopy != nil {
			// BUG-270 Decision 2: the typed decode of the kept copy goes through the one
			// guarded package, so a merge beside a list/map key (a yaml.v3 panic) becomes an
			// ordinary error and recording never crashes.
			var mrf ManualResultFile
			if err := yamldecode.Unmarshal(manualCopy, &mrf); err == nil && mrf.TestCaseHash != "" {
				rf.TestCaseHash = mrf.TestCaseHash
			}
		}
		return warnings
	}

	// A script's result: the record's artefact AND artefact_hash both come from the
	// link record's path and hash as the execute RESOLVED them at launch, carried on
	// the task file so neither the adapter nor a later link-record change can alter
	// them (REV-391 CLAUDE-001 / CODEX-001). The link record is NEVER re-read here.
	// When that saved pair is unavailable the record is written WITHOUT an artefact or
	// a hash -- never the adapter-reported path (REV-391 CLAUDE-003) -- and the loss is
	// reported, not silent (CODEX-001).
	if tf.ArtefactHash != "" && wiring.IsRealArtefactHash(tf.ArtefactHash) && tf.ArtefactPath != "" {
		rf.Artefact = tf.ArtefactPath
		rf.ArtefactHash = tf.ArtefactHash
	} else {
		rf.Artefact = ""
		warnings = append(warnings, fmt.Sprintf(
			"execution record for %s carries no artefact or artefact_hash: the link record path and hash captured at launch were not available",
			tf.Target))
	}
	return warnings
}

// ReconcileExecutedBy makes executed_by a GTMS-owned field on the EXECUTE result contract
// (ENH-274 Decision 5). launchName is the name GTMS worked out when the execute was started
// (tf.ExecutedBy: --executed-by -> GTMS_EXECUTED_BY -> git user.name). An adapter is not a
// source of the name: a script that wrote its own executed_by into the contract has it
// replaced (AC2b/AC2c), a dropped line is restored, and when no name was worked out an
// adapter-written line is removed (AC3a). It mutates rc and records the change in updates
// (result.DeleteField to remove the key) so the caller persists it with the rest of the
// terminal restore. With nothing to change it writes nothing.
//
// Exported so every execute exit that rewrites the handoff applies the same rule: the sync
// valid-terminal restore and both sync error exits (recoverUnusableContract's wholesale
// rebuild aside, which carries nothing from the adapter), plus the async finalize and the
// async invalid-contract error exit in internal/cli/status_common.go. Keeping the rule in one
// core helper keeps internal/cli a thin caller (CLAUDE.md rule 1).
//
// resultPath is the on-disk handoff the adapter left (not yet rewritten with updates). When no
// name was worked out, removal is decided by the RAW key being present, not by the decoded
// value: an adapter that wrote `executed_by: ""` or a bare `executed_by:` / null decodes to the
// empty string but the key is still on disk, and AC3a requires it gone (CODEX-001). Deciding by
// raw presence also keeps the write-nothing property when the key is already absent, so the
// async finalize does not rewrite a handoff that never carried the key. A raw read error falls
// back to the decoded value.
func ReconcileExecutedBy(resultPath string, rc *result.ResultContract, launchName string, updates map[string]interface{}) {
	if launchName != "" {
		if rc.ExecutedBy != launchName {
			rc.ExecutedBy = launchName
			updates["executed_by"] = launchName
		}
		return
	}
	// COMBINE the two pieces of evidence, never replace one with the other (CODEX-001, fix
	// review). The raw scan sees a literal `executed_by: ""`/null that the decode flattens to
	// "" (the earlier finding); the decode sees a value a YAML merge key (`<<: *anchor`) supplies
	// that the literal raw scan cannot (yaml.v3 expands the merge on read, and result.Update
	// re-expands it to a literal key on write, so the adapter's name would otherwise persist).
	// A raw read error leaves the decoded value as the sole evidence.
	present := rc.ExecutedBy != ""
	if _, _, rawPresent, rawErr := result.RawExecutedBy(resultPath); rawErr == nil {
		present = present || rawPresent
	}
	if present {
		rc.ExecutedBy = ""
		updates["executed_by"] = result.DeleteField
	}
}

// ReconcileEnvironment makes environment a GTMS-owned field on the EXECUTE/PRIME result
// contract (ENH-249 Decision 7). launchEnv is the effective environment worked out at launch
// (tf.Environment: the --env value, or the primed result file's value). An adapter is not a
// source of the environment: a script that wrote its own environment into the contract has it
// replaced, a dropped line is restored, and when GTMS has none an adapter-written line is
// removed. It mutates rc and records the change in updates (result.DeleteField to remove the
// key) so the caller persists it with the rest of the terminal restore. With nothing to change
// it writes nothing. The caller scopes this to execute/prime, as it does ReconcileExecutedBy.
//
// Exported (CLAUDE-002 / CODEX-001) so every execute/prime exit that rewrites the handoff
// applies the same rule -- the sync valid-terminal restore, the invalid-contract recovery, both
// Tier 1 terminal writes and the non-terminal error recorder, plus the async finalize
// (RestoreAsyncTier2Identity) and the async invalid-contract exit in internal/cli -- so a plain
// `gtms status` read of the handoff never disagrees with the committed record.
//
// Removal COMBINES the decoded value (rc.Environment, which sees a value a YAML merge key
// `<<: *anchor` supplies, since yaml.v3 expands the merge on read) with the raw key presence
// (RawEnvironment, which sees a literal `environment: ""`/null the decode flattens to ""), as
// ReconcileExecutedBy does -- so a merge-supplied environment is removed too (CODEX-004). A raw
// read error leaves the decoded value as the sole evidence.
func ReconcileEnvironment(resultPath string, rc *result.ResultContract, launchEnv string, updates map[string]interface{}) {
	if launchEnv != "" {
		if rc.Environment != launchEnv {
			rc.Environment = launchEnv
			updates["environment"] = launchEnv
		}
		return
	}
	present := rc.Environment != ""
	if _, _, rawPresent, rawErr := result.RawEnvironment(resultPath); rawErr == nil {
		present = present || rawPresent
	}
	if present {
		rc.Environment = ""
		updates["environment"] = result.DeleteField
	}
}

// isRecordedOutcome reports whether an execution outcome is a recorded manual
// result (pass/fail/skip), as opposed to an error GTMS records itself.
func isRecordedOutcome(outcome string) bool {
	switch outcome {
	case "pass", "fail", "skip":
		return true
	default:
		return false
	}
}

// writeManualEvidencePair writes the byte-identical manual-result copy and the
// execution record beside each other, all-or-nothing (ENH-265 Decision 5).
//
// It refuses the save when gtms/execution, or any folder above it inside the
// project, is a link (CODEX-001), and when a link or non-regular file sits where
// either file should go (Decision 5/9). It then writes the COPY FIRST and the
// execution record LAST (CODEX-002): if the record write fails the copy is
// removed, and a failure of that removal is folded into the returned error, so a
// failure leaves neither file -- and a crash between the two writes leaves at most
// an orphan copy, which no reader ever takes for a recorded result (a reader finds
// a copy only from an execution record's name).
func writeManualEvidencePair(projectRoot string, tf *task.TaskFile, rf *execution.ResultsFile, manualCopy []byte) error {
	recordPath, err := execution.ResultsFilePath(projectRoot, tf.ID, tf.Target)
	if err != nil {
		return &ManualEvidenceSaveError{Path: tf.ID, Err: err}
	}
	copyPath, err := execution.ManualResultFilePath(projectRoot, tf.ID, tf.Target)
	if err != nil {
		return &ManualEvidenceSaveError{Path: tf.ID, Err: err}
	}

	// CODEX-001: refuse when gtms/execution or a folder above it (inside the
	// project) is a symbolic link or junction -- an O_EXCL create only guards the
	// final component, so a linked ancestor could place the files outside the
	// project.
	execDir := filepath.Dir(copyPath)
	if linkErr := fileguard.NoLinkedAncestor(projectRoot, execDir); linkErr != nil {
		if np, is := fileguard.AsNotPlain(linkErr); is {
			return &ManualEvidenceSaveError{Path: pairRel(projectRoot, np.Path), Err: errors.New(string(np.Reason))}
		}
		// CODEX-003 (REV-348): a path-free cause; the project-relative dir is in Path.
		return &ManualEvidenceSaveError{Path: pairRel(projectRoot, execDir), Err: saveCause(linkErr)}
	}

	// Guard both targets before writing anything: a link, a hard-linked file or a
	// non-regular file where either should go is a save failure, and nothing is
	// written through it (Decision 5/9).
	if guardErr := guardEvidenceTarget(copyPath); guardErr != nil {
		return &ManualEvidenceSaveError{Path: pairRel(projectRoot, copyPath), Err: guardErr}
	}
	if guardErr := guardEvidenceTarget(recordPath); guardErr != nil {
		return &ManualEvidenceSaveError{Path: pairRel(projectRoot, recordPath), Err: guardErr}
	}

	// Write the COPY FIRST (CODEX-002).
	if failPairWriteForTest != nil {
		if e := failPairWriteForTest("copy"); e != nil {
			return &ManualEvidenceSaveError{Path: pairRel(projectRoot, copyPath), Err: e}
		}
	}
	if werr := writeEvidenceCopy(copyPath, manualCopy); werr != nil {
		return &ManualEvidenceSaveError{Path: pairRel(projectRoot, copyPath), Err: saveCause(werr)}
	}

	// Write the execution record LAST, ATOMICALLY (CODEX-002, one-user-reachable
	// part): execution.Write uses os.WriteFile on the final path, so a failed write
	// (a full disk, a short write) would leave a partial, unreadable *.results.yaml
	// -- and under ENH-243 one unreadable execution record stops every
	// gtms status --run view. The manual record is therefore written to a temp file
	// in the same folder and renamed, so a failure leaves no partial final record.
	// If it fails, remove the copy so neither file is left; a failure of that
	// removal is folded into the error.
	recordWriteErr := writeEvidenceRecordAtomic(recordPath, rf)
	if recordWriteErr != nil {
		removeErr := removeEvidenceCopy(copyPath)
		if removeErr != nil {
			// CODEX-003 (REV-348): path-free causes; only the project-relative copy
			// path is named.
			return &ManualEvidenceSaveError{
				Path: pairRel(projectRoot, recordPath),
				Err:  fmt.Errorf("%s (and removing the orphan copy %s failed: %s)", pathsafe.ErrorCauseNoPath(recordWriteErr), pairRel(projectRoot, copyPath), pathsafe.ErrorCauseNoPath(removeErr)),
			}
		}
		return &ManualEvidenceSaveError{Path: pairRel(projectRoot, recordPath), Err: saveCause(recordWriteErr)}
	}
	return nil
}

// saveCause renders err as a path-free cause for a ManualEvidenceSaveError
// (CODEX-003, REV-348): the save error names only the project-relative path, never
// an absolute path from an os.PathError.
func saveCause(err error) error {
	return errors.New(pathsafe.ErrorCauseNoPath(err))
}

// writeEvidenceRecordAtomic writes the execution record to a temp file in the same
// folder and renames it into place, so a failed write never leaves a partial final
// record (CODEX-002). It mirrors execution.Write's marshalling and location; the
// record's identifiers were already validated when recordPath was derived from
// execution.ResultsFilePath. On any failure the temp file is removed. The
// failPairWriteForTest("record") hook fires after the temp is written and synced,
// just before the rename, so a test can prove the temp is cleaned and no final
// record appears.
func writeEvidenceRecordAtomic(recordPath string, rf *execution.ResultsFile) error {
	dir := filepath.Dir(recordPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := yaml.Marshal(rf)
	if err != nil {
		return err
	}
	// CODEX-002 (REV-348): create the staged record with O_EXCL and mode 0644 so the
	// KERNEL applies the caller's umask. os.CreateTemp forces 0600, and a later
	// Chmod(0644) ignores umask and would widen a record a restrictive umask meant
	// to keep private; this O_EXCL path gives the same effective mode
	// execution.Write (os.WriteFile 0644) produced before.
	tmpName, tmp, err := createStagedRecord(dir, filepath.Base(recordPath))
	if err != nil {
		return err
	}
	if _, werr := tmp.Write(data); werr != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return werr
	}
	if serr := tmp.Sync(); serr != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return serr
	}
	if cerr := tmp.Close(); cerr != nil {
		_ = os.Remove(tmpName)
		return cerr
	}
	if failPairWriteForTest != nil {
		if e := failPairWriteForTest("record"); e != nil {
			_ = os.Remove(tmpName)
			return e
		}
	}
	if rerr := os.Rename(tmpName, recordPath); rerr != nil {
		_ = os.Remove(tmpName)
		return rerr
	}
	return nil
}

// createStagedRecord creates a unique staged file beside the record with O_EXCL
// and mode 0644, so the kernel applies the process umask (CODEX-002, REV-348). It
// retries on a name collision.
func createStagedRecord(dir, base string) (string, *os.File, error) {
	for i := 0; i < 8; i++ {
		suffix := make([]byte, 8)
		if _, err := rand.Read(suffix); err != nil {
			return "", nil, err
		}
		name := filepath.Join(dir, base+".tmp-"+hex.EncodeToString(suffix))
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			return name, f, nil
		}
		if !os.IsExist(err) {
			return "", nil, err
		}
	}
	return "", nil, errors.New("could not create a unique staged execution record")
}

// removeEvidenceCopy removes the copy during rollback; a test hook can force the
// removal to fail (CODEX-002: a removal failure is folded into the returned error).
func removeEvidenceCopy(path string) error {
	if failPairRemoveForTest != nil {
		if e := failPairRemoveForTest(); e != nil {
			return e
		}
	}
	return os.Remove(path)
}

// guardEvidenceTarget refuses a path that exists and is not a plain single-link
// regular file (a link, a Windows junction/reparse point, a hard-linked file, or
// any non-regular file). A path that does not exist is fine; so is a plain
// regular file (overwritten below).
func guardEvidenceTarget(path string) error {
	_, err := fileguard.InspectPlain(path)
	if err != nil {
		if np, is := fileguard.AsNotPlain(err); is {
			return errors.New(string(np.Reason))
		}
		// CODEX-003 (REV-348): a path-free cause; the caller names the relative path.
		return saveCause(err)
	}
	return nil
}

// writeEvidenceCopy writes the byte-identical copy. O_EXCL means it never writes
// through a pre-existing link or file at the (fresh, task-ID-named) copy path.
func writeEvidenceCopy(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if _, werr := f.Write(data); werr != nil {
		f.Close()
		_ = os.Remove(path)
		return werr
	}
	if serr := f.Sync(); serr != nil {
		f.Close()
		_ = os.Remove(path)
		return serr
	}
	// CLAUDE-001 (REV-347): a failed Close must also remove the copy, so a failed
	// save leaves neither file (Decision 5), as the Write and Sync branches do. The
	// "copy-close" stage lets a test simulate that Close failure.
	if failPairWriteForTest != nil {
		if e := failPairWriteForTest("copy-close"); e != nil {
			f.Close()
			_ = os.Remove(path)
			return e
		}
	}
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(path)
		return cerr
	}
	return nil
}

// pairRel renders an execution-pair path project-relative with forward slashes
// for a diagnostic, falling back to the path as given.
func pairRel(projectRoot, path string) string {
	if rel, err := filepath.Rel(projectRoot, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// executionOutcome resolves the per-test outcome for the execution
// results file. Mirrors pipeline.contractOutcome: prefer rc.Result when
// set; lift status: error to outcome "error"; default to "error" as a
// defensive fallback (validation at Update should have rejected a
// status:complete with empty result).
func executionOutcome(rc *result.ResultContract) string {
	if rc.Result != "" {
		return rc.Result
	}
	if rc.Status == "error" {
		return "error"
	}
	return "error"
}
