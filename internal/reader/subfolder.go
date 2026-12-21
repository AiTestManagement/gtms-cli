package reader

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
)

// SubfolderView is the BUG-251 look below a folder: the per-direct-subfolder rollup
// that gtms status prints as a FOLDER table, the names and count that gtms gaps and
// gtms map print as one line, whether a file below the folder could not be counted,
// and the identity diagnostics for the whole subtree (recursive scope).
//
// It is built BESIDE the folder's own-test-case view, never by widening it: the
// reader's shallow PipelineStatus / Gaps / Map still return only the folder's own
// test cases (BUG-251 Decision 2, TestPipelineStatus_ShallowAtLogin et al.).
//
// AC18: this look below reads wiring and the .gtms/results overlay (the same sources
// the project summary uses) and NEVER opens a gtms/execution record -- it builds no
// primeRecordIndex -- so the folder view still lists gtms/execution at most once per
// command (the per-test-case view's single build) and opens no out-of-folder record.
type SubfolderView struct {
	// Entries is one FolderSummaryEntry per direct subfolder that counts (has at
	// least one test case in it or below it), alphabetical, with the same counts the
	// project summary gives a top-level folder under the same flags.
	Entries []FolderSummaryEntry
	// Names mirrors Entries[].Folder (alphabetical).
	Names []string
	// TotalBelow is the number of test cases below the folder, counted through every
	// level (the sum of Entries[].Created). It is what gtms gaps / gtms map count.
	TotalBelow int
	// BelowDamaged is true when a spec file strictly below the folder could not be
	// counted (an ambiguous or unprovable identity in a subfolder). Decision 14: the
	// screen view then warns, exits 1, and never calls the folder empty.
	BelowDamaged bool
	// Diags are the recursive (whole-subtree) identity diagnostics. The screen folder
	// view surfaces these once so its warnings match those of the same command with -r
	// (Decision 14). --json never consults them (it keeps the shallow diagnostics).
	Diags IdentityDiagnostics
}

// HasSubfolders reports whether at least one direct subfolder counts.
func (sv SubfolderView) HasSubfolders() bool { return len(sv.Entries) > 0 }

// subfolderBase returns the absolute logical path of the target folder and the
// per-test-case grouping function that names a test case's direct subfolder under it
// ("" for the folder's own test cases). The base is taken from the snapshot's
// filesystem-resolved scope spelling (CODEX-001), not the raw scope.RelPath, so an
// in-tree alias or a case-varied folder name resolves to the directory the walk
// recorded -- the same namespace the owner paths (tc.SourceFile) use -- and its
// subfolders are not dropped. Both base and tc.SourceFile are logical paths rooted at
// projectRoot, consistent with deriveFolderName.
func subfolderBase(projectRoot string, snap *testcase.Snapshot, scope *ScopeInfo) (string, func(testCaseFrontmatter) string) {
	scopeRel := strings.TrimSuffix(filepath.ToSlash(scope.RelPath), "/")
	resolvedRel := snap.ScopeSpelling(scopeRel)
	baseAbs := filepath.Join(projectRoot, filepath.FromSlash(resolvedRel))
	return baseAbs, func(tc testCaseFrontmatter) string { return deriveSubfolderName(baseAbs, tc.SourceFile) }
}

// recursiveScope copies a folder scope with Recursive forced on, so the look below
// enumerates the whole subtree (the folder's own test cases plus every level below).
func recursiveScope(scope *ScopeInfo) *ScopeInfo {
	return &ScopeInfo{ScanDir: scope.ScanDir, RelPath: scope.RelPath, Recursive: true}
}

