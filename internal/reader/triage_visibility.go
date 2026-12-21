package reader

// ENH-202 triage visibility for the status and gaps read surfaces.
//
// This file is the ONLY new triage-join code for status/gaps, and it exists to
// satisfy ENH-202 item 12: status and gaps must reuse the ENH-201 read
// machinery rather than fork it. Every triage record here is enumerated through
// triage.ListAll (the canonical all-records enumerator) in ONE directory pass
// and read through triage.Read; every result comparison goes through
// compareRawResult against an overlay produced by the single canonical
// scanTerminalResults scanner. There is no second triage-directory scan and no
// second terminal-result selection path.
//
// The source-shape guards in source_shape_test.go pin this: this file must not
// walk .gtms/results/ itself (it takes the overlay from scanTerminalResults) and
// must not open-code a gtms/triage/ scan (it uses triage.ListAll).

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/triage"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// identitySeparator mirrors the triage package's filename separator. A record
// is named "{test-case-id}--{framework}.triage.yaml", and a test case ID may
// itself contain the separator, which is why ownership is never inferred from a
// filename prefix alone (see scopedTriageRecords).
const identitySeparator = "--"

// scopedTriageRecords performs ONE gtms/triage/ directory pass and returns the
// records belonging to the requested test cases, keyed by their VALIDATED body
// identity: tcID -> framework -> record.
//
// Identity (ENH-200): a prefix match is not proof of ownership.
// "tc-foo--bar--bats.triage.yaml" starts with "tc-foo--" but belongs to
// tc-foo--bar, not tc-foo. Each candidate filename is therefore matched against
// the LONGEST complete in-scope ID, and the record is accepted only when its own
// body identity agrees. triage.Read already refuses a filename that disagrees
// with its body; this adds the scope check on top of that.
//
// Scope (ENH-201 boundary): when tcIDs is non-nil, only in-scope candidates are
// OPENED at all, so a malformed record belonging to some other folder cannot
// fail a scoped query. Root-scope callers pass nil, which reads and validates
// every record in the project -- including one whose test case no longer exists,
// so a corrupt orphan is reported rather than silently skipped.
// ENH-257: the value is a SLICE of records per (test case, framework) because a
// pair may now hold a note for each run plus a no-run note. Consumers that need a
// single note select it by run (the latest result's run, or an explicit --run).
func scopedTriageRecords(projectRoot string, tcIDs []string) (map[string]map[string][]*triage.Record, error) {
	refs, err := triage.ListAll(projectRoot)
	if err != nil {
		return nil, err
	}

	var inScope map[string]bool
	if tcIDs != nil {
		inScope = make(map[string]bool, len(tcIDs))
		for _, id := range tcIDs {
			inScope[id] = true
		}
	}

	out := make(map[string]map[string][]*triage.Record)
	for _, ref := range refs {
		if inScope != nil && longestScopedID(filepath.Base(ref.Path), inScope) == "" {
			// Out of scope: never opened, so it cannot poison this query.
			continue
		}
		rec, err := triage.Read(projectRoot, ref.Path)
		if err != nil {
			return nil, err
		}
		// Key by the body identity, never by the requested ID. A record whose
		// body names a test case outside this scope is dropped rather than
		// attributed to the shorter ID whose prefix it happened to match.
		if inScope != nil && !inScope[rec.TestCaseID] {
			continue
		}
		if out[rec.TestCaseID] == nil {
			out[rec.TestCaseID] = make(map[string][]*triage.Record)
		}
		out[rec.TestCaseID][rec.Framework] = append(out[rec.TestCaseID][rec.Framework], rec)
	}
	return out, nil
}

// triageNoteForRun selects, from the notes a (test case, framework) holds, the one
// for the given run (wantRun=="" selects the no-run note). Returns nil when there
// is none. There is at most one note per run, so this is a lookup, not a choice.
func triageNoteForRun(notes []*triage.Record, wantRun string) *triage.Record {
	for _, rec := range notes {
		if rec.Run == wantRun {
			return rec
		}
	}
	return nil
}

