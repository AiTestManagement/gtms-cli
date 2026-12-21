package reader

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/adrg/frontmatter"

	"github.com/aitestmanagement/gtms-cli/internal/evidence"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pipeline"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/triage"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// PipelineStatus returns the pipeline status of test cases in the project.
// When scope is nil, it scans all test cases (backward compatible).
// When scope is non-nil, it scans only test cases within the scope directory.
// defaultFramework selects which wiring record to display when a TC has
// multiple. strictFramework (ENH-082) honours an explicit --framework
// filter: when true and defaultFramework is non-empty and pickWiring
// finds no wiring record for that framework, the entry has no selected
// framework -- SelectedFramework is empty (JSON-encoded as null) and the
// legacy Framework / AutomateStatus / ExecuteStatus / LastResult carriers
// remain at their "none"/"" defaults. Wired remains true whenever any
// wiring record exists for the TC, regardless of strict-framework
// selection: "wired" means "at least one wiring record exists for this
// TC", not "the requested framework is wired".
// CON-023 / ENH-146: identity comes from wiring (gtms/automation/wiring/);
// runtime overlay from terminal handoffs (.gtms/results/, status: complete
// or status: error only); manual-ready from gtms/manual/records/.
func PipelineStatus(projectRoot string, scope *ScopeInfo, defaultFramework string, strictFramework bool) ([]PipelineEntry, error) {
	entries, diags, err := PipelineStatusWithDiagnostics(projectRoot, scope, defaultFramework, strictFramework)
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return entries, nil
}

// PipelineStatusWithDiagnostics is PipelineStatus plus the ADR-024 5b identity
// diagnostics for every in-scope test case that could not be resolved to a single
// proven, decodable owner. The CLI uses this variant so it can surface those
// identities on stderr and exit non-zero (policy (e)); PipelineStatus keeps its
// slimmer signature but returns *IncompleteReadError (no rows) when any identity
// is affected (REV-184 CODEX-004).
//
// ENH-205: identity and enumeration come from ONE project-wide snapshot per
// operation (resolveScopedSpecs), not from the pre-migration scanTestCases walk.
// Only proven, unique, display-decodable owners become rows; affected identities
// are returned as diagnostics rather than silently dropped or double-counted.
func PipelineStatusWithDiagnostics(projectRoot string, scope *ScopeInfo, defaultFramework string, strictFramework bool) ([]PipelineEntry, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, scope)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}

	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	diags.addResultsRefusals(refusals)
	diags.resultsOverlay = overlay
	manuals := scanManualByTC(projectRoot)
	tasks, err := scanTasks(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning tasks: %w", err)
	}

	// ENH-170 (peer-review advisory): list gtms/execution once per command and reuse
	// it for every test case's prime-path match, instead of listing it per test case.
	primeIdx := newPrimeRecordIndex(projectRoot)
	entries := make([]PipelineEntry, 0, len(testCases))
	for _, tc := range testCases {
		entry := buildPipelineEntry(projectRoot, tc, wiringByTC[tc.ID], overlay, manuals[tc.ID], defaultFramework, strictFramework, false, primeIdx)
		applyTaskStatus(&entry, tasks)
		entries = append(entries, entry)
	}

	// Sort by test case ID for deterministic output
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].TestCaseID < entries[j].TestCaseID
	})

	return entries, diags, nil
}

// PipelineStatusForRun is PipelineStatusWithDiagnostics for a by-run view
// (ENH-243). Every result comes from the committed execution records (rr, built
// by LoadRunResults) instead of the .gtms/results handoff overlay, the manual
// result file is not read, and no task scan is consulted -- a task in progress
// is not a finished result under the run, so its test case shows as "not run"
// (Owner Decisions 2 and 5). Identity diagnostics (ADR-024) are still surfaced.
func PipelineStatusForRun(projectRoot string, scope *ScopeInfo, defaultFramework string, strictFramework bool, rr *RunRead) ([]PipelineEntry, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, scope)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	// ENH-243 (CLAUDE-002): the manual FILE gives the automate/create state, which
	// --run leaves unchanged (Owner Decision 7); buildPipelineEntry in runMode takes
	// only the result fields from the run overlay. A primed-but-not-run-this-run
	// manual test case therefore stays "manual" with its coverage, not "none".
	manuals := scanManualByTC(projectRoot)

	entries := make([]PipelineEntry, 0, len(testCases))
	for _, tc := range testCases {
		entry := buildPipelineEntry(projectRoot, tc, wiringByTC[tc.ID], rr.overlay, manuals[tc.ID], defaultFramework, strictFramework, true)
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].TestCaseID < entries[j].TestCaseID
	})
	return entries, diags, nil
}

// PipelineFolderSummary returns aggregate pipeline counts per folder.
// It scans all test cases recursively and groups by the immediate subfolder under gtms/test/cases/.
//
// ENH-089: also populates Passing/Failing/Errored/InFlight for the icon-forward
// renderer. InFlight is sourced from active execute task files (gtms/tasks/in-progress/);
// outcome counts are sourced from automation-record result (was last-formal-result). The framework
// filter (ENH-075) continues to scope which automation records contribute outcome counts;
// in-flight tasks have no framework field so they count for any --framework value.
//
// TODO(CON-023 / ENH-146): PipelineFolderSummary still routes through the
// transitional automationFrontmatter carrier (scanAutomationRecords +
// selectAutomationRecord). It is the last reader that has not been
// retargeted onto the wiring-aware picker (buildPipelineEntry +
// pickWiring). The carrier synthesises Status="developed" and Cycle=0 to
// keep this path compiling, which means: (a) folder-summary results
// remain deterministic per commit, (b) but folder-summary counts use the
// transitional carrier semantics, not the ENH-146 picker semantics. When
// folder-summary is converted to consume PipelineEntry / Frameworks[]
// directly, scanAutomationRecords and selectAutomationRecord can be
// retired alongside the automationFrontmatter struct fields marked with
// the related retirement TODO in types.go.
func PipelineFolderSummary(projectRoot string, defaultFramework string) ([]FolderSummaryEntry, error) {
	entries, diags, err := PipelineFolderSummaryWithDiagnostics(projectRoot, defaultFramework, false)
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return entries, nil
}

// PipelineFolderSummaryWithDiagnostics is the ENH-205 folder-summary operation on
// the snapshot. It builds ONE project-wide snapshot, resolves identity once, and
// returns the per-folder summary plus the identity diagnostics for policy (e).
// withTriage folds the per-folder TRIAGED counts in from the SAME snapshot pass, so
// the no-argument `status --show-triage` operation -- which reaches both the summary
// and the triaged counts -- enumerates the tree once and diagnoses each affected
// identity once (ADR-024 5b "The operation, not the function, is the unit of
// migration"; tc-64663eb0 step 5).
func PipelineFolderSummaryWithDiagnostics(projectRoot string, defaultFramework string, withTriage bool) ([]FolderSummaryEntry, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, nil)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	// ENH-275: with no --framework filter the counts are kind-blind, so the carrier path is
	// kept unchanged and the folder summary reads no gtms/execution record (BUG-253 AC18).
	// Under ANY explicit filter -- a run-kind word OR a script framework's name -- the summary
	// must count exactly what the rows show (Decision 14): a script filter excludes prime-path
	// results and their in-flight tasks and manual coverage (CLAUDE-001/PEER-002), and a
	// run-kind filter selects by kind. Both route through the per-test-case entries, reading
	// gtms/execution at most once per operation (Decision 15, AC18).
	if defaultFramework == "" {
		entries, refusals, err := folderSummaryFromSpecs(projectRoot, testCases, defaultFramework)
		diags.addResultsRefusals(refusals)
		if err != nil {
			return nil, IdentityDiagnostics{}, err
		}
		if withTriage {
			counts, cErr := folderTriagedCountsFromSpecs(projectRoot, testCases, defaultFramework)
			if cErr != nil {
				return nil, IdentityDiagnostics{}, cErr
			}
			for i := range entries {
				c := counts[entries[i].Folder]
				entries[i].Triaged = &c
			}
		}
		return entries, diags, nil
	}

	// Run-kind filter: count what the rows show. Build the per-test-case filtered entries
	// once (through one shared gtms/execution index, AC18) and aggregate from them, so the
	// summary and the rows agree under the filter (Decision 14).
	entriesByID, manuals, refusals, err := buildSummaryEntries(projectRoot, testCases, defaultFramework, false)
	diags.addResultsRefusals(refusals)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	tcDir := layout.TestCasesDir(projectRoot)
	folderOf := func(tc testCaseFrontmatter) string { return deriveFolderName(tcDir, tc.SourceFile) }
	var tri *folderTriageInputs
	if withTriage {
		byTC, aerr := activeTriageByTC(projectRoot, nil)
		if aerr != nil {
			return nil, IdentityDiagnostics{}, aerr
		}
		wiringByTC, werr := wiringScan(projectRoot)
		if werr != nil {
			return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", werr)
		}
		overlay, _ := scanTerminalResults(projectRoot, wiringByTC)
		tri = &folderTriageInputs{byTC: byTC, overlay: overlay, strictRun: false}
	}
	entries := folderCountsFromEntries(testCases, entriesByID, manuals, defaultFramework, folderOf, tri)
	return entries, diags, nil
}

