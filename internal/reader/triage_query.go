package reader

import (
	"fmt"
	"sort"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/triage"
)

// ENH-201 read surface for structured triage records.
//
// ShowTriage returns one record; ListTriage returns many for a scope. Both join
// each record to the ENH-146 terminal-result overlay so the read surface can
// report whether the latest execution result still matches what was classified.
// The comparison is RAW-vs-RAW (skip stays skip, never the presentation value
// skipped) and NULLABLE: nil means "no latest terminal result to compare
// against", which a plain Boolean cannot express honestly.

// TriageView is one triage record joined to the terminal-result overlay for its
// (test case, framework) pair.
type TriageView struct {
	Record *triage.Record

	// ResultChanged compares the classified raw snapshot result against the
	// latest terminal raw result: non-nil true when they differ, non-nil false
	// when they match, and nil when no latest terminal handoff exists to compare
	// against (comparison unavailable).
	ResultChanged *bool

	// SpecMissing is true when no test-case spec exists anywhere in the cases
	// tree for the record's test case (an orphan). Computed for the root list
	// and the test-case-target list (ENH-210) -- both query the record namespace
	// rather than derive scope from specs -- whose human output marks such
	// records "[spec missing]". A folder list is spec-scoped, so orphans never
	// appear and SpecMissing stays false there.
	SpecMissing bool
	// Diagnostics carries the BUG-209 refusals found by ShowTriage's result join, so
	// the show command can warn and exit non-zero. Unset on list views, whose
	// refusals are returned by the list call itself.
	Diagnostics IdentityDiagnostics
}

// ShowTriage selects one triage record for (testCaseID, framework) using the
// shared selection rule, reads and validates it, and joins it to the latest
// terminal result. Selection is never lifecycle-filtered: a resolved record is
// returned directly (ENH-201 item 5). Selection reads no spec, wiring, or
// handoff; only the result JOIN consults the overlay, and its absence yields a
// nil comparison rather than an error.
func ShowTriage(projectRoot, testCaseID, framework string, sel TriageSelect) (*TriageView, error) {
	path, err := selectTriageRecordPath(projectRoot, testCaseID, framework, sel)
	if err != nil {
		return nil, err
	}
	rec, err := triage.Read(projectRoot, path)
	if err != nil {
		return nil, err
	}

	// ENH-257 Decision 11: compare the note with the result of its OWN run. A no-run
	// note is compared with the latest no-run result (the single-TC no-run overlay);
	// a run note with that run's committed execution result. The no-run scan also
	// carries the BUG-209 refusals, reported regardless of the note's run as today.
	noRun, refusals, err := noRunOverlayForTC(projectRoot, rec.TestCaseID)
	if err != nil {
		return nil, fmt.Errorf("scanning terminal results: %w", err)
	}
	var diags IdentityDiagnostics
	diags.addResultsRefusals(refusals)
	basis := newTriageChangeBasis(projectRoot, noRun)
	return &TriageView{Record: rec, ResultChanged: basis.compare(rec), Diagnostics: diags}, nil
}

// triageChangeBasis computes result_changed_since_triage for a note against the
// result of its OWN run (ENH-257 Decision 11): a no-run note against the latest
// no-run result overlay (built once by the caller); a run note against that run's
// committed execution result, loaded on demand and cached. A run with no readable
// execution record for the pair -- including when a broken record stops the run
// load, which show/resolve must survive (tc-a871db4c) -- yields nil ("comparison
// unavailable"), never an error.
type triageChangeBasis struct {
	projectRoot string
	noRun       map[string]overlayHit
	runCache    map[string]map[string]overlayHit
}

func newTriageChangeBasis(projectRoot string, noRun map[string]overlayHit) *triageChangeBasis {
	return &triageChangeBasis{projectRoot: projectRoot, noRun: noRun, runCache: map[string]map[string]overlayHit{}}
}