// longestScopedID returns the longest in-scope test case ID that base could
// belong to, or "" when none does. Longest wins so that with both tc-foo and
// tc-foo--bar in scope, "tc-foo--bar--bats.triage.yaml" is a candidate for
// tc-foo--bar rather than tc-foo.
//
// The record extension is deliberately NOT referenced here: reconstructing a
// triage filename in reader code is exactly what the source-shape guard forbids,
// and a leading-prefix test does not need it. Ownership is settled by the body
// identity in scopedTriageRecords, not by this filename shortlist.
func longestScopedID(base string, inScope map[string]bool) string {
	best := ""
	for id := range inScope {
		if !strings.HasPrefix(base, id+identitySeparator) {
			continue
		}
		if len(id) > len(best) {
			best = id
		}
	}
	return best
}

// activeTriageByTC enumerates triage records for the given test case IDs and
// returns tcID -> framework -> *triage.Record, filtered to ACTIVE records only.
// It is the shared counting basis for the folder/gaps aggregations: those need
// only to know whether an applicable active classification exists, not the
// result-changed comparison, so it takes no overlay.
//
// Fail-closed like ListTriage: a malformed in-scope record fails the whole call
// with its path, rather than being silently dropped.
func activeTriageByTC(projectRoot string, tcIDs []string) (map[string]map[string][]*triage.Record, error) {
	all, err := scopedTriageRecords(projectRoot, tcIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string][]*triage.Record, len(all))
	for tc, byFramework := range all {
		for fw, notes := range byFramework {
			for _, rec := range notes {
				if rec.Status != triage.StatusActive {
					continue
				}
				if out[tc] == nil {
					out[tc] = make(map[string][]*triage.Record)
				}
				out[tc][fw] = append(out[tc][fw], rec)
			}
		}
	}
	return out, nil
}

// tcIsTriaged reports whether a test case counts once as triaged under a
// framework selection (ENH-202 item 9), made run-aware by ENH-257 Decision 10 /
// AC15. The decision of WHICH note (if any) applies to a (test case, framework) is
// delegated to selectNoteForView, so the count agrees exactly with what the matching
// status view would SHOW beside the result:
//
//   - a result is shown for the pair (overlay hit): the note for that result's run,
//     or none -- strict run match;
//   - plain status (strictRun == false) with no result shown: the no-run note or the
//     sole note (REV-335 CLAUDE-001 -- this is the AC17 fallback, which is why a
//     project that never used run names still counts its notes after a fresh clone or
//     gtms reset, when .gtms/results is absent);
//   - by-run status (strictRun == true) with no result under the run: nothing.
//
// byFramework holds only ACTIVE notes (activeTriageByTC), so a selected note is an
// active one.
//
//   - defaultFramework == "" : triaged when any applicable framework qualifies.
//   - defaultFramework != "" : only that framework is considered.
func tcIsTriaged(byFramework map[string][]*triage.Record, defaultFramework string, overlay map[string]overlayHit, tcID string, strictRun bool) bool {
	if len(byFramework) == 0 {
		return false
	}
	triagedForFramework := func(fw string) bool {
		return selectNoteForView(byFramework[fw], overlay, tcID, fw, strictRun) != nil
	}
	if defaultFramework != "" {
		return triagedForFramework(defaultFramework)
	}
	for fw := range byFramework {
		if triagedForFramework(fw) {
			return true
		}
	}
	return false
}

// FolderTriagedCounts returns the per-folder count of test cases with at least
// one applicable active triage classification, deduped once per test case and
// framework-aware (defaultFramework restricts counting to that framework). It
// backs the root `gtms status --show-triage` TRIAGED column; the CLI calls it
// only under --show-triage so default status output is unchanged. Every folder
// that has test cases appears in the map (with 0 when none are triaged).
func FolderTriagedCounts(projectRoot, defaultFramework string) (map[string]int, error) {
	// ENH-205: identity from the one project-wide snapshot. Affected identities are
	// left out of the counts (their diagnostics are surfaced by the folder-summary
	// operation this backs, which shares its snapshot -- see
	// PipelineFolderSummaryWithDiagnostics). This standalone entry is kept for
	// internal callers that want only the counts; it returns *IncompleteReadError
	// rather than partial counts when any identity is affected (REV-184 CODEX-004).
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	testCases, diags, err := resolveScopedSpecs(snap, projectRoot, nil)
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return folderTriagedCountsFromSpecs(projectRoot, testCases, defaultFramework)
}

