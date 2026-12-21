package reader

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// ErrMapTargetNotFound is returned by MapTargetDiagnostics when the named target
// resolves to NotFound, so the CLI can render map's existing not-found wording.
var ErrMapTargetNotFound = errors.New("map target not found")

// Map returns a traceability report grouping test cases by their requirement field.
// When scope is nil, all test cases are included. When scope is non-nil, only test cases
// within the scope directory are included. Wiring records and tasks are always global.
// strictFramework (ENH-082) honours an explicit --framework flag in per-TC entries:
// when true and defaultFramework is non-empty, TCs without a matching wiring record
// render with no SelectedFramework and em-dashes for AUTOMATE/EXECUTE (no fallback).
// CON-023 / ENH-145 / ENH-146 -- Phase 3D:
// Automation identity comes from wiring (gtms/automation/wiring/);
// execution state comes from the latest terminal handoff in .gtms/results/;
// manual-only TCs surface via gtms/manual/records/. The map shares the
// Phase 3C wiring-aware reader path (buildPipelineEntry) with status, so
// the picker, terminal-overlay discipline, manual-ready signal, and
// per-framework entries are computed once. The map then applies a
// worst-of-frameworks override on the compact LastResult / ExecuteStatus
// carriers so a sibling-framework failure cannot hide behind a
// picker-selected pass on the human row.
func Map(projectRoot string, scope *ScopeInfo, defaultFramework string, strictFramework bool) (*MapReport, error) {
	report, diags, err := MapWithDiagnostics(projectRoot, scope, defaultFramework, strictFramework)
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return report, nil
}

// MapWithDiagnostics is the ENH-205 bulk map operation on the snapshot. It resolves
// identity from ONE snapshot per operation and returns the traceability report over
// the proven, unique, decodable owners plus the identity diagnostics for policy (e):
// a duplicated or unprovable test case is left out of every group, the unlinked
// section and the summary, named on stderr, and the command exits 1 (tc-197d8c3b).
func MapWithDiagnostics(projectRoot string, scope *ScopeInfo, defaultFramework string, strictFramework bool) (*MapReport, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, scope)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	report, refusals, err := mapFromSpecs(projectRoot, testCases, defaultFramework, strictFramework)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	diags.addResultsRefusals(refusals)
	return report, diags, nil
}

// mapFromSpecs builds the traceability report from already-resolved, proven specs.
func mapFromSpecs(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, strictFramework bool) (*MapReport, resultsRefusals, error) {
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	manuals := scanManualByTC(projectRoot)
	tasks, err := scanTasks(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, fmt.Errorf("scanning tasks: %w", err)
	}

	// ENH-170 (peer-review advisory): list gtms/execution once per command and reuse
	// it for every test case's prime-path match.
	primeIdx := newPrimeRecordIndex(projectRoot)

	// Group test cases by requirement.
	groups := make(map[string]*RequirementGroup)
	unlinked := []MapEntry{}

	for _, tc := range testCases {
		entry := buildMapEntry(projectRoot, tc, wiringByTC[tc.ID], overlay, manuals[tc.ID], tasks, defaultFramework, strictFramework, primeIdx)

		if tc.Requirement == "" {
			unlinked = append(unlinked, entry)
			continue
		}

		grp, ok := groups[tc.Requirement]
		if !ok {
			grp = &RequirementGroup{Requirement: tc.Requirement}
			groups[tc.Requirement] = grp
		}
		grp.TestCases = append(grp.TestCases, entry)
	}

	// Convert map to sorted slice.
	sortedGroups := make([]RequirementGroup, 0, len(groups))
	for _, grp := range groups {
		// Sort test cases within group by ID.
		sort.Slice(grp.TestCases, func(i, j int) bool {
			return grp.TestCases[i].TestCaseID < grp.TestCases[j].TestCaseID
		})
		sortedGroups = append(sortedGroups, *grp)
	}

	// Sort groups alphabetically by requirement.
	sort.Slice(sortedGroups, func(i, j int) bool {
		return sortedGroups[i].Requirement < sortedGroups[j].Requirement
	})

	// Sort unlinked by ID.
	sort.Slice(unlinked, func(i, j int) bool {
		return unlinked[i].TestCaseID < unlinked[j].TestCaseID
	})

	// Build summary.
	totalTC := 0
	automated := 0
	executed := 0
	for _, grp := range sortedGroups {
		totalTC += len(grp.TestCases)
		for _, e := range grp.TestCases {
			if e.AutomateStatus == "complete" || e.AutomateStatus == "developed" {
				automated++
			}
			if e.LastResult != "none" {
				executed++
			}
		}
	}
	for _, e := range unlinked {
		totalTC++
		if e.AutomateStatus == "complete" || e.AutomateStatus == "developed" {
			automated++
		}
		if e.LastResult != "none" {
			executed++
		}
	}

	summary := MapSummary{
		TotalRequirements: len(sortedGroups),
		TotalTestCases:    totalTC,
		Automated:         automated,
		Executed:          executed,
		UnlinkedCount:     len(unlinked),
	}

	return &MapReport{
		Groups:   sortedGroups,
		Unlinked: unlinked,
		Summary:  summary,
	}, refusals, nil
}