// buildSummaryEntries builds the per-test-case filtered PipelineEntry for the folder summary,
// through ONE shared gtms/execution index (BUG-253 / ENH-275 AC18): the directory is listed
// once per summary operation and no out-of-view record is opened. defaultFramework is the
// EXPLICIT --framework value (empty unless the flag was passed), so strict per-test-case
// selection is on exactly when a filter was given. quietTasks suppresses the per-file task
// warning for the BUG-251 subfolder look-below (Decision 14: no second warning).
func buildSummaryEntries(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, quietTasks bool) (map[string]*PipelineEntry, map[string]*manualRecord, resultsRefusals, error) {
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, nil, resultsRefusals{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	manuals := scanManualByTC(projectRoot)
	tasks, err := scanTasksMaybeQuiet(projectRoot, quietTasks)
	if err != nil {
		return nil, nil, resultsRefusals{}, fmt.Errorf("scanning tasks: %w", err)
	}
	strict := defaultFramework != ""
	idx := newPrimeRecordIndex(projectRoot)
	byID := make(map[string]*PipelineEntry, len(testCases))
	for _, tc := range testCases {
		e := buildPipelineEntry(projectRoot, tc, wiringByTC[tc.ID], overlay, manuals[tc.ID], defaultFramework, strict, false, idx)
		applyTaskStatus(&e, tasks)
		ec := e
		byID[tc.ID] = &ec
	}
	return byID, manuals, refusals, nil
}

// buildSummaryEntriesForRun is buildSummaryEntries for a by-run view (ENH-243 + ENH-275):
// every result comes from the run overlay (rr), no task scan is consulted, and the prime
// index is not needed (the run record carries its own adapter for run_kind). Manual coverage
// still comes from the manual FILE (Owner Decision 7), returned in the manuals map.
func buildSummaryEntriesForRun(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, rr *RunRead) (map[string]*PipelineEntry, map[string]*manualRecord, error) {
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("scanning wiring records: %w", err)
	}
	manuals := scanManualByTC(projectRoot)
	strict := defaultFramework != ""
	byID := make(map[string]*PipelineEntry, len(testCases))
	for _, tc := range testCases {
		e := buildPipelineEntry(projectRoot, tc, wiringByTC[tc.ID], rr.overlay, manuals[tc.ID], defaultFramework, strict, true)
		byID[tc.ID] = &e
	}
	return byID, manuals, nil
}

// PipelineFolderSummaryForRun is the project summary for a by-run view (ENH-243).
// Every count that depends on a result is worked out from the run's committed
// execution records (rr): a test case with no result under the run is counted
// where a never-executed test case is counted today, and an in-progress task
// never contributes (the in-flight set is empty). created and automated come
// from the wiring, unchanged.
// withTriage folds the per-folder TRIAGED count into the summary from the SAME
// resolved test cases, snapshot and wiring (REV-335 CODEX-003 / CODEX-004): no second
// snapshot, no turning identity diagnostics into a hard error, and the count uses the
// current-framework set the carrier uses, so project-scope `status --run --show-triage`
// renders the same partial rows as without triage and names the affected identities.
func PipelineFolderSummaryForRun(projectRoot string, defaultFramework string, rr *RunRead, withTriage bool) ([]FolderSummaryEntry, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, nil)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	recs, err := wiringScan(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	tcDir := layout.TestCasesDir(projectRoot)
	folderOf := func(tc testCaseFrontmatter) string { return deriveFolderName(tcDir, tc.SourceFile) }

	// ENH-275: with no --framework filter the --run summary keeps the carrier path; under any
	// explicit filter (run-kind or a script name) it counts what the --run rows show through
	// the per-test-case entries, so a script filter excludes prime-path coverage too
	// (CLAUDE-001). The --run record carries its own adapter, so no extra execution read is made.
	if defaultFramework == "" {
		carrier := buildAutomationCarrier(recs, rr.overlay, manualRecordsForRun(projectRoot, rr.overlay))
		coverage := manualCoverageFromFile(projectRoot)
		entries := folderSummaryFromCarrier(projectRoot, testCases, defaultFramework, carrier, map[string]bool{}, coverage)
		if withTriage {
			byTC, aerr := activeTriageByTC(projectRoot, nil)
			if aerr != nil {
				return nil, IdentityDiagnostics{}, aerr
			}
			counts := make(map[string]int)
			for _, tc := range testCases {
				folder := folderOf(tc)
				if _, ok := counts[folder]; !ok {
					counts[folder] = 0
				}
				if runFolderTriaged(byTC[tc.ID], defaultFramework, rr.overlay, tc.ID, recs[tc.ID]) {
					counts[folder]++
				}
			}
			for i := range entries {
				c := counts[entries[i].Folder]
				entries[i].Triaged = &c
			}
		}
		return entries, diags, nil
	}

	// Run-kind filter: count what the --run rows show. Build the per-test-case run entries
	// and aggregate from them (Decision 14), so the summary and the -r rows agree under --run.
	entriesByID, manuals, err := buildSummaryEntriesForRun(projectRoot, testCases, defaultFramework, rr)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	var tri *folderTriageInputs
	if withTriage {
		byTC, aerr := activeTriageByTC(projectRoot, nil)
		if aerr != nil {
			return nil, IdentityDiagnostics{}, aerr
		}
		tri = &folderTriageInputs{
			runGate: func(tcID string) bool {
				// Notes are stored under manual; the kind gate is applied in folderEntryTriaged.
				return runFolderTriaged(byTC[tcID], "manual", rr.overlay, tcID, recs[tcID])
			},
		}
	}
	entries := folderCountsFromEntries(testCases, entriesByID, manuals, defaultFramework, folderOf, tri)
	return entries, diags, nil
}

// manualCoverageFromFile maps each manual-only test case to its coverage sub-state
// ("prepared" when the file has no result yet, "recorded" when it has one),
// computed from the manual result FILE. ENH-243 (CODEX-001): --run keeps this
// automate-state classification unchanged, independent of the run result.
func manualCoverageFromFile(projectRoot string) map[string]string {
	out := make(map[string]string)
	for tcID, mr := range scanManualByTC(projectRoot) {
		if mr.Result == "" {
			out[tcID] = "prepared"
		} else {
			out[tcID] = "recorded"
		}
	}
	return out
}

// manualStateByTC maps each prime-path result file to its ENH-253 four-valued
// recording state (prepared/filled/recorded/unknown), through one shared
// per-command index of gtms/execution so the folder is listed once and each record
// opened at most once (Decision 8). It is the manual-coverage override for the plain
// folder summaries (no --run), so manual_recorded counts only truly recorded results
// and the two new state counts are populated (Decision 4). The --run / --no-run
// summaries keep manualCoverageFromFile (prepared/recorded only), unchanged (AC13a).
// inScope restricts the computation to the test cases in view (CODEX-002, REV-397):
// a scoped folder summary or gaps view works out the state only for its own test
// cases, so it opens no execution record of an unrelated folder. A nil set means
// every test case (no caller passes nil today). The index is built -- and the
// execution folder therefore listed -- only when some in-scope test case has a
// prime-path result file; a record is opened at most once and only for an in-scope
// test case, via idx.match / idx.hasUnknownCandidate (corrected Decision 8 / AC16).
func manualStateByTC(projectRoot string, inScope map[string]bool) map[string]string {
	manuals := scanManualByTC(projectRoot)
	scoped := make(map[string]*manualRecord, len(manuals))
	for tcID, mr := range manuals {
		if inScope == nil || inScope[tcID] {
			scoped[tcID] = mr
		}
	}
	if len(scoped) == 0 {
		// Nothing in view has a result file: list and open nothing (BUG-253 AC4).
		return map[string]string{}
	}
	idx := newPrimeRecordIndex(projectRoot)
	out := make(map[string]string, len(scoped))
	for tcID, mr := range scoped {
		out[tcID] = manualResultState(projectRoot, tcID, mr, idx)
	}
	return out
}

// tcIDSet is the in-scope set of a resolved spec list, for manualStateByTC.
func tcIDSet(testCases []testCaseFrontmatter) map[string]bool {
	s := make(map[string]bool, len(testCases))
	for _, tc := range testCases {
		s[tc.ID] = true
	}
	return s
}

// manualRecordsForRun builds the manual carrier rows for the --run folder summary.
// ENH-243 (CLAUDE-002): a manual test case's presence comes from the manual result
// FILE (so a primed-but-not-run-this-run test case still counts, its automate and
// manual-coverage state unchanged by --run, Owner Decision 7), while its Result --
// which drives the executed/outcome counts -- comes from the run overlay (empty
// when the run has no record for it, i.e. "not run"). A manual test case whose
// file is gone but which does have a run record is still included from the run
// overlay so it is not dropped.
func manualRecordsForRun(projectRoot string, overlay map[string]overlayHit) map[string]*manualRecord {
	out := make(map[string]*manualRecord)
	for tcID, mr := range scanManualByTC(projectRoot) {
		result := ""
		if hit, ok := overlay[overlayKey(tcID, "manual")]; ok && hit.RunView {
			result = hit.Result
		}
		out[tcID] = &manualRecord{TestCaseID: tcID, Framework: "manual", Result: result, ArtefactPath: mr.ArtefactPath}
	}
	for key, hit := range overlay {
		if !hit.RunView {
			continue
		}
		tcID, framework, ok := splitOverlayKey(key)
		if !ok || framework != "manual" {
			continue
		}
		if _, exists := out[tcID]; !exists {
			out[tcID] = &manualRecord{TestCaseID: tcID, Framework: "manual", Result: hit.Result}
		}
	}
	return out
}

// splitOverlayKey reverses overlayKey.
func splitOverlayKey(key string) (testCase, framework string, ok bool) {
	i := strings.IndexByte(key, '\x00')
	if i < 0 {
		return "", "", false
	}
	return key[:i], key[i+1:], true
}

// folderSummaryFromSpecs computes the per-folder summary from already-resolved,
// proven test-case specs (their SourceFile carries the owner path). It performs no
// identity resolution or enumeration of its own.
func folderSummaryFromSpecs(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string) ([]FolderSummaryEntry, resultsRefusals, error) {
	autoRecords, refusals, err := scanAutomationRecords(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, fmt.Errorf("scanning automation records: %w", err)
	}

	// ENH-089: load active tasks once and build a TC-id -> in-flight set so
	// the per-TC loop is O(1) per check rather than O(tasks).
	tasks, err := scanTasks(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, fmt.Errorf("scanning tasks: %w", err)
	}
	inFlightTCs := make(map[string]bool)
	for _, t := range tasks {
		if t.Type == "execute" && (t.Status == "in-progress" || t.Status == "pending") {
			inFlightTCs[t.Target] = true
		}
	}

	// ENH-253: the plain folder summary counts by the four-valued recording state, so
	// manual_recorded means truly recorded and manual_filled / manual_unknown are
	// populated (Decision 4). The state is the manual-coverage override here.
	return folderSummaryFromCarrier(projectRoot, testCases, defaultFramework, autoRecords, inFlightTCs, manualStateByTC(projectRoot, tcIDSet(testCases))), refusals, nil
}