// folderTriagedCountsFromSpecs computes per-folder triaged counts from
// already-resolved, proven specs, performing no identity resolution of its own.
func folderTriagedCountsFromSpecs(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string) (map[string]int, error) {
	tcDir := layout.TestCasesDir(projectRoot)
	// Root scope: triageScope nil means "read and validate every triage record", so a
	// corrupt orphan anywhere fails the root summary (tc-9dcdb665 steps 6/7).
	return folderTriagedCountsGrouped(projectRoot, testCases, defaultFramework,
		func(tc testCaseFrontmatter) string { return deriveFolderName(tcDir, tc.SourceFile) }, nil)
}

// folderTriagedCountsGrouped is folderTriagedCountsFromSpecs with the grouping key
// supplied by folderOf (BUG-251). A test case whose folderOf returns "" (the target
// folder's own test case, in the subfolder summary) is skipped. triageScope bounds
// which triage records are read and validated: nil reads every record (the root
// summary, fail-closed on any malformed record anywhere), while the BUG-251 subfolder
// summary passes the subtree's test-case IDs so a malformed record OUTSIDE the folder
// does not fail a scoped view (tc-9dcdb665 steps 1/2) -- matching how the scoped
// per-test-case --show-triage read has always bounded itself.
func folderTriagedCountsGrouped(projectRoot string, testCases []testCaseFrontmatter, defaultFramework string, folderOf func(testCaseFrontmatter) string, triageScope []string) (map[string]int, error) {
	// triageScope nil validates every record (root); a non-nil scope validates only
	// the named test cases' records, so a malformed record outside a BUG-251 subfolder
	// view's subtree does not fail it (tc-9dcdb665).
	byTC, err := activeTriageByTC(projectRoot, triageScope)
	if err != nil {
		return nil, err
	}
	// ENH-257 AC15: a test case counts as triaged only when the note belongs to the
	// run of the result the view shows (the latest result overlay).
	//
	// REV-333 (CLAUDE-002): build the overlay TOLERANTLY. overlayForTriageRead turns
	// a refused .gtms/results handoff into an IncompleteReadError, which would make
	// root `gtms status --show-triage` fail outright -- a regression from the
	// pre-ENH-257 behaviour, which rendered with diagnostics. The refusal is already
	// surfaced (and the exit set) by the folder summary's own scan, so here we use the
	// partial overlay from the single shared scanner and never fail on a refusal.
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, _ := scanTerminalResults(projectRoot, wiringByTC)

	counts := make(map[string]int)
	for _, tc := range testCases {
		folder := folderOf(tc)
		if folder == "" {
			continue // BUG-251: the target folder's own test cases are not a subfolder row
		}
		if _, ok := counts[folder]; !ok {
			counts[folder] = 0
		}
		// Plain path: strictRun=false, so a project that never used run names still
		// counts its notes when .gtms/results is absent (fresh clone / after reset),
		// matching selectNoteForView's fallback (REV-335 CLAUDE-001 / AC17).
		if tcIsTriaged(byTC[tc.ID], defaultFramework, overlay, tc.ID, false) {
			counts[folder]++
		}
	}
	return counts, nil
}

// AttachTriageToEntries decorates FrameworkEntry.Triage on every per-test-case
// status entry. filter=="" attaches every record (active AND resolved) so
// per-TC JSON exposes lifecycle; filter!="" attaches only active records whose
// value matches, so a filtered view surfaces only matching classifications.
// triageValues supplies the friendly label best-effort (nil is fine -> labels
// omitted). The caller owns whether the attached data is also rendered in
// human output.
// requestedFramework is the EXPLICIT --framework value ("" when none was
// given). It gates only the BUG-193 entry-level manual carrier: a strict
// non-manual selection on a manual-only case must not surface the manual
// classification for rendering, filtering, or JSON (REV-170 CODEX-001).
func AttachTriageToEntries(projectRoot string, entries []PipelineEntry, triageValues map[string]string, filter string, requestedFramework string) error {
	overlay, err := overlayForTriageRead(projectRoot)
	if err != nil {
		return err
	}
	return attachTriageToEntries(projectRoot, entries, overlay, triageValues, filter, requestedFramework, false)
}