// MapTargetDiagnostics resolves the target of `map <tc-id>` and, when the target
// is proven, builds the whole-tree map plus the diagnostics scoped for the single-TC
// form (ADR-024 5b "Single-TC forms" -> map <tc-id>):
//
//   - targetErr != nil: the target itself is Ambiguous / Unprovable / NotFound / a
//     display-field decode failure. The CLI refuses with empty stdout and exit 1.
//     NotFound is signalled with ErrMapTargetNotFound so the CLI keeps map's wording.
//   - otherwise: report is the whole-tree proven map (the CLI filters it to the
//     target's printed group), and diags carries the Ambiguous IDs whose owners fall
//     in the printed group PLUS every tree-wide Unprovable / display-field failure.
//     An Ambiguous ID outside the printed group does not affect map <tc-id>.
func MapTargetDiagnostics(projectRoot, tcID, defaultFramework string, strictFramework bool) (report *MapReport, targetErr error, diags IdentityDiagnostics, err error) {
	snap, serr := testcase.NewSnapshot(projectRoot)
	if serr != nil {
		return nil, nil, IdentityDiagnostics{}, serr
	}
	return MapTargetDiagnosticsWithSnapshot(snap, projectRoot, tcID, defaultFramework, strictFramework)
}

// MapTargetDiagnosticsWithSnapshot is MapTargetDiagnostics against a snapshot the
// caller already built, so a qualified `map <folder>/<tc-id>` runs its scoped-owner
// check and this read against ONE snapshot (ADR-024 5b "Qualified targets resolve
// once").
func MapTargetDiagnosticsWithSnapshot(snap *testcase.Snapshot, projectRoot, tcID, defaultFramework string, strictFramework bool) (report *MapReport, targetErr error, diags IdentityDiagnostics, err error) {
	r := snap.Resolve(tcID)
	switch r.Outcome {
	case testcase.OutcomeAmbiguous, testcase.OutcomeUnprovable:
		return nil, testcase.OwnershipErrorFor(r), IdentityDiagnostics{}, nil
	case testcase.OutcomeNotFound:
		return nil, ErrMapTargetNotFound, IdentityDiagnostics{}, nil
	}
	// UniqueOwner: consume the normalized fields already carried by the snapshot.
	targetTC, badField := testCaseFromNormalized(r.OwnerMetadata, r.OwnerDecodeFailure)
	if badField != "" {
		return nil, errors.New(renderDisplayFieldError(r.OwnerLogicalRel, badField)), IdentityDiagnostics{}, nil
	}

	// The target is proven. Resolve the whole-tree proven specs for the tree-wide
	// diagnostics, but build map entries only for the target's printed group.
	testCases, treeDiags, rerr := resolveScopedSpecs(snap, projectRoot, nil)
	if rerr != nil {
		return nil, nil, IdentityDiagnostics{}, rerr
	}
	targetReq := targetTC.Requirement
	// BUG-253 CODEX-001: map <tc-id> prints only the target's requirement group (or,
	// for an unlinked target, the unlinked set). Build entries for that group alone, so
	// the lazy prime-path index never opens execution records of test cases in other
	// groups (AC2). The group is defined by the requirement field, exactly as
	// mapFromSpecs groups and the CLI narrows (writeMapSingleTC), so the printed output
	// is unchanged (AC5). Tree-wide identity diagnostics (treeDiags) stay whole-tree.
	groupSpecs := make([]testCaseFrontmatter, 0, len(testCases))
	for _, tc := range testCases {
		if tc.Requirement == targetReq {
			groupSpecs = append(groupSpecs, tc)
		}
	}
	var mapRefusals resultsRefusals
	report, mapRefusals, rerr = mapFromSpecs(projectRoot, groupSpecs, defaultFramework, strictFramework)
	if rerr != nil {
		return nil, nil, IdentityDiagnostics{}, rerr
	}
	scoped := IdentityDiagnostics{
		// Unprovable and display-field failures are checked tree-wide: their group
		// membership cannot be ruled out (ADR-024 5b; tc-a99b5902).
		pathIssues: treeDiags.pathIssues,
	}
	scoped.addResultsRefusals(mapRefusals)
	for _, a := range treeDiags.ambiguous {
		if ambiguousInPrintedGroup(a, targetReq) {
			scoped.ambiguous = append(scoped.ambiguous, a)
		}
	}
	return report, nil, scoped, nil
}