// folderSummaryFromCarrier computes the per-folder summary from already-resolved
// specs, a pre-built automation carrier and an in-flight TC set. ENH-243's --run
// folder summary calls it with the run carrier and an empty in-flight set (a
// by-run view counts only finished results from the execution records, so an
// in-progress task never contributes).
//
// manualCoverageOverride (ENH-243 CODEX-001) decouples the manual-coverage counts
// from the outcome counts. The plain path passes nil, so coverage is derived from
// the carrier rows as before. Under --run the carrier's manual Result is the
// RUN result (driving executed/outcome), which would mis-classify coverage, so the
// run path passes the FILE-derived coverage here (Owner Decision 7: manual
// coverage is automate state, unchanged by --run).
func folderSummaryFromCarrier(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, autoRecords map[string][]automationFrontmatter, inFlightTCs map[string]bool, manualCoverageOverride map[string]string) []FolderSummaryEntry {
	tcDir := layout.TestCasesDir(projectRoot)
	return folderSummaryFromCarrierGrouped(projectRoot, testCases, defaultFramework, autoRecords, inFlightTCs, manualCoverageOverride,
		func(tc testCaseFrontmatter) string { return deriveFolderName(tcDir, tc.SourceFile) })
}

// folderSummaryFromCarrierGrouped is folderSummaryFromCarrier with the grouping key
// supplied by folderOf. The project summary passes a closure over deriveFolderName
// (every test case has a top-level folder or "(root)", so it never returns ""). The
// BUG-251 subfolder summary passes a closure over deriveSubfolderName, which returns
// "" for a test case directly in the target folder; those are the folder's OWN test
// cases and are skipped here, so only the counting subfolders become rows.
func folderSummaryFromCarrierGrouped(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, autoRecords map[string][]automationFrontmatter, inFlightTCs map[string]bool, manualCoverageOverride map[string]string, folderOf func(testCaseFrontmatter) string) []FolderSummaryEntry {
	// Group test cases by folder
	type folderAccum struct {
		created   int
		drafts    int
		automated int
		executed  int
		// ENH-089: outcome counts (drive icon selection in the renderer)
		passing  int
		failing  int
		errored  int
		skipped  int
		inFlight int
		// BUG-043: TCs with records under other frameworks but not the requested one.
		frameworkMismatch int
		// ENH-134: manual-coverage sub-state counts.
		manualPrepared int
		manualRecorded int
		// ENH-253: the two new recording-state counts (plain path only).
		manualFilled  int
		manualUnknown int
	}
	folders := make(map[string]*folderAccum)

	for _, tc := range testCases {
		folder := folderOf(tc)
		if folder == "" {
			continue // BUG-251: skip the target folder's own test cases
		}

		acc, ok := folders[folder]
		if !ok {
			acc = &folderAccum{}
			folders[folder] = acc
		}

		acc.created++
		if strings.EqualFold(tc.Status, "draft") {
			acc.drafts++
		}

		// ENH-089: in-flight counts increment BEFORE the framework-filter
		// `continue` below so a TC with an active execute task is visible
		// even if its selected automation record doesn't match --framework.
		if inFlightTCs[tc.ID] {
			acc.inFlight++
		}

		// ENH-134: manual-coverage sub-state counts derived from ALL records,
		// before framework filtering. ENH-243 (CODEX-001): under --run the coverage
		// comes from the FILE via manualCoverageOverride, not the carrier's run-scoped
		// Result, so Owner Decision 7 holds (coverage unchanged by --run).
		if manualCoverageOverride != nil {
			switch manualCoverageOverride[tc.ID] {
			case "prepared":
				acc.manualPrepared++
			case "recorded":
				acc.manualRecorded++
			case ManualStateFilled:
				// ENH-253: only the plain path's override (manualStateByTC) ever carries
				// these; the --run override (manualCoverageFromFile) never does, so the
				// by-run summary is unchanged (AC13a).
				acc.manualFilled++
			case ManualStateUnknown:
				acc.manualUnknown++
			}
		} else if records, ok := autoRecords[tc.ID]; ok {
			mc := deriveManualCoverage(records)
			switch mc {
			case "prepared":
				acc.manualPrepared++
			case "recorded":
				acc.manualRecorded++
			}
		}

		if records, ok := autoRecords[tc.ID]; ok {
			// PipelineFolderSummary already gates on framework match below
			// (ENH-075), so non-strict selection is sufficient here. Strict
			// mode (ENH-082) applies to per-TC views, not folder aggregation.
			ar := selectAutomationRecord(records, defaultFramework, false)
			// When a framework filter is active, skip TCs that don't have
			// a matching record for that framework (ENH-075).
			if defaultFramework != "" && ar.Framework != defaultFramework {
				// BUG-043: this TC has records under other frameworks but not the
				// requested one -- count as framework mismatch so --json consumers
				// can distinguish from "not automated at all".
				acc.frameworkMismatch++
				continue
			}
			autoStatus := deriveAutomateStatus(ar)
			if autoStatus == "complete" || autoStatus == "developed" {
				acc.automated++
			}
			result, _ := deriveExecuteResult(ar)
			if result != "" && result != "none" {
				acc.executed++
			}
			// ENH-089/094: outcome breakdown -- drives the EXECUTE column icons.
			switch result {
			case "pass":
				acc.passing++
			case "fail":
				acc.failing++
			case "error":
				acc.errored++
			case "skipped":
				acc.skipped++
			}
		}
	}

	// Convert to sorted slice
	entries := make([]FolderSummaryEntry, 0, len(folders))
	for name, acc := range folders {
		entries = append(entries, FolderSummaryEntry{
			Folder:            name,
			Created:           acc.created,
			DraftCount:        acc.drafts,
			Automated:         acc.automated,
			Executed:          acc.executed,
			Passing:           acc.passing,
			Failing:           acc.failing,
			Errored:           acc.errored,
			Skipped:           acc.skipped,
			InFlight:          acc.inFlight,
			FrameworkMismatch: acc.frameworkMismatch,
			ManualPrepared:    acc.manualPrepared,
			ManualRecorded:    acc.manualRecorded,
			ManualFilled:      acc.manualFilled,
			ManualUnknown:     acc.manualUnknown,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Folder < entries[j].Folder
	})

	return entries
}

// ENH-275 folder summary: count what the rows show.
//
// Decision 14 requires the per-folder summary to count, for each folder, exactly the results
// the rows of the same command with the same filter would show. The surest way to guarantee
// that is to count the SAME per-test-case entries the rows are built from. folderCountsFromEntries
// takes the already-built, already-filtered PipelineEntry for each test case (the row the
// user would see) and aggregates the FolderSummaryEntry counts from it, so the summary and the
// rows cannot disagree. The caller builds the entries once (through one shared
// primeRecordIndex on the plain path, or the run overlay on the --run path), satisfying AC18.
//
// filter is the EXPLICIT --framework value (empty unless the flag was passed, BUG-082). The
// entries were built with that filter, so result/automate/execute carriers are already the
// filtered row; this function only reads them and adds the manual-coverage and
// framework-mismatch classifications the summary needs, through the same shared predicate.
type folderTriageInputs struct {
	byTC      map[string]map[string][]*triage.Record
	overlay   map[string]overlayHit
	strictRun bool
	// runGate, when non-nil, decides the by-run triaged flag (runFolderTriaged) instead of
	// the plain selectNoteForView path.
	runGate func(tcID string) bool
}

func folderCountsFromEntries(testCases []testCaseFrontmatter, entriesByID map[string]*PipelineEntry, manuals map[string]*manualRecord, filter string, folderOf func(testCaseFrontmatter) string, triage *folderTriageInputs) []FolderSummaryEntry {
	type folderAccum struct {
		created           int
		drafts            int
		automated         int
		executed          int
		passing           int
		failing           int
		errored           int
		skipped           int
		inFlight          int
		frameworkMismatch int
		manualPrepared    int
		manualRecorded    int
		manualFilled      int
		manualUnknown     int
		triaged           int
	}
	folders := make(map[string]*folderAccum)

	for _, tc := range testCases {
		folder := folderOf(tc)
		if folder == "" {
			continue // BUG-251: the target folder's own test cases are not subfolder rows
		}
		acc, ok := folders[folder]
		if !ok {
			acc = &folderAccum{}
			folders[folder] = acc
		}
		acc.created++
		if strings.EqualFold(tc.Status, "draft") {
			acc.drafts++
		}

		e := entriesByID[tc.ID]
		if e == nil {
			continue
		}

		// A row the explicit --framework filter (run-kind or script name) does not select shows
		// a dash (Decision 14): it counts for nothing except framework_mismatch, when it has
		// records of another framework or kind.
		if e.FilteredOut {
			if len(e.Frameworks) > 0 {
				acc.frameworkMismatch++
			}
			continue
		}

		// A selected row's legacy carriers hold the result the filter chose, so the counts
		// come straight off them.
		switch e.LastResult {
		case "pass":
			acc.passing++
		case "fail":
			acc.failing++
		case "error":
			acc.errored++
		case "skipped":
			acc.skipped++
		}
		if e.LastResult != "none" && e.LastResult != "" {
			acc.executed++
		}
		// automated counts a (non-manual) wiring framework (Decision 11: 0 under agent/manual).
		if e.AutomateStatus == "complete" {
			acc.automated++
		}
		// in_flight follows the tasks the filter selects (HasInFlightTask), not ExecuteStatus:
		// a pending task over an earlier result keeps ExecuteStatus at the result (PEER round 3).
		if e.HasInFlightTask {
			acc.inFlight++
		}
		// Manual-coverage sub-states count only the prime-path results the filter selects.
		// CLAUDE-001 (REV-397): count by the four-valued recording state the entry carries
		// (ManualCoverage), not by whether a result is typed in, so an explicit --framework
		// plain view counts manual_filled / manual_unknown like the unfiltered view
		// (Decision 4). The carrier holds prepared/recorded only under --run, so the by-run
		// summary keeps those two and gains neither new count (AC13a). A filled result is
		// not selected under --framework agent (its kind is "", Decision 5).
		if mr := manuals[tc.ID]; mr != nil && manualCoverageSelectedByFilter(filter, manualEntryKind(e)) {
			switch e.ManualCoverage {
			case ManualStatePrepared:
				acc.manualPrepared++
			case ManualStateRecorded:
				acc.manualRecorded++
			case ManualStateFilled:
				acc.manualFilled++
			case ManualStateUnknown:
				acc.manualUnknown++
			}
		}
		// TRIAGED follows the selected result (Decision 12).
		if triage != nil && folderEntryTriaged(tc.ID, e, filter, triage) {
			acc.triaged++
		}
	}

	entries := make([]FolderSummaryEntry, 0, len(folders))
	for name, acc := range folders {
		fse := FolderSummaryEntry{
			Folder:            name,
			Created:           acc.created,
			DraftCount:        acc.drafts,
			Automated:         acc.automated,
			Executed:          acc.executed,
			Passing:           acc.passing,
			Failing:           acc.failing,
			Errored:           acc.errored,
			Skipped:           acc.skipped,
			InFlight:          acc.inFlight,
			FrameworkMismatch: acc.frameworkMismatch,
			ManualPrepared:    acc.manualPrepared,
			ManualRecorded:    acc.manualRecorded,
			ManualFilled:      acc.manualFilled,
			ManualUnknown:     acc.manualUnknown,
		}
		if triage != nil {
			c := acc.triaged
			fse.Triaged = &c
		}
		entries = append(entries, fse)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Folder < entries[j].Folder })
	return entries
}