func (b *triageChangeBasis) compare(rec *triage.Record) *bool {
	var overlay map[string]overlayHit
	if rec.Run == "" {
		overlay = b.noRun
	} else {
		ov, ok := b.runCache[rec.Run]
		if !ok {
			ov = b.loadRun(rec.Run)
			b.runCache[rec.Run] = ov
		}
		overlay = ov
	}
	hit, ok := overlay[overlayKey(rec.TestCaseID, rec.Framework)]
	if !ok {
		return nil
	}
	changed := rec.Snapshot.Result != hit.RawResult
	return &changed
}

// loadRun returns the committed-execution-record overlay for one run, or an empty
// overlay when the records cannot be loaded (a broken record must not stop a show,
// list or resolve -- Decision 8 / tc-a871db4c). RunView hits carry RawResult.
func (b *triageChangeBasis) loadRun(run string) map[string]overlayHit {
	rr, err := LoadRunResults(b.projectRoot, run)
	if err != nil {
		return map[string]overlayHit{}
	}
	return rr.overlay
}

// ListTriage enumerates, validates, filters, joins, and orders triage records
// for a scope. A nil scope is the root list (every triage record, including
// orphans). A non-nil scope is spec-scoped: test case IDs are discovered from
// the specifications under the scope, then each ID's records are enumerated.
//
// The list is FAIL-CLOSED (ENH-201 item 14): every in-scope record is read and
// validated before any view is produced, so one malformed in-scope record
// fails the whole call with its path and no partial result. A malformed record
// outside a folder's scope is never read and so cannot poison that folder's
// list.
//
// The result JOIN uses ONE canonical bulk terminal-result scan for the whole
// project (ENH-201 item 7); it must not scan per test case or per record.
func ListTriage(projectRoot string, scope *ScopeInfo, valueFilter string, includeResolved bool) ([]TriageView, error) {
	views, diags, err := ListTriageWithDiagnostics(projectRoot, scope, valueFilter, includeResolved, TriageRunFilter{})
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return views, nil
}