// ambiguousInPrintedGroup reports whether an Ambiguous ID belongs to the group
// map <tc-id> prints: the target's requirement group for a linked target, or the
// whole unlinked section for an unlinked one. An owner declaring the target's
// requirement (or, for an unlinked target, declaring no requirement) puts the
// ambiguous ID in the printed group.
//
// Membership is decided from each owner's `requirement` field ALONE (REV-184
// CODEX-001). A full-frontmatter decode would fail on an unrelated wrong-type
// field (priority, tags, ...) and silently drop an owner whose requirement
// plainly matches -- and ambiguous owners are never in the tree-wide display-field
// diagnostics, so the affected identity would vanish with exit 0. When an owner's
// requirement cannot be read at all, membership cannot be ruled out, so the ID is
// conservatively treated as in the group and surfaced.
func ambiguousInPrintedGroup(a ambiguousDiag, targetReq string) bool {
	if len(a.evidence) != len(a.owners) {
		return true
	}
	for _, owner := range a.evidence {
		if owner.DecodeFailure != nil && (owner.DecodeFailure.Key == "" || schemaFailureHasRetainedKey(owner.DecodeFailure, "requirement")) {
			return true
		}
		if owner.Metadata.Requirement == targetReq {
			return true
		}
	}
	return false
}

func schemaFailureHasRetainedKey(failure *testcase.SchemaFailure, key string) bool {
	if failure.Key == key {
		return true
	}
	for _, field := range failure.RetainedFields {
		if field.Key == key {
			return true
		}
	}
	return false
}