// AttachTriageToEntriesFromScan is AttachTriageToEntries for a command that already
// scanned .gtms/results: diags comes from that scan, so the command scans once and its
// refusals are the only ones to report (section 8, CODEX-006).
func AttachTriageToEntriesFromScan(projectRoot string, entries []PipelineEntry, diags IdentityDiagnostics, triageValues map[string]string, filter string, requestedFramework string) error {
	return attachTriageToEntries(projectRoot, entries, diags.resultsOverlay, triageValues, filter, requestedFramework, false)
}

// AttachTriageToEntriesForRun is AttachTriageToEntries for the by-run view
// (ENH-257 Decision 10): the overlay is the run's committed execution results, so
// each entry carries the note for THAT run (and the comparison is against that
// run's result). A note whose run is not this run is never attached.
func AttachTriageToEntriesForRun(projectRoot string, entries []PipelineEntry, rr *RunRead, triageValues map[string]string, filter string, requestedFramework string) error {
	// strictRun=true: a note is shown only beside an actual result under the run; a
	// run with no result for the pair shows no note (AC12), never a fallback.
	return attachTriageToEntries(projectRoot, entries, rr.overlay, triageValues, filter, requestedFramework, true)
}

// AttachTriageToDetailForRun is AttachTriageToDetail for the by-run detail view.
func AttachTriageToDetailForRun(projectRoot string, detail *PipelineDetailEntry, rr *RunRead, triageValues map[string]string, filter string, requestedFramework string) error {
	return attachTriageToDetail(projectRoot, detail, rr.overlay, triageValues, filter, requestedFramework, true)
}

// runFolderTriaged reports whether a test case counts as triaged in the by-run folder
// summary (ENH-257 AC14): an active note exists for the run of the result the by-run
// view shows, considering ONLY the currently-wired frameworks (plus manual when the
// run holds a manual result) -- the same set the summary's carrier uses.
//
// REV-335 CODEX-004: restricting to the current frameworks is what stops a note plus a
// HISTORICAL result for a removed framework from counting as triaged when the by-run
// view shows no such framework. The match is strict (no fallback): status --run shows
// a note only beside an actual result under the run.
//
// wiredRecs is the current wiring for the TC (recs[tc.ID]); overlay is the run overlay.
func runFolderTriaged(notesByFw map[string][]*triage.Record, defaultFramework string, overlay map[string]overlayHit, tcID string, wiredRecs []*wiring.WiringRecord) bool {
	if len(notesByFw) == 0 {
		return false
	}
	current := make(map[string]bool, len(wiredRecs)+1)
	for _, w := range wiredRecs {
		current[w.Framework] = true
	}
	// manual is a current framework only when the run holds a manual result for the TC
	// (the by-run manual row is driven by the run overlay).
	if _, ok := overlay[overlayKey(tcID, "manual")]; ok {
		current["manual"] = true
	}
	consider := func(fw string) bool {
		if !current[fw] {
			return false
		}
		hit, ok := overlay[overlayKey(tcID, fw)]
		if !ok {
			return false // strict: no result under the run for this framework
		}
		return triageNoteForRun(notesByFw[fw], hit.Run) != nil
	}
	if defaultFramework != "" {
		return consider(defaultFramework)
	}
	for fw := range notesByFw {
		if consider(fw) {
			return true
		}
	}
	return false
}

func attachTriageToEntries(projectRoot string, entries []PipelineEntry, overlay map[string]overlayHit, triageValues map[string]string, filter string, requestedFramework string, strictRun bool) error {
	ids := make([]string, 0, len(entries))
	for i := range entries {
		ids = append(ids, entries[i].TestCaseID)
	}
	idx, err := buildFrameworkTriage(projectRoot, ids, overlay, triageValues, filter, strictRun)
	if err != nil {
		return err
	}
	for i := range entries {
		byFramework := idx[entries[i].TestCaseID]
		if byFramework == nil {
			continue
		}
		attachedManual := false
		for j := range entries[i].Frameworks {
			fw := entries[i].Frameworks[j].Framework
			if ft := byFramework[fw]; ft != nil {
				// BUG-206: on a manual-ONLY (unwired) case the synthesized
				// `manual` row must NOT carry triage; it stays at the test-case
				// top level (Owner Decision 2), and leaving attachedManual false
				// lets the top-level fallback below fire. On a wired case the
				// manual row nests triage (BUG-127 / BUG-193, unchanged).
				if fw == "manual" && !entries[i].Wired {
					continue
				}
				entries[i].Frameworks[j].Triage = ft
				if fw == "manual" {
					attachedManual = true
				}
			}
		}
		// BUG-193 / BUG-206: a manual-only test case keeps its manual triage at
		// the test-case level. Since BUG-206 it has a synthesized manual row, but
		// that row deliberately does not carry the triage (BUG-206 Owner
		// Decision 2), so attach it at the test-case level instead. The gate is
		// "the case is NOT wired", not "no manual row received it": on a wired case whose manual artefact was
		// removed after classification, the BUG-127 synthesised manual row is
		// gone but the manual record remains, and attaching it here would let the
		// selected wired framework inherit a manual classification (BUG-193 worktree review, 2026-09-13).
		// Such a record stays framework-isolated and reachable via triage --show.
		if !entries[i].Wired && !attachedManual && manualNoteSelectedByFilter(requestedFramework, entries[i].FilteredOut, entries[i].SelectedFramework) {
			if mft := byFramework["manual"]; mft != nil {
				entries[i].Triage = mft
			}
		}
	}
	return nil
}