// ListTriageWithDiagnostics is the ENH-205 triage listing on the snapshot. It
// resolves each record's ID and the scope's identities from ONE snapshot per
// operation, and applies policy (e) point 8:
//
//   - A record whose ID resolves Ambiguous or Unprovable is left out (it cannot be
//     attributed to one test case) and the identity is diagnosed.
//   - "[spec missing]" now means the snapshot returned NotFound for that ID, so a
//     renamed owner is no longer reported missing.
//   - The root listing's scope is the whole tree: an Unprovable candidate tied to no
//     record is still diagnosed, and the command exits 1.
//   - A folder listing selects records through the snapshot's in-scope proven owners;
//     an Ambiguous ID with an owner in scope is excluded and diagnosed.
//
// ENH-271: runFilter narrows the LISTED notes to one run (or to the no-run
// notes). It is applied after every in-scope record has been read and validated,
// so a damaged in-scope note still fails the call whichever run it is filed under
// (Decision 9 / AC11); and before the result overlay is built, so a filter that
// matches no note reads no stored result and cannot be stopped by a damaged
// result file (AC7a).
func ListTriageWithDiagnostics(projectRoot string, scope *ScopeInfo, valueFilter string, includeResolved bool, runFilter TriageRunFilter) ([]TriageView, IdentityDiagnostics, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}

	var recs []*triage.Record
	var resolve triageRecordResolver

	// ONE identity pass per operation: the scope's proven owners and the
	// diagnostics come from the same resolveScopedSpecs call.
	specs, diags, err := resolveScopedSpecs(snap, projectRoot, scope)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}

	if scope == nil {
		// Root list: enumerate EVERY record and validate each. Identity comes from
		// Read, not the filename. The diagnostics scope is the whole tree, so every
		// Ambiguous/Unprovable identity in the tree is surfaced -- including an
		// Unprovable candidate tied to no record.
		all, aerr := triage.ListAll(projectRoot)
		if aerr != nil {
			return nil, IdentityDiagnostics{}, aerr
		}
		recs = make([]*triage.Record, 0, len(all))
		for _, r := range all {
			rec, rerr := triage.Read(projectRoot, r.Path)
			if rerr != nil {
				return nil, IdentityDiagnostics{}, rerr
			}
			recs = append(recs, rec)
		}
		resolve = snapshotTriageResolver(snap)
	} else {
		// Folder list: discover the in-scope PROVEN test-case IDs from the snapshot,
		// then attribute records by validated body identity. An Ambiguous owner in
		// scope is excluded from the proven ids (and diagnosed), so its records are
		// not selected. A folder is spec-scoped, so orphans never appear and
		// SpecMissing stays false.
		//
		// ADR-024 5b point 8: each record's ID is resolved with section 4a's PER-ID
		// relevance, exactly as the bare single-TC form resolves it -- the one
		// exception to the scope-only bulk relevance rule. So a proven in-scope
		// owner whose ID is Unprovable per-id (an unreadable file elsewhere whose
		// name matches it) has its records left out AND is diagnosed: never a
		// silent absence (REV-184 CLAUDE-001).
		ids := make([]string, 0, len(specs))
		seen := make(map[string]bool)
		for _, tc := range specs {
			if seen[tc.ID] {
				continue
			}
			seen[tc.ID] = true
			if r := snap.Resolve(tc.ID); r.Outcome == testcase.OutcomeUnprovable {
				diags.addUnprovableResolution(r)
				continue
			}
			ids = append(ids, tc.ID)
		}
		var rerr error
		recs, rerr = flattenScopedRecords(projectRoot, ids)
		if rerr != nil {
			return nil, IdentityDiagnostics{}, rerr
		}
		resolve = folderTriageResolver
	}

	// ENH-271: filter to the asked-for run AFTER the fail-closed read above, so a
	// damaged in-scope note has already failed the call (Decision 9 / AC11). A
	// filter that matches no note short-circuits BEFORE buildTriageViews builds the
	// result overlay, so no stored result is read and a damaged result file cannot
	// stop the empty list (AC7a). The identity diagnostics computed over the scope
	// are returned unchanged -- the filter narrows what is listed, not what is
	// checked.
	recs = filterRecordsByRun(recs, runFilter)
	if runFilter.Active && len(recs) == 0 {
		return nil, diags, nil
	}

	views, refusals, err := buildTriageViews(projectRoot, recs, resolve, valueFilter, includeResolved)
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	diags.addResultsRefusals(refusals)
	return views, diags, nil
}

// ListTriageForTC lists every triage record stored for one test case, queried by
// its bare ID against the RECORD namespace (never via a spec), exactly as --show
// selects. It is the ENH-210 test-case-target list route: it lists all framework
// records for the test case, marks an orphaned record [spec missing] (SpecMissing
// computed), and inherits scopedTriageRecords' exact-body-identity attribution
// and relevant/unprovable fail-closed boundary. A prefix sibling (tc-foo--bar)
// is never attributed to the shorter ID; a malformed record whose filename could
// represent tcID fails the query closed with its path; a malformed record whose
// filename cannot represent tcID is never opened.
func ListTriageForTC(projectRoot, tcID, valueFilter string, includeResolved bool) ([]TriageView, error) {
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	views, diags, err := ListTriageForTCWithSnapshot(snap, projectRoot, tcID, valueFilter, includeResolved, TriageRunFilter{})
	if err != nil {
		return nil, err
	}
	if ierr := incompleteReadErr(diags); ierr != nil {
		return nil, ierr
	}
	return views, nil
}