// buildMapEntry constructs a MapEntry from a test case, its wiring
// records, the global terminal-result overlay, the manual record (if
// any), and active tasks. Routes through buildPipelineEntry so the map
// shares the Phase 3C wiring-aware path with status, then applies the
// map-specific worst-of-frameworks override on the compact carriers
// BEFORE active-task overlays so task-derived execute state always has
// the final say.
//
// Phase 3D fix-pass (review Finding 1): worst-of runs on the PipelineEntry
// before applyTaskStatus. Reason: applyTaskStatus is the final, authoritative
// overlay for pending/in-progress/task-error state. If worst-of runs after
// it, a sibling-framework terminal fail can clobber a task-derived in-progress
// or task-error label and the user loses visibility of the active run.
// Running worst-of first lets applyTaskStatus take the bumped LastResult
// into account when deciding whether a stale execute-error task is
// superseded by a passing record (it correctly says "no" when the
// worst-of bump made LastResult=fail/error/skipped), so task-error and
// in-progress state still win.
//
// CON-023 / ENH-146: orphan terminal handoffs (no matching wiring) are
// ignored -- buildPipelineEntry only joins overlay entries on (TC,
// framework) keys taken from wiring. Non-terminal handoffs are
// pre-filtered in scanTerminalResults.
func buildMapEntry(
	projectRoot string,
	tc testCaseFrontmatter,
	wiringRecs []*wiring.WiringRecord,
	overlay map[string]overlayHit,
	manual *manualRecord,
	tasks []taskFrontmatter,
	defaultFramework string,
	strictFramework bool,
	primeIdx *primeRecordIndex,
) MapEntry {
	pe := buildPipelineEntry(projectRoot, tc, wiringRecs, overlay, manual, defaultFramework, strictFramework, false, primeIdx)

	// Worst-of-frameworks compact override: pin the Phase 3D rule that
	// "Human output may stay compact, but it must not report the TC as
	// unwired or passing solely because the selected framework passes
	// while a sibling wired framework has terminal fail/error/skip state."
	//
	// Scoping rules:
	//   - Non-strict mode: every wired framework contributes -- a sibling
	//     failure must not hide behind a picker-selected pass.
	//   - Strict mode with --framework X: the user has explicitly asked
	//     for X only, so sibling frameworks are out of scope. Restrict
	//     worst-of to the selected framework, which collapses to "use
	//     the picker's overlay" -- matches the existing strict-framework
	//     contract pinned by TestMap_StrictFrameworkOmitsNonMatching.
	//   - Strict-mode miss (no matching wiring): no relevant framework,
	//     so worst-of contributes nothing and the em-dash carries through.
	//   - Manual-only TCs are skipped -- they're not wiring units, and
	//     the manual record drives the compact LastResult upstream.
	//
	// Applied on PipelineEntry before applyTaskStatus (see function-level
	// comment for the ordering rationale).
	// BUG-235: the framework tag names the frameworks that produced the worst recorded
	// result the icon shows. Captured here (pre-task, from the same worst-of calculation
	// that drives the icon) and committed below only if the task state did not change the
	// icon away from that recorded result (Decision 4).
	var tagCandidate []string
	var tagRecordedExec, tagRecordedResult string
	if pe.Wired {
		// Worst-of considers only WIRED frameworks (real wiring units). The
		// synthesized result-file `manual` entry (Wired==false, BUG-127) must NOT
		// bleed into the compact default-view result -- per Option A it surfaces
		// only under explicit --framework manual (resolved in buildPipelineEntry).
		relevant := make([]FrameworkEntry, 0, len(pe.Frameworks))
		for _, fe := range pe.Frameworks {
			if fe.Wired {
				relevant = append(relevant, fe)
			}
		}
		// wiredCount is the number of linked (wired) frameworks BEFORE any strict
		// filter -- the "two or more frameworks" test for the tag (Decision 4).
		wiredCount := len(relevant)
		if strictFramework && defaultFramework != "" {
			relevant = frameworksWithName(relevant, defaultFramework)
		}
		worstResult, worstExec := worstFrameworkOutcome(relevant)
		if outcomePriority(worstResult) > outcomePriority(pe.LastResult) {
			pe.LastResult = worstResult
			pe.ExecuteStatus = worstExec
		}
		// Tag eligibility: two or more linked frameworks, no explicit --framework filter,
		// and a recorded result behind the icon (not "—"). The names come from the
		// worst-of calculation, never from SelectedFramework.
		if !strictFramework && wiredCount >= 2 && pe.LastResult != "none" {
			tagCandidate = frameworksProducingOutcome(relevant, pe.LastResult)
			tagRecordedExec = pe.ExecuteStatus
			tagRecordedResult = pe.LastResult
		}
	}

	applyTaskStatus(&pe, tasks)

	// BUG-235: keep the tag only if the task state did not change the displayed icon
	// away from the worst recorded result (Decision 4). The map icon renders from
	// MapExecuteStatus / MapLastResult (the unfiltered, task-applied short fields set by
	// applyTaskStatus), so the comparison is against those, not the filtered carriers.
	// A pending task silenced by a terminal result leaves MapExecuteStatus unchanged and
	// keeps the tag; an in-progress or overriding-error task changes it and drops the tag.
	// A recorded error (an ordinary run whose adapter reported error) is not a task change,
	// so it keeps its tag even when a task file sits in gtms/tasks/error.
	var frameworkTag []string
	if len(tagCandidate) > 0 &&
		pe.MapExecuteStatus == tagRecordedExec && pe.MapLastResult == tagRecordedResult {
		frameworkTag = tagCandidate
	}

	// ENH-240 / AC10b: the run label is a STATUS-only read view. `gtms map` (JSON and
	// screen) must be byte-identical with or without run names on the results, so the
	// framework entries the map carries have their Run stripped. MapEntry reuses
	// FrameworkEntry (the status struct), and FrameworkEntry.Run is json:"run,omitempty";
	// without this, map JSON would leak `run` where Owner Decision 7 says it never
	// appears. (`gtms gaps` carries no FrameworkEntry, so it never leaked.)
	mapFrameworks := make([]FrameworkEntry, len(pe.Frameworks))
	copy(mapFrameworks, pe.Frameworks)
	for i := range mapFrameworks {
		mapFrameworks[i].Run = ""
	}

	entry := MapEntry{
		TestCaseID:            pe.TestCaseID,
		Slug:                  pe.Slug,
		Title:                 pe.Title,
		CreateStatus: pe.CreateStatus,
		// ENH-275 (CODEX-002/PEER-001): the map SHORT fields are the UNFILTERED task-applied
		// values, so gtms map --json and the map summary keep each test case's last_result /
		// execute_status / automate_status as today under every filter (Decision 11). The map
		// SCREEN dashes a filtered-out row through FilteredOut, so it does not read these as a
		// result.
		AutomateStatus:        pe.MapAutomateStatus,
		ExecuteStatus:         pe.MapExecuteStatus,
		LastResult:            pe.MapLastResult,
		Stale:                 pe.Stale,
		ManualCoverage:        pe.ManualCoverage,
		ManualStateMark:       pe.ManualStateMark, // ENH-253: map row not-recorded marker
		AvailableFrameworks:   pe.AvailableFrameworks,
		DriftDetected:         pe.DriftDetected,
		DriftDetectedAt:       pe.DriftDetectedAt,
		TestCaseHashAtExecute: pe.TestCaseHashAtExecute,
		Wired:                 pe.Wired,
		ManualReady:           pe.ManualReady,
		SelectedFramework:     pe.SelectedFramework,
		Frameworks:            mapFrameworks,
		// ENH-170: the row's kind, so the AUTOMATE stage reads "agent" for an agent's
		// result. automate_status stays "manual" in --json (AC13); run_kind rides the
		// framework entries inside Frameworks[].
		RunKind: pe.RunKind,
		// ENH-275: the --framework filter does not select this row -> the map SCREEN shows a
		// dash. last_result / execute_status / automate_status above stay UNFILTERED so map
		// --json keeps them (Decision 11).
		FilteredOut: pe.FilteredOut,
		// BUG-245: the missing-file mark carriers, so the map EXECUTE cell carries the same
		// "[missing file]" mark as the status LAST RESULT cell (json:"-", so map --json is
		// unchanged).
		MissingFiles:     pe.MissingFiles,
		NameMissingFiles: pe.NameMissingFiles,
		// BUG-235: the frameworks that produced the icon's worst recorded result, in name
		// order. Empty unless the row is linked to 2+ frameworks, no --framework filter is
		// in force, and the task state did not change the icon (computed above).
		FrameworkTag: frameworkTag,
	}

	// Default to "none" for the CLI label vocabulary when nothing was
	// populated by the wiring/overlay path (matches the pre-cutover
	// renderer behaviour for unwired TCs).
	if entry.AutomateStatus == "" {
		entry.AutomateStatus = "none"
	}
	if entry.ExecuteStatus == "" {
		entry.ExecuteStatus = "none"
	}
	if entry.LastResult == "" {
		entry.LastResult = "none"
	}

	// ArtefactPath: when a framework is selected, surface its wiring
	// artefact verbatim on the top-level carrier so the existing slug
	// view / detail view CLI consumers keep working. The same value is
	// also present inside Frameworks[<selected>].Artefact.
	if pe.SelectedFramework != "" {
		for _, fe := range pe.Frameworks {
			if fe.Framework == pe.SelectedFramework {
				entry.ArtefactPath = fe.Artefact
				break
			}
		}
	}

	return entry
}

