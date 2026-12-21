package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

func newGapsCmd() *cobra.Command {
	var jsonOut bool
	var recursive bool
	var framework string

	cmd := &cobra.Command{
		Use:   "gaps [folder]",
		Short: "Show test coverage gaps",
		Long: `Analyse the project for test coverage gaps across the wiring-aware
categories: missing automation, currently failing,
execution errors, runtime-skipped, test case specs changed, automation scripts changed,
missing artefacts, and manual test cases with spec drift.

  gtms gaps              -- folder summary table (per-folder gap counts)
  gtms gaps bug-022      -- scoped to gtms/test/cases/bug-022/ (full category breakdown)
  gtms gaps tc-a1b2c3d4  -- error (positional arg is a folder; use 'gtms status tc-...' for per-TC views)
  gtms gaps --json       -- machine-readable JSON output
  gtms gaps -r           -- include test cases from subdirectories
  gtms gaps --framework bats  -- limit the report to one framework's coverage

When a folder's test cases are in subfolders, the folder view names those subfolders in
one line (how many test cases in which subfolders) instead of, or after, its report.
--json is not changed: it covers only the test cases directly in the folder and keeps
its shape; use -r to include the subfolders.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := GetProjectRoot()
			cfg := GetConfig()

			// ENH-275 Decision 13: gaps does not take the two filter words. `agent` is
			// refused like the other commands (gaps never shows run_kind), and `manual`
			// prints what it prints today. The refusal comes before any output.
			if err := refuseReservedFramework(framework); err != nil {
				return err
			}

			// BUG-128 v2: non-fatal "did you mean" hint (stderr only).
			if hint := frameworkHint(framework, knownFrameworks(cfg, root)); hint != "" {
				fmt.Fprintln(os.Stderr, hint)
			}

			defaultFw := config.DefaultFramework(cfg)
			if framework != "" {
				defaultFw = framework
			}
			// ENH-082: explicit --framework enables strict per-TC selection;
			// config-default fallback is unchanged.
			strict := framework != ""

			if len(args) == 0 {
				// No arg: -r → recursive flat list; default → folder summary
				if recursive {
					scope, serr := buildScopeFromArg(root, "", true)
					if serr != nil {
						output.Errorf(serr.Error(), "")
						return output.AsDisplayed(serr)
					}
					return runGaps(os.Stdout, root, scope, jsonOut, defaultFw, strict)
				}
				// BUG-082: pass the explicit --framework value, not the
				// config default. When no flag is given, framework == ""
				// and GapsFolderSummary skips framework filtering,
				// counting ALL non-manual wiring as automated.
				return runGapsFolderSummary(os.Stdout, root, jsonOut, framework)
			}

			// BUG-081: existence-first guard against TC-ID-shaped args.
			// isTestCaseID is a loose prefix check, so a legitimate folder named
			// e.g. "tc-regression" must still scope normally. Only reject when
			// the arg is TC-shaped AND no folder of that name exists. REV-119:
			// IsBulkFolder delegates to the containment-checked resolver, so an
			// out-of-tree symlink is NOT treated as an existing folder here.
			trimmedArg, terr := trimPaddedTestCaseID(root, args[0])
			if terr != nil {
				output.Errorf(terr.Error(), "")
				return output.AsDisplayed(terr)
			}
			normalised := normaliseTarget(trimmedArg)
			if isTestCaseID(normalised) && !IsBulkFolder(root, normalised) {
				output.Errorf("argument must be a folder, not a TC ID",
					"Use 'gtms status "+normalised+"' for per-TC detail.")
				return output.AsDisplayed(fmt.Errorf("argument must be a folder, not a TC ID"))
			}

			folder, err := validateFolderArg(args[0])
			if err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			scope, serr := buildScopeFromArg(root, folder, recursive)
			if serr != nil {
				output.Errorf(serr.Error(), "")
				return output.AsDisplayed(serr)
			}
			return runGaps(os.Stdout, root, scope, jsonOut, defaultFw, strict)
		},
	}

	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Include test cases from subdirectories")
	cmd.Flags().StringVar(&framework, "framework", "", "Limit the report to one framework")

	return cmd
}

// runGapsFolderSummary displays the folder summary view for gaps (no-arg default).
func runGapsFolderSummary(w io.Writer, projectRoot string, jsonOut bool, defaultFramework string) error {
	entries, diags, err := reader.GapsFolderSummaryWithDiagnostics(projectRoot, defaultFramework)
	if err != nil {
		return err
	}

	if jsonOut {
		if err := writeGapsFolderJSON(w, entries); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	if len(entries) == 0 {
		if diags.Affected() {
			return finishWithIdentityDiagnostics(diags)
		}
		fmt.Fprintln(w, "No test cases found.")
		printReadViewHint("Next: gtms create <folder> --reference <doc>  -- create your first test cases")
		return finishWithIdentityDiagnostics(diags)
	}

	// CON-023 / ENH-146: "Not run here" is not a gap -- fresh clones legitimately
	// have all wiring un-run locally. The NOT EXECUTED column is therefore
	// dropped from the folder-summary human surface. The `not_executed`
	// JSON field is kept on GapsFolderSummaryEntry for shape stability but
	// is no longer populated.
	// ENH-202: TRIAGED / UNTRIAGED partition the created population and are shown
	// unconditionally (no --show-triage gate on gaps). For every row,
	// TRIAGED + UNTRIAGED == CREATED, independent of execution result.
	tbl := output.NewTable("FOLDER", "CREATED", "NOT AUTOMATED", "FAILING", "TRIAGED", "UNTRIAGED")
	for _, e := range entries {
		tbl.AddRow(
			e.Folder,
			fmt.Sprintf("%d", e.Created),
			fmt.Sprintf("%d", e.NotAutomated),
			fmt.Sprintf("%d", e.Failing),
			fmt.Sprintf("%d", e.Triaged),
			fmt.Sprintf("%d", e.Untriaged),
		)
	}
	tbl.Render(w)

	printReadViewHint("Next: gtms gaps <folder>  -- see detailed gap breakdown")
	return finishWithIdentityDiagnostics(diags)
}

// writeGapsFolderJSON outputs the gaps folder summary as indented JSON.
func writeGapsFolderJSON(w io.Writer, entries []reader.GapsFolderSummaryEntry) error {
	if entries == nil {
		entries = []reader.GapsFolderSummaryEntry{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(entries)
}

// runGaps displays the gap report for test cases within the scope.
// ENH-082: strictFramework is true when the user supplied --framework explicitly,
// causing per-TC categorisation to skip TCs without a matching framework record.
func runGaps(w io.Writer, projectRoot string, scope *reader.ScopeInfo, jsonOut bool, defaultFramework string, strictFramework bool) error {
	report, diags, err := reader.GapsWithDiagnostics(projectRoot, scope, defaultFramework, strictFramework)
	if err != nil {
		return err
	}

	if jsonOut {
		if err := writeGapsJSON(w, report); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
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

	// BUG-251: a folder view (a folder target, not -r, not --json) looks one level
	// below the folder and prints one line naming the subfolders. The count never
	// changes what gaps counts (Decision 4), so the look below uses no framework
	// filter. --json returned earlier and is unchanged (Decision 2).
	if scope != nil && !scope.Recursive {
		// Count-only look below (CLAUDE-002): gaps reads no automation records, tasks
		// or triage for its one-line count, so a malformed task file is never warned
		// about here (gaps -r does not scan tasks).
		sv, sErr := reader.FolderSubfolderNames(projectRoot, scope)
		if sErr != nil {
			return failWithIdentityDiagnostics(diags, sErr)
		}
		return runGapsFolderView(w, scope, report, diags, sv)
	}

	// Distinguish empty project from fully covered
	if report.TotalGaps() == 0 {
		if report.TotalTestCases == 0 {
			// ADR-024 5b (e) point 7: an all-affected read is not an empty state.
			if !diags.Affected() {
				fmt.Fprintln(w, "No test cases found.")
				printReadViewHint("Next: gtms create <folder> --reference <doc>  -- create your first test cases")
			}
		} else {
			fmt.Fprintln(w, "No coverage gaps found.")
		}
		return finishWithIdentityDiagnostics(diags)
	}

	printGapsReportBody(w, report)
	return finishWithIdentityDiagnostics(diags)
}

// printGapsReportBody prints the GAPS REPORT heading and every category. It is the
// body of the scoped gaps report, shared by the plain path and the BUG-251 folder view.
func printGapsReportBody(w io.Writer, report *reader.GapReport) {
	fmt.Fprintln(w, "GAPS REPORT")
	fmt.Fprintln(w, "\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500")
	fmt.Fprintln(w)

	// CON-023 / ENH-146 wiring-aware category set. BUG-138: "Requirements without
	// test cases" retired; the JSON "no_tests" key is kept for shape stability.
	printGapCategory(w, "Test cases without automation", report.NoAutomation)
	// ENH-202: the currently-failing heading carries the triaged/untriaged split.
	printCurrentlyFailing(w, report.CurrentlyFailing, report.CurrentlyFailingTriaged, report.CurrentlyFailingUntriaged)
	printGapCategory(w, "Execution errors", report.ExecutionErrors)
	printGapCategory(w, "Runtime-skipped tests", report.RuntimeSkipped)
	printGapCategory(w, "Test case specs changed", report.StaleTestCaseHash)
	printGapCategory(w, "Automation scripts changed", report.StaleArtefactHash)
	printGapCategory(w, "Missing artefacts", report.MissingArtefact)
	printGapCategory(w, "Manual results with TC drift", report.DriftDetected)
}

// runGapsFolderView renders the BUG-251 gaps folder view on screen (Decisions 3, 4,
// 14, 17). A folder of only subfolders prints one line naming them instead of the false
// "No test cases found."; a folder with test cases of its own prints its report as
// today and then one "Not shown:" line. A spec file below the folder that cannot be
// counted makes the view warn and exit 1 via the recursive diagnostics, and such a
// folder is never called empty. The scope line has already been printed.
func runGapsFolderView(w io.Writer, scope *reader.ScopeInfo, report *reader.GapReport, ownDiags reader.IdentityDiagnostics, sv reader.SubfolderView) error {
	// Surface the union of the shallow read (ownDiags) and the recursive subtree read
	// (sv.Diags), so the shallow diagnostics are consumed and each identity is named
	// once (ADR-024 (e); Decision 14).
	diags := reader.CombineDiagnostics(ownDiags, sv.Diags)
	if report.TotalTestCases == 0 {
		// No own test cases resolved. CLAUDE-001: if the folder's OWN spec files are
		// damaged (ownDiags affected), the folder is NOT empty, so do not print the
		// false "No test cases directly in this folder." -- name the subfolders and let
		// the warnings stand (Decision 14, ADR-024 5b (e)).
		if sv.HasSubfolders() {
			if ownDiags.Affected() {
				fmt.Fprintf(w, "%s.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
			} else {
				fmt.Fprintf(w, "No test cases directly in this folder. %s.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
			}
			printReadViewHint("Next: gtms gaps " + folderRelFromScope(scope) + " -r  -- include the subfolders")
			return finishWithIdentityDiagnostics(diags)
		}
		// Nothing countable below. Decision 14: a damaged file below (or own-file
		// damage) prints the scope line and the warnings only -- never the empty hint.
		if !sv.BelowDamaged && !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
			printReadViewHint("Next: gtms create <folder> --reference <doc>  -- create your first test cases")
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// The folder has test cases of its own: its report as today, then one Not-shown line.
	if report.TotalGaps() == 0 {
		fmt.Fprintln(w, "No coverage gaps found.")
	} else {
		printGapsReportBody(w, report)
	}
	if sv.HasSubfolders() {
		fmt.Fprintf(w, "Not shown: %s. Use -r to include them.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
	}
	return finishWithIdentityDiagnostics(diags)
}

// printGapCategory prints a single gap category with its entries.
func printGapCategory(w io.Writer, title string, entries []reader.GapEntry) {
	fmt.Fprintf(w, "%s: %d\n", title, len(entries))
	for _, e := range entries {
		fmt.Fprintf(w, "  %s  %s\n", e.ID, e.Title)
	}
	fmt.Fprintln(w)
}

// printCurrentlyFailing prints the currently-failing category with the ENH-202
// triaged/untriaged split in the heading. The entry lines keep the pre-ENH-202
// format exactly -- the split is carried by the heading, not by turning the list
// into a per-entry triage report (tc-716af7e0 step 2). This replaced the older
// printGapCategoryWithSince, which was removed as dead code (REV-148
// CLAUDE-004); `go vet` does not flag unused functions but `make lint` does.
func printCurrentlyFailing(w io.Writer, entries []reader.GapEntry, triaged, untriaged int) {
	fmt.Fprintf(w, "Currently failing: %d (%d triaged, %d untriaged)\n", len(entries), triaged, untriaged)
	for _, e := range entries {
		if e.Since != "" {
			fmt.Fprintf(w, "  %s  %s (fail since %s)\n", e.ID, e.Title, e.Since)
		} else {
			fmt.Fprintf(w, "  %s  %s\n", e.ID, e.Title)
		}
	}
	fmt.Fprintln(w)
}

// writeGapsJSON outputs the gap report as indented JSON.
// Nil slices are initialized to empty slices so they serialize as [] not null.
// CON-023 / ENH-146 retired SpecButNoRecord / NeverExecuted / StaleExecution
// (json:"-" carriers -- not normalized here).
func writeGapsJSON(w io.Writer, report *reader.GapReport) error {
	// BUG-138: NoTests retired from the human surface but kept in JSON
	// for shape stability (always []).
	if report.NoTests == nil {
		report.NoTests = []reader.GapEntry{}
	}
	if report.NoAutomation == nil {
		report.NoAutomation = []reader.GapEntry{}
	}
	if report.CurrentlyFailing == nil {
		report.CurrentlyFailing = []reader.GapEntry{}
	}
	if report.ExecutionErrors == nil {
		report.ExecutionErrors = []reader.GapEntry{}
	}
	if report.RuntimeSkipped == nil {
		report.RuntimeSkipped = []reader.GapEntry{}
	}
	if report.StaleTestCaseHash == nil {
		report.StaleTestCaseHash = []reader.GapEntry{}
	}
	if report.StaleArtefactHash == nil {
		report.StaleArtefactHash = []reader.GapEntry{}
	}
	if report.MissingArtefact == nil {
		report.MissingArtefact = []reader.GapEntry{}
	}
	if report.DriftDetected == nil {
		report.DriftDetected = []reader.GapEntry{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}