// manualEntryKind returns the run kind of a built entry's prime-path (stored "manual")
// framework entry ("" when not known or absent).
func manualEntryKind(e *PipelineEntry) string {
	for _, fe := range e.Frameworks {
		if fe.Framework == "manual" {
			return fe.RunKind
		}
	}
	return ""
}

// manualCoverageSelectedByFilter reports whether a prime-path result's manual-coverage
// sub-state is counted under the filter. No filter counts any; a run-kind filter counts by
// kind (the shared predicate); a script filter never counts a prime-path result.
func manualCoverageSelectedByFilter(filter, kind string) bool {
	switch filter {
	case "":
		return true
	case "agent", "manual":
		return manualSelectedByFilter(filter, kind)
	default:
		return false
	}
}

// folderEntryTriaged decides the per-test-case TRIAGED flag under the filter. A run-kind
// filter looks under the stored "manual" framework and gates by the result's kind; a script
// filter and no filter use the framework name directly, as before ENH-275.
func folderEntryTriaged(tcID string, e *PipelineEntry, filter string, triage *folderTriageInputs) bool {
	if triage.runGate != nil {
		if !triage.runGate(tcID) {
			return false
		}
		if isRunKindFilter(filter) {
			return manualSelectedByFilter(filter, manualEntryKind(e))
		}
		return true
	}
	if isRunKindFilter(filter) {
		return tcIsTriaged(triage.byTC[tcID], "manual", triage.overlay, tcID, triage.strictRun) &&
			manualSelectedByFilter(filter, manualEntryKind(e))
	}
	return tcIsTriaged(triage.byTC[tcID], filter, triage.overlay, tcID, triage.strictRun)
}

// deriveFolderName extracts the immediate subfolder name under gtms/test/cases/.
// Returns "(root)" for test cases directly in gtms/test/cases/ with no subfolder.
func deriveFolderName(tcDir, sourceFile string) string {
	dir := filepath.Dir(sourceFile)
	rel, err := filepath.Rel(tcDir, dir)
	if err != nil || rel == "." {
		return "(root)"
	}
	// Use the first path component only
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 2)
	if len(parts) > 0 && parts[0] != "" {
		return parts[0]
	}
	return "(root)"
}

// deriveSubfolderName returns the first path component of a test case's directory
// relative to baseAbs (the target folder's absolute path), used by the BUG-251
// subfolder summary. It returns "" when the test case is directly in baseAbs (the
// folder's OWN test case, left out of the subfolder table) or is not under baseAbs.
// Both baseAbs and sourceFile are logical paths rooted at the project root, so this
// stays consistent with deriveFolderName's attribution.
func deriveSubfolderName(baseAbs, sourceFile string) string {
	dir := filepath.Dir(sourceFile)
	rel, err := filepath.Rel(baseAbs, dir)
	if err != nil || rel == "." {
		return ""
	}
	slashRel := filepath.ToSlash(rel)
	if strings.HasPrefix(slashRel, "../") || slashRel == ".." {
		return "" // not under the target folder
	}
	parts := strings.SplitN(slashRel, "/", 2)
	if len(parts) > 0 && parts[0] != "" {
		return parts[0]
	}
	return ""
}

// PipelineDetail returns detailed pipeline information for a single test case.
// It always performs an unscoped (global) scan -- Convention 4: ID-based lookups are global.
// defaultFramework selects which wiring record to display when a TC has multiple.
// strictFramework (ENH-082) honours an explicit --framework flag: when true and
// defaultFramework is non-empty, a TC without a matching wiring record yields
// an empty selection, so the detail view shows em-dashes for AUTOMATE/EXECUTE
// instead of pretending another framework's record applies.
//
// CON-023 / ENH-146: detail builds its per-TC view through the same
// wiring-aware path as PipelineStatus (buildPipelineEntry -> frameworks[]) so
// the --json shape is the per-TC ENH-146 contract with the selected
// framework's overlay fields surfaced inside frameworks[].
func PipelineDetail(projectRoot, testCaseID, defaultFramework string, strictFramework bool) (*PipelineDetailEntry, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	detail, diags, err := PipelineDetailWithSnapshot(snap, projectRoot, testCaseID, defaultFramework, strictFramework)
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return detail, nil
}

// PipelineDetailWithSnapshot is PipelineDetail against a snapshot the caller already
// built. ENH-205: a folder-qualified `status <folder>/<tc-id>` runs its scoped-owner
// check and this detail read against ONE snapshot, so the qualified operation
// performs exactly one project-wide enumeration (ADR-024 5b "Qualified targets
// resolve once, too").
//
// BUG-209 section 8: the diagnostics carry any refused handoff or refused results
// directory found by the scan. A refused entry cannot be attributed to a test case,
// so it applies to this single-test-case read too: the caller shows the safe detail,
// warns and exits non-zero.
func PipelineDetailWithSnapshot(snap *testcase.Snapshot, projectRoot, testCaseID, defaultFramework string, strictFramework bool) (*PipelineDetailEntry, IdentityDiagnostics, error) {
	// ADR-024: direct single-TC read is in the first-half scope. It must refuse an
	// Ambiguous id (naming its owners) and surface an Unprovable candidate with its
	// repair, rather than presenting the first scan candidate as fact -- so a user
	// refused a delete can ask `status <id>` why and get the same answer. Bulk
	// read/list keeps its degraded policy (ENH-205).
	owner, err := snap.RequireOwner(testCaseID)
	if err != nil {
		if errors.Is(err, testcase.ErrOwnerNotFound) {
			return nil, IdentityDiagnostics{}, fmt.Errorf("test case '%s' not found", testCaseID)
		}
		return nil, IdentityDiagnostics{}, err
	}

	// ADR-024 s5: consume the normalized fields from the same snapshot read that
	// proved this owner. Reopening the spec here would create a second schema view.
	tc, badField := testCaseFromNormalized(owner.Metadata(), owner.DecodeFailure())
	if badField != "" {
		return nil, IdentityDiagnostics{}, fmt.Errorf("reading test case '%s' at %s: field '%s' has the wrong type", testCaseID, owner.SpecRel(), badField)
	}
	tc.SourceFile = owner.SpecAbs()

	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	var diags IdentityDiagnostics
	diags.addResultsRefusals(refusals)
	diags.resultsOverlay = overlay
	manuals := scanManualByTC(projectRoot)
	tasks, err := scanTasks(projectRoot)
	if err != nil {
		return nil, diags, fmt.Errorf("scanning tasks: %w", err)
	}

	detail := assembleDetail(projectRoot, tc, wiringByTC[tc.ID], overlay, manuals[tc.ID], tasks, defaultFramework, strictFramework, false)
	return detail, diags, nil
}

// PipelineDetailForRun is PipelineDetailWithSnapshot for a by-run view (ENH-243).
// It resolves the owner the same way, then builds the detail from the committed
// execution records (rr) instead of the .gtms/results handoff overlay: no manual
// result file is read, and no task scan is consulted (a task in progress is not a
// finished result under the run, so it shows as "not run"). The run overlay is
// read-only and carries no results-directory refusals.
func PipelineDetailForRun(snap *testcase.Snapshot, projectRoot, testCaseID, defaultFramework string, strictFramework bool, rr *RunRead) (*PipelineDetailEntry, IdentityDiagnostics, error) {
	owner, err := snap.RequireOwner(testCaseID)
	if err != nil {
		if errors.Is(err, testcase.ErrOwnerNotFound) {
			return nil, IdentityDiagnostics{}, fmt.Errorf("test case '%s' not found", testCaseID)
		}
		return nil, IdentityDiagnostics{}, err
	}
	tc, badField := testCaseFromNormalized(owner.Metadata(), owner.DecodeFailure())
	if badField != "" {
		return nil, IdentityDiagnostics{}, fmt.Errorf("reading test case '%s' at %s: field '%s' has the wrong type", testCaseID, owner.SpecRel(), badField)
	}
	tc.SourceFile = owner.SpecAbs()

	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	// ENH-243 (CLAUDE-002): pass the manual FILE so the automate/create state is
	// unchanged by --run (Owner Decision 7); runMode=true makes buildPipelineEntry
	// take only the result fields from the run overlay.
	manuals := scanManualByTC(projectRoot)
	detail := assembleDetail(projectRoot, tc, wiringByTC[tc.ID], rr.overlay, manuals[tc.ID], nil, defaultFramework, strictFramework, true)
	return detail, IdentityDiagnostics{}, nil
}