// FolderSubfolders builds the plain (not --run) subfolder summary of a folder scope.
// defaultFramework and withTriage behave exactly as the project summary's, so each
// subfolder row counts as the project summary counts a top-level folder with the same
// flags (Decision 8). A nil scope (no folder target) yields an empty view.
func FolderSubfolders(projectRoot string, scope *ScopeInfo, defaultFramework string, withTriage bool) (SubfolderView, error) {
	var sv SubfolderView
	if scope == nil {
		return sv, nil
	}
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return sv, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, recursiveScope(scope))
	if err != nil {
		return sv, err
	}
	sv.Diags = diags

	baseAbs, folderOf := subfolderBase(projectRoot, snap, scope)

	// ENH-275: with no --framework filter the subfolder table keeps the carrier path, which
	// reads no gtms/execution record (BUG-253 AC18). Under any explicit filter (run-kind or a
	// script name) it counts what the rows show through the per-test-case entries, so a script
	// filter excludes prime-path in-flight tasks and manual coverage too (CLAUDE-001); the
	// index lists gtms/execution at most once per operation (AC18).
	if defaultFramework == "" {
		autoRecords, refusals, err := scanAutomationRecords(projectRoot)
		if err != nil {
			return sv, err
		}
		sv.Diags.addResultsRefusals(refusals)
		// CLAUDE-002: quiet task scan -- the status folder view's own-table read already
		// warned about any malformed task file (Decision 14, no second warning).
		tasks, err := scanTasksQuiet(projectRoot)
		if err != nil {
			return sv, fmt.Errorf("scanning tasks: %w", err)
		}
		inFlightTCs := make(map[string]bool)
		for _, t := range tasks {
			if t.Type == "execute" && (t.Status == "in-progress" || t.Status == "pending") {
				inFlightTCs[t.Target] = true
			}
		}
		// CODEX-002 / CLAUDE-002 (REV-397): the subfolder table works out the recording
		// state only for the test cases it actually counts -- those in a counting subfolder
		// (folderOf != ""), not the folder's own rows (which the rows view already read) and
		// not any unrelated folder. So this view opens only subfolder records, lists
		// gtms/execution at most once, and not at all when no such test case has a
		// prime-path result file.
		subScope := make(map[string]bool)
		for _, tc := range testCases {
			if folderOf(tc) != "" {
				subScope[tc.ID] = true
			}
		}
		entries := folderSummaryFromCarrierGrouped(projectRoot, testCases, defaultFramework, autoRecords, inFlightTCs, manualStateByTC(projectRoot, subScope), folderOf)
		if withTriage {
			counts, cErr := folderTriagedCountsGrouped(projectRoot, testCases, defaultFramework, folderOf, subtreeIDs(testCases))
			if cErr != nil {
				return sv, cErr
			}
			for i := range entries {
				c := counts[entries[i].Folder]
				entries[i].Triaged = &c
			}
		}
		sv.Entries = entries
		sv.fill(baseAbs, projectRoot)
		return sv, nil
	}

	// Run-kind filter: count what the rows show (Decision 14), through the per-test-case
	// filtered entries and one shared gtms/execution index.
	entriesByID, manuals, refusals, err := buildSummaryEntries(projectRoot, testCases, defaultFramework, true)
	if err != nil {
		return sv, err
	}
	sv.Diags.addResultsRefusals(refusals)

	var tri *folderTriageInputs
	if withTriage {
		byTC, aerr := activeTriageByTC(projectRoot, subtreeIDs(testCases))
		if aerr != nil {
			return sv, aerr
		}
		wiringByTC, werr := wiringScan(projectRoot)
		if werr != nil {
			return sv, fmt.Errorf("scanning wiring records: %w", werr)
		}
		overlay, _ := scanTerminalResults(projectRoot, wiringByTC)
		tri = &folderTriageInputs{byTC: byTC, overlay: overlay, strictRun: false}
	}
	sv.Entries = folderCountsFromEntries(testCases, entriesByID, manuals, defaultFramework, folderOf, tri)
	sv.fill(baseAbs, projectRoot)
	return sv, nil
}