// deriveSlug extracts the slug portion from a test case filename.
// e.g. "tc-a1b2c3d-tier1-sync-happy-path.md" -> "tier1-sync-happy-path"
func deriveSlug(tc testCaseFrontmatter) string {
	if tc.SourceFile == "" {
		return ""
	}
	base := filepath.Base(tc.SourceFile)
	noExt := strings.TrimSuffix(base, ".md")
	if len(noExt) > len(tc.ID)+1 {
		return noExt[len(tc.ID)+1:]
	}
	return ""
}

// outcomePriority orders compact LastResult values from "lowest signal"
// to "highest signal" for the worst-of override. Higher wins.
//
//	none < pass < skipped < error < fail
//
// fail beats error so a confirmed test outcome failure dominates an
// adapter failure on the compact display. error beats skipped so an
// adapter failure is more visible than a deliberate skip. skipped
// beats pass so any non-pass outcome surfaces over a sibling pass.
func outcomePriority(result string) int {
	switch result {
	case "fail":
		return 4
	case "error":
		return 3
	case "skipped":
		return 2
	case "pass":
		return 1
	default:
		return 0
	}
}

// frameworkOutcome returns the (compact LastResult, legacy ExecuteStatus) a single
// framework entry contributes to the worst-of calculation. An empty result means the
// framework has no terminal result and contributes nothing. An adapter failure
// (status:error with no result) contributes "error". This is the single source of
// truth for a framework's outcome, shared by worstFrameworkOutcome (which picks the
// worst) and frameworksProducingOutcome (which names the frameworks that produced it),
// so the BUG-235 tag can never disagree with the icon.
func frameworkOutcome(fe FrameworkEntry) (string, string) {
	if fe.LastStatusHere == "error" {
		return "error", "error"
	}
	if fe.LastResultHere == "" {
		return "", ""
	}
	return fe.LastResultHere, legacyExecuteStatusForResult(fe.LastResultHere)
}