// ListTriageForTCWithSnapshot is ListTriageForTC against a snapshot the caller
// already built, so a qualified or bare `triage --list <tc-id>` runs its ownership
// check and this listing against ONE snapshot (ADR-024 5b "Qualified targets resolve
// once"). Spec existence is not a prerequisite for a bare record lookup; the orphan
// marker comes from the snapshot ("[spec missing]" == NotFound).
//
// The single-target ownership rule is enforced HERE, not left to the caller
// (REV-184 CODEX-004): an ID whose spec is Ambiguous or Unprovable is refused with
// the typed *testcase.OwnershipError and no views, because a record keyed by that
// ID cannot be attributed to one test case (ADR-024 5b "Single-TC forms").
//
// BUG-209 section 8: the diagnostics carry any refused handoff or results directory
// from the scan behind the result join, so the caller can warn and exit non-zero.
//
// ENH-271: runFilter narrows the listed notes to one run (or the no-run notes),
// applied after the fail-closed read of this test case's records and before the
// result overlay is built (Decision 9 / AC11, AC7a), exactly as the scope list does.
func ListTriageForTCWithSnapshot(snap *testcase.Snapshot, projectRoot, tcID, valueFilter string, includeResolved bool, runFilter TriageRunFilter) ([]TriageView, IdentityDiagnostics, error) {
	if oerr := snap.RequireOwnership(tcID); oerr != nil {
		return nil, IdentityDiagnostics{}, oerr
	}
	recs, err := flattenScopedRecords(projectRoot, []string{tcID})
	if err != nil {
		return nil, IdentityDiagnostics{}, err
	}
	recs = filterRecordsByRun(recs, runFilter)
	if runFilter.Active && len(recs) == 0 {
		// Empty diagnostics here (unlike the scope list, which returns the ones it
		// computed) is correct: this path gathers diagnostics only inside
		// buildTriageViews, so there are none to return before it runs.
		return nil, IdentityDiagnostics{}, nil
	}
	views, refusals, err := buildTriageViews(projectRoot, recs, snapshotTriageResolver(snap), valueFilter, includeResolved)
	var diags IdentityDiagnostics
	diags.addResultsRefusals(refusals)
	return views, diags, err
}

// triageRecordResolver decides, per record test-case ID, whether the record's spec
// is missing (renders "[spec missing]") and whether the record must be OMITTED
// because its ID cannot be attributed to one test case (Ambiguous/Unprovable).
type triageRecordResolver func(tcID string) (specMissing, omit bool)

// snapshotTriageResolver resolves a record's ID through the snapshot: NotFound is
// spec-missing (listed), Ambiguous/Unprovable is omitted, UniqueOwner is listed and
// present.
func snapshotTriageResolver(snap *testcase.Snapshot) triageRecordResolver {
	return func(tcID string) (bool, bool) {
		switch snap.Resolve(tcID).Outcome {
		case testcase.OutcomeNotFound:
			return true, false
		case testcase.OutcomeAmbiguous, testcase.OutcomeUnprovable:
			return false, true
		default:
			return false, false
		}
	}
}

// folderTriageResolver is used by a folder list, which selects records only for
// proven in-scope owners: nothing is spec-missing (spec-scoped) and nothing is
// omitted here (Ambiguous owners were already excluded from the proven id set).
func folderTriageResolver(string) (bool, bool) { return false, false }

// flattenScopedRecords enumerates the triage records owned by the given test-case
// IDs through the body-authoritative scopedTriageRecords boundary and flattens
// the tcID->framework->record map into a flat slice. ids must be NON-NIL (an
// empty non-nil slice is an empty scope; a nil slice would read every record).
func flattenScopedRecords(projectRoot string, ids []string) ([]*triage.Record, error) {
	byTC, err := scopedTriageRecords(projectRoot, ids)
	if err != nil {
		return nil, err
	}
	var recs []*triage.Record
	for _, byFramework := range byTC {
		for _, notes := range byFramework {
			recs = append(recs, notes...)
		}
	}
	return recs, nil
}

