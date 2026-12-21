package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/evidence"
	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	targetpkg "github.com/aitestmanagement/gtms-cli/internal/target"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/spf13/cobra"
)

func newStatusCmd() *cobra.Command {
	var jsonOut bool
	var recursive bool
	var framework string
	var showTriage bool
	var triageValue string
	var run string
	var noRun bool

	cmd := &cobra.Command{
		Use:   "status [test-case-id | folder]",
		Short: "Show pipeline overview status",
		Long: `Show the pipeline dashboard. With no arguments, displays a folder summary.
Use 'gaps' for coverage analysis or 'map' for requirement traceability.

  gtms status              -- folder summary (per-folder pipeline rollup)
  gtms status bug-022      -- scoped to gtms/test/cases/bug-022/
  gtms status tc-a1b2c3d4       -- detail view for one test case
  gtms status --json       -- machine-readable JSON output
  gtms status -r           -- flat per test case list (all folders)
  gtms status --framework bats  -- select the framework shown per test case
  gtms status --run a      -- show the result recorded under run 'a' in place of the latest
  gtms status --no-run     -- show the results recorded with no run name

When a folder's test cases are in subfolders, the folder view adds a table of those
subfolders (one row each, counted through every level) below the folder's own test
cases. --json is not changed: it lists only the test cases directly in the folder and
keeps its shape; use -r for a flat list through the subfolders.

--run reads a previous run back. With --run <name> each test case and framework
shows the result recorded under that run in place of the latest. The results are
read from the committed execution records under gtms/execution/, so --run can
show results plain status does not: on a fresh clone, and after gtms reset. A
test case with no result under the run shows 'not run'. A result under --run
carries who ran it (shown as 'Run by:' and as executed_by in --json) and the
environment it ran against (shown as 'env' on the EXECUTE line and as environment
in --json); it does not carry the git commit, the branch, the dirty flag, the log
excerpt, or whether the run itself errored. A run that ended
in an error and left no execution record is not seen: its row shows 'not run', or
an earlier result under the same run name. With --show-triage or --triage, the
triage note shown is the one for that run, beside that run's result; a note made
on a run that left no execution record is not visible in the by-run view.

For a single manual test case, --run also shows the evidence kept for that
result: its steps and notes, who executed it, any defects or skip reason, and
the path of the copy under gtms/execution/. With --json the manual framework
entry carries an 'evidence' object. A result with no copy says so and exits 0.

--no-run reads the results recorded with no run name, in the same way, from the
same committed execution records. The results with no run name are not a run:
they are every result recorded without a name, whenever that was; for each test
case and framework the latest of them is shown. --no-run cannot be used with
--run.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := GetProjectRoot()
			cfg := GetConfig()

			// BUG-128 v2: non-fatal "did you mean" hint for near-typo
			// framework names. Fires only when --framework is unrecognised
			// AND within edit distance <= 2 of a known name. Never errors,
			// never changes stdout/JSON/exit code.
			// BUG-236 (CODEX-003/CLAUDE-002): compute the recognised-framework set ONCE here
			// -- knownFrameworks runs wiring.Scan, which warns per malformed wiring file -- and
			// reuse it for the "did you mean" note and the Next-hint recognition, so the scan
			// and any warning happen once. recognized is needed only when the Next hint can
			// matter: guidance on, and a framework that is neither empty, manual nor agent (the
			// script-framework branch of statusHint; "manual"/"agent"/"" never consult it).
			known := knownFrameworks(cfg, root)
			if hint := frameworkHint(framework, known); hint != "" {
				fmt.Fprintln(os.Stderr, hint)
			}
			recognized := false
			if guidanceEnabled() && framework != "" && framework != "manual" && framework != "agent" {
				for _, fw := range known {
					if fw == framework {
						recognized = true
						break
					}
				}
			}

			defaultFw := config.DefaultFramework(cfg)
			if framework != "" {
				defaultFw = framework
			}
			// ENH-082: an explicit --framework flag enables strict per-TC
			// filtering -- TCs without a matching framework record render as
			// em-dashes instead of falling back to a different framework.
			// A config-level default keeps its current fallback behaviour.
			strict := framework != ""

			// ENH-243: --run reads a previous run back from the committed execution
			// records. It is a separate, read-only path: validate the name, refuse
			// triage (not available by run yet), load + validate the records, refuse
			// an unknown run, then dispatch the same scopes to run-aware renderers.
			// All refusals print on stderr and nothing on stdout.
			//
			// CODEX-004: route on Changed("run"), as execute/prime do, so that an
			// empty value (`--run ""` or `--run=`) is validated and refused here
			// instead of falling through to the normal (possibly triaged) status view.
			// Best-effort triage labels for JSON; a config problem never blocks a read.
			triageValues := map[string]string{}
			if cfg != nil {
				if v, verr := cfg.ResolveTriageValues(); verr == nil {
					triageValues = v
				}
			}

			// ENH-276 Decision 7 / AC10: --run and --no-run cannot be combined. Decide by
			// the PARSED noRun VALUE, not by whether the flag was typed: --no-run is a
			// boolean, so `--no-run=false` must behave as if absent (REV-385
			// CLAUDE-001/CODEX-001). --run is a string whose empty value must still be
			// refused, so it keeps Changed("run"). Refuse the conflict before anything is
			// read, so a project with an unreadable execution record still gets this
			// refusal and not the record error (tc-16f70756 step 6).
			if cmd.Flags().Changed("run") && noRun {
				msg := "--run and --no-run cannot be used together."
				output.Errorf(msg, "")
				return output.AsDisplayed(errors.New(msg))
			}
			if cmd.Flags().Changed("run") {
				return runStatusByRun(root, args, run, recursive, jsonOut, framework, defaultFw, strict, showTriage, triageValue, triageValues, false)
			}
			// ENH-276: --no-run reads the results recorded with no run name through the
			// same by-run path, with the empty run name (LoadRunResults(root, "")). Routed
			// on the parsed value, so --no-run=false falls through to the latest view.
			if noRun {
				return runStatusByRun(root, args, "", recursive, jsonOut, framework, defaultFw, strict, showTriage, triageValue, triageValues, true)
			}

			// ENH-202: --triage implies triage presentation and requires a
			// scope. An unscoped root invocation (no folder, no TC, no -r) is
			// refused BEFORE any scan so it never expands the whole project
			// (item 2 / tc-cd5d4d75 step 9). --show-triage at root is allowed;
			// only the filter needs a scope.
			triageFilter := triageValue
			if triageFilter != "" && len(args) == 0 && !recursive {
				msg := "--triage requires a folder, test-case ID, or --recursive scope."
				output.Errorf(msg, "Try 'gtms status -r --triage environment'.")
				return output.AsDisplayed(errors.New(msg))
			}
			// The filter implies presentation for the scoped views.
			showTriageEff := showTriage || triageFilter != ""

			if len(args) > 0 {
				// BUG-167: shared classifier -- folder case preserved (existence
				// first), only confirmed TC IDs lowercased/stripped.
				res, err := targetpkg.Classify(root, args[0])
				if err != nil {
					output.Errorf(err.Error(), "")
					return output.AsDisplayed(err)
				}
				if res.Kind == targetpkg.KindTCID {
					// ENH-205: build ONE snapshot and run both the scoped-owner check
					// (qualified only) and the detail read against it, so a qualified
					// `status <folder>/<tc-id>` performs exactly one project-wide
					// enumeration (ADR-024 5b "Qualified targets resolve once").
					snap, serr := testcase.NewSnapshot(root)
					if serr != nil {
						return serr
					}
					// BUG-059 (REV-113): a folder-qualified TC must resolve scoped.
					if err := requireScopedSpecIn(snap, root, res); err != nil {
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}
					// TC ID -> detail view (flat lookup on the bare ID)
					return runStatusDetail(os.Stdout, snap, root, res.TCID, jsonOut, defaultFw, strict, showTriageEff, triageFilter, triageValues)
				}
				// Folder scope for overview
				scope, serr := buildScopeFromArg(root, res.Target, recursive)
				if serr != nil {
					output.Errorf(serr.Error(), "")
					return output.AsDisplayed(serr)
				}
				return runStatusOverview(os.Stdout, root, scope, jsonOut, defaultFw, strict, showTriageEff, triageFilter, triageValues, recognized)
			}

			// No arg: -r → recursive flat list; default → folder summary
			if recursive {
				scope, serr := buildScopeFromArg(root, "", true)
				if serr != nil {
					output.Errorf(serr.Error(), "")
					return output.AsDisplayed(serr)
				}
				return runStatusOverview(os.Stdout, root, scope, jsonOut, defaultFw, strict, showTriageEff, triageFilter, triageValues, recognized)
			}
			// BUG-082: pass the explicit --framework value, not the
			// config default. When no flag is given, framework == ""
			// and PipelineFolderSummary skips framework filtering,
			// counting ALL non-manual wiring as automated.
			// ENH-202: the root summary gains a per-folder TRIAGED count only
			// under --show-triage (the filter is refused at root above).
			return runStatusFolderSummary(os.Stdout, root, jsonOut, framework, showTriage, triageValues)
		},
	}

	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Include test cases from subdirectories; with no folder, show the flat per test case view")
	cmd.Flags().StringVar(&framework, "framework", "", "Select the framework shown per test case: 'agent' selects the results an agent recorded, 'manual' the results a person recorded or whose origin is not known, and a framework name that framework's own results. Non-matching test cases show as not-set; --json still lists every framework and names the selected one in selected_framework")
	cmd.Flags().BoolVar(&showTriage, "show-triage", false, "Show triage classification (per-folder TRIAGED count, or a per-test-case TRIAGE column/section)")
	cmd.Flags().StringVar(&triageValue, "triage", "", "Filter to test cases carrying this triage value (implies --show-triage; needs a folder, test-case ID, or -r)")
	cmd.Flags().StringVar(&run, "run", "", "Show the result recorded under this run, from the committed execution records under gtms/execution/, in place of the latest (see the command description for what --run reads and leaves out)")
	cmd.Flags().BoolVar(&noRun, "no-run", false, "Show, for each test case, the latest result recorded with no run name, read from the committed execution records under gtms/execution/, as --run <name> reads a named run. The results with no run name are not a run: they are every result recorded without a name, whenever that was. Cannot be used with --run")

	return cmd
}

// runStatusOverview displays the pipeline overview table for test cases within the scope.
// ENH-082: strictFramework is set by the caller when --framework was supplied
// explicitly so per-TC selection skips fallback to a different framework.
//
// ENH-202: per-test-case JSON ALWAYS carries the nested triage object (no
// presentation flag), so the JSON path always attaches triage. Human output
// gains a TRIAGE column only under showTriage (which the caller already ORs
// with an active --triage filter). triageFilter, when set, restricts the view
// to test cases whose selected framework carries that active value; an empty
// match is a successful, empty result.
func runStatusOverview(w io.Writer, projectRoot string, scope *reader.ScopeInfo, jsonOut bool, defaultFramework string, strictFramework bool, showTriage bool, triageFilter string, triageValues map[string]string, recognized bool) error {
	entries, diags, err := reader.PipelineStatusWithDiagnostics(projectRoot, scope, defaultFramework, strictFramework)
	if err != nil {
		return err
	}
	// BUG-193 / REV-170 CODEX-001: only an EXPLICIT --framework (strict) gates
	// the manual-only entry-level triage carrier; a config default does not.
	explicitFramework := ""
	if strictFramework {
		explicitFramework = defaultFramework
	}

	if jsonOut {
		// Per-TC JSON always exposes triage; the filter, when set, narrows both
		// which rows appear and which triage objects attach.
		if err := reader.AttachTriageToEntriesFromScan(projectRoot, entries, diags, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		if triageFilter != "" {
			entries = filterEntriesByTriage(entries)
		}
		if err := writeStatusJSON(w, entries); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		// ADR-024 5b (e): the JSON keeps its existing (possibly empty) shape on
		// stdout; affected identities are named on stderr and force exit 1.
		return finishWithIdentityDiagnostics(diags)
	}

	// Human output. Attach triage only when it will be shown (showTriage is the
	// caller's showTriage||filter), so default output stays byte-identical.
	if showTriage {
		if err := reader.AttachTriageToEntriesFromScan(projectRoot, entries, diags, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		if triageFilter != "" {
			entries = filterEntriesByTriage(entries)
		}
	}

	// Print scope feedback BEFORE the empty-state check
	if scope != nil {
		fmt.Fprintf(w, "Scope: %s", scope.RelPath)
		if !scope.Recursive {
			fmt.Fprint(w, " (use -r for recursive)")
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w)
	}

	// ENH-202: an empty --triage match is a successful, empty result with a
	// diagnostic naming the value (tc-cd5d4d75 steps 4-5). Exit status alone
	// separates it from the refused root invocation. ADR-024 5b (e) point 7
	// (REV-184 CODEX-002): with affected identities no reliable match decision
	// was possible, so no empty-match claim is printed.
	if triageFilter != "" && len(entries) == 0 {
		if !diags.Affected() {
			fmt.Fprintf(w, "No test cases match triage value '%s'.\n", triageFilter)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// BUG-251: a folder view (a folder target, not -r, no --triage filter; --json
	// returned earlier) looks one level below the folder and prints the subfolders that
	// count as a FOLDER table below the folder's own rows. -r, --json and a --triage
	// filter keep today's behaviour (Decisions 2, 9, 15).
	if scope != nil && !scope.Recursive && triageFilter == "" {
		// PEER-001: the subfolder table counts as the project summary counts a top-level
		// folder, which is given the --framework FLAG value (empty unless passed; BUG-082),
		// not the config default. explicitFramework is that value.
		sv, sErr := reader.FolderSubfolders(projectRoot, scope, explicitFramework, showTriage)
		if sErr != nil {
			return failWithIdentityDiagnostics(diags, sErr)
		}
		return renderStatusFolderView(w, scope, entries, diags, sv, showTriage,
			explicitFramework, recognized)
	}

	if len(entries) == 0 {
		// ADR-024 5b (e) point 7: do not render an all-affected result as an empty
		// state (that would present the failures as absence). The diagnostics and
		// the closing line stand alone.
		if !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
		}
		return finishWithIdentityDiagnostics(diags)
	}

	renderStatusTestCaseTable(w, entries, showTriage, formatLastResultColumn, false, false)

	if hint := statusHint(entries, explicitFramework, recognized); hint != "" {
		printReadViewHint("Next: " + hint)
	}
	return finishWithIdentityDiagnostics(diags)
}

// appendRowMarks adds the trailing LAST RESULT / EXECUTE-cell marks in their fixed
// order (Decision 4): [drift], then the prime-path not-recorded mark
// ([not recorded] / [recording not known]), then the BUG-245 missing-file mark,
// which is always last. It is called only for a non-filtered row (the reader gates
// DriftDetected / ManualStateMark / MissingFiles so a dashed row carries none).
func appendRowMarks(resultCol string, e reader.PipelineEntry) string {
	// BUG-079: append drift text marker when the manual result has drifted.
	if e.DriftDetected {
		resultCol += " [drift]"
	}
	// ENH-253: mark a filled / unknown prime-path result the row shows, AFTER [drift]
	// so a row with both reads "pass [manual] [drift] [not recorded]" (Decision 3).
	if e.ManualStateMark != "" {
		resultCol += " [" + e.ManualStateMark + "]"
	}
	// BUG-245: the missing-file mark is the last mark on the row (Decision 4).
	resultCol += missingFileMark(e.MissingFiles, e.NameMissingFiles)
	return resultCol
}

// missingFileMark (BUG-245) returns the trailing missing-file mark: "" when nothing in
// scope is missing, " [missing file]" when it must not name frameworks, and
// " [missing file: a, b]" (framework-name order) when it must (named is Decision 3's
// NameMissingFiles). Shared by the status table and the map EXECUTE cell so they cannot
// diverge. missing is already in framework-name order (the reader sorts frameworks[]).
func missingFileMark(missing []reader.MissingArtefactFramework, named bool) string {
	if len(missing) == 0 {
		return ""
	}
	if !named {
		return " [missing file]"
	}
	// REV-407 CODEX-001: a framework name comes from a wiring record (only required to be
	// non-empty), so a hand-written one could carry control characters that forge marks or
	// break the row. Sanitise each name at the point of printing; an ordinary name is
	// unchanged, so output stays byte-identical.
	names := make([]string, len(missing))
	for i, m := range missing {
		names[i] = pathsafe.SanitizeControlChars(m.Framework)
	}
	return " [missing file: " + strings.Join(names, ", ") + "]"
}

// shownArtefactMissing reports whether the framework the card shows (detail.Framework)
// is a linked framework whose file is missing (BUG-245), so its "Automation:" line ends
// " (file missing)".
func shownArtefactMissing(detail *reader.PipelineDetailEntry) bool {
	for _, m := range detail.MissingFiles {
		if m.Framework == detail.Framework {
			return true
		}
	}
	return false
}

// writeMissingFileCardLines writes one left-margin "Missing file: <path> [<fw>]" line
// (BUG-245 Decision 5) for each in-scope linked framework whose file is missing OTHER
// than the one the card shows, in framework-name order (detail.MissingFiles is sorted).
// It prints nothing when there are no such frameworks.
func writeMissingFileCardLines(w io.Writer, detail *reader.PipelineDetailEntry) {
	for _, m := range detail.MissingFiles {
		if m.Framework == detail.Framework {
			continue // the shown framework is marked on the Automation: line itself
		}
		// REV-407 CODEX-001: both the artefact path and the framework name reach this line
		// from a wiring record, so sanitise control characters before printing (an ordinary
		// value is unchanged).
		fmt.Fprintf(w, "Missing file: %s [%s]\n",
			pathsafe.SanitizeControlChars(m.Artefact), pathsafe.SanitizeControlChars(m.Framework))
	}
}

// formatLastResultColumn is the plain (not --run) LAST RESULT cell. ENH-275: a row an
// explicit --framework filter does not select shows a dash, even though its legacy carriers
// stay set (so gtms map --json keeps the short result fields).
func formatLastResultColumn(e reader.PipelineEntry) string {
	if e.FilteredOut {
		return formatLastResult("none", "", "")
	}
	return formatLastResult(e.LastResult, e.LastResultDate, e.Label)
}

// renderStatusTestCaseTable renders the per-test-case overview table (the folder's own
// test cases) and its key. resultCell formats the LAST RESULT column; runView selects
// the by-run second key line, and noRun (ENH-276 Decision 13) selects its wording:
// "not run = no result with no run name" under --no-run, "not run = no result under
// this run" under --run.
func renderStatusTestCaseTable(w io.Writer, entries []reader.PipelineEntry, showTriage bool, resultCell func(reader.PipelineEntry) string, runView, noRun bool) {
	var tbl *output.Table
	if showTriage {
		tbl = output.NewTable("TEST CASE", "CREATE", "AUTOMATE", "EXECUTE", "LAST RESULT", "TRIAGE")
	} else {
		tbl = output.NewTable("TEST CASE", "CREATE", "AUTOMATE", "EXECUTE", "LAST RESULT")
	}
	anyChanged := false
	for _, e := range entries {
		var execCol string
		resultCol := resultCell(e)
		if e.FilteredOut {
			// ENH-275: the filter does not select this row; it shows a dash. resultCell
			// already returns the not-set LAST RESULT, and no stale/drift marker is added.
			execCol = formatStageStatus("none")
		} else {
			execCol = formatStageStatus(e.ExecuteStatus)
			if e.Stale {
				execCol += " " + output.IconWarning
			}
			// The trailing LAST RESULT marks: [drift], then the prime-path not-recorded
			// mark, then the BUG-245 missing-file mark (always last, Decision 4).
			resultCol = appendRowMarks(resultCol, e)
		}
		if showTriage {
			triageCol, changed := formatTriageCell(selectedFrameworkTriage(e))
			if changed {
				anyChanged = true
			}
			tbl.AddRow(
				formatTestCaseColumn(e.TestCaseID, e.Slug),
				formatStageStatus(e.CreateStatus),
				formatOverviewAutomateCell(e),
				execCol,
				resultCol,
				triageCol,
			)
		} else {
			tbl.AddRow(
				formatTestCaseColumn(e.TestCaseID, e.Slug),
				formatStageStatus(e.CreateStatus),
				formatOverviewAutomateCell(e),
				execCol,
				resultCol,
			)
		}
	}

	tbl.Render(w)
	fmt.Fprintf(w, "\nKey:\n")
	fmt.Fprintf(w, "  %s = complete  %s = error  %s = spec or script changed  %s = skipped\n",
		output.IconComplete, output.IconError, output.IconWarning, output.IconSkipped)
	if runView {
		keyTail := "not run = no result under this run"
		if noRun {
			keyTail = "not run = no result with no run name"
		}
		fmt.Fprintf(w, "  %s = in progress    %s = pending  \u2014 = not yet attempted  %s\n",
			output.IconInProgress, output.IconPending, keyTail)
	} else {
		fmt.Fprintf(w, "  %s = in progress    %s = pending  \u2014 = not yet attempted\n",
			output.IconInProgress, output.IconPending)
	}
	// ENH-202: explain the triage warning glyph when a row carries it, so the
	// reader can learn what it means from the same output (tc-8ed5c09e step 3).
	if showTriage && anyChanged {
		fmt.Fprintf(w, "  %s = result changed since triage\n", output.IconWarning)
	}
}

// renderStatusFolderView renders a BUG-251 status folder view on screen: the folder's
// own test-case table (when it has own test cases), then the FOLDER table of its
// subfolders that count (when any), then one Next hint, last. It surfaces the recursive
// (subtree) diagnostics once, so its warnings match those of the same command with -r
// (Decision 14); a spec file below the folder that cannot be counted makes the view
// warn and exit 1, and such a folder is never called empty. entries are the folder's
// own rows (already resolved shallow). resultCell / hint come from the plain path.
func renderStatusFolderView(w io.Writer, scope *reader.ScopeInfo, entries []reader.PipelineEntry, ownDiags reader.IdentityDiagnostics, sv reader.SubfolderView, showTriage bool, requestedFramework string, recognized bool) error {
	// The folder view surfaces the union of the shallow read (ownDiags, the folder's
	// own test cases) and the recursive subtree read (sv.Diags), so every affected
	// identity is named once and the shallow diagnostics are consumed (ADR-024 (e)).
	diags := reader.CombineDiagnostics(ownDiags, sv.Diags)
	ownHas := len(entries) > 0
	if ownHas {
		renderStatusTestCaseTable(w, entries, showTriage, formatLastResultColumn, false, false)
	}
	if sv.HasSubfolders() {
		if ownHas {
			fmt.Fprintln(w)
		}
		renderFolderSummaryTable(w, sv.Entries, showTriage)
	}
	if !ownHas && !sv.HasSubfolders() {
		// Decision 6: a folder empty and with nothing below says so. Decision 14: a
		// folder whose files below (or own files) could not be counted prints the scope
		// line and the warnings only -- never "No test cases found." -- and exits 1.
		if !sv.BelowDamaged && !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
		}
		return finishWithIdentityDiagnostics(diags)
	}
	// One Next hint, last (Decision 7). BUG-236: printed as guidance (stderr / silent).
	if hint := folderViewStatusHint(scope, entries, requestedFramework, recognized); hint != "" {
		printReadViewHint("Next: " + hint)
	}
	return finishWithIdentityDiagnostics(diags)
}

// folderViewStatusHint returns the single Next hint for a status folder view
// (Decision 7): a folder with its own test cases uses the framework-aware statusHint; a folder
// of only subfolders points one level down, as the project summary's hint does.
func folderViewStatusHint(scope *reader.ScopeInfo, entries []reader.PipelineEntry, requestedFramework string, recognized bool) string {
	if len(entries) > 0 {
		return statusHint(entries, requestedFramework, recognized)
	}
	return "gtms status " + folderRelFromScope(scope) + "/<subfolder>  -- see individual test cases"
}

// selectedFrameworkTriage returns the triage object attached to a test case's
// SELECTED framework entry, or nil when the test case has no selected framework
// or no attached triage there. Human presentation and filtering both key off
// the selected framework so a classification on another framework never renders
// or matches (ENH-202 / tc-82eebc80).
func selectedFrameworkTriage(e reader.PipelineEntry) *reader.FrameworkTriage {
	if e.SelectedFramework != "" {
		// BUG-206: a manual-ONLY (unwired) `--framework manual` selection carries
		// its triage at the test-case top level (Owner Decision 2), not on the
		// synthesized manual row. No-op pre-fix (SelectedFramework was never
		// "manual" on an unwired case).
		if e.SelectedFramework == "manual" && !e.Wired {
			return e.Triage
		}
		// A selected (wired) framework answers for itself: its own triage or
		// nil. Never fall through to the entry-level carrier here, or a manual
		// classification could render or filter as the wired framework's
		// (BUG-193 worktree review, 2026-09-13).
		for i := range e.Frameworks {
			if e.Frameworks[i].Framework == e.SelectedFramework {
				return e.Frameworks[i].Triage
			}
		}
		return nil
	}
	// BUG-193 / BUG-206: a manual-only test case carries its manual triage at the
	// test-case level, not on its synthesized manual row (BUG-206 Owner Decision 2).
	return e.Triage
}

// filterEntriesByTriage keeps only entries whose selected framework carries an
// attached triage object. AttachTriage has already restricted attachment to the
// active records matching the --triage value, so a non-nil selected triage means
// the row matched the filter.
func filterEntriesByTriage(entries []reader.PipelineEntry) []reader.PipelineEntry {
	kept := make([]reader.PipelineEntry, 0, len(entries))
	for _, e := range entries {
		if selectedFrameworkTriage(e) != nil {
			kept = append(kept, e)
		}
	}
	return kept
}

// formatTriageCell renders the per-test-case TRIAGE column: the stable stored
// value key (never the friendly label), with the warning glyph appended when
// the latest execution result has changed since triage. Returns "\u2014" when
// no active classification applies. The second return reports whether the cell
// carries the changed-result warning so the caller can emit the legend.
func formatTriageCell(t *reader.FrameworkTriage) (string, bool) {
	if t == nil || t.Status != "active" {
		return "\u2014", false
	}
	changed := t.ResultChangedSinceTriage != nil && *t.ResultChangedSinceTriage
	if changed {
		return t.Value + " " + output.IconWarning, true
	}
	return t.Value, false
}

// runStatusFolderSummary displays the folder summary view (no-arg default).
//
// ENH-089: cells use icon-forward rendering (✓ ● ○ ✗) with fraction suffix
// only on non-✓ cells. CREATE column always shows ✓ (a TC existing in
// gtms/test/cases/ IS the creation). AUTOMATE/EXECUTE columns apply the
// documented priority rule via the formatFolder*Cell helpers below.
func runStatusFolderSummary(w io.Writer, projectRoot string, jsonOut bool, defaultFramework string, showTriage bool, triageValues map[string]string) error {
	// ENH-205: one snapshot per operation. --show-triage folds the per-folder
	// TRIAGED count in from the same snapshot pass so the two readers share one
	// operation and diagnose each affected identity once (tc-64663eb0 step 5). The
	// TRIAGED pointer stays nil without the flag, so default output is byte-unchanged.
	entries, diags, err := reader.PipelineFolderSummaryWithDiagnostics(projectRoot, defaultFramework, showTriage)
	if err != nil {
		return err
	}

	if jsonOut {
		if err := writeStatusFolderJSON(w, entries); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	if len(entries) == 0 {
		// ADR-024 5b (e) point 7: an all-affected summary is not rendered as an
		// empty state. Only the genuine no-test-cases case prints the onboarding hint.
		if diags.Affected() {
			return finishWithIdentityDiagnostics(diags)
		}
		fmt.Fprintln(w, "No test cases found.")
		printReadViewHint(
			"Next:",
			"    gtms create <folder>                    -- create your first test case",
			"  or",
			"    gtms create <folder> --reference <doc>  -- create with a linked reference",
		)
		return finishWithIdentityDiagnostics(diags)
	}

	fmt.Fprintln(w)
	// BUG-042: dedicated SKIP column surfaces the runtime-skipped count as a
	// digit alongside the existing ⊘ glyph. The JSON folder summary already
	// emits a numeric `skipped` field (ENH-094); the text renderer now
	// matches it so users can read skip counts without subtracting.
	var tbl *output.Table
	if showTriage {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP", "TRIAGED")
	} else {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP")
	}
	for _, e := range entries {
		// TC column carries the raw count plus the optional draft annotation
		// (ENH-066). Draft annotation does NOT duplicate into CREATE.
		tcCol := fmt.Sprintf("%d", e.Created)
		if e.DraftCount == 1 {
			tcCol = fmt.Sprintf("%d (1 draft)", e.Created)
		} else if e.DraftCount > 1 {
			tcCol = fmt.Sprintf("%d (%d drafts)", e.Created, e.DraftCount)
		}
		if showTriage {
			triaged := 0
			if e.Triaged != nil {
				triaged = *e.Triaged
			}
			tbl.AddRow(
				e.Folder,
				tcCol,
				output.IconComplete, // CREATE always ✓
				formatFolderAutomateCell(e),
				formatFolderExecuteCell(e),
				formatFolderSkipCell(e),
				fmt.Sprintf("%d", triaged),
			)
		} else {
			tbl.AddRow(
				e.Folder,
				tcCol,
				output.IconComplete, // CREATE always ✓
				formatFolderAutomateCell(e),
				formatFolderExecuteCell(e),
				formatFolderSkipCell(e),
			)
		}
	}
	tbl.Render(w)

	fmt.Fprintf(w, "\nKey: %s = all pass  %s = some failing  %s = in progress  %s = not yet attempted  %s = skipped\n",
		output.IconComplete, output.IconError, output.IconInProgress, output.IconPending, output.IconSkipped)

	printReadViewHint("Next: gtms status <folder>  -- see individual test cases")
	return finishWithIdentityDiagnostics(diags)
}

// renderFolderSummaryTable renders the FOLDER summary table and its key -- the same
// table the project summary shows (gtms status, no target) and, under BUG-251, the
// table of a folder's subfolders in the folder view. It prints no leading blank line
// and no Next hint; the caller owns both. Its row/cell logic matches
// runStatusFolderSummary cell-for-cell so the subfolder table is byte-identical to the
// project summary's row for a subfolder promoted to top level (Decisions 1, 8).
func renderFolderSummaryTable(w io.Writer, entries []reader.FolderSummaryEntry, showTriage bool) {
	var tbl *output.Table
	if showTriage {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP", "TRIAGED")
	} else {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP")
	}
	for _, e := range entries {
		tcCol := fmt.Sprintf("%d", e.Created)
		if e.DraftCount == 1 {
			tcCol = fmt.Sprintf("%d (1 draft)", e.Created)
		} else if e.DraftCount > 1 {
			tcCol = fmt.Sprintf("%d (%d drafts)", e.Created, e.DraftCount)
		}
		if showTriage {
			triaged := 0
			if e.Triaged != nil {
				triaged = *e.Triaged
			}
			tbl.AddRow(e.Folder, tcCol, output.IconComplete,
				formatFolderAutomateCell(e), formatFolderExecuteCell(e), formatFolderSkipCell(e),
				fmt.Sprintf("%d", triaged))
		} else {
			tbl.AddRow(e.Folder, tcCol, output.IconComplete,
				formatFolderAutomateCell(e), formatFolderExecuteCell(e), formatFolderSkipCell(e))
		}
	}
	tbl.Render(w)
	fmt.Fprintf(w, "\nKey: %s = all pass  %s = some failing  %s = in progress  %s = not yet attempted  %s = skipped\n",
		output.IconComplete, output.IconError, output.IconInProgress, output.IconPending, output.IconSkipped)
}

// formatFolderAutomateCell returns the AUTOMATE-column text for a folder summary row.
// ENH-089: ✓ when fully automated, ○ N/M (automated/total) otherwise.
// Manual-framework records are excluded from the Automated count by the reader
// (ENH-068), so a folder with only manual records correctly shows ○ 0/N here.
func formatFolderAutomateCell(e reader.FolderSummaryEntry) string {
	if e.Created == 0 || e.Automated >= e.Created {
		return output.IconComplete
	}
	return output.IconPending + " " + fmt.Sprintf("%d/%d", e.Automated, e.Created)
}

// formatFolderExecuteCell returns the EXECUTE-column text for a folder summary row.
// ENH-089 priority rule (worst-news-wins): ✗ > ● > ○ > ✓.
//   - ✗ : at least one TC has last-formal-result fail or error.
//   - ● : at least one TC has an active execute task in gtms/tasks/in-progress/
//     AND no fails / errors.
//   - ○ : not all TCs have a passing result yet AND nothing in flight AND no fails.
//   - ✓ : all TCs in the folder have last-formal-result: pass.
//
// The fraction is always passing/total, regardless of icon. The icon tells you
// WHY the fraction isn't full (fail vs in-flight vs unrun) without overloading
// the number.
//
// BUG-042: the explicit skipped COUNT lives in the dedicated SKIP column
// (formatFolderSkipCell). EXECUTE keeps the ⊘ glyph + pass-ratio when nothing
// worse is happening in the folder so the at-a-glance severity ordering is
// preserved and the user still sees why the ratio isn't 3/3.
func formatFolderExecuteCell(e reader.FolderSummaryEntry) string {
	if e.Created == 0 {
		// No TCs in folder -- treat as ✓ (vacuously all-pass). Defensive only.
		return output.IconComplete
	}
	fraction := fmt.Sprintf("%d/%d", e.Passing, e.Created)
	switch {
	case e.Failing+e.Errored > 0:
		return output.IconError + " " + fraction
	case e.InFlight > 0:
		return output.IconInProgress + " " + fraction
	case e.Skipped > 0:
		return output.IconSkipped + " " + fraction
	case e.Passing < e.Created:
		return output.IconPending + " " + fraction
	default:
		return output.IconComplete
	}
}

// formatFolderSkipCell returns the SKIP-column text for a folder summary row.
//
// BUG-042: the existing EXECUTE column collapses pass/skipped into a single
// `⊘ 1/3` glyph + ratio, so the literal skipped count (e.g. 2) never appears
// anywhere in the row. This helper surfaces the count as a digit so users
// can read it without subtracting from the denominator. The JSON folder
// summary already emits this number via FolderSummaryEntry.Skipped.
//
// Rendering:
//   - No skips -> "--" (em-dash, same "not applicable" glyph the other columns use).
//   - Skips present -> "⊘ N" so the glyph and the numeric count stay together
//     even if future layout changes split columns.
func formatFolderSkipCell(e reader.FolderSummaryEntry) string {
	if e.Skipped == 0 {
		return "\u2014"
	}
	return fmt.Sprintf("%s %d", output.IconSkipped, e.Skipped)
}

// writeStatusFolderJSON outputs the folder summary as indented JSON.
func writeStatusFolderJSON(w io.Writer, entries []reader.FolderSummaryEntry) error {
	if entries == nil {
		entries = []reader.FolderSummaryEntry{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(entries)
}

// runStatusByRun is the ENH-243 --run entry point. It validates the run name,
// refuses triage (not available by run yet), loads and validates the committed
// execution records, refuses an unknown run, then dispatches the requested scope
// to a run-aware renderer. Every refusal prints on stderr and nothing on stdout.
//
// ENH-276: with noRun set, run is "" and this reads the results recorded with no run
// name through the same path. The run name is not validated (there is none), and an
// empty read is a success, not a refusal (Decision 5): "nothing was recorded without a
// name" is a true answer. Every other rule is shared with --run.
func runStatusByRun(root string, args []string, run string, recursive, jsonOut bool, framework, defaultFw string, strict, showTriage bool, triageValue string, triageValues map[string]string, noRun bool) error {
	if !noRun {
		if err := runlabel.ValidateName(run); err != nil {
			// ENH-276 AC11: `gtms status --run ""` keeps its first line and gains a
			// second line pointing at the new flag. Any other invalid name keeps today's
			// single line.
			hint := ""
			if run == "" {
				hint = "Use --no-run for the results recorded with no run name."
			}
			output.Errorf(err.Error(), hint)
			return output.AsDisplayed(err)
		}
	}
	// ENH-257 AC14: --show-triage and --triage now work with --run (the ENH-243
	// refusal is gone). The filter needs a scope, exactly as plain status.
	triageFilter := triageValue
	if triageFilter != "" && len(args) == 0 && !recursive {
		msg := "--triage requires a folder, test-case ID, or --recursive scope."
		// ENH-276 (REV-385 CODEX-002): the retry hint keeps the flag the user is on, so
		// following it does not switch result sets. --no-run points at --no-run; a named
		// run keeps the --run <name> hint.
		hint := "Try 'gtms status -r --run <name> --triage environment'."
		if noRun {
			hint = "Try 'gtms status -r --no-run --triage environment'."
		}
		output.Errorf(msg, hint)
		return output.AsDisplayed(errors.New(msg))
	}
	showTriageEff := showTriage || triageFilter != ""
	rr, lerr := reader.LoadRunResults(root, run)
	if lerr != nil {
		output.Errorf(lerr.Error(), "")
		return output.AsDisplayed(lerr)
	}
	// ENH-276 Decision 5: under --no-run an empty read succeeds (every row shows what
	// --run shows for a test case with no result in the run). Under --run an unused run
	// name is still refused, to catch a typo.
	if !noRun && !rr.Found() {
		msg := fmt.Sprintf("no result is recorded under run %q.", run)
		output.Errorf(msg, "Check the run name, or run gtms status without --run to see the latest results.")
		return output.AsDisplayed(errors.New(msg))
	}

	if len(args) > 0 {
		res, err := targetpkg.Classify(root, args[0])
		if err != nil {
			output.Errorf(err.Error(), "")
			return output.AsDisplayed(err)
		}
		if res.Kind == targetpkg.KindTCID {
			snap, serr := testcase.NewSnapshot(root)
			if serr != nil {
				return serr
			}
			if err := requireScopedSpecIn(snap, root, res); err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			return renderStatusDetailRun(os.Stdout, snap, root, res.TCID, run, jsonOut, defaultFw, strict, rr, showTriageEff, triageFilter, triageValues, noRun)
		}
		scope, serr := buildScopeFromArg(root, res.Target, recursive)
		if serr != nil {
			output.Errorf(serr.Error(), "")
			return output.AsDisplayed(serr)
		}
		return renderStatusOverviewRun(os.Stdout, root, scope, run, jsonOut, defaultFw, strict, rr, showTriageEff, triageFilter, triageValues, noRun)
	}
	if recursive {
		scope, serr := buildScopeFromArg(root, "", true)
		if serr != nil {
			output.Errorf(serr.Error(), "")
			return output.AsDisplayed(serr)
		}
		return renderStatusOverviewRun(os.Stdout, root, scope, run, jsonOut, defaultFw, strict, rr, showTriageEff, triageFilter, triageValues, noRun)
	}
	return renderStatusFolderSummaryRun(os.Stdout, root, run, jsonOut, framework, rr, showTriage, triageValues, noRun)
}

// runHeadingLine is the line printed above every by-run status table. ENH-276
// Decision 13: under --no-run it says the results have no run name; under --run it
// names the run, exactly as before.
func runHeadingLine(run string, noRun bool) string {
	if noRun {
		return "Showing results recorded with no run name."
	}
	return fmt.Sprintf("Showing results recorded under run '%s'.", run)
}

// formatRunResultCell renders the LAST RESULT column under --run. A framework the
// row represents (wired/picked, or the manual framework on a manual-only default
// view) that has no result under the run shows "not run"; a strict --framework
// miss (no framework for the row) keeps today's em-dash via formatLastResult.
//
// CLAUDE-001 / CODEX-002 (cycle 2): a manual-only default view leaves
// SelectedFramework empty but sets Framework="manual", so "not run" must key on
// the framework the row represents (e.Framework), not SelectedFramework alone.
func formatRunResultCell(e reader.PipelineEntry) string {
	// ENH-275: a row the --framework filter does not select shows a dash (not "not run").
	if e.FilteredOut {
		return formatLastResult("none", "", "")
	}
	if (e.Framework != "" || e.SelectedFramework != "") && (e.LastResult == "none" || e.LastResult == "") {
		return "not run"
	}
	// ENH-170: the bracket text is the worked-out label (e.Label), not the stored
	// framework, so a prime-path result reads [manual]/[agent] and an imported one
	// [<fw>, imported].
	return formatLastResult(e.LastResult, e.LastResultDate, e.Label)
}

// formatOverviewAutomateCell is the per-test-case overview AUTOMATE column. It
// reads "agent" for an agent's prime-path result (Decision 3), worked out from the
// row's run_kind, and otherwise renders the stored stage status exactly as before
// ("manual" for a person's or unknown prime-path result, a glyph for a wired
// framework). The stored AutomateStatus is unchanged (AC13, AC15).
func formatOverviewAutomateCell(e reader.PipelineEntry) string {
	if e.FilteredOut {
		return formatStageStatus("none")
	}
	if e.AutomateStatus == "manual" && e.RunKind == reader.RunKindAgent {
		return "agent"
	}
	return formatStageStatus(e.AutomateStatus)
}

// renderStatusOverviewRun renders the folder/`-r` overview under --run (or, with
// noRun, under --no-run).
func renderStatusOverviewRun(w io.Writer, projectRoot string, scope *reader.ScopeInfo, run string, jsonOut bool, defaultFramework string, strictFramework bool, rr *reader.RunRead, showTriage bool, triageFilter string, triageValues map[string]string, noRun bool) error {
	entries, diags, err := reader.PipelineStatusForRun(projectRoot, scope, defaultFramework, strictFramework, rr)
	if err != nil {
		return err
	}
	// ENH-257 AC14: triage under --run is the note for THIS run (rr.overlay), beside
	// that run's result. An explicit --framework gates the manual-only carrier.
	explicitFramework := ""
	if strictFramework {
		explicitFramework = defaultFramework
	}
	if jsonOut {
		if err := reader.AttachTriageToEntriesForRun(projectRoot, entries, rr, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		if triageFilter != "" {
			entries = filterEntriesByTriage(entries)
		}
		if err := writeStatusJSON(w, entries); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	if showTriage {
		if err := reader.AttachTriageToEntriesForRun(projectRoot, entries, rr, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		if triageFilter != "" {
			entries = filterEntriesByTriage(entries)
		}
	}

	if scope != nil {
		fmt.Fprintf(w, "Scope: %s", scope.RelPath)
		if !scope.Recursive {
			fmt.Fprint(w, " (use -r for recursive)")
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "%s\n\n", runHeadingLine(run, noRun))

	if triageFilter != "" && len(entries) == 0 {
		if !diags.Affected() {
			fmt.Fprintf(w, "No test cases match triage value '%s'.\n", triageFilter)
		}
		return finishWithIdentityDiagnostics(diags)
	}
	// BUG-251: a folder view under --run looks below the folder too (Decision 8/16).
	// The subfolder table is worked out from the one read of the run's records (rr),
	// which is reused -- never read a second time. -r / --json / --triage unchanged.
	if scope != nil && !scope.Recursive && triageFilter == "" {
		// PEER-001: match the project summary, which is given the --framework FLAG value
		// (empty unless passed; BUG-082), not the config default.
		sv, sErr := reader.FolderSubfoldersForRun(projectRoot, scope, explicitFramework, showTriage, rr)
		if sErr != nil {
			return failWithIdentityDiagnostics(diags, sErr)
		}
		return renderStatusFolderViewRun(w, entries, diags, sv, showTriage, noRun)
	}

	if len(entries) == 0 {
		if !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
		}
		return finishWithIdentityDiagnostics(diags)
	}

	renderStatusTestCaseTable(w, entries, showTriage, formatRunResultCell, true, noRun)
	return finishWithIdentityDiagnostics(diags)
}

// renderStatusFolderViewRun is renderStatusFolderView for a --run (or --no-run) folder
// view: the folder's own rows (run result cells and the by-run key), then the FOLDER
// table of its subfolders counted under the run. Like the run overview today, it prints
// no Next hint.
func renderStatusFolderViewRun(w io.Writer, entries []reader.PipelineEntry, ownDiags reader.IdentityDiagnostics, sv reader.SubfolderView, showTriage, noRun bool) error {
	diags := reader.CombineDiagnostics(ownDiags, sv.Diags)
	ownHas := len(entries) > 0
	if ownHas {
		renderStatusTestCaseTable(w, entries, showTriage, formatRunResultCell, true, noRun)
	}
	if sv.HasSubfolders() {
		if ownHas {
			fmt.Fprintln(w)
		}
		renderFolderSummaryTable(w, sv.Entries, showTriage)
	}
	if !ownHas && !sv.HasSubfolders() {
		if !sv.BelowDamaged && !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
		}
	}
	return finishWithIdentityDiagnostics(diags)
}

// renderStatusDetailRun renders the single-test-case detail view under --run (or, with
// noRun, under --no-run). The EXECUTE line's ", run <name>" part is driven by detail.Run,
// which is "" for a no-run record, so it is dropped with no extra code (Decision 13).
func renderStatusDetailRun(w io.Writer, snap *testcase.Snapshot, projectRoot, testCaseID, run string, jsonOut bool, defaultFramework string, strictFramework bool, rr *reader.RunRead, showTriage bool, triageFilter string, triageValues map[string]string, noRun bool) error {
	detail, diags, err := reader.PipelineDetailForRun(snap, projectRoot, testCaseID, defaultFramework, strictFramework, rr)
	if err != nil {
		var oe *testcase.OwnershipError
		if errors.As(err, &oe) {
			output.Errorf(oe.Error(), "")
			return output.AsDisplayed(err)
		}
		return err
	}
	// ENH-257 AC14: the note shown is the one for THIS run (rr.overlay).
	explicitFramework := ""
	if strictFramework {
		explicitFramework = defaultFramework
	}

	if jsonOut {
		if err := reader.AttachTriageToDetailForRun(projectRoot, detail, rr, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		// ENH-265: attach the shown manual result's evidence to the manual entry.
		reader.AttachEvidenceToDetailForRun(projectRoot, detail, rr)
		if err := writeStatusDetailJSON(w, detail); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		// AC18: a broken copy makes the exit non-zero while stdout stays valid JSON.
		if path, broken := brokenRunEvidencePath(detail); broken {
			reportBrokenEvidence(path)
			return output.AsDisplayed(fmt.Errorf("evidence could not be read: %s", path))
		}
		return finishWithIdentityDiagnostics(diags)
	}
	// ENH-265: attach evidence for the screen detail too (rendered under EXECUTE).
	reader.AttachEvidenceToDetailForRun(projectRoot, detail, rr)

	if showTriage {
		if err := reader.AttachTriageToDetailForRun(projectRoot, detail, rr, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
	}
	if triageFilter != "" && selectedDetailTriage(detail) == nil {
		if !diags.Affected() {
			fmt.Fprintf(w, "No test cases match triage value '%s'.\n", triageFilter)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	header := formatTestCaseColumn(detail.TestCaseID, detail.Slug) + ": " + detail.Title
	fmt.Fprintln(w, header)
	fmt.Fprintln(w, strings.Repeat("─", len(header)))
	fmt.Fprintf(w, "%s\n", runHeadingLine(run, noRun))

	createLabel := appendDate(formatDetailLabel(detail.CreateStatus, detail.Requirement), detail.CreateDate)
	fmt.Fprintf(w, "CREATE:     %s (%s)\n", formatStageStatus(detail.CreateStatus), createLabel)

	autoWord, autoBase := formatDetailAutomate(detail)
	autoLabel := appendDate(autoBase, detail.AutomateDate)
	if detail.ManualCoverage != "" && detail.AutomateStatus == "manual" {
		autoLabel += " (" + detail.ManualCoverage + ")"
	}
	fmt.Fprintf(w, "AUTOMATE:   %s (%s)\n", autoWord, autoLabel)

	var execIcon, execLabel string
	if (detail.Framework != "" || detail.SelectedFramework != "") && (detail.LastResult == "none" || detail.LastResult == "") {
		// A framework the detail represents (incl. the manual framework on a
		// manual-only default view) with no result under this run: "not run".
		// CLAUDE-001 / CODEX-002 (cycle 2): key on detail.Framework, not
		// SelectedFramework alone, which a manual-only default view leaves empty.
		execIcon = "—"
		execLabel = "not run"
	} else {
		execLabel = formatExecuteLabel(detail.ExecuteStatus, detail.LastResult, detail.LastResultDate)
		execLabel = appendDate(execLabel, formatRunAt(detail.LastRunAt))
		// ENH-170: the worked-out label (detail.Label), not the stored framework.
		if detail.Framework != "" && detail.LastResult != "none" && detail.LastResult != "" {
			execLabel += " [" + detail.Label + "]"
		}
		if detail.Run != "" {
			execLabel += ", run " + detail.Run
		}
		// ENH-249 (Decision 9): the environment of the displayed result, after the run name.
		// Control characters are made harmless on screen (JSON keeps the exact text).
		if detail.Environment != "" {
			execLabel += ", env " + sanitizeEvidence(detail.Environment)
		}
		if detail.LastRecordedHere != "" && detail.LastRecordedHere != detail.LastRunAt {
			execLabel += ", loaded " + formatRunAt(detail.LastRecordedHere)
		}
		execIcon = formatExecuteStageIcon(detail.ExecuteStatus, detail.LastResult)
	}
	// CODEX-002 (cycle 3): the wired drift warning is current state (Owner Decision
	// 7), shown under --run as in the plain detail view, from the same selected
	// wiring that set detail.Stale.
	if detail.Stale {
		execIcon += " " + output.IconWarning
		execLabel += " " + driftDetailSuffix(selectedWiringDrift(detail))
	}
	fmt.Fprintf(w, "EXECUTE:    %s (%s)\n", execIcon, execLabel)

	// CODEX-002 (cycle 3): manual drift line (BUG-079), current state under --run.
	if detail.DriftDetected {
		driftTime := detail.DriftDetectedAt
		if driftTime == "" {
			driftTime = "unknown"
		}
		fmt.Fprintf(w, "  Drift detected: %s\n", driftTime)
	}

	// ENH-170: one Run by line, from the committed record of this run (Decision 18),
	// printed before the evidence steps as in the Decision 6 mock-up.
	renderRunByLine(w, detail)

	// ENH-265: the evidence of the shown manual result, under the EXECUTE line
	// (Decisions 6/7). Only when the shown framework is manual, so a view of an
	// automated framework shows none (tc-3a86768e). A broken copy prints nothing
	// here; it is reported on stderr with a non-zero exit below (AC18).
	if detail.Framework == "manual" {
		renderRunEvidence(w, selectedRunEvidence(detail))
	}

	// CODEX-002 (cycle 3): Runner provenance (ENH-191) for the selected framework.
	// The adapter is a field a run result may carry (Owner Decision 7), so it is
	// shown here from the run record's last-run adapter, scoped to the framework the
	// EXECUTE line represents (REV-105).
	for _, fe := range detail.Frameworks {
		if fe.Framework != detail.Framework {
			continue
		}
		if !fe.Wired || fe.LastRunAdapter == "" {
			continue
		}
		if fe.WiredAdapter != "" && fe.WiredAdapter != fe.LastRunAdapter {
			fmt.Fprintf(w, "  Runner: %s (wired default: %s)\n", fe.LastRunAdapter, fe.WiredAdapter)
		} else {
			fmt.Fprintf(w, "  Runner: %s\n", fe.LastRunAdapter)
		}
	}

	// ENH-257 AC14: triage block beneath EXECUTE, under --show-triage / --triage,
	// showing this run's note.
	if showTriage {
		renderTriageDetail(w, selectedDetailTriage(detail))
	}

	// CODEX-002 (cycle 3): the Automation path is current wiring state (Owner
	// Decision 7). The log excerpt / Notes block is result-contract provenance and
	// stays out under --run.
	fmt.Fprintln(w)
	// BUG-245 (Decision 5): the same missing-file card treatment under --run / --no-run
	// as the plain card.
	if detail.ArtefactPath != "" {
		line := "Automation: " + detail.ArtefactPath
		if shownArtefactMissing(detail) {
			line += " (file missing)"
		}
		fmt.Fprintln(w, line)
		writeMissingFileCardLines(w, detail)
	}
	// ENH-263 / REV-391 F1: under --run every script record now carries an artefact
	// line (Decision 8), so "Last run:" would otherwise print on every by-run detail,
	// normally repeating the "Automation:" path. Show it only when it names a
	// different path, so the by-run detail output is unchanged from before ENH-263
	// except when the run actually used a different file (AC17).
	if detail.LastRunPath != "" && detail.LastRunPath != detail.ArtefactPath {
		fmt.Fprintf(w, "Last run:   %s\n", detail.LastRunPath)
	}
	// AC18: a broken copy of the shown result exits non-zero; the detail above was
	// still printed.
	if path, broken := brokenRunEvidencePath(detail); broken {
		reportBrokenEvidence(path)
		return output.AsDisplayed(fmt.Errorf("evidence could not be read: %s", path))
	}
	return finishWithIdentityDiagnostics(diags)
}

// selectedRunEvidence returns the evidence attached to the framework entry the
// EXECUTE line represents (the manual entry on a manual view), or nil.
func selectedRunEvidence(detail *reader.PipelineDetailEntry) *evidence.Evidence {
	for i := range detail.Frameworks {
		fe := detail.Frameworks[i]
		if fe.Framework == detail.Framework && fe.Evidence != nil {
			return fe.Evidence
		}
	}
	return nil
}

// brokenRunEvidencePath reports the copy path of any attached evidence that could
// not be read (ENH-265 AC18). Only the shown result's copy is ever attached, so a
// broken one here is always the result being shown.
func brokenRunEvidencePath(detail *reader.PipelineDetailEntry) (string, bool) {
	for i := range detail.Frameworks {
		if ev := detail.Frameworks[i].Evidence; ev != nil && ev.Broken() {
			return ev.Path, true
		}
	}
	return "", false
}

// reportBrokenEvidence prints the ENH-265 Decision 9 message on stderr: the copy
// is named and the evidence could not be read.
func reportBrokenEvidence(path string) {
	output.Errorf(fmt.Sprintf("the evidence for this result could not be read: %s", path),
		"Fix or remove the copy and run gtms again, or the result is shown without its evidence.")
}

// renderRunEvidence prints the manual result's evidence under the EXECUTE line
// (ENH-265 Decision 6). A nil entry or a broken copy prints nothing on stdout (a
// broken copy is reported on stderr); the Null() sentinel prints the "no evidence"
// line; a readable copy prints the steps, then who executed it, the defects and
// the skip reason when present, then the copy path.
func renderRunEvidence(w io.Writer, ev *evidence.Evidence) {
	if ev == nil || ev.Broken() {
		return
	}
	if ev.IsNull() {
		fmt.Fprintln(w, "  No evidence is kept for this result.")
		return
	}
	// CODEX-001 (REV-348): evidence text comes from repository-controlled YAML, so
	// every field is scrubbed of control characters before it is printed, lest a
	// note, name or defect carrying ESC/C1/newline forge or manipulate the terminal.
	// F1 (REV-348 test-reviewer): a multi-line note or skip reason keeps its line
	// breaks -- each line is scrubbed and printed indented. The path is
	// GTMS-generated and needs none. JSON output is unaffected.
	for _, s := range ev.Steps {
		fmt.Fprintf(w, "  Step %s: %s [%s]\n", sanitizeEvidence(s.Step), sanitizeEvidence(s.Name), sanitizeEvidence(s.Status))
		if s.Notes != "" {
			for _, l := range sanitizeEvidenceLines(s.Notes) {
				fmt.Fprintf(w, "    %s\n", l)
			}
		}
		if len(s.Defect) > 0 {
			fmt.Fprintf(w, "    Defects: %s\n", sanitizeEvidenceList(s.Defect))
		}
	}
	// ENH-170 Decision 18: the "Executed by:" line (the name typed into the result
	// file, from the kept copy) is no longer printed. Who ran it is shown on the one
	// "Run by:" line above, taken from the committed execution record only. The
	// evidence object in --json keeps its own executed_by key (unchanged).
	if len(ev.Defect) > 0 {
		fmt.Fprintf(w, "  Defects: %s\n", sanitizeEvidenceList(ev.Defect))
	}
	if ev.SkipReason != "" {
		lines := sanitizeEvidenceLines(ev.SkipReason)
		fmt.Fprintf(w, "  Skip reason: %s\n", lines[0])
		for _, l := range lines[1:] {
			fmt.Fprintf(w, "    %s\n", l)
		}
	}
	fmt.Fprintf(w, "  Evidence: %s\n", ev.Path)
}

// sanitizeEvidence scrubs control characters from one evidence string for screen
// rendering (CODEX-001, REV-348). JSON output never calls this.
func sanitizeEvidence(s string) string { return pathsafe.SanitizeControlChars(s) }

// sanitizeEvidenceLines splits an evidence text (a note, step note or skip
// reason) into its lines (treating CRLF, and a lone CR, as one break) and scrubs
// the other control characters from each line, so a multi-line YAML block scalar
// keeps its line breaks on screen rather than collapsing to one line (F1,
// REV-348 test-reviewer). Always returns at least one element.
func sanitizeEvidenceLines(s string) []string {
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	parts := strings.Split(norm, "\n")
	// L1 (REV-348, test-reviewer and Codex): a `|` block scalar ends in a newline,
	// so Split leaves a final empty element that the renderer (which adds its own
	// newline) would print as a blank indented line. Remove exactly ONE trailing
	// line break -- the terminator -- so any additional trailing blank lines, and
	// blank lines in the middle, are kept.
	if n := len(parts); n > 1 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	for i := range parts {
		// L2 (REV-348 test-reviewer): a tab is a control character; show it as
		// spaces rather than '?'. Every other control character is still scrubbed.
		expanded := strings.ReplaceAll(parts[i], "\t", "    ")
		parts[i] = pathsafe.SanitizeControlChars(expanded)
	}
	return parts
}

// sanitizeEvidenceList scrubs each element and joins them for screen rendering.
func sanitizeEvidenceList(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = pathsafe.SanitizeControlChars(x)
	}
	return strings.Join(out, ", ")
}

// renderStatusFolderSummaryRun renders the no-argument project summary under --run (or,
// with noRun, under --no-run).
func renderStatusFolderSummaryRun(w io.Writer, projectRoot, run string, jsonOut bool, defaultFramework string, rr *reader.RunRead, showTriage bool, triageValues map[string]string, noRun bool) error {
	// ENH-257 AC14: the per-folder TRIAGED count under --show-triage is computed inside
	// PipelineFolderSummaryForRun from its own snapshot, so project-scope
	// status --run --show-triage renders the same partial rows and diagnostics as
	// without triage (REV-335 CODEX-003), counting a test case as triaged only when an
	// active note exists for the run beside that run's result in a current framework.
	entries, diags, err := reader.PipelineFolderSummaryForRun(projectRoot, defaultFramework, rr, showTriage)
	if err != nil {
		return err
	}
	if jsonOut {
		if err := writeStatusFolderJSON(w, entries); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// CODEX-005 (cycle 2): name the run before the empty-state branch so an empty
	// project summary still states which run it is showing.
	fmt.Fprintf(w, "%s\n", runHeadingLine(run, noRun))
	fmt.Fprintln(w)

	if len(entries) == 0 {
		if diags.Affected() {
			return finishWithIdentityDiagnostics(diags)
		}
		fmt.Fprintln(w, "No test cases found.")
		return finishWithIdentityDiagnostics(diags)
	}

	var tbl *output.Table
	if showTriage {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP", "TRIAGED")
	} else {
		tbl = output.NewTable("FOLDER", "TC", "CREATE", "AUTOMATE", "EXECUTE", "SKIP")
	}
	for _, e := range entries {
		tcCol := fmt.Sprintf("%d", e.Created)
		if e.DraftCount == 1 {
			tcCol = fmt.Sprintf("%d (1 draft)", e.Created)
		} else if e.DraftCount > 1 {
			tcCol = fmt.Sprintf("%d (%d drafts)", e.Created, e.DraftCount)
		}
		if showTriage {
			triaged := 0
			if e.Triaged != nil {
				triaged = *e.Triaged
			}
			tbl.AddRow(
				e.Folder,
				tcCol,
				output.IconComplete,
				formatFolderAutomateCell(e),
				formatFolderExecuteCell(e),
				formatFolderSkipCell(e),
				fmt.Sprintf("%d", triaged),
			)
		} else {
			tbl.AddRow(
				e.Folder,
				tcCol,
				output.IconComplete,
				formatFolderAutomateCell(e),
				formatFolderExecuteCell(e),
				formatFolderSkipCell(e),
			)
		}
	}
	tbl.Render(w)
	fmt.Fprintf(w, "\nKey: %s = all pass  %s = some failing  %s = in progress  %s = not yet attempted  %s = skipped\n",
		output.IconComplete, output.IconError, output.IconInProgress, output.IconPending, output.IconSkipped)
	return finishWithIdentityDiagnostics(diags)
}

// statusHint suggests the next action under the list of test cases shown. BUG-236: it is
// worked out from the framework asked for (requestedFramework, the explicit --framework value;
// "" when none was given) and from what the rows need. recognized is true when
// requestedFramework is a script framework GTMS recognises (knownFrameworks); "manual" and
// "agent" are handled before it is consulted, and an unrecognised name gets no hint
// (Decision 12). A row with an active prime-path execute task is left out of the working
// (Decision 13). Returns "" for no hint. The caller prints it as guidance via
// printReadViewHint, so it is silent with guidance off and on stderr with guidance on.
func statusHint(entries []reader.PipelineEntry, requestedFramework string, recognized bool) string {
	switch {
	case requestedFramework == "":
		return noFilterStatusHint(entries) // Decision 6: wording unchanged
	case requestedFramework == "manual":
		return manualFilterStatusHint(entries) // Decision 4
	case requestedFramework == "agent":
		return agentFilterStatusHint(entries) // Decision 4
	case recognized:
		return scriptFrameworkStatusHint(entries, requestedFramework) // Decision 3
	default:
		return "" // Decision 12: a name that is no framework gets no hint
	}
}

// manualRecordHint is the hint for a primed test case whose result is still empty. The same
// line is given under --framework manual (BUG-236) and with no --framework (BUG-275), so it is
// one constant.
const manualRecordHint = "gtms execute <tc-id> --adapter manual-execute  -- record the result"

// noFilterStatusHint is the hint when no --framework was given (Decision 6). A row with
// nothing automated comes first: a project that is unambiguously manual-prime-oriented gets
// the gtms prime hint, otherwise gtms automate (BUG-080/BUG-097/BUG-254). Then a linked script
// that has not been run gets gtms execute, with no adapter name: gtms execute takes the
// adapter from the link record (BUG-275 Decision 5). Last, a primed test case with an empty
// result and no link gets the record line (BUG-275 Decisions 1-3). The order of the rows does
// not matter. If no default automate adapter is configured, the automate hint includes
// --adapter <name> so the user isn't left guessing.
func noFilterStatusHint(entries []reader.PipelineEntry) string {
	needsAutomate := false
	needsExecute := false
	needsRecord := false
	for _, e := range entries {
		switch {
		case e.AutomateStatus == "none":
			needsAutomate = true
		case e.ExecuteStatus != "none":
			// A result, or an execute pending, in progress or errored: nothing to suggest.
		case isPrimedEmptyRow(e):
			needsRecord = true
		default:
			needsExecute = true
		}
	}
	if needsAutomate {
		// BUG-080: when the project is unambiguously manual-prime-oriented,
		// surface the first-class gtms prime command instead of gtms automate.
		if shouldRewriteToPrime() {
			return "gtms prime <tc-id> --framework manual  -- stamp a manual result template"
		}
		return "gtms automate " + adapterHint("automate") + "<tc-id>  -- automate a test case"
	}
	if needsExecute {
		return "gtms execute <tc-id>   -- run an automated test"
	}
	if needsRecord {
		return manualRecordHint
	}
	return ""
}

// isPrimedEmptyRow reports whether a row is a test case primed by gtms prime whose result is
// still empty and that has no link record (BUG-275 Decision 2): a stamped result file
// (ManualReady), no link (not Wired), the AUTOMATE state "manual" and the EXECUTE state "none".
// The two states alone are not enough: a link record for the manual framework with no stamped
// file gives the same two states and keeps the execute line.
func isPrimedEmptyRow(e reader.PipelineEntry) bool {
	return e.ManualReady && !e.Wired && e.AutomateStatus == "manual" && e.ExecuteStatus == "none"
}

// scriptFrameworkStatusHint is the hint under --framework <a script framework> (Decision 3,
// AC6/7/8). A shown row with no wiring for the framework (FilteredOut) names both automate and
// link, with the framework, and never gtms prime -- GTMS cannot tell whether the next step is
// to write the test or to link one that exists. A row wired to the framework and not run names
// gtms execute with the framework. Wiring comes before running when both apply.
func scriptFrameworkStatusHint(entries []reader.PipelineEntry, fw string) string {
	needsWiring := false
	needsExecute := false
	for _, e := range entries {
		// Decision 13 (the prime-path exclusion) is scoped to --framework agent only; under
		// a script framework's filter a row with an active prime-path execute still needs its
		// own framework's wiring or execute hint (Decision 3, AC6/AC7), so it is NOT skipped.
		if e.FilteredOut {
			needsWiring = true
			continue
		}
		if e.ExecuteStatus == "none" && e.AutomateStatus != "none" {
			needsExecute = true
		}
	}
	if needsWiring {
		return "gtms automate <tc-id> --framework " + fw +
			"  -- automate a test case, or gtms link <tc-id> --framework " + fw +
			" --artefact <path>  -- link an existing script"
	}
	if needsExecute {
		return "gtms execute <tc-id> --framework " + fw + "  -- run an automated test"
	}
	return ""
}

// manualFilterStatusHint is the hint under --framework manual (Decisions 4, 5; AC9/10). A row
// with no manual-kind result selected gets the manual prime hint, word for word as today, also
// when it holds an agent's result (never --force). A row primed and not recorded gets the
// manual execute command, whichever adapter stamped the file. Priming comes before recording.
func manualFilterStatusHint(entries []reader.PipelineEntry) string {
	needsPrime := false
	needsRecord := false
	for _, e := range entries {
		if e.HasActivePrimePathExecute {
			continue // Decision 13: a run in flight is left out of the working
		}
		if e.FilteredOut {
			needsPrime = true // no manual-kind result (e.g. only an agent's)
			continue
		}
		if e.LastResult != "" && e.LastResult != "none" {
			continue // recorded
		}
		if e.ManualReady {
			needsRecord = true // primed, not recorded
		} else {
			needsPrime = true // not primed
		}
	}
	if needsPrime {
		return "gtms prime <tc-id> --framework manual  -- stamp a manual result template"
	}
	if needsRecord {
		return manualRecordHint
	}
	return ""
}

// agentFilterStatusHint is the hint under --framework agent (Decisions 4, 5; AC11). A row with
// no agent's result gets the agent's prime command with a run and the gtms-tests-prime skill.
// The hint never says --framework agent (valid only in the read views) or --force, also when a
// row holds a person's result.
func agentFilterStatusHint(entries []reader.PipelineEntry) string {
	for _, e := range entries {
		if e.HasActivePrimePathExecute {
			continue // Decision 13: left out of the working
		}
		if e.FilteredOut || e.LastResult == "" || e.LastResult == "none" {
			return "gtms prime <tc-id> --adapter agent-prime --run <name>" +
				"  -- stamp an agent result template (see the gtms-tests-prime skill)"
		}
	}
	return ""
}

// shouldRewriteToPrime returns true when the status hint should be rewritten
// to the gtms prime command for an un-automated test case.
//
// BUG-080 round-2: the rewrite only fires when the project is unambiguously
// manual-prime-oriented. The real adapter resolver
// (internal/adapter/resolver.go) does not pick a "first registered" adapter
// when no default is set -- it errors out -- so a status hint that picks a
// first-registered would propose a command (gtms prime) the user hadn't
// signalled they wanted in an ambiguous multi-adapter project.
//
// BUG-097: ENH-150 moved manual-prime from adapters.automate to a peer
// adapters.prime bucket (the minimal preset now registers manual-prime under
// prime:). Both shapes must route to the prime hint to preserve ENH-150's
// promised backward compatibility while still picking up the new shape.
//
// BUG-254: when defaults.automate is set, the project's kind is the framework of the
// adapter it names, and the prime default is not read. Every shipped preset sets
// defaults.prime: manual-prime, so reading it told bats and playwright projects to prime a
// manual result. The adapter's name does not decide it: both built-in automate adapters can
// automate a script framework.
//
// With defaults.automate set, rewrite when:
//   - defaults.automate == "manual-prime" (legacy ENH-111 explicit), OR
//   - the adapter it names has `framework: manual` under adapters.automate.
//
// Any other automate default (another framework, no framework, no entry) keeps the
// gtms automate hint.
//
// With no defaults.automate, rewrite when ANY of (the rules before BUG-254, unchanged):
//   - exactly one automate adapter is registered AND it is "manual-prime"
//     (legacy ENH-111 single-adapter shape), OR
//   - defaults.prime == "manual-prime" (ENH-150 explicit prime default), OR
//   - exactly one prime adapter is registered AND it is "manual-prime"
//     (ENH-150 single-prime shape).
//
// Otherwise fall through to the generic gtms automate hint.
func shouldRewriteToPrime() bool {
	cfg := GetConfig()
	if cfg == nil {
		return false
	}
	if automateDefault := cfg.Defaults["automate"]; automateDefault != "" {
		return automateDefault == "manual-prime" || config.DefaultFramework(cfg) == "manual"
	}
	// Legacy ENH-111 shape: manual-prime under adapters.automate
	if adapters, ok := cfg.Adapters["automate"]; ok && len(adapters) == 1 {
		if _, isManualPrime := adapters["manual-prime"]; isManualPrime {
			return true
		}
	}
	// ENH-150 shape: manual-prime under peer adapters.prime bucket
	if cfg.Defaults["prime"] == "manual-prime" {
		return true
	}
	if adapters, ok := cfg.Adapters["prime"]; ok && len(adapters) == 1 {
		if _, isManualPrime := adapters["manual-prime"]; isManualPrime {
			return true
		}
	}
	return false
}

// adapterHint returns "--adapter <name> " if no default is configured for the
// given command, naming the first adapter registered for it in alphabetical
// order, so the hint is the same on every run (BUG-275 Decision 4). Returns ""
// if a default is already set or no adapter is registered for the command.
func adapterHint(command string) string {
	cfg := GetConfig()
	if cfg == nil {
		return ""
	}
	if cfg.Defaults != nil && cfg.Defaults[command] != "" {
		return ""
	}
	if names := cfg.AdapterNames(command); len(names) > 0 {
		return "--adapter " + names[0] + " "
	}
	return ""
}

// selectedWiringDrift returns the wiring_drift value ("" | "testcase" |
// "artefact" | "both") of the framework the detail view selected -- the same
// selected wiring that sets detail.Stale (ENH-225 Decision 3). It never
// aggregates drift across sibling frameworks.
func selectedWiringDrift(detail *reader.PipelineDetailEntry) string {
	for _, fe := range detail.Frameworks {
		if fe.Framework == detail.Framework {
			return fe.WiringDrift
		}
	}
	return ""
}

// driftDetailSuffix maps a wiring_drift kind to the plain-language EXECUTE
// detail suffix (ENH-225 target wording), reusing ENH-222's vocabulary. The
// default guards against an empty kind while detail.Stale is set; it names both
// conditions rather than claiming one it cannot confirm.
func driftDetailSuffix(drift string) string {
	switch drift {
	case "testcase":
		return "-- test case spec changed"
	case "artefact":
		return "-- automation script changed"
	case "both":
		return "-- test case spec and automation script changed"
	default:
		return "-- test case spec and automation script changed"
	}
}

// runStatusDetail displays detailed status for a single test case.
// ENH-082: strictFramework is true when the user supplied --framework on the
// command line, so the detail view shows em-dashes for AUTOMATE/EXECUTE
// instead of falling back to a different framework's record.
func runStatusDetail(w io.Writer, snap *testcase.Snapshot, projectRoot, testCaseID string, jsonOut bool, defaultFramework string, strictFramework bool, showTriage bool, triageFilter string, triageValues map[string]string) error {
	// F3: direct single-TC read resolves ownership once and reuses that snapshot
	// for the rest of the read (one project-wide enumeration per operation). ENH-205
	// shares that one snapshot with the qualified scoped-owner check.

	detail, diags, err := reader.PipelineDetailWithSnapshot(snap, projectRoot, testCaseID, defaultFramework, strictFramework)
	if err != nil {
		// ADR-024 / BUG-185 / BUG-188: direct single-TC read refuses an ambiguous id
		// (naming its owners) or an unprovable candidate (with its repair), visibly
		// on stderr with a non-zero exit, rather than presenting one arbitrary owner.
		var oe *testcase.OwnershipError
		if errors.As(err, &oe) {
			output.Errorf(oe.Error(), "")
			return output.AsDisplayed(err)
		}
		return err
	}
	// BUG-193 / REV-170 CODEX-001: see runStatusOverview.
	explicitFramework := ""
	if strictFramework {
		explicitFramework = defaultFramework
	}

	if jsonOut {
		// Per-TC JSON always exposes triage (no presentation flag). A --triage
		// filter narrows attachment to matching active records; a non-matching
		// single-test-case view returns the object WITHOUT a triage member
		// rather than an empty collection (tc-cd5d4d75 step 7).
		if err := reader.AttachTriageToDetailFromScan(projectRoot, detail, diags, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		if err := writeStatusDetailJSON(w, detail); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		// BUG-209 section 8: stdout JSON stays clean; a refusal goes to stderr and
		// makes the exit non-zero, because the detail may be missing evidence.
		return finishWithIdentityDiagnostics(diags)
	}

	// Human output. Attach triage only when it will be shown (showTriage already
	// ORs an active --triage filter), so default detail output is byte-identical.
	if showTriage {
		if err := reader.AttachTriageToDetailFromScan(projectRoot, detail, diags, triageValues, triageFilter, explicitFramework); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
	}
	// ENH-202: a --triage filter that matches nothing is a successful, empty
	// result -- print the diagnostic and stop before rendering the record body
	// (tc-cd5d4d75 step 4).
	if triageFilter != "" && selectedDetailTriage(detail) == nil {
		if !diags.Affected() {
			fmt.Fprintf(w, "No test cases match triage value '%s'.\n", triageFilter)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// Header
	header := formatTestCaseColumn(detail.TestCaseID, detail.Slug) + ": " + detail.Title
	fmt.Fprintln(w, header)
	fmt.Fprintln(w, strings.Repeat("\u2500", len(header)))

	// Stage statuses -- per-stage timestamps are appended inside the paren
	// clause via appendDate (which skips on em-dash / empty inputs).
	createLabel := appendDate(formatDetailLabel(detail.CreateStatus, detail.Requirement), detail.CreateDate)
	fmt.Fprintf(w, "CREATE:     %s (%s)\n",
		formatStageStatus(detail.CreateStatus),
		createLabel)

	autoWord, autoBase := formatDetailAutomate(detail)
	autoLabel := appendDate(autoBase, detail.AutomateDate)
	// ENH-134/ENH-253: append the manual recording state to the AUTOMATE label. The
	// state is four-valued now: "prepared"/"recorded" read as before, while "filled"
	// reads "filled in, not recorded" and "unknown" reads "recording not known" (AC8/AC9a).
	if detail.ManualCoverage != "" && detail.AutomateStatus == "manual" {
		autoLabel += " (" + manualCoverageWord(detail.ManualCoverage) + ")"
	}
	fmt.Fprintf(w, "AUTOMATE:   %s (%s)\n", autoWord, autoLabel)

	execLabel := formatExecuteLabel(detail.ExecuteStatus, detail.LastResult, detail.LastResultDate)
	// Timestamp goes BEFORE the framework-bracket append so the output
	// reads "Pass, 2026-04-16 14:32 UTC [bats]" -- substring matches on
	// "[bats]" / "fail [playwright]" stay intact.
	execLabel = appendDate(execLabel, formatRunAt(detail.LastRunAt))
	// ENH-170: the bracket is the worked-out label (detail.Label), not the stored
	// framework, so a prime-path result reads [manual]/[agent].
	if detail.Framework != "" && detail.LastResult != "none" && detail.LastResult != "" {
		execLabel += " [" + detail.Label + "]"
	}
	// ENH-240 (AC10a): show the run label of the displayed result on the EXECUTE line,
	// after the framework bracket. Gated on a non-empty run so the line is byte-identical
	// to before when the result carries no run name.
	if detail.Run != "" {
		execLabel += ", run " + detail.Run
	}
	// ENH-249 (Decision 9): the environment of the displayed result, after the run name.
	// Control characters are made harmless on screen (JSON keeps the exact text).
	if detail.Environment != "" {
		execLabel += ", env " + sanitizeEvidence(detail.Environment)
	}
	// ENH-254 (Decision 5, clarifications 1 and 2): after the run name, show
	// "loaded <recorded> UTC" when the recorded time differs from the time the test
	// ran (a loaded result). LastRecordedHere is set by the reader only when the two
	// differ, so a live run leaves this off and the line is byte-identical to before.
	if detail.LastRecordedHere != "" && detail.LastRecordedHere != detail.LastRunAt {
		// formatRunAt already yields "YYYY-MM-DD HH:MM UTC"; do not append UTC again.
		execLabel += ", loaded " + formatRunAt(detail.LastRecordedHere)
	}
	// BUG-162 Symptom A: the per-TC detail EXECUTE line is RESULT-AWARE (ADR-021
	// amendment). A cleanly completed run whose test outcome is `fail` must render
	// ✗ beside the "Fail" label, not ✓ -- folding LastResult the same way `gtms map`
	// does, via the shared output.ExecuteResultIcon. The orthogonal ENH-130 data is
	// untouched (ExecuteStatus stays "complete" for a fail). The status TABLE/overview
	// (runStatusOverview) stays STATUS-TIED per BUG-078 and is NOT changed.
	execIcon := formatExecuteStageIcon(detail.ExecuteStatus, detail.LastResult)
	if detail.Stale {
		// ENH-225: name the actual drift kind (spec, script, or both) in plain
		// language, replacing the old blanket "script modified since last run".
		// The kind is read from the SAME selected wiring/framework that sets
		// detail.Stale today (Decision 3), so framework selection is unchanged
		// and sibling-framework drift is never folded in.
		execIcon += " " + output.IconWarning
		execLabel += " " + driftDetailSuffix(selectedWiringDrift(detail))
	}
	// ENH-253: a filled / unknown prime-path result is marked not-recorded at the very
	// end of the EXECUTE line, after run/env/loaded (tc-ba4250dd step 4). The reader
	// (ManualStateMark) sets it only for a manual result the row shows and clears it on
	// a filtered-out row, so the CLI stays thin. It is empty in the by-run view (Decision 7).
	if detail.ManualStateMark != "" {
		execLabel += ", " + detail.ManualStateMark
	}
	fmt.Fprintf(w, "EXECUTE:    %s (%s)\n", execIcon, execLabel)

	// BUG-079: drift detection line under EXECUTE when present.
	// Raw RFC3339 timestamp (not formatRunAt) so it stays byte-comparable
	// with drift_detected_at in JSON and the manual result file.
	//
	// ENH-252 / REV-399: the wording is chosen from the CAUSE the reader recorded, not
	// from whether a timestamp happens to be present. The later-edit cause
	// (SpecChangedSinceRecorded) names the change; execute-time drift keeps its timestamp,
	// or "unknown" when the stored drift carries no drift-detected-at -- unchanged from
	// before ENH-252, and matching what the --run view prints.
	if detail.DriftDetected {
		if detail.SpecChangedSinceRecorded {
			fmt.Fprintf(w, "  Drift detected: test case spec changed since this result was recorded\n")
		} else {
			driftTime := detail.DriftDetectedAt
			if driftTime == "" {
				driftTime = "unknown"
			}
			fmt.Fprintf(w, "  Drift detected: %s\n", driftTime)
		}
	}

	// ENH-170: one Run by line, from the committed record only (Decision 18).
	renderRunByLine(w, detail)

	// ENH-191: Runner provenance line for wiring-derived entries with an
	// execution result. Shows the adapter that actually ran, and appends the
	// wired default when they differ.
	//
	// REV-105 CLAUDE-001: scope this to the framework the EXECUTE line above
	// represents (detail.Framework). detail.Frameworks holds one entry per
	// wiring record -- all frameworks, unfiltered -- so on a multi-wired TC
	// viewed with a --framework selector the unscoped loop rendered a second,
	// unlabeled Runner line for the OTHER framework's runner directly under
	// the selected framework's EXECUTE result, misattributing provenance. The
	// EXECUTE line is already scoped to detail.Framework; the Runner line must
	// match it so exactly one runner is shown, for the result on display.
	for _, fe := range detail.Frameworks {
		if fe.Framework != detail.Framework {
			continue
		}
		if !fe.Wired || fe.LastRunAdapter == "" {
			continue
		}
		if fe.WiredAdapter != "" && fe.WiredAdapter != fe.LastRunAdapter {
			fmt.Fprintf(w, "  Runner: %s (wired default: %s)\n", fe.LastRunAdapter, fe.WiredAdapter)
		} else {
			fmt.Fprintf(w, "  Runner: %s\n", fe.LastRunAdapter)
		}
	}

	// ENH-202: triage block beneath EXECUTE, under --show-triage / --triage.
	if showTriage {
		renderTriageDetail(w, selectedDetailTriage(detail))
	}

	fmt.Fprintln(w)

	// File paths. BUG-245 (Decision 5): the shown framework's "Automation:" line ends
	// " (file missing)" when its linked file is missing, and one "Missing file:" line
	// follows -- directly under "Automation:", before "Last run:" -- for each OTHER
	// linked framework in scope whose file is missing.
	if detail.ArtefactPath != "" {
		line := "Automation: " + detail.ArtefactPath
		if shownArtefactMissing(detail) {
			line += " (file missing)"
		}
		fmt.Fprintln(w, line)
		writeMissingFileCardLines(w, detail)
	}
	if detail.LastRunPath != "" {
		fmt.Fprintf(w, "Last run:   %s\n", detail.LastRunPath)
	}

	// ENH-077/ENH-123: diagnostic notes block rendered under the file-paths
	// section when the most recent execute outcome is fail or error AND the
	// committed automation record carries a non-empty notes payload. Passing
	// runs, never-run TCs, and records without notes content render nothing.
	if detail.Notes != "" && (detail.LastResult == "fail" || detail.LastResult == "error") {
		fmt.Fprintln(w)
		header := "Notes:"
		if detail.NotesSpill != "" {
			header = fmt.Sprintf("Notes:  (truncated to 64 KB \u2014 full output at %s)", detail.NotesSpill)
		}
		fmt.Fprintln(w, header)
		for _, line := range strings.Split(strings.TrimRight(detail.Notes, "\n"), "\n") {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}

	return finishWithIdentityDiagnostics(diags)
}

// selectedDetailTriage returns the triage object attached to the detail's
// SELECTED framework entry, or nil. Detail presentation and filtering key off
// the selected framework so a sibling framework's classification never renders
// or matches (ENH-202 / tc-82eebc80).
func selectedDetailTriage(detail *reader.PipelineDetailEntry) *reader.FrameworkTriage {
	if detail == nil {
		return nil
	}
	if detail.SelectedFramework != "" {
		// BUG-206: manual-ONLY (unwired) `--framework manual` keeps its triage at
		// the test-case top level (Owner Decision 2). No-op pre-fix.
		if detail.SelectedFramework == "manual" && !detail.Wired {
			return detail.Triage
		}
		// Same rule as selectedFrameworkTriage: a selected framework answers
		// for itself and never inherits the entry-level carrier (BUG-193 worktree review, 2026-09-13).
		for i := range detail.Frameworks {
			if detail.Frameworks[i].Framework == detail.SelectedFramework {
				return detail.Frameworks[i].Triage
			}
		}
		return nil
	}
	// BUG-193: manual-only detail carries the manual triage at the test-case level.
	return detail.Triage
}

// renderTriageDetail prints the single-test-case TRIAGE block beneath EXECUTE.
// It shows the stable value (never the label), the optional summary and defect
// (each omitted independently when empty), and a self-explanatory changed-result
// line. A resolved record is treated as untriaged in the human detail and shows
// nothing. tc-23ab0b6b / tc-8ed5c09e.
func renderTriageDetail(w io.Writer, t *reader.FrameworkTriage) {
	if t == nil || t.Status != "active" {
		return
	}
	changed := t.ResultChangedSinceTriage != nil && *t.ResultChangedSinceTriage
	line := "TRIAGE:     " + t.Value
	if changed {
		line += " " + output.IconWarning
	}
	fmt.Fprintln(w, line)
	// ENH-209: summary and defect are persisted record content reaching the
	// terminal at read time, so harden this reference renderer with the same
	// shared control-character sanitiser the triage --show/--list surfaces use.
	// Ordinary prose is unchanged (the sanitiser is a no-op on clean text);
	// status JSON is untouched.
	if t.Summary != "" {
		fmt.Fprintf(w, "  Summary:  %s\n", pathsafe.SanitizeControlChars(t.Summary))
	}
	if t.Defect != "" {
		fmt.Fprintf(w, "  Defect:   %s\n", pathsafe.SanitizeControlChars(t.Defect))
	}
	switch {
	case changed:
		// Name both results so the warning is self-explanatory in place.
		fmt.Fprintf(w, "  Snapshot: %s; latest result: %s\n", t.Snapshot.Result, t.LatestResult)
	case t.ResultChangedSinceTriage == nil:
		// No latest terminal result to compare -- state it rather than implying
		// the result is unchanged.
		fmt.Fprintf(w, "  Snapshot: %s; latest result: unavailable\n", t.Snapshot.Result)
	}
	if changed {
		fmt.Fprintln(w)
		fmt.Fprintf(w, "%s = result changed since triage\n", output.IconWarning)
	}
}

// formatTestCaseColumn returns the test case ID with its slug appended if available.
// e.g. "tc-a1b2c3d  login-happy" or just "tc-a1b2c3d" when slug is empty.
func formatTestCaseColumn(id, slug string) string {
	if slug == "" {
		return id
	}
	return id + "  " + slug
}

// formatStageStatus returns the status icon for a pipeline stage.
func formatStageStatus(status string) string {
	switch status {
	case "complete":
		return output.IconComplete
	case "in-progress":
		return output.IconInProgress
	case "pending":
		return output.IconPending
	case "developed":
		return output.IconComplete
	case "error":
		return output.IconError
	case "skipped":
		return output.IconSkipped
	case "manual":
		return "manual"
	case "none":
		return "\u2014" // em dash
	default:
		return "\u2014"
	}
}

// formatExecuteStageIcon returns the EXECUTE icon for the per-TC detail view,
// folding the orthogonal ENH-130 test result into the glyph (BUG-162 Symptom A,
// ADR-021 amendment). Lifecycle states keep status-detail's own front-half:
// in-progress -> ●, pending(+no result) -> ○, and lifecycle error -> ✗
// (status detail's error glyph; `gtms map` uses ⚠ for error and that divergence
// is intentional and out of scope). Terminal results (pass/fail/skipped) route
// through the SHARED output.ExecuteResultIcon so detail and map cannot diverge.
//
// This is the detail-view derivation ONLY. The status table/overview
// (runStatusOverview) deliberately stays status-tied via formatStageStatus
// (BUG-078) and must not call this.
func formatExecuteStageIcon(executeStatus, lastResult string) string {
	switch {
	case executeStatus == "in-progress":
		return output.IconInProgress
	case executeStatus == "error":
		return output.IconError
	case executeStatus == "pending" && (lastResult == "none" || lastResult == ""):
		return output.IconPending
	default:
		return output.ExecuteResultIcon(lastResult)
	}
}

// formatLastResult formats the last result column.
// When framework is non-empty, it appends [framework] after the result.
func formatLastResult(result, date, framework string) string {
	if result == "none" || result == "" {
		return "\u2014" // em dash
	}
	// "error", "pass", "fail" all display as their text value
	s := result
	if date != "" {
		s = fmt.Sprintf("%s (%s)", result, date)
	}
	if framework != "" {
		s += " [" + framework + "]"
	}
	return s
}

// formatDetailLabel returns a context label for a stage in detail view.
func formatDetailLabel(status, info string) string {
	switch status {
	case "complete", "developed":
		label := "Complete"
		if info != "" {
			label = info
		}
		return label
	case "in-progress":
		return "In progress"
	case "pending":
		return "Pending"
	case "error":
		return "Error"
	case "manual":
		return "Manual testing"
	default:
		return "\u2014"
	}
}

// formatDetailAutomate returns the AUTOMATE-line status word and base label for a
// single-test-case detail view. For an agent's prime-path result (Decision 14) it
// reads "agent" and "Agent testing"; otherwise it is unchanged -- "manual" /
// "Manual testing" for a person's or unknown prime-path result, and the stored
// stage word/label for a wired framework. The stored AutomateStatus is unchanged
// (AC13); only the display is worked out from run_kind.
func formatDetailAutomate(detail *reader.PipelineDetailEntry) (word, label string) {
	if detail.AutomateStatus == "manual" && detail.RunKind == reader.RunKindAgent {
		return "agent", "Agent testing"
	}
	return formatStageStatus(detail.AutomateStatus), formatDetailLabel(detail.AutomateStatus, detail.Framework)
}

// manualCoverageWord maps the ENH-253 four-valued recording state to the word shown
// inside the AUTOMATE-line parentheses. "prepared" and "recorded" are unchanged;
// "filled" and "unknown" read in plain English so a person can tell them from a
// recorded result (AC8/AC9a/AC10).
func manualCoverageWord(state string) string {
	switch state {
	case reader.ManualStateFilled:
		return "filled in, not recorded"
	case reader.ManualStateUnknown:
		return "recording not known"
	default:
		return state // "prepared" | "recorded"
	}
}

// renderRunByLine prints the one "Run by:" line for a single-test-case view
// (Decisions 6, 13, 18). The name is the one on the committed execution record
// (gated by applyRunKinds: present only for a known kind with a recorded name),
// made safe for a terminal and printed on one line (AC9b). Nothing is printed when
// no name is known -- no "not recorded" placeholder (AC9).
func renderRunByLine(w io.Writer, detail *reader.PipelineDetailEntry) {
	if detail.RunBy != "" {
		fmt.Fprintf(w, "  Run by: %s\n", sanitizeEvidence(detail.RunBy))
	}
}

// formatExecuteLabel returns the execute stage label for detail view.
func formatExecuteLabel(executeStatus, result, date string) string {
	// Error execute status shows "Error" (infrastructure/automation problem)
	if executeStatus == "error" || result == "error" {
		return "Error"
	}
	// Runtime-skipped shows "Skipped"
	if result == "skipped" {
		return "Skipped"
	}
	if result == "none" || result == "" {
		return "\u2014"
	}
	label := capitalize(result)
	if date != "" {
		label = fmt.Sprintf("%s (%s)", label, date)
	}
	return label
}

// capitalize returns the string with its first letter upper-cased.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// appendDate appends a timestamp/date to an existing detail-view label
// (the text inside the parens of a CREATE / AUTOMATE / EXECUTE line),
// rendered as ", <value>" to keep the view compact.
//
// Skip rules:
//   - If the label is empty or an em-dash ("--"), do not append -- the stage
//     has never run and a trailing date would be misleading.
//   - If the date is empty, do not append.
func appendDate(label, date string) string {
	if label == "" || label == "\u2014" || date == "" {
		return label
	}
	return label + ", " + date
}

// formatRunAt renders an ISO 8601 (RFC3339) UTC timestamp as a compact
// human-readable form for the EXECUTE line: "YYYY-MM-DD HH:MM UTC".
// Returns "" for empty input or parse failure (appendDate will skip the
// append in that case).
func formatRunAt(iso string) string {
	if iso == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// writeStatusJSON outputs the pipeline entries as indented JSON.
func writeStatusJSON(w io.Writer, entries []reader.PipelineEntry) error {
	if entries == nil {
		entries = []reader.PipelineEntry{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(entries)
}

// writeStatusDetailJSON outputs a single pipeline detail entry as indented JSON.
func writeStatusDetailJSON(w io.Writer, detail *reader.PipelineDetailEntry) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(detail)
}