// AttachEvidenceToDetailForRun reads the manual-result copy of the result the run
// shows for this single test case and attaches it to the manual framework entry
// (ENH-265 Decisions 6/7/9). It is called only on the single-test-case --run
// detail path; folder, -r, project and plain views never call it, so their
// entries keep no `evidence` key (AC15).
//
// Only the copy of the shown manual result is read (Decision 9): the one chosen
// for this run by the shared ENH-254 order, found by the execution record's own
// name. A manual result with no copy attaches the Null() sentinel so the view
// says "no evidence" and the JSON carries `evidence: null` (AC14); a broken copy
// attaches a {path,error} evidence the CLI reports with a non-zero exit (AC18); a
// readable copy attaches the full object (AC12). When the run shows no manual
// result for the test case (the manual entry is "not run"), nothing is attached.
func AttachEvidenceToDetailForRun(projectRoot string, detail *PipelineDetailEntry, rr *RunRead) {
	if detail == nil || rr == nil {
		return
	}
	// CLAUDE-002 / CODEX-003: read and attach the manual copy only when the manual
	// framework is the one the view shows (Decision 9: only the shown result's copy
	// is read). When another framework is selected (e.g. --framework fx), GTMS never
	// locates or reads the manual copy, so an unshown broken manual copy cannot make
	// the view exit non-zero or leak into the JSON.
	if detail.Framework != "manual" {
		return
	}
	hit, ok := rr.overlay[overlayKey(detail.TestCaseID, "manual")]
	for i := range detail.Frameworks {
		if detail.Frameworks[i].Framework != "manual" {
			continue
		}
		if !ok || !hit.RunView {
			return // no manual result under this run: nothing to show
		}
		copyRel := hit.EvidenceCopyRel
		if copyRel == "" {
			detail.Frameworks[i].Evidence = evidence.Null()
			return
		}
		copyAbs := filepath.Join(projectRoot, filepath.FromSlash(copyRel))
		ev := evidence.ReadEvidence(copyAbs, copyRel, evidence.Want{
			TestCaseID: detail.TestCaseID,
			RawResult:  hit.RawResult,
			Run:        hit.Run,
		})
		if ev == nil {
			ev = evidence.Null() // the shown result has no copy
		}
		detail.Frameworks[i].Evidence = ev
		// ENH-265 AC12: under --run the manual entry's artefact names the copy, not
		// the live file. Only when a copy path is known (valid or broken evidence);
		// a result with no copy keeps its existing artefact.
		if !ev.IsNull() {
			detail.Frameworks[i].Artefact = ev.Path
		}
		return
	}
}

// assembleDetail builds a PipelineDetailEntry from a resolved spec, its wiring
// records, a result overlay, the optional manual result record and the optional
// task set. A nil tasks slice makes applyTaskStatus a no-op, which is how the
// --run detail view keeps an in-progress task from showing as a result. runMode
// (ENH-243) tells buildPipelineEntry to take manual result fields from the run
// overlay rather than the manual result file.
func assembleDetail(projectRoot string, tc *testCaseFrontmatter, wiringRecs []*wiring.WiringRecord, overlay map[string]overlayHit, manual *manualRecord, tasks []taskFrontmatter, defaultFramework string, strictFramework bool, runMode bool) *PipelineDetailEntry {
	// BUG-253: on the plain (non --run) view build one per-command index and pass it,
	// so the single-test-case path lists gtms/execution once and opens only this test
	// case's own records -- the (up to two) time/run joins and the ENH-170 match share
	// one open, instead of each scanning the whole folder. --run never needs the prime
	// index, so it passes none, exactly as the --run folder path does.
	var pe PipelineEntry
	if runMode {
		pe = buildPipelineEntry(projectRoot, *tc, wiringRecs, overlay, manual, defaultFramework, strictFramework, true)
	} else {
		pe = buildPipelineEntry(projectRoot, *tc, wiringRecs, overlay, manual, defaultFramework, strictFramework, false, newPrimeRecordIndex(projectRoot))
	}
	applyTaskStatus(&pe, tasks)

	detail := &PipelineDetailEntry{
		TestCaseID:        pe.TestCaseID,
		Slug:              pe.Slug,
		Title:             pe.Title,
		Requirement:       tc.Requirement,
		CreateStatus:      pe.CreateStatus,
		Wired:             pe.Wired,
		ManualReady:       pe.ManualReady,
		SelectedFramework: pe.SelectedFramework,
		Frameworks:        pe.Frameworks,

		Tags:       tc.Tags,
		CreateDate: tc.Created,

		// Legacy carriers driving the CLI text renderer (json:"-").
		AutomateStatus:        pe.AutomateStatus,
		ExecuteStatus:         pe.ExecuteStatus,
		LastResult:            pe.LastResult,
		LastResultDate:        pe.LastResultDate,
		Framework:             pe.Framework,
		LastRunAt:             pe.LastRunAt,
		LastRecordedHere:      pe.LastRecordedHere, // ENH-254: drives the EXECUTE-line "loaded" marker
		Run:                   pe.Run,              // ENH-240
		Stale:                 pe.Stale,
		StaleTestCaseHash:     pe.StaleTestCaseHash,
		ManualCoverage:        pe.ManualCoverage,
		ManualStateMark:       pe.ManualStateMark, // ENH-253: EXECUTE-line not-recorded suffix
		AvailableFrameworks:   pe.AvailableFrameworks,
		DriftDetected:            pe.DriftDetected,
		DriftDetectedAt:          pe.DriftDetectedAt,
		TestCaseHashAtExecute:    pe.TestCaseHashAtExecute,
		SpecChangedSinceRecorded: pe.SpecChangedSinceRecorded, // ENH-252 / REV-399: cause of the drift line wording
		MissingFiles:             pe.MissingFiles,             // BUG-245: linked frameworks with a missing file, for the card
	}
	// Default to "none" for the CLI label vocabulary when nothing has been
	// populated by the wiring/overlay path (preserves the pre-cutover detail
	// renderer behaviour: em-dash for unwired TCs).
	if detail.AutomateStatus == "" {
		detail.AutomateStatus = "none"
	}
	if detail.ExecuteStatus == "" {
		detail.ExecuteStatus = "none"
	}
	if detail.LastResult == "" {
		detail.LastResult = "none"
	}

	// File-path carriers for the CLI renderer ("Automation:" / "Last run:")
	// and the notes payload come from the SELECTED framework's overlay /
	// wiring record. These stay flat at the detail top-level because the
	// text renderer reads them directly. They are json:"-" except for
	// Notes / NotesSpill, which the user-task pins as preserved on the
	// detail surface (ENH-077 / ENH-123 contract).
	// BUG-206: `&& pe.Wired` keeps the manual-ONLY `--framework manual`
	// selection (SelectedFramework=="manual" on an unwired case) from newly
	// populating the "Automation:"/"Last run:" file-path lines, which would
	// change text output the AC pins as unchanged. Provable no-op for pre-fix
	// behavior: SelectedFramework was non-empty only on wired cases.
	if pe.SelectedFramework != "" && pe.Wired {
		for _, fe := range pe.Frameworks {
			if fe.Framework == pe.SelectedFramework {
				detail.ArtefactPath = fe.Artefact
				detail.Notes = fe.LogExcerpt
				break
			}
		}
		if hit, ok := overlay[overlayKey(tc.ID, pe.SelectedFramework)]; ok {
			detail.LastRunPath = hit.Artefact
			detail.NotesSpill = hit.NotesSpill
		}
		// AutomateDate is the local mtime of the selected wiring file.
		detail.AutomateDate = automationRecordMtime(projectRoot, tc.ID, pe.SelectedFramework)
	}

	// ENH-170: carry the row's label/kind for the EXECUTE bracket and the AUTOMATE
	// wording, and the single Run by name from the framework entry that represents
	// the row (the committed record's name only, Decision 18). Empty when no name is
	// known or the kind is not known -- applyRunKinds already gated fe.ExecutedBy.
	detail.Label = pe.Label
	detail.RunKind = pe.RunKind
	detailRowFw := pe.Framework
	if detailRowFw == "" {
		detailRowFw = pe.SelectedFramework
	}
	for _, fe := range pe.Frameworks {
		if fe.Framework == detailRowFw {
			detail.RunBy = fe.ExecutedBy
			detail.Environment = fe.Environment // ENH-249: EXECUTE-line env of the displayed result
			break
		}
	}

	// ENH-275: a single-test-case view the --framework filter does not select shows a dash
	// for AUTOMATE / EXECUTE / LAST RESULT and no "Run by:" line. The flat carriers drive the
	// screen only -- status detail --json uses frameworks[] and selected_framework (already
	// null via the cleared SelectedFramework) -- so they are zeroed here. The single-test-case
	// map view keeps its own MapEntry short fields (Decision 11).
	detail.FilteredOut = pe.FilteredOut
	if pe.FilteredOut {
		detail.AutomateStatus = "none"
		detail.ExecuteStatus = "none"
		detail.LastResult = "none"
		detail.Label = ""
		detail.RunKind = ""
		detail.Framework = ""
		detail.RunBy = ""
		detail.Stale = false
		detail.StaleTestCaseHash = false
		detail.DriftDetected = false
		detail.SpecChangedSinceRecorded = false
		detail.ManualCoverage = ""
		detail.ManualStateMark = "" // ENH-253: a filtered-out row shows a dash, never a not-recorded suffix (tc-f9ced5d2 step 3)
		detail.MissingFiles = nil   // BUG-245: a filtered-out card shows no missing-file text (the mark/line are hidden with the dashes)
		// TP-001: the EXECUTE line must read "-- (--)", not "-- (--, run n1)". The run name
		// and the loaded-marker time are result state, so they are cleared with the rest.
		detail.Run = ""
		detail.Environment = "" // ENH-249: environment is result state too
		detail.LastRunAt = ""
		detail.LastRecordedHere = ""
		detail.LastResultDate = ""
	}

	return detail
}