// TriageRunFilter narrows a triage listing to the notes of one run, or to the
// notes with no run name (ENH-271). The zero value is inactive: every note
// passes. It is applied to the records that have already been read and validated
// for the scope (so a damaged in-scope note still stops the list, Decision 9),
// and BEFORE the result overlay is built (so a list that matches no note reads no
// stored result, AC7a).
type TriageRunFilter struct {
	// Active turns filtering on. When false the filter is a no-op.
	Active bool
	// Run is the run name a note must carry to be kept, used only when NoRun is false.
	Run string
	// NoRun keeps only the notes with no run name (rec.Run == "").
	NoRun bool
}

// keep reports whether one record passes the filter. An inactive filter keeps
// every record.
func (f TriageRunFilter) keep(rec *triage.Record) bool {
	if !f.Active {
		return true
	}
	if f.NoRun {
		return rec.Run == ""
	}
	return rec.Run == f.Run
}

// filterRecordsByRun returns the records that pass the run filter, preserving
// their order. An inactive filter returns recs unchanged. It must run AFTER the
// fail-closed read of the scope's records (Decision 9 / AC11) and BEFORE the
// result overlay is built, so a list that matches no note reads no stored result
// (AC7a).
func filterRecordsByRun(recs []*triage.Record, f TriageRunFilter) []*triage.Record {
	if !f.Active {
		return recs
	}
	out := make([]*triage.Record, 0, len(recs))
	for _, r := range recs {
		if f.keep(r) {
			out = append(out, r)
		}
	}
	return out
}

// buildTriageViews joins each record to the ONE canonical bulk terminal-result
// scan, applies the lifecycle-then-value filters, optionally computes the orphan
// [spec missing] marker, and returns views in the deterministic (test_case_id,
// framework) order every list scope shares. It is the single builder behind the
// root, folder, and test-case-target list routes so their JSON and human shapes
// cannot diverge.
func buildTriageViews(projectRoot string, recs []*triage.Record, resolve triageRecordResolver, valueFilter string, includeResolved bool) ([]TriageView, resultsRefusals, error) {
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, resultsRefusals{}, fmt.Errorf("scanning wiring records: %w", err)
	}
	// ENH-257 Decision 11: each note is compared with the result of its OWN run.
	// The no-run overlay (built once) backs no-run notes; run notes are compared
	// against their run's execution records via the basis's cache.
	noRun, refusals := noRunOverlay(projectRoot, wiringByTC)
	basis := newTriageChangeBasis(projectRoot, noRun)

	views := make([]TriageView, 0, len(recs))
	for _, rec := range recs {
		if !includeResolved && rec.Status != triage.StatusActive {
			continue
		}
		if valueFilter != "" && rec.Value != valueFilter {
			continue
		}
		// ENH-205: the snapshot decides orphan-vs-present and whether the record's
		// ID is attributable to one test case. A record whose ID is Ambiguous or
		// Unprovable is omitted (its identity is diagnosed by the operation).
		specMissing, omit := resolve(rec.TestCaseID)
		if omit {
			continue
		}
		v := TriageView{Record: rec, ResultChanged: basis.compare(rec), SpecMissing: specMissing}
		views = append(views, v)
	}

	sort.Slice(views, func(i, j int) bool {
		a, b := views[i].Record, views[j].Record
		if a.TestCaseID != b.TestCaseID {
			return a.TestCaseID < b.TestCaseID
		}
		if a.Framework != b.Framework {
			return a.Framework < b.Framework
		}
		return a.Run < b.Run
	})
	return views, refusals, nil
}

// compareRawResult joins a record to the terminal-result overlay and returns
// the nullable raw-vs-raw comparison. A missing overlay hit yields nil
// (comparison unavailable). The comparison never normalises: a skip snapshot
// against a skip result is false, not a comparison of skip against skipped.
func compareRawResult(rec *triage.Record, overlay map[string]overlayHit) *bool {
	hit, ok := overlay[overlayKey(rec.TestCaseID, rec.Framework)]
	if !ok {
		return nil
	}
	changed := rec.Snapshot.Result != hit.RawResult
	return &changed
}