// AttachTriageToDetail decorates FrameworkEntry.Triage on a single-test-case
// detail entry, using the same rules as AttachTriageToEntries.
func AttachTriageToDetail(projectRoot string, detail *PipelineDetailEntry, triageValues map[string]string, filter string, requestedFramework string) error {
	overlay, err := overlayForTriageRead(projectRoot)
	if err != nil {
		return err
	}
	return attachTriageToDetail(projectRoot, detail, overlay, triageValues, filter, requestedFramework, false)
}

// AttachTriageToDetailFromScan is AttachTriageToDetail for a command that already
// scanned .gtms/results. See AttachTriageToEntriesFromScan.
func AttachTriageToDetailFromScan(projectRoot string, detail *PipelineDetailEntry, diags IdentityDiagnostics, triageValues map[string]string, filter string, requestedFramework string) error {
	return attachTriageToDetail(projectRoot, detail, diags.resultsOverlay, triageValues, filter, requestedFramework, false)
}

func attachTriageToDetail(projectRoot string, detail *PipelineDetailEntry, overlay map[string]overlayHit, triageValues map[string]string, filter string, requestedFramework string, strictRun bool) error {
	if detail == nil {
		return nil
	}
	idx, err := buildFrameworkTriage(projectRoot, []string{detail.TestCaseID}, overlay, triageValues, filter, strictRun)
	if err != nil {
		return err
	}
	byFramework := idx[detail.TestCaseID]
	attachedManual := false
	for j := range detail.Frameworks {
		fw := detail.Frameworks[j].Framework
		if ft := byFramework[fw]; ft != nil {
			// BUG-206: manual-ONLY (unwired) detail keeps its manual triage at
			// the test-case top level (Owner Decision 2); see
			// AttachTriageToEntries.
			if fw == "manual" && !detail.Wired {
				continue
			}
			detail.Frameworks[j].Triage = ft
			if fw == "manual" {
				attachedManual = true
			}
		}
	}
	// BUG-193: manual-only detail carries the manual triage at the test-case
	// level (see AttachTriageToEntries for why the gate is !Wired).
	if !detail.Wired && !attachedManual && manualNoteSelectedByFilter(requestedFramework, detail.FilteredOut, detail.SelectedFramework) {
		if mft := byFramework["manual"]; mft != nil {
			detail.Triage = mft
		}
	}
	return nil
}

// manualNoteSelectedByFilter reports whether a manual-stored triage note on a manual-only test
// case may attach at the test-case level under the given explicit --framework value. ENH-275
// Decision 12 (TP-002): the note follows the RESULT the filter selects, not the note's stored
// framework. With no explicit framework it attaches (BUG-193). Under a run-kind filter
// (agent/manual) it attaches only when the row selects the manual result -- the manual-stored
// prime-path result of the matching kind -- i.e. the row is not filtered out and the manual
// framework is the selected one; so an agent's fail shows its note under --framework agent and
// not under --framework manual. Under a script framework's filter the note never attaches
// (ENH-082 strict contract; REV-170 CODEX-001).
func manualNoteSelectedByFilter(requestedFramework string, filteredOut bool, selectedFramework string) bool {
	switch requestedFramework {
	case "":
		return true
	case "manual", "agent":
		return !filteredOut && selectedFramework == "manual"
	default:
		return false
	}
}