// scanAutomationRecords reads the canonical automation identity from
// tracked wiring records (CON-023 / ENH-145) and overlays the latest
// matching terminal result contract from .gtms/results/. Manual-only
// TCs (no wiring) surface as framework="manual" rows sourced from
// gtms/manual/records/.
//
// The returned shape is automationFrontmatter -- a transitional carrier
// kept while internal/reader/gaps.go and internal/reader/map.go are
// refactored onto the new picker. No production read path touches the
// legacy gtms/automation/records/*.automation.md directory.
//
// Synthesised fields:
//   - Status = "developed"   (wiring has no lifecycle -- synthetic stamp)
//   - Cycle  = 0             (cycle is retired)
func scanAutomationRecords(projectRoot string) (map[string][]automationFrontmatter, resultsRefusals, error) {
	recs, err := wiringScan(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, err
	}
	overlay, refusals := scanTerminalResults(projectRoot, recs)
	manuals := scanManualByTC(projectRoot)
	return buildAutomationCarrier(recs, overlay, manuals), refusals, nil
}

// buildAutomationCarrier assembles the transitional automationFrontmatter carrier
// from wiring records, a terminal-or-run result overlay, and the manual-only
// result rows. ENH-243 reuses it for the --run folder summary by passing the run
// overlay (RunView hits) and manual rows derived from the run overlay instead of
// the .gtms/results overlay and the manual result file.
func buildAutomationCarrier(recs map[string][]*wiring.WiringRecord, overlay map[string]overlayHit, manuals map[string]*manualRecord) map[string][]automationFrontmatter {
	out := make(map[string][]automationFrontmatter)
	for tcID, wRecs := range recs {
		for _, w := range wRecs {
			af := automationFrontmatter{
				TestCase:     w.TestCase,
				Framework:    w.Framework,
				Adapter:      w.Adapter,
				Artefact:     w.Artefact,
				ArtefactHash: w.ArtefactHash,
				TestCaseHash: w.TestCaseHash,
				Status:       "developed",
			}
			if hit, ok := overlay[overlayKey(w.TestCase, w.Framework)]; ok {
				af.Result = hit.Result
				// Adapter-failure terminal handoffs (ENH-130: status: error,
				// no result) lose the error signal in the transitional carrier
				// unless we synthesise it here, because downstream gap
				// classifiers key off af.Result. CON-023 / ENH-146 keeps the
				// orthogonal status/result split on the result contract itself;
				// this synthesis is local to the legacy carrier only.
				if af.Result == "" && hit.Status == "error" {
					af.Result = "error"
				}
				af.ExecutedAt = hit.ExecutedAt
				af.ExecutedBy = hit.ExecutedBy
				af.Environment = hit.Environment
				af.Notes = hit.Notes
				af.NotesSpill = hit.NotesSpill
				af.ExecutedArtefact = hit.Artefact
				af.Attempts = hit.Attempts
				af.Summary = hit.Summary
			}
			out[tcID] = append(out[tcID], af)
		}
	}

	// CON-023 / Edge Case 1: manual-only TCs surface via the manual
	// result file. They have no wiring record but the gaps/map code
	// paths still need them visible. Add a framework="manual" row.
	for tcID, mr := range manuals {
		af := automationFrontmatter{
			TestCase:  tcID,
			Framework: "manual",
			Status:    "developed",
			Artefact:  mr.ArtefactPath,
			Result:    mr.Result,
		}
		out[tcID] = append(out[tcID], af)
	}

	return out
}

// wiringScanFn is a package-level seam so test fixtures can stub the
// wiring scan without touching the filesystem. Defaults to the real
// implementation; tests that want to inject can swap it.
var wiringScanFn = defaultWiringScan

// selectAutomationRecord picks one automation record from a slice for display.
// Selection rule (in priority order):
//  1. If no records -> return empty.
//  2. If strictFramework && defaultFramework != "" (ENH-082):
//     - Return the first record matching defaultFramework, or empty if no match.
//     - Bypasses the single-record short-circuit so a single non-matching
//     record still yields empty (caller wants strict per-TC filtering).
//  3. If only one record -> use it (no framework check).
//  4. If defaultFramework matches a record -> use it.
//  5. Fallback: pick the record with the highest cycle count, with manual
//     deprioritised on ties.
//
// strictFramework should be true only when the caller wants an explicit
// --framework filter to suppress fallback (per-TC views in status / gaps /
// map). It should be false when the caller just wants a sensible default
// pick (config-default fallback, or folder-summary aggregation that has its
// own framework gating).
//
// TODO(CON-023 / ENH-146): selectAutomationRecord is the picker for the
// transitional automationFrontmatter carrier -- it still consults the
// retired Cycle field on step 5. Its only remaining caller is
// PipelineFolderSummary; PipelineStatus, PipelineDetail, Map, and Triage
// route through pickWiring (internal/reader/picker.go) instead. Retire
// this function (and the synthesised Cycle/Status fields it reads) when
// folder-summary is migrated onto the wiring-aware picker.
func selectAutomationRecord(records []automationFrontmatter, defaultFramework string, strictFramework bool) automationFrontmatter {
	if len(records) == 0 {
		return automationFrontmatter{}
	}

	// Strict mode (ENH-082): explicit --framework filter rules out fallback.
	// Must come BEFORE the single-record short-circuit so that one record
	// with the wrong framework still yields empty.
	if strictFramework && defaultFramework != "" {
		for _, r := range records {
			if r.Framework == defaultFramework {
				return r
			}
		}
		return automationFrontmatter{}
	}

	if len(records) == 1 {
		return records[0]
	}

	// Try to match defaultFramework
	if defaultFramework != "" {
		for _, r := range records {
			if r.Framework == defaultFramework {
				return r
			}
		}
	}

	// Fallback: highest cycle count, with manual deprioritised on ties.
	best := records[0]
	for _, r := range records[1:] {
		if r.Cycle > best.Cycle {
			best = r
		} else if r.Cycle == best.Cycle && best.Framework == "manual" && r.Framework != "manual" {
			// Prefer non-manual over manual when cycles are tied
			best = r
		}
	}
	return best
}

// availableFrameworks returns a sorted, deduplicated list of framework names
// from the given automation records. Returns nil (not empty slice) when no
// records exist or none carry a framework name, so JSON omitempty correctly
// omits the field for TCs with no automation at all (BUG-043).
func availableFrameworks(records []automationFrontmatter) []string {
	if len(records) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(records))
	var fws []string
	for _, r := range records {
		if r.Framework != "" && !seen[r.Framework] {
			seen[r.Framework] = true
			fws = append(fws, r.Framework)
		}
	}
	sort.Strings(fws)
	if len(fws) == 0 {
		return nil
	}
	return fws
}

// scanTasks reads all task files from active status directories (pending, in-progress).
// It warns on stderr for each task file it cannot parse.
func scanTasks(projectRoot string) ([]taskFrontmatter, error) {
	return scanTasksMaybeQuiet(projectRoot, false)
}

// scanTasksQuiet is scanTasks without the per-file "warning: skipping ..." stderr line.
// BUG-251 CLAUDE-002: the subfolder look-below reuses it so a malformed task file is not
// warned about a second time -- the folder view's own-table read (status) or map's own
// read has already surfaced it, and gaps never scans tasks at all, so its subfolder
// summary must stay silent too (Decision 14: the look-below prints no warning a file the
// same command with -r would not).
func scanTasksQuiet(projectRoot string) ([]taskFrontmatter, error) {
	return scanTasksMaybeQuiet(projectRoot, true)
}

func scanTasksMaybeQuiet(projectRoot string, quiet bool) ([]taskFrontmatter, error) {
	tasksDir := layout.TasksDir(projectRoot)
	if _, err := os.Stat(tasksDir); os.IsNotExist(err) {
		return nil, nil
	}

	var results []taskFrontmatter

	// Scan all status subdirectories
	statusDirs := []string{"pending", "in-progress", "in-review", "complete", "error"}
	for _, status := range statusDirs {
		dir := filepath.Join(tasksDir, status)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}

			path := filepath.Join(dir, entry.Name())
			task, err := parseTaskFile(path)
			if err != nil {
				if !quiet {
					fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", path, err)
				}
				continue
			}
			// Use the directory name as the canonical status
			task.Status = status
			results = append(results, *task)
		}
	}

	return results, nil
}

// parseTaskFile reads and parses frontmatter from a task file.
func parseTaskFile(path string) (*taskFrontmatter, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var task taskFrontmatter
	_, err = frontmatter.Parse(f, &task)
	if err != nil {
		return nil, fmt.Errorf("parsing frontmatter: %w", err)
	}
	return &task, nil
}

// deriveManualCoverage classifies the manual-coverage sub-state from ALL
// automation records for a test case (not just the selected one).
// Returns "" if no manual record exists, "prepared" if a manual record
// exists with an empty Result (prime ran, execute hasn't), or "recorded"
// if a manual record exists with a non-empty Result (post-execute coverage).
//
// ENH-134: this is additive -- it does not alter the NoAutomation classification
// (hasNonManualRecord semantics unchanged). A TC in NoAutomation can carry
// ManualCoverage = "prepared" or "recorded" to disambiguate from no-coverage.
func deriveManualCoverage(records []automationFrontmatter) string {
	for _, r := range records {
		if r.Framework == "manual" {
			if r.Result == "" {
				return "prepared"
			}
			return "recorded"
		}
	}
	return ""
}