// worstFrameworkOutcome walks Frameworks[] and returns the worst
// (LastResult, ExecuteStatus) pair seen across the per-framework overlay
// hits. Frameworks without a terminal overlay contribute nothing.
func worstFrameworkOutcome(frameworks []FrameworkEntry) (string, string) {
	worstResult := "none"
	worstExec := "none"
	for _, fe := range frameworks {
		candidate, candExec := frameworkOutcome(fe)
		if candidate == "" {
			continue
		}
		if outcomePriority(candidate) > outcomePriority(worstResult) {
			worstResult = candidate
			worstExec = candExec
		}
	}
	return worstResult, worstExec
}

// frameworksProducingOutcome returns, in framework-name order, the names of the
// frameworks whose own outcome equals `outcome` (BUG-235). It uses the same
// per-framework derivation as worstFrameworkOutcome (frameworkOutcome), so the tag
// always names exactly the frameworks that drove the icon. A framework with no result
// is never named (AC4). An imported result is named by its framework alone, because the
// entry's Framework is the real framework name -- the "imported" label lives only in the
// status LAST RESULT column, not here (AC9).
func frameworksProducingOutcome(frameworks []FrameworkEntry, outcome string) []string {
	var names []string
	for _, fe := range frameworks {
		if r, _ := frameworkOutcome(fe); r != "" && r == outcome {
			names = append(names, fe.Framework)
		}
	}
	sort.Strings(names)
	return names
}

// frameworksWithName returns the subset of Frameworks[] whose framework
// name matches `name`. Returns an empty slice if no match. Used by the
// worst-of override to restrict the scan in strict-framework mode.
func frameworksWithName(frameworks []FrameworkEntry, name string) []FrameworkEntry {
	out := make([]FrameworkEntry, 0, 1)
	for _, fe := range frameworks {
		if fe.Framework == name {
			out = append(out, fe)
		}
	}
	return out
}

// legacyExecuteStatusForResult maps a compact LastResult value to the
// legacy ExecuteStatus column vocabulary. Mirrors legacyExecuteStatus
// in wiring_scan.go but accepts the post-overlay normalised result
// label directly.
func legacyExecuteStatusForResult(result string) string {
	switch result {
	case "error":
		return "error"
	case "skipped":
		return "skipped"
	case "pass", "fail":
		return "complete"
	default:
		return "none"
	}
}