// FolderSubfoldersForRun is FolderSubfolders for a by-run view (--run). Every count
// that depends on a result comes from the run's committed execution records (rr),
// exactly as PipelineFolderSummaryForRun does for the project summary, and rr is
// reused -- no second read of the execution records (Decision 16).
func FolderSubfoldersForRun(projectRoot string, scope *ScopeInfo, defaultFramework string, withTriage bool, rr *RunRead) (SubfolderView, error) {
	var sv SubfolderView
	if scope == nil {
		return sv, nil
	}
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return sv, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, recursiveScope(scope))
	if err != nil {
		return sv, err
	}
	sv.Diags = diags

	baseAbs, folderOf := subfolderBase(projectRoot, snap, scope)

	recs, err := wiringScan(projectRoot)
	if err != nil {
		return sv, fmt.Errorf("scanning wiring records: %w", err)
	}

	// ENH-275: with no --framework filter the --run subfolder table keeps the carrier path;
	// under any explicit filter it aggregates from the per-test-case run entries so the table
	// counts what the --run rows show, a script filter excluding prime-path coverage too
	// (CLAUDE-001, Decision 14). Either way rr is reused (no second execution read).
	if defaultFramework == "" {
		carrier := buildAutomationCarrier(recs, rr.overlay, manualRecordsForRun(projectRoot, rr.overlay))
		coverage := manualCoverageFromFile(projectRoot)
		entries := folderSummaryFromCarrierGrouped(projectRoot, testCases, defaultFramework, carrier, map[string]bool{}, coverage, folderOf)
		if withTriage {
			byTC, aerr := activeTriageByTC(projectRoot, subtreeIDs(testCases))
			if aerr != nil {
				return sv, aerr
			}
			counts := make(map[string]int)
			for _, tc := range testCases {
				folder := folderOf(tc)
				if folder == "" {
					continue
				}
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
		sv.Entries = entries
		sv.fill(baseAbs, projectRoot)
		return sv, nil
	}

	entriesByID, manuals, err := buildSummaryEntriesForRun(projectRoot, testCases, defaultFramework, rr)
	if err != nil {
		return sv, err
	}
	var tri *folderTriageInputs
	if withTriage {
		byTC, aerr := activeTriageByTC(projectRoot, subtreeIDs(testCases))
		if aerr != nil {
			return sv, aerr
		}
		tri = &folderTriageInputs{
			runGate: func(tcID string) bool {
				return runFolderTriaged(byTC[tcID], "manual", rr.overlay, tcID, recs[tcID])
			},
		}
	}
	sv.Entries = folderCountsFromEntries(testCases, entriesByID, manuals, defaultFramework, folderOf, tri)
	sv.fill(baseAbs, projectRoot)
	return sv, nil
}

// FolderSubfolderNames is the count-only look below a folder for gtms gaps and gtms map
// (Decisions 3, 4, 17). It resolves the subtree and groups by direct subfolder to get
// the names and the test-case count, but reads NO automation records, NO tasks and NO
// triage -- gaps and map need only how many test cases sit in which subfolders, and
// (CLAUDE-002) must not scan tasks, so a malformed task file is never warned about by
// their folder view (neither gaps -r nor map's own read would add a second warning).
// Created on each entry is the count of test cases in that subfolder; the other
// FolderSummaryEntry counts stay zero and are not read by gaps or map.
func FolderSubfolderNames(projectRoot string, scope *ScopeInfo) (SubfolderView, error) {
	var sv SubfolderView
	if scope == nil {
		return sv, nil
	}
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return sv, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, recursiveScope(scope))
	if err != nil {
		return sv, err
	}
	sv.Diags = diags
	baseAbs, folderOf := subfolderBase(projectRoot, snap, scope)
	// CLAUDE-003 (REV-397): this names-only look below a folder consumes only Created, so
	// it computes no recording state and reads no execution record (nil coverage override).
	sv.Entries = folderSummaryFromCarrierGrouped(projectRoot, testCases, "",
		map[string][]automationFrontmatter{}, map[string]bool{}, nil, folderOf)
	sv.fill(baseAbs, projectRoot)
	return sv, nil
}

// subtreeIDs lists the test-case IDs of the resolved subtree specs, used to bound a
// scoped triage read to the folder's own subtree (tc-9dcdb665).
func subtreeIDs(testCases []testCaseFrontmatter) []string {
	ids := make([]string, 0, len(testCases))
	for _, tc := range testCases {
		ids = append(ids, tc.ID)
	}
	return ids
}

// fill derives Names, TotalBelow and BelowDamaged from the entries and diagnostics.
func (sv *SubfolderView) fill(baseAbs, projectRoot string) {
	sv.Names = make([]string, 0, len(sv.Entries))
	total := 0
	for _, e := range sv.Entries {
		sv.Names = append(sv.Names, e.Folder)
		total += e.Created
	}
	sv.TotalBelow = total
	sv.BelowDamaged = diagsHaveBelow(sv.Diags, baseAbs, projectRoot)
}

// diagsHaveBelow reports whether any affected identity sits strictly below the folder
// (in a subfolder), as opposed to directly in the folder itself. A folder whose OWN
// files have an identity problem behaves as today (Decision 14); the new "a file below
// cannot be counted" handling fires only for a subfolder file.
func diagsHaveBelow(d IdentityDiagnostics, baseAbs, projectRoot string) bool {
	isBelow := func(logicalRel string) bool {
		abs := filepath.Join(projectRoot, filepath.FromSlash(logicalRel))
		return deriveSubfolderName(baseAbs, abs) != ""
	}
	for _, p := range d.pathIssues {
		if isBelow(p.path) {
			return true
		}
	}
	for _, a := range d.ambiguous {
		for _, o := range a.owners {
			if isBelow(o) {
				return true
			}
		}
	}
	return false
}

// FormatSubfolderCount renders the body of the gtms gaps / gtms map one-liner:
// "<N test case(s)> in <M subfolder(s)>: <name list>", with the caller supplying the
// surrounding sentence and the closing period. The name list names the first five
// subfolders alphabetically; beyond five it appends ", and K more" (Decision 3).
func FormatSubfolderCount(total int, names []string) string {
	tc := "test cases"
	if total == 1 {
		tc = "test case"
	}
	sub := "subfolders"
	if len(names) == 1 {
		sub = "subfolder"
	}
	return fmt.Sprintf("%d %s in %d %s: %s", total, tc, len(names), sub, subfolderNameList(names))
}

// subfolderNameList joins the names, naming the first five and counting the rest.
func subfolderNameList(names []string) string {
	if len(names) <= 5 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:5], ", ") + fmt.Sprintf(", and %d more", len(names)-5)
}