// manualDriftDiagnostics holds the drift fields extracted from a manual result file.
type manualDriftDiagnostics struct {
	DriftDetected         bool
	DriftDetectedAt       string
	TestCaseHashAtExecute string
}

// manualResultDriftFields mirrors the three drift diagnostic fields in the
// manual result YAML. The field names use the exact casing written by the
// manual-execute adapter script (kebab-case for the first two, snake_case for
// the third -- matching driftFieldRe in internal/cli/prime.go:342).
type manualResultDriftFields struct {
	DriftDetected         bool   `yaml:"drift-detected"`
	DriftDetectedAt       string `yaml:"drift-detected-at"`
	TestCaseHashAtExecute string `yaml:"test_case_hash_at_execute"`
}

// readManualDriftDiagnostics opens the manual result file for the given
// automation record and extracts the drift diagnostic fields.
//
// Returns the zero value when:
//   - ar.Framework is not "manual"
//   - ar.Artefact is empty
//   - the file does not exist or cannot be read
//   - the file does not contain drift-detected: true
//
// BUG-079: this is the hook between the adapter-written diagnostics and the
// reader pipeline. It is called after each selectAutomationRecord() call,
// gated on the selected record's framework.
func readManualDriftDiagnostics(projectRoot string, ar automationFrontmatter) manualDriftDiagnostics {
	if ar.Framework != "manual" || ar.Artefact == "" {
		return manualDriftDiagnostics{}
	}

	absPath := filepath.Join(projectRoot, filepath.FromSlash(ar.Artefact))
	data, err := os.ReadFile(absPath)
	if err != nil {
		return manualDriftDiagnostics{}
	}

	var fields manualResultDriftFields
	if err := yamldecode.Unmarshal(data, &fields); err != nil {
		return manualDriftDiagnostics{}
	}

	if !fields.DriftDetected {
		return manualDriftDiagnostics{}
	}

	return manualDriftDiagnostics{
		DriftDetected:         true,
		DriftDetectedAt:       fields.DriftDetectedAt,
		TestCaseHashAtExecute: fields.TestCaseHashAtExecute,
	}
}

// deriveCreateStatus determines the CREATE stage status from a test case.
// If the test case file exists, creation is complete.
func deriveCreateStatus(tc testCaseFrontmatter) string {
	// The existence of a test case file means it was created
	return "complete"
}

// deriveAutomateStatus determines the AUTOMATE stage status from an automation record.
// Manual framework records return "manual" regardless of their status value,
// so the AUTOMATE column honestly shows "manual" instead of a checkmark.
//
// CON-023 / ENH-145: wiring records carry no lifecycle. scanAutomationRecords
// synthesises Status = "developed" on every wiring-backed row to keep the
// legacy carrier alive for downstream consumers. Under the new contract
// "developed" and "accepted" both mean "wiring exists for this TC x framework"
// -- i.e. complete -- so the two values collapse here.
func deriveAutomateStatus(ar automationFrontmatter) string {
	if ar.Framework == "manual" {
		return "manual"
	}
	switch ar.Status {
	case "accepted", "developed":
		return "complete"
	case "in-progress", "pending":
		return ar.Status
	default:
		if ar.Status != "" {
			return ar.Status
		}
		return "none"
	}
}

// deriveExecuteResult determines the last execution result from an automation record.
func deriveExecuteResult(ar automationFrontmatter) (result, date string) {
	if ar.Result == "" {
		return "none", ""
	}
	return ar.Result, "" // date would come from the result file if available
}

// isReservedMode3ExecuteAdapter reports whether name is one of the four reserved
// Mode 3 execute adapters, which always produce manual evidence (BUG-210).
//
// The authoritative list is adapter.IsMode3ExecuteAdapterName in
// internal/adapter/mode3.go. internal/adapter imports internal/reader
// (builtin.go), so reader cannot import adapter without a cycle; this is a
// deliberate local copy. A source-shape parity test
// (bug210_mode3_parity_source_shape_test.go) asserts these four names match the
// adapter package's list, so the two cannot drift apart silently.
func isReservedMode3ExecuteAdapter(name string) bool {
	return name == "manual-execute" ||
		name == "agent-execute" ||
		name == "manual-execute-script" ||
		name == "agent-execute-script"
}

// applyTaskStatus checks active tasks and updates pipeline entry statuses.
// For execute tasks, it compares timestamps of error vs completed tasks
// so the most recent execution state wins (BUG-018).
//
// BUG-210: a terminal error task produced by a reserved Mode 3 (manual) execute
// adapter is manual evidence. It must not mark a SELECTED non-manual framework
// view errored. So such an error task is ignored for the error-override decision
// when the view is a non-manual framework. It is still honoured for the manual
// view (SelectedFramework == "manual") and for a truly unwired/manual-only test
// case, preserving the existing manual-error precedence. A real automated
// adapter's error task is unaffected.
//
// REV-273: SelectedFramework alone cannot tell the two views apart. It is empty
// both for a strict `--framework manual` view of a wired test case with no
// parseable manual record (where the manual error MUST stay visible) and for a
// strict non-manual request the test case has no wiring for, e.g. `--framework fy`
// (where the manual error must be hidden). So the decision uses the EXPLICITLY
// requested framework (entry.RequestedFramework, set only under strictFramework):
//   - `--framework manual` is always a manual view, even with no selected row.
//   - an unmatched non-manual request on a wired test case is a non-manual view.
//   - a default selected non-manual view (SelectedFramework set) stays non-manual.
//   - a truly unwired/manual-only test case keeps today's visibility.
func applyTaskStatus(entry *PipelineEntry, tasks []taskFrontmatter) {
	// A manual view shows the reserved-adapter error; a non-manual view hides it.
	manualView := entry.RequestedFramework == "manual" || entry.SelectedFramework == "manual"
	nonManualView := !manualView &&
		(entry.SelectedFramework != "" || entry.Wired)

	// Committed-result carriers, snapshotted BEFORE any task is applied.
	crExecuteStatus := entry.ExecuteStatus
	crLastResult := entry.LastResult
	crAutomateStatus := entry.AutomateStatus

	// Active create/automate tasks apply to every view (they are not framework-filtered here).
	for _, task := range tasks {
		if task.Target != entry.TestCaseID {
			continue
		}
		if task.Status != "pending" && task.Status != "in-progress" {
			continue
		}
		switch task.Type {
		case "create":
			if entry.CreateStatus == "none" || task.Status == "in-progress" {
				entry.CreateStatus = task.Status
			}
		case "automate":
			if entry.AutomateStatus == "none" || task.Status == "in-progress" {
				entry.AutomateStatus = task.Status
			}
		}
	}

	// ENH-275 (PEER-001): the UNFILTERED execute status -- every execute task applied --
	// feeds the gtms map --json short fields, which stay as-today under every filter
	// (Decision 11). Execute tasks never change last_result; AutomateStatus above is already
	// unfiltered (automate tasks are not framework-filtered).
	entry.MapLastResult = crLastResult
	entry.MapExecuteStatus, _, _ = computeExecuteTaskStatus(entry, tasks, nonManualView,
		func(string) bool { return true })
	entry.MapAutomateStatus = entry.AutomateStatus

	// ENH-275 (PEER round 3): the folder summary's in_flight counts the pending/in-progress
	// execute tasks the --framework filter SELECTS, not the row's ExecuteStatus mark. A pending
	// task on a test case that already has a result leaves ExecuteStatus at that result, so the
	// task presence is recorded here independently (inFlightTaskCounts applies the filter).
	for _, task := range tasks {
		if task.Target != entry.TestCaseID || task.Type != "execute" {
			continue
		}
		if (task.Status == "pending" || task.Status == "in-progress") &&
			inFlightTaskCounts(entry.RequestedFramework, task.Adapter) {
			entry.HasInFlightTask = true
			break
		}
	}

	// BUG-236 Decision 13: mark a pending/in-progress prime-path (Mode-3) execute task
	// uniformly -- independent of the --framework filter -- so the status Next hint can leave
	// such a row out of its working. Under --framework agent the lifecycle below is reverted
	// and inFlightTaskCounts("agent", _) is false, so HasInFlightTask does not capture it.
	for _, task := range tasks {
		if task.Target != entry.TestCaseID || task.Type != "execute" {
			continue
		}
		if (task.Status == "pending" || task.Status == "in-progress") &&
			isReservedMode3ExecuteAdapter(task.Adapter) {
			entry.HasActivePrimePathExecute = true
			break
		}
	}

	// ENH-275 (CODEX-001): the FILTERED execute status -- for the status/detail screen and the
	// folder-summary counts -- applies only the execute tasks the --framework filter shows,
	// BEFORE precedence. Under a run-kind filter only Mode-3 (prime-path) execute tasks count;
	// under a script framework's filter only that framework's own (non-Mode-3) tasks count. So
	// a script task never overrides a selected prime-path result under agent/manual (and never
	// counts in in_flight there), and a prime-path task never counts under a script filter; a
	// completed script task cannot suppress a prime-path error under a run-kind filter either.
	var activeExecAdapter, errorTaskAdapter string
	entry.ExecuteStatus, activeExecAdapter, errorTaskAdapter = computeExecuteTaskStatus(entry, tasks, nonManualView,
		func(adapter string) bool { return executeTaskInFilteredView(entry.RequestedFramework, adapter) })

	// ENH-275 (CLAUDE-002/CODEX-002, BUG-210): classify a result-less prime-path execute
	// LIFECYCLE from the task itself, independently of any prior committed result. It is of
	// unknown kind (Decision 8 "Nothing executed yet" / "A run that ended in an error"), so
	// --framework manual shows it and --framework agent or a script framework's filter hide
	// it and reveal the committed result beneath (if any). It is a result-less lifecycle when:
	//   - an active (pending/in-progress) Mode-3 execute task drove ExecuteStatus (a rerun
	//     over any prior result), or
	//   - a Mode-3 execute task's error drove ExecuteStatus AND no committed result sits
	//     beneath it (crLastResult == "none"); an error that overlays a committed result keeps
	//     that result's kind, and a committed result:error stays reconcile's business.
	// Every other case keeps reconcileRunKindFilter's committed-result decision -- including a
	// manual run that ended in an error WITH a filled result file, whose unfiltered
	// ExecuteStatus stays "error" so gtms map --json reports it (PEER-001).
	var lifecycleAdapter string
	switch entry.ExecuteStatus {
	case "in-progress", "pending":
		lifecycleAdapter = activeExecAdapter
	case "error":
		if crLastResult == "none" {
			lifecycleAdapter = errorTaskAdapter
		}
	}
	if entry.RequestedFramework != "" && isReservedMode3ExecuteAdapter(lifecycleAdapter) {
		if entry.RequestedFramework == "manual" {
			// The unknown-kind lifecycle is shown; a committed result (if any) is of another
			// kind and is not shown under manual, so its result carriers are cleared.
			entry.FilteredOut = false
			entry.SelectedFramework = "manual"
			entry.LastResult = "none"
			entry.LastResultDate = ""
			entry.Label = ""
			entry.RunKind = ""
		} else {
			// agent or a script framework: hide the unknown-kind lifecycle, revert to the
			// committed result beneath it, and keep reconcile's committed-result FilteredOut.
			entry.ExecuteStatus = crExecuteStatus
			entry.LastResult = crLastResult
			entry.AutomateStatus = crAutomateStatus
		}
	}
}

