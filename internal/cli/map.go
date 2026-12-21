package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
	targetpkg "github.com/aitestmanagement/gtms-cli/internal/target"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
)

func newMapCmd() *cobra.Command {
	var detail bool
	var jsonOut bool
	var recursive bool
	var framework string

	cmd := &cobra.Command{
		Use:   "map [test-case-id | folder]",
		Short: "Show test cases grouped by requirement",
		Long: `Show which test cases cover each requirement and their pipeline progress.

Unlike 'status' (which summarises folders and lists test cases when scoped) or
'gaps' (which finds what's missing), 'map' groups test cases by the requirement
they trace to -- answering "what am I actually testing?"

Requirements come from each test case's 'requirement:' frontmatter field. Test
cases without one appear in an UNLINKED TEST CASES section and are counted in
the summary.

  gtms map                      -- slug view, all requirements
  gtms map bug-022              -- scoped to gtms/test/cases/bug-022/
  gtms map --detail             -- full titles, all requirements
  gtms map tc-a1b2c3d4          -- full detail for one test case in its requirement group
  gtms map --json               -- machine-readable JSON output
  gtms map bug-022 -r           -- folder scope, including subdirectories
  gtms map --framework bats     -- select the framework shown per test case

When a folder's test cases are in subfolders, the folder view names those subfolders in
one line (how many test cases in which subfolders) instead of, or after, its map.
--json is not changed: it covers only the test cases directly in the folder and keeps
its shape; use -r to include the subfolders.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := GetProjectRoot()
			cfg := GetConfig()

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

			if len(args) > 0 {
				// BUG-167: shared classifier -- folder case preserved (existence
				// first), only confirmed TC IDs lowercased/stripped.
				res, err := targetpkg.Classify(root, args[0])
				if err != nil {
					output.Errorf(err.Error(), "")
					return output.AsDisplayed(err)
				}
				if res.Kind == targetpkg.KindTCID {
					// ENH-205: one snapshot for the scoped-owner check and the read, so
					// a qualified `map <folder>/<tc-id>` enumerates once (ADR-024 5b).
					snap, serr := testcase.NewSnapshot(root)
					if serr != nil {
						return serr
					}
					// BUG-059 (REV-113): a folder-qualified TC must resolve scoped.
					if err := requireScopedSpecIn(snap, root, res); err != nil {
						output.Errorf(err.Error(), "")
						return output.AsDisplayed(err)
					}
					// TC ID -> detail view (flat lookup on the bare ID, no scope)
					return runMapSingleTC(os.Stdout, snap, root, res.TCID, jsonOut, defaultFw, strict)
				}
				// Folder scope for overview
				scope, serr := buildScopeFromArg(root, res.Target, recursive)
				if serr != nil {
					output.Errorf(serr.Error(), "")
					return output.AsDisplayed(serr)
				}
				return runMap(os.Stdout, root, scope, detail, jsonOut, defaultFw, strict)
			}

			// No arg → full recursive scan (scope=nil)
			return runMap(os.Stdout, root, nil, detail, jsonOut, defaultFw, strict)
		},
	}

	cmd.Flags().BoolVar(&detail, "detail", false, "Show full titles in two-line format")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Include test cases from subdirectories")
	cmd.Flags().StringVar(&framework, "framework", "", "Select the framework shown per test case: 'agent' selects the results an agent recorded, 'manual' the results a person recorded or whose origin is not known, and a framework name that framework's own results. Non-matching test cases show as not-set; --json still lists every framework and names the selected one in selected_framework")

	return cmd
}

// runMap displays the traceability map in the requested format.
// ENH-082: strictFramework is true when the user supplied --framework explicitly,
// causing per-TC entries to render em-dashes for TCs without a matching wiring
// record instead of falling back to a different framework.
func runMap(w io.Writer, projectRoot string, scope *reader.ScopeInfo, detail bool, jsonOut bool, defaultFramework string, strictFramework bool) error {
	report, diags, err := reader.MapWithDiagnostics(projectRoot, scope, defaultFramework, strictFramework)
	if err != nil {
		return err
	}

	// JSON mode: always output valid JSON, even if empty.
	if jsonOut {
		if err := writeMapJSON(w, report); err != nil {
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
	// changes what map reports (Decision 4), so the look below uses no framework
	// filter. --json returned earlier and is unchanged (Decision 2).
	if scope != nil && !scope.Recursive {
		// Count-only look below (CLAUDE-002): map reads no tasks for its one-line count,
		// so its own read (MapWithDiagnostics) is the only task scan -- no second warning.
		sv, sErr := reader.FolderSubfolderNames(projectRoot, scope)
		if sErr != nil {
			return failWithIdentityDiagnostics(diags, sErr)
		}
		return runMapFolderView(w, scope, report, detail, diags, sv)
	}

	// Empty project check (non-JSON modes only). ADR-024 5b (e) point 7: an
	// all-affected result is not rendered as an empty state.
	if len(report.Groups) == 0 && len(report.Unlinked) == 0 {
		if diags.Affected() {
			return finishWithIdentityDiagnostics(diags)
		}
		fmt.Fprintln(w, "No test cases found.")
		printReadViewHint("Next: gtms create <folder> --reference <doc>  -- create your first test cases")
		return finishWithIdentityDiagnostics(diags)
	}

	// Detail view (all)
	if detail {
		if err := writeMapDetailAll(w, report); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// Default slug view
	if err := writeMapDefault(w, report); err != nil {
		return failWithIdentityDiagnostics(diags, err)
	}
	return finishWithIdentityDiagnostics(diags)
}

// runMapFolderView renders the BUG-251 map folder view on screen (Decisions 3, 4, 14,
// 17). A folder of only subfolders prints one line naming them instead of the false
// "No test cases found."; a folder with test cases of its own prints its map as today
// and then one "Not shown:" line. A spec file below the folder that cannot be counted
// makes the view warn and exit 1 via the recursive diagnostics; such a folder is never
// called empty. The scope line has already been printed.
func runMapFolderView(w io.Writer, scope *reader.ScopeInfo, report *reader.MapReport, detail bool, ownDiags reader.IdentityDiagnostics, sv reader.SubfolderView) error {
	// Surface the union of the shallow read (ownDiags) and the recursive subtree read
	// (sv.Diags), so the shallow diagnostics are consumed and each identity is named
	// once (ADR-024 (e); Decision 14).
	diags := reader.CombineDiagnostics(ownDiags, sv.Diags)
	if len(report.Groups) == 0 && len(report.Unlinked) == 0 {
		// No own test cases resolved. CLAUDE-001: if the folder's OWN spec files are
		// damaged (ownDiags affected), the folder is NOT empty, so do not print the
		// false "No test cases directly in this folder." -- name the subfolders and let
		// the warnings stand (Decision 14).
		if sv.HasSubfolders() {
			if ownDiags.Affected() {
				fmt.Fprintf(w, "%s.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
			} else {
				fmt.Fprintf(w, "No test cases directly in this folder. %s.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
			}
			printReadViewHint("Next: gtms map " + folderRelFromScope(scope) + " -r  -- include the subfolders")
			return finishWithIdentityDiagnostics(diags)
		}
		if !sv.BelowDamaged && !diags.Affected() {
			fmt.Fprintln(w, "No test cases found.")
			printReadViewHint("Next: gtms create <folder> --reference <doc>  -- create your first test cases")
		}
		return finishWithIdentityDiagnostics(diags)
	}

	// The folder has test cases of its own: its map as today, then one Not-shown line.
	if detail {
		if err := writeMapDetailAll(w, report); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
	} else {
		if err := writeMapDefault(w, report); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
	}
	if sv.HasSubfolders() {
		fmt.Fprintf(w, "Not shown: %s. Use -r to include them.\n", reader.FormatSubfolderCount(sv.TotalBelow, sv.Names))
	}
	return finishWithIdentityDiagnostics(diags)
}

// runMapSingleTC implements `map <tc-id>`: refuse an unprovable target, else print
// the target's requirement group under policy (e) (ADR-024 5b "Single-TC forms").
// It runs against the snapshot the caller already built, so a qualified target
// enumerates once.
func runMapSingleTC(w io.Writer, snap *testcase.Snapshot, projectRoot, detailID string, jsonOut bool, defaultFramework string, strictFramework bool) error {
	report, targetErr, diags, err := reader.MapTargetDiagnosticsWithSnapshot(snap, projectRoot, detailID, defaultFramework, strictFramework)
	if err != nil {
		return err
	}
	if targetErr != nil {
		if errors.Is(targetErr, reader.ErrMapTargetNotFound) {
			msg := fmt.Sprintf("Test case %s not found.", detailID)
			output.Errorf(msg, "")
			return output.AsDisplayed(errors.New(msg))
		}
		// Ambiguous / Unprovable / display-field: empty stdout, diagnostic, exit 1.
		output.Errorf(targetErr.Error(), "")
		return output.AsDisplayed(targetErr)
	}
	// REV-184 round 7: a failed output write still emits the identity
	// diagnostics, and keeps the write error and the non-zero exit.
	if jsonOut {
		if err := writeMapSingleTCJSON(w, report, detailID); err != nil {
			return failWithIdentityDiagnostics(diags, err)
		}
		return finishWithIdentityDiagnostics(diags)
	}
	if err := writeMapSingleTC(w, report, detailID); err != nil {
		return failWithIdentityDiagnostics(diags, err)
	}
	return finishWithIdentityDiagnostics(diags)
}

// writeMapJSON outputs the MapReport as indented JSON.
func writeMapJSON(w io.Writer, report *reader.MapReport) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

// writeMapSingleTCJSON emits a TC-scoped, group-preserving filtered MapReport.
// BUG-081: mirrors the text-mode semantic of writeMapSingleTC -- when the TC
// belongs to a requirement group, the group is preserved with all sibling
// TCs intact; when the TC is unlinked, only that entry is returned. Unknown
// TC IDs error out (no silent empty payload).
func writeMapSingleTCJSON(w io.Writer, report *reader.MapReport, detailID string) error {
	for _, grp := range report.Groups {
		for _, entry := range grp.TestCases {
			if entry.TestCaseID == detailID {
				filtered := &reader.MapReport{
					Groups:   []reader.RequirementGroup{grp},
					Unlinked: []reader.MapEntry{},
					Summary: reader.MapSummary{
						TotalRequirements: 1,
						TotalTestCases:    len(grp.TestCases),
						Automated:         countAutomated(grp.TestCases),
						Executed:          countExecuted(grp.TestCases),
						UnlinkedCount:     0,
					},
				}
				return writeMapJSON(w, filtered)
			}
		}
	}
	for _, entry := range report.Unlinked {
		if entry.TestCaseID == detailID {
			single := []reader.MapEntry{entry}
			filtered := &reader.MapReport{
				Groups:   []reader.RequirementGroup{},
				Unlinked: single,
				Summary: reader.MapSummary{
					TotalRequirements: 0,
					TotalTestCases:    1,
					Automated:         countAutomated(single),
					Executed:          countExecuted(single),
					UnlinkedCount:     1,
				},
			}
			return writeMapJSON(w, filtered)
		}
	}
	// BUG-081: not-found is an argument-validation error, not render output --
	// emit to stderr so JSON consumers can `2>/dev/null | jq` cleanly, in
	// line with the rest of the GTMS CLI's argument-error convention.
	output.Errorf(fmt.Sprintf("Test case %s not found.", detailID), "")
	return output.AsDisplayed(fmt.Errorf("test case %s not found", detailID))
}

// countAutomated mirrors reader.Map summary logic exactly: an entry counts as
// automated when its AutomateStatus is "complete" or "developed". Keeping this
// in lockstep with internal/reader/map.go ensures the filtered summary block
// matches what the full-project summary would have reported for the same set.
func countAutomated(entries []reader.MapEntry) int {
	n := 0
	for _, e := range entries {
		if e.AutomateStatus == "complete" || e.AutomateStatus == "developed" {
			n++
		}
	}
	return n
}

// countExecuted mirrors reader.Map summary logic: an entry counts as executed
// when LastResult is anything other than "none" (pass / fail / error / skipped).
func countExecuted(entries []reader.MapEntry) int {
	n := 0
	for _, e := range entries {
		if e.LastResult != "none" {
			n++
		}
	}
	return n
}

// writeMapDefault renders the default slug-based view.
func writeMapDefault(w io.Writer, report *reader.MapReport) error {
	slugWidth := maxSlugWidth(report)

	fmt.Fprintln(w, "TRACEABILITY MAP")
	fmt.Fprintln(w)

	for i, grp := range report.Groups {
		fmt.Fprintf(w, "%s (%s)\n", grp.Requirement, pluralTestCases(len(grp.TestCases)))
		for _, entry := range grp.TestCases {
			writeSlugEntry(w, entry, slugWidth)
		}
		if i < len(report.Groups)-1 {
			fmt.Fprintln(w)
		}
	}

	// Unlinked section (only show when there are unlinked test cases)
	if len(report.Unlinked) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "UNLINKED TEST CASES (no requirement in frontmatter)")
		for _, entry := range report.Unlinked {
			writeSlugEntry(w, entry, slugWidth)
		}
	}

	writeKeyAndSummary(w, report)
	return nil
}

// writeSlugEntry writes one test case line in the default slug view.
func writeSlugEntry(w io.Writer, entry reader.MapEntry, slugWidth int) {
	slug := entry.Slug
	if slug == "" {
		slug = entry.TestCaseID
	}
	execIcon := appendMapExecuteMarks(formatExecuteIcon(entry), entry)
	fmt.Fprintf(w, "  %s  %-*s  CREATE %s  AUTOMATE %s  EXECUTE %s\n",
		entry.TestCaseID,
		slugWidth, slug,
		formatMapStageIcon(entry.CreateStatus),
		formatMapAutomateStage(entry),
		execIcon,
	)
}

// maxSlugWidth computes the widest slug across all entries in the report.
func maxSlugWidth(report *reader.MapReport) int {
	w := 0
	for _, grp := range report.Groups {
		for _, e := range grp.TestCases {
			s := e.Slug
			if s == "" {
				s = e.TestCaseID
			}
			if len(s) > w {
				w = len(s)
			}
		}
	}
	for _, e := range report.Unlinked {
		s := e.Slug
		if s == "" {
			s = e.TestCaseID
		}
		if len(s) > w {
			w = len(s)
		}
	}
	return w
}

// writeMapDetailAll renders the detail view with full titles for all test cases.
func writeMapDetailAll(w io.Writer, report *reader.MapReport) error {
	fmt.Fprintln(w, "TRACEABILITY MAP")
	fmt.Fprintln(w)

	for i, grp := range report.Groups {
		fmt.Fprintf(w, "%s (%s)\n", grp.Requirement, pluralTestCases(len(grp.TestCases)))
		for _, entry := range grp.TestCases {
			writeDetailEntry(w, "  ", entry)
		}
		if i < len(report.Groups)-1 {
			fmt.Fprintln(w)
		}
	}

	// Unlinked section (only show when there are unlinked test cases)
	if len(report.Unlinked) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "UNLINKED TEST CASES (no requirement in frontmatter)")
		for _, entry := range report.Unlinked {
			writeDetailEntry(w, "  ", entry)
		}
	}

	writeKeyAndSummary(w, report)
	return nil
}

// writeMapSingleTC renders a single test case in its requirement group context.
func writeMapSingleTC(w io.Writer, report *reader.MapReport, detailID string) error {
	// Search all groups for the target test case
	for _, grp := range report.Groups {
		for _, entry := range grp.TestCases {
			if entry.TestCaseID == detailID {
				fmt.Fprintf(w, "TRACEABILITY MAP \u2014 %s\n", detailID)
				fmt.Fprintln(w)
				fmt.Fprintf(w, "%s (%s)\n", grp.Requirement, pluralTestCases(len(grp.TestCases)))
				for _, e := range grp.TestCases {
					prefix := "  "
					if e.TestCaseID == detailID {
						prefix = "\u2192 "
					}
					writeDetailEntry(w, prefix, e)
				}
				writeKey(w)
				return nil
			}
		}
	}

	// Search unlinked
	for _, entry := range report.Unlinked {
		if entry.TestCaseID == detailID {
			fmt.Fprintf(w, "TRACEABILITY MAP \u2014 %s\n", detailID)
			fmt.Fprintln(w)
			fmt.Fprintln(w, "UNLINKED TEST CASES (no requirement in frontmatter)")
			for _, e := range report.Unlinked {
				prefix := "  "
				if e.TestCaseID == detailID {
					prefix = "\u2192 "
				}
				writeDetailEntry(w, prefix, e)
			}
			writeKey(w)
			return nil
		}
	}

	// BUG-081 (extended to text mode): the not-found error was previously
	// written to the passed writer (= os.Stdout from runMap). Move it to
	// stderr so it matches the JSON branch above and the rest of the CLI's
	// argument-error convention.
	output.Errorf(fmt.Sprintf("Test case %s not found.", detailID), "")
	return output.AsDisplayed(fmt.Errorf("test case %s not found", detailID))
}

// writeDetailEntry writes a two-line detail entry for a test case.
func writeDetailEntry(w io.Writer, prefix string, entry reader.MapEntry) {
	title := entry.Title
	if title == "" {
		title = entry.Slug
	}
	fmt.Fprintf(w, "%s%s  %s\n", prefix, entry.TestCaseID, title)
	indent := strings.Repeat(" ", len(entry.TestCaseID)+4)
	execIcon := appendMapExecuteMarks(formatExecuteIcon(entry), entry)
	fmt.Fprintf(w, "%sCREATE %s  AUTOMATE %s  EXECUTE %s\n",
		indent,
		formatMapStageIcon(entry.CreateStatus),
		formatMapAutomateStage(entry),
		execIcon,
	)
}

// writeKeyAndSummary writes the KEY and SUMMARY lines.
func writeKeyAndSummary(w io.Writer, report *reader.MapReport) {
	writeKey(w)

	s := report.Summary
	autoPct := 0
	execPct := 0
	if s.TotalTestCases > 0 {
		autoPct = s.Automated * 100 / s.TotalTestCases
		execPct = s.Executed * 100 / s.TotalTestCases
	}
	fmt.Fprintf(w, "\nSUMMARY: %s, %s, %d automated (%d%%), %d executed (%d%%), %d unlinked\n",
		pluralRequirements(s.TotalRequirements),
		pluralTestCases(s.TotalTestCases),
		s.Automated, autoPct,
		s.Executed, execPct,
		s.UnlinkedCount,
	)
}

// writeKey writes the symbol key line.
func writeKey(w io.Writer) {
	fmt.Fprintf(w, "\nKEY: %s complete  %s in progress  %s pending  \u2014 not started  %s failed  %s skipped  %s error or spec or script changed\n",
		output.IconComplete, output.IconInProgress, output.IconPending, output.IconError, output.IconSkipped, output.IconWarning)
}

// formatMapAutomateStage returns the AUTOMATE-stage text for a map row. It reads
// "agent" for an agent's prime-path result (Decision 3), worked out from the row's
// run_kind, and is otherwise the stored stage icon/word. automate_status stays
// "manual" in --json (AC13); only the screen wording is derived.
func formatMapAutomateStage(entry reader.MapEntry) string {
	// ENH-275: a row the --framework filter does not select shows a dash on screen, even
	// though its last_result / automate_status stay set for map --json (Decision 11).
	if entry.FilteredOut {
		return formatMapStageIcon("none")
	}
	if entry.AutomateStatus == "manual" && entry.RunKind == reader.RunKindAgent {
		return "agent"
	}
	return formatMapStageIcon(entry.AutomateStatus)
}

// formatMapStageIcon returns the icon for a pipeline stage status.
// Extends formatStageStatus with "developed" → in-progress mapping.
func formatMapStageIcon(status string) string {
	switch status {
	case "complete":
		return output.IconComplete
	case "in-progress":
		return output.IconInProgress
	case "pending":
		return output.IconPending
	case "developed":
		return output.IconComplete
	case "manual":
		return "manual"
	case "none":
		return "\u2014" // em dash
	default:
		return "\u2014"
	}
}

// formatExecuteIcon returns the EXECUTE column icon, folding in the last result.
// Appends ⚠ when the artefact has been modified since the last execution.
func formatExecuteIcon(entry reader.MapEntry) string {
	// ENH-275: a row the --framework filter does not select shows a dash on screen (its
	// last_result / execute_status stay set for map --json, Decision 11).
	if entry.FilteredOut {
		return "—"
	}
	// CON-023 / ENH-146 - Phase 3D fix-pass: precedence is explicit at
	// one place. Active task-derived ExecuteStatus values are checked
	// FIRST so applyTaskStatus' final overlay can never be masked by a
	// worst-of-frameworks LastResult bump:
	//
	//   1. ExecuteStatus="in-progress"  -> always wins (active run).
	//   2. ExecuteStatus="error"        -> always wins (task-derived
	//                                      error OR terminal adapter
	//                                      failure).
	//   3. ExecuteStatus="pending"
	//      AND LastResult=="none"       -> pending wins ONLY when no
	//                                      terminal result exists. The
	//                                      important contract sits in
	//                                      applyTaskStatus: a queued
	//                                      pending task must never
	//                                      hide a real terminal result.
	//                                      Expressing the gate here too
	//                                      keeps the renderer defensive
	//                                      and consistent with the data
	//                                      layer.
	//   4. LastResult terminal values   -> pass/fail/error/skipped icons.
	//   5. Default                      -> em-dash (covers
	//                                      ExecuteStatus="none" and any
	//                                      unrecognised state).
	var icon string
	switch {
	// 1-3: active task-derived states (map's own front-half; the lifecycle
	// error glyph \u26a0 is map-specific and stays here, NOT in the shared fold --
	// ADR-021 / BUG-162 DECISION A2).
	case entry.ExecuteStatus == "in-progress":
		icon = output.IconInProgress
	case entry.ExecuteStatus == "error":
		icon = output.IconWarning
	case entry.ExecuteStatus == "pending" && entry.LastResult == "none":
		icon = output.IconPending
	// 4-5: terminal LastResult (pass/fail/skipped/error) + not-started default,
	// via the shared derivation so map and `gtms status` detail cannot diverge
	// on these rungs (BUG-162 Symptom A). output.ExecuteResultIcon returns the
	// em-dash for "none"/unrecognised, preserving the previous default.
	default:
		icon = output.ExecuteResultIcon(entry.LastResult)
	}
	if entry.Stale {
		icon += " " + output.IconWarning
	}
	return icon
}

// appendMapExecuteMarks appends the trailing EXECUTE-cell marks to the already-formatted
// icon in their fixed order (BUG-235 Decision 2 / AC8):
//
//	icon, ⚠, framework tag, [drift], [not recorded] / [recording not known], [missing file]
//
// The icon (with its ⚠ for a changed spec) arrives in execIcon from formatExecuteIcon;
// this function adds the BUG-235 framework tag first, then the BUG-079 drift marker, the
// ENH-253 prime-path not-recorded marker, and finally the BUG-245 missing-file mark, which
// is always last. Shared by the slug and detail rows so the default, --detail and
// map <tc-id> views show the same marks in the same order (AC7). A filtered-out row (an
// explicit --framework filter did not select it) carries none of these -- the reader gates
// every carrier, including FrameworkTag.
func appendMapExecuteMarks(execIcon string, entry reader.MapEntry) string {
	if entry.FilteredOut {
		return execIcon
	}
	// BUG-235: name the frameworks the icon comes from, after the icon and the ⚠, before
	// every bracketed mark. FrameworkTag is populated by the reader only when the tag shows.
	// REV-407 CODEX-001: a framework name reaches this line from a wiring record, which only
	// requires it to be non-empty -- a hand-written one can carry newlines or ANSI control
	// sequences that would forge marks or break the row. Sanitise each name at the point of
	// printing (an ordinary name is unchanged, so output stays byte-identical).
	if len(entry.FrameworkTag) > 0 {
		names := make([]string, len(entry.FrameworkTag))
		for i, n := range entry.FrameworkTag {
			names[i] = pathsafe.SanitizeControlChars(n)
		}
		execIcon += " [" + strings.Join(names, ", ") + "]"
	}
	// BUG-079: drift text marker when the manual result has drifted.
	if entry.DriftDetected {
		execIcon += " [drift]"
	}
	// ENH-253: filled / unknown prime-path not-recorded marker, after [drift] (Decision 3).
	if entry.ManualStateMark != "" {
		execIcon += " [" + entry.ManualStateMark + "]"
	}
	// BUG-245: the missing-file mark is the last thing on the EXECUTE cell (Decision 5).
	execIcon += missingFileMark(entry.MissingFiles, entry.NameMissingFiles)
	return execIcon
}

// pluralTestCases returns "1 test case" or "N test cases".
func pluralTestCases(n int) string {
	if n == 1 {
		return "1 test case"
	}
	return fmt.Sprintf("%d test cases", n)
}

// pluralRequirements returns "1 requirement" or "N requirements".
func pluralRequirements(n int) string {
	if n == 1 {
		return "1 requirement"
	}
	return fmt.Sprintf("%d requirements", n)
}