// overlayForTriageRead scans for a caller with no scan of its own. A refusal comes back
// as an *IncompleteReadError, because such a caller has no other way to report it.
func overlayForTriageRead(projectRoot string) (map[string]overlayHit, error) {
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("scanning wiring records: %w", err)
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	var diags IdentityDiagnostics
	diags.addResultsRefusals(refusals)
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return overlay, nil
}

// buildFrameworkTriage enumerates and joins triage records for the given test
// cases into presentation objects keyed by tcID -> framework. It joins each record
// with compareRawResult against the given overlay, so the result-changed comparison is
// identical to the ENH-201 read surface, and it does not scan .gtms/results itself.
func buildFrameworkTriage(projectRoot string, tcIDs []string, overlay map[string]overlayHit, triageValues map[string]string, filter string, strictRun bool) (map[string]map[string]*FrameworkTriage, error) {
	all, err := scopedTriageRecords(projectRoot, tcIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]*FrameworkTriage)
	for tc, byFramework := range all {
		for fw, notes := range byFramework {
			// ENH-257 Decision 10: a note is shown only beside the result of its own
			// run. The note to show is the one for the run of the result this view
			// shows (overlay hit's run), or the no-run note when the result has none.
			rec := selectNoteForView(notes, overlay, tc, fw, strictRun)
			if rec == nil {
				continue
			}
			if filter != "" {
				// A value filter surfaces only active records that match it.
				if rec.Status != triage.StatusActive || rec.Value != filter {
					continue
				}
			}
			if out[tc] == nil {
				out[tc] = make(map[string]*FrameworkTriage)
			}
			out[tc][fw] = frameworkTriageFromRecord(rec, overlay, triageValues)
		}
	}
	return out, nil
}

// selectNoteForView picks the single note to show beside a (test case, framework)
// in a status view (ENH-257 Decision 10). When the view shows a result for the
// pair (an overlay hit), the note is the one for that result's run (or the no-run
// note when the result has no run), and nil when that run has no note -- no note
// from another run is ever shown.
//
// strictRun is set for the by-run view (status --run): there a note shows only
// beside an actual result under the run, so a missing hit means no note (AC12),
// never a fallback. For plain status (strictRun=false), when the view shows no
// result (a fresh clone or after gtms reset) the note falls back ONLY to a note
// with NO run name (REV-336 CODEX-003 / AC17): a named-run note appears only beside
// its own run's result, so with no result there is nothing it may be shown beside.
// A lone named-run note therefore shows and counts nothing here.
func selectNoteForView(notes []*triage.Record, overlay map[string]overlayHit, tcID, framework string, strictRun bool) *triage.Record {
	if hit, ok := overlay[overlayKey(tcID, framework)]; ok {
		return triageNoteForRun(notes, hit.Run)
	}
	if strictRun {
		return nil
	}
	return triageNoteForRun(notes, "")
}

// frameworkTriageFromRecord builds the presentation object for one triage
// record, joining it to the terminal-result overlay for the nullable
// result-changed comparison and the raw latest result (renderer-only).
func frameworkTriageFromRecord(rec *triage.Record, overlay map[string]overlayHit, triageValues map[string]string) *FrameworkTriage {
	ft := &FrameworkTriage{
		Value:        rec.Value,
		Run:          rec.Run,
		Status:       rec.Status,
		Summary:      rec.Summary,
		Defect:       rec.Defect,
		ClassifiedAt: rec.ClassifiedAt,
		ResolvedAt:   rec.ResolvedAt,
		Snapshot: FrameworkTriageSnapshot{
			Task:                 rec.Snapshot.Task,
			Result:               rec.Snapshot.Result,
			CompletedAt:          rec.Snapshot.CompletedAt,
			Artefact:             rec.Snapshot.Artefact,
			ArtefactHash:         rec.Snapshot.ArtefactHash,
			TestcaseHashAtTriage: rec.Snapshot.TestcaseHashAtTriage,
		},
		ResultChangedSinceTriage: compareRawResult(rec, overlay),
	}
	if triageValues != nil {
		ft.Label = triageValues[rec.Value]
	}
	if hit, ok := overlay[overlayKey(rec.TestCaseID, rec.Framework)]; ok {
		ft.LatestResult = hit.RawResult
	}
	return ft
}