// executeTaskInFilteredView reports whether an execute task's state belongs in the FILTERED
// status/detail/summary view under the given --framework value. No filter shows every task;
// a run-kind filter (agent/manual) shows only prime-path (Mode-3) execute tasks; a script
// framework's filter shows only that framework's own (non-Mode-3) tasks. The gate is applied
// before task precedence so a hidden task cannot set the status, count in in_flight, or
// suppress another task's error (CODEX-001). The map --json short fields bypass it (they use
// the unfiltered pass).
func executeTaskInFilteredView(requested, adapter string) bool {
	switch requested {
	case "":
		return true
	case "manual", "agent":
		return isReservedMode3ExecuteAdapter(adapter)
	default:
		return !isReservedMode3ExecuteAdapter(adapter)
	}
}

// computeExecuteTaskStatus runs the execute-task precedence for one test case. It starts from
// entry.ExecuteStatus -- the committed-result status, which is still the pre-task value at both
// call sites (the active create/automate loop above touches only create/automate, and the
// unfiltered pass does not write ExecuteStatus) -- then applies an active (pending/in-progress)
// task (in-progress always wins; a pending task only when nothing is set) and the
// newest-error-vs-complete override with the BUG-044 recordSupersedes guard (reading
// entry.LastResult / entry.LastRunAt, both still the committed values here) and the BUG-210
// reserved-error suppression. Only execute tasks the `show` predicate admits take part, so the
// same precedence serves both the unfiltered pass (show-all) and the filtered pass
// (framework-gated). It returns the computed status plus the adapter of the active task that
// set it and of the surviving newest error task, which classify a result-less prime-path
// lifecycle in the caller.
//
// It takes no string parameter and resolves no identity: the start, the outcome and the times
// all come from the *PipelineEntry it is handed (ADR-024 effect-guard: a plain string parameter
// that flowed to the return read, under the taint fixpoint, as a cases-path resolver).
func computeExecuteTaskStatus(entry *PipelineEntry, tasks []taskFrontmatter, nonManualView bool, show func(adapter string) bool) (exec, activeAdapter, errorAdapter string) {
	exec = entry.ExecuteStatus
	var newestErrorCreated, newestCompleteCreated string
	for _, task := range tasks {
		if task.Target != entry.TestCaseID || task.Type != "execute" || !show(task.Adapter) {
			continue
		}
		switch task.Status {
		case "pending", "in-progress":
			if exec == "none" || task.Status == "in-progress" {
				exec = task.Status
				activeAdapter = task.Adapter
			}
		case "error":
			if task.Created > newestErrorCreated &&
				!(nonManualView && isReservedMode3ExecuteAdapter(task.Adapter)) {
				newestErrorCreated = task.Created
				errorAdapter = task.Adapter
			}
		case "complete":
			if task.Created > newestCompleteCreated {
				newestCompleteCreated = task.Created
			}
		}
	}
	if newestErrorCreated != "" && newestErrorCreated > newestCompleteCreated {
		recordSupersedes := entry.LastRunAt != "" &&
			entry.LastRunAt >= newestErrorCreated &&
			(entry.LastResult == "pass" || entry.LastResult == "skipped")
		if !recordSupersedes {
			exec = "error"
		}
	}
	return exec, activeAdapter, errorAdapter
}

// inFlightTaskCounts reports whether a pending/in-progress execute task counts toward the
// folder summary's in_flight under the --framework filter (ENH-275 Decision 11 / PEER round 3):
// the count follows the tasks the filter SELECTS, not the row's ExecuteStatus mark (a pending
// task over an earlier result leaves ExecuteStatus at the result, yet is still a queued run).
// No filter counts any execute task; a script framework's filter counts that framework's own
// (non-Mode-3) tasks; --framework manual counts prime-path (Mode-3) tasks -- of unknown kind
// while unfinished (Decision 8); --framework agent counts none (an unfinished prime-path run is
// unknown, not agent, and a script task is not a prime-path run).
func inFlightTaskCounts(requested, adapter string) bool {
	switch requested {
	case "":
		return true
	case "manual":
		return isReservedMode3ExecuteAdapter(adapter)
	case "agent":
		return false
	default:
		return !isReservedMode3ExecuteAdapter(adapter)
	}
}

// isStaleTestCaseHash checks if the test case spec has been modified since the
// automation record was written. Returns false if no hash stored (legacy records)
// or if the spec cannot be resolved/hashed (graceful degradation).
//
// ENH-117: mirrors isStaleArtefact but compares the spec hash, not the artefact hash.

// isStaleTestCaseHashForSpec compares ar.TestCaseHash against the current content of
// the proven spec at specAbs (absolute). It performs no identity resolution. Empty
// stored hash or an unreadable spec is not stale (graceful degradation, unchanged).
func isStaleTestCaseHashForSpec(specAbs string, ar automationFrontmatter) bool {
	if ar.TestCaseHash == "" {
		return false
	}
	if specAbs == "" {
		return false
	}
	currentHash, err := pipeline.HashFile(specAbs)
	if err != nil {
		return false
	}
	return currentHash != ar.TestCaseHash
}

// isCanonicalTestCaseHash reports whether s is a GTMS test-case hash as GTMS writes
// one: exactly 16 lowercase hexadecimal characters (ENH-252 Decision 6). A hand-edited
// test_case_hash of any other shape (empty, 15 or 17 characters, upper-case, or other
// text) is never marked, because gtms prime --update-hash rewrites that line only when
// it already holds such a hash -- so a mark on any other value could never be cleared.
func isCanonicalTestCaseHash(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// specChangedSinceRecorded reports whether a recorded prime-path result's stored
// test_case_hash is a canonical GTMS hash that no longer matches the current content of
// the proven spec at specAbs (ENH-252 Decision 3/6). It is the later-edit drift test: a
// recorded result whose spec was edited AFTER the result was recorded. It writes nothing
// and mirrors isStaleTestCaseHashForSpec's graceful degradation -- a non-canonical stored
// hash, an empty spec path, or an unreadable spec is not a change. The caller gates this
// on the ENH-253 `recorded` state and on the absence of execute-time drift (Decision 4).
func specChangedSinceRecorded(specAbs, storedHash string) bool {
	if !isCanonicalTestCaseHash(storedHash) {
		return false
	}
	if specAbs == "" {
		return false
	}
	currentHash, err := pipeline.HashFile(specAbs)
	if err != nil {
		return false
	}
	return currentHash != storedHash
}

// isStaleArtefact checks if the wiring-bound artefact has been modified
// since wiring was written. CON-023 / ENH-145: read artefact directly
// from ar.Artefact (the wiring path) -- the legacy ResolveArtefact glob
// fallback is retired.
func isStaleArtefact(projectRoot string, ar automationFrontmatter) bool {
	if ar.ArtefactHash == "" || ar.Artefact == "" {
		return false
	}
	// ENH-151: pending artefact-hash is never stale -- pre-bootstrap drift
	// is not meaningful. The sentinel means "awaiting first execute."
	if wiring.IsPendingArtefactHash(ar.ArtefactHash) {
		return false
	}
	currentHash, err := pipeline.HashFile(pipeline.AbsArtefactPath(projectRoot, ar.Artefact))
	if err != nil {
		return false
	}
	return currentHash != ar.ArtefactHash
}

// resolveArtefactPath returns the wiring-bound artefact path verbatim.
// CON-023 / ENH-145 retires the legacy glob fallback -- wiring's
// artefact field is authoritative.
func resolveArtefactPath(ar automationFrontmatter) string {
	return ar.Artefact
}

// automationRecordMtime returns the date-only (YYYY-MM-DD) local mtime
// of the wiring record file backing (tcID, framework). CON-023 / ENH-145:
// the file is gtms/automation/wiring/{tc}--{framework}.wiring.yaml.
func automationRecordMtime(projectRoot, tcID, framework string) string {
	if framework == "" || tcID == "" {
		return ""
	}
	path := filepath.Join(layout.WiringDir(projectRoot),
		fmt.Sprintf("%s--%s.wiring.yaml", tcID, framework))
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fi.ModTime().UTC().Format("2006-01-02")
}
