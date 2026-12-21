package reader

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/pipeline"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/triage"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// ENH-200 / CON-040:
//
// Triage is a generic classifier. `gtms triage <tc> --value <key>` writes one
// structured YAML record (internal/triage) for the resolved (test case,
// framework) pair, snapshotting the latest terminal execution result.
// `--resolve` marks that record resolved without deleting it. Neither operation
// mutates a spec, wiring, an automation record, or an execution handoff, and no
// value carries behaviour: the old action-bearing category model (task
// creation, gtms/triage-history Markdown appends, ValidTriageCategories) is
// gone.

// ClassifyTriage writes (or reactivates and replaces) the triage record for the
// latest terminal result of one (test case, framework) pair.
//
// values is the resolved permitted-value set from config.ResolveTriageValues.
// The precondition order is deliberate and matches the acceptance specs:
//
//  0. ADR-024: ownership must be uniquely proven (Ambiguous/Unprovable refuse
//     before any hash or write);
//  1. value must be a configured key;
//  2. framework must resolve through wiring (a missing --framework on a
//     multi-framework TC is an ambiguity error naming the candidates);
//  3. the test-case spec must resolve and be readable (its hash is captured);
//  4. a terminal execution result must exist to classify.
//
// Only after every precondition passes is any existing record strict-read (so a
// record this binary cannot understand blocks the overwrite) and the new record
// written atomically.
func ClassifyTriage(projectRoot, testCaseID, value, summary, defect, framework, run string, values map[string]string) (*triage.Record, error) {
	// ENH-257 Decision 4: with --run the result is chosen from the committed
	// execution records (exactly as `gtms status --run` chooses it), not from the
	// local result contracts, so the two commands never disagree and the command
	// works on a fresh clone and after `gtms reset`.
	if run != "" {
		return classifyTriageForRun(projectRoot, testCaseID, value, summary, defect, framework, run, values)
	}
	// 0. ADR-024 (tc-af0ee202): triage classification writes a record attributed to
	// an identity and hashes that identity's spec, so it is a mutating consumer by
	// EFFECT even though it lives in a reader package. Refuse an Ambiguous or
	// Unprovable id BEFORE hashing the spec and before writing any triage record.
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	// ADR-024 s5: keep the resolved owner. Step 3 below hashes THIS spec. It used
	// to prove ownership here, discard the answer, and then ask
	// pipeline.ResolveTestCaseSpec to find the spec again -- a second, independent
	// identity decision on the write path of a record attributed to that identity.
	owner, oerr := snap.RequireOwner(testCaseID)
	if oerr != nil && !errors.Is(oerr, testcase.ErrOwnerNotFound) {
		return nil, oerr
	}

	// 1. Value must be configured.
	if _, ok := values[value]; !ok {
		return nil, fmt.Errorf("'%s' is not a configured triage value. Configured values: %s", value, sortedKeys(values))
	}

	// BUG-209 AC30: run the shared scanner before anything can change. A refused
	// entry cannot be attributed and may be the newest evidence for this test case,
	// so any refusal stops the classification (the global veto). A missing results
	// directory is not a refusal, and falls through to the normal step 4 message.
	scan := result.OpenScan(projectRoot)
	defer scan.Close()
	var refusalDiags IdentityDiagnostics
	refusalDiags.addResultsRefusals(refusalsFrom(scan))
	if err := incompleteReadErr(refusalDiags); err != nil {
		return nil, err
	}

	// 2. Resolve framework through wiring (ambiguity names candidates).
	resolvedFramework, err := resolveTriageFramework(projectRoot, scan, testCaseID, framework)
	if err != nil {
		return nil, err
	}
	framework = resolvedFramework

	// 3. Hash the resolved owner's spec. NotFound surfaces here, keeping the
	// existing "could not be found or read" wording for a missing spec.
	if owner == nil {
		return nil, fmt.Errorf("cannot classify '%s': its test-case specification could not be found or read: %w", testCaseID, oerr)
	}
	testcaseHash, err := pipeline.HashFile(owner.SpecAbs())
	if err != nil {
		return nil, fmt.Errorf("cannot classify '%s': its test-case specification could not be read: %w", testCaseID, err)
	}

	// 4. Select the latest terminal result for the pair. scanTerminalResultsForTC
	// loads every wiring record for the TC so the ENH-146 join ladder sees the
	// full sibling set (do not narrow it -- see the function's docstring).
	overlay, oErr := overlayForTCFromScan(projectRoot, scan, testCaseID)
	if oErr != nil {
		return nil, fmt.Errorf("scanning terminal results: %w", oErr)
	}
	hit, ok := overlay[overlayKey(testCaseID, framework)]
	if !ok {
		return nil, fmt.Errorf("no execution result is available to classify for '%s' (framework: %s). Run 'gtms execute %s' first.", testCaseID, framework, testCaseID)
	}

	// ENH-257 Decision 4: the note records the run of the result it classified
	// (the overlay hit's run, ENH-240), or no run when the result has none. The
	// note is stored under that run, so plain triage on two nights leaves two
	// notes (tc-1a00a6e5 step 5) and a no-run result keeps the top-level path.
	noteRun := hit.Run

	// Guard: if a record already exists, strict-read it first so a record with
	// an unsupported version or an unknown field blocks the overwrite rather
	// than being silently replaced (tc-fffa7eea step 11).
	path, err := triage.PathForRun(projectRoot, testCaseID, framework, noteRun)
	if err != nil {
		return nil, err
	}
	// BUG-187: Lstat, not Stat, so a symlink or DANGLING link at the target is
	// seen as PRESENT and strict-read (where triage.Read refuses it by name)
	// rather than reported absent -- os.Stat follows a link and reports a dangling
	// one as absent, which would skip this guard and let the writer run.
	//
	// Three outcomes, kept distinct. Only fs.ErrNotExist means "no record here,
	// go ahead and create one". Any OTHER error means GTMS could not determine
	// what is there, and an overwrite guard that cannot see its target must fail
	// closed rather than wave the writer through.
	switch _, statErr := os.Lstat(path); {
	case statErr == nil:
		if _, readErr := triage.Read(projectRoot, path); readErr != nil {
			return nil, readErr
		}
	case !errors.Is(statErr, fs.ErrNotExist):
		return nil, fmt.Errorf("cannot classify '%s' (framework: %s): the existing record could not be inspected: %w",
			testCaseID, framework, statErr)
	}

	// BUG-234: a terminal execute result may be `status: error` with no `result:`
	// (a Tier 1 non-zero exit without fail-exit-codes, a non-terminal Tier 2
	// contract, an unusable or invalid contract, a bad executed_at, or an async
	// execute that ended in error). Such a run reports no outcome, so there is
	// nothing to classify. Refuse here -- after the overwrite guard (so an
	// existing record this command meets, including the legacy empty
	// snapshot.result shape, is reported by name with its own diagnostic, AC7 /
	// tc-9502e2c1 step 2) and before any record is built or written, so nothing
	// is written (AC1). The latest hit is the one classified, so hit.Task names
	// the errored run even when an earlier run failed; the message never points
	// at that earlier result (Owner Decision 1, AC1-AC3). Refusing before the
	// record is built also keeps the success line from ever printing an empty
	// result (AC10).
	if strings.TrimSpace(hit.RawResult) == "" {
		return nil, fmt.Errorf("the latest execute for '%s' (framework: %s) errored and reported no result (task: %s); there is no outcome to classify. Have the adapter report a result -- for a command (Tier 1) adapter, declare fail-exit-codes so a failing exit is recorded as a result -- or execute '%s' again.", testCaseID, framework, hit.Task, testCaseID)
	}

	rec := &triage.Record{
		Version:      triage.SchemaVersion,
		TestCaseID:   testCaseID,
		Framework:    framework,
		Run:          noteRun,
		Status:       triage.StatusActive,
		Value:        value,
		Summary:      summary,
		Defect:       defect,
		ClassifiedAt: time.Now().UTC().Format(time.RFC3339),
		Snapshot: triage.Snapshot{
			Task:                 hit.Task,
			Result:               hit.RawResult,    // raw contract vocabulary (skip, not skipped)
			CompletedAt:          hit.RawCompleted, // handoff `completed` verbatim; empty -> omitted
			Artefact:             hit.Artefact,
			ArtefactHash:         hit.ArtefactHash, // handoff hash only; never wiring
			TestcaseHashAtTriage: testcaseHash,
		},
	}
	if _, err := triage.Write(projectRoot, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// classifyTriageForRun is the ENH-257 Decision 4 by-run classify path. It chooses
// the result from the committed execution records via the SAME LoadRunResults the
// by-run status view uses (AC4 parity), so it works with .gtms/results/ absent.
// It never reads a result contract.
//
// Precondition order:
//  0. the run name must satisfy the ENH-240 rule (invalid -> refuse, nothing written);
//  1. the value must be a configured key;
//  2. ownership must be uniquely proven and the spec readable (its hash is captured);
//  3. the execution records load cleanly (a broken record stops the command, naming
//     the file -- Decision 7); the run must be used somewhere (unknown run -> refuse);
//  4. the framework must resolve among the frameworks that have a result under the run
//     for this test case (none/ambiguous handled); that pair must have a result.
//
// Only then is any existing note strict-read (so an unreadable note blocks the
// overwrite) and the new version 2 run note written.
func classifyTriageForRun(projectRoot, testCaseID, value, summary, defect, framework, run string, values map[string]string) (*triage.Record, error) {
	// 0. Run-name rule (ENH-240). An invalid name is refused before anything is read.
	if err := runlabel.ValidateName(run); err != nil {
		return nil, err
	}

	// 1. Value must be configured.
	if _, ok := values[value]; !ok {
		return nil, fmt.Errorf("'%s' is not a configured triage value. Configured values: %s", value, sortedKeys(values))
	}

	// 2. ADR-024 ownership + spec hash. Resolve the owner before loading records so a
	// missing or ambiguous spec is reported the same way as the latest path.
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	owner, oerr := snap.RequireOwner(testCaseID)
	if oerr != nil && !errors.Is(oerr, testcase.ErrOwnerNotFound) {
		return nil, oerr
	}

	// 3. Load the committed execution records. A broken record stops the command
	// (Decision 7, *RunRecordError names the file); an unknown run is refused.
	rr, lerr := LoadRunResults(projectRoot, run)
	if lerr != nil {
		return nil, lerr
	}
	if !rr.Found() {
		return nil, fmt.Errorf("no result is recorded under run %q.", run)
	}

	// 4. Resolve the framework among those with a result under the run for this TC.
	resolvedFramework, ferr := resolveTriageFrameworkForRun(projectRoot, rr, testCaseID, framework, run)
	if ferr != nil {
		return nil, ferr
	}
	framework = resolvedFramework

	hit, ok := rr.overlay[overlayKey(testCaseID, framework)]
	if !ok {
		return nil, fmt.Errorf("no result is recorded for '%s' (framework: %s) under run %q.", testCaseID, framework, run)
	}

	// Spec hash (after ownership): a missing spec surfaces here with the shared wording.
	if owner == nil {
		return nil, fmt.Errorf("cannot classify '%s': its test-case specification could not be found or read: %w", testCaseID, oerr)
	}
	testcaseHash, herr := pipeline.HashFile(owner.SpecAbs())
	if herr != nil {
		return nil, fmt.Errorf("cannot classify '%s': its test-case specification could not be read: %w", testCaseID, herr)
	}

	// Overwrite guard on the per-run path: an unreadable existing note blocks the write.
	path, perr := triage.PathForRun(projectRoot, testCaseID, framework, run)
	if perr != nil {
		return nil, perr
	}
	switch _, statErr := os.Lstat(path); {
	case statErr == nil:
		if _, readErr := triage.Read(projectRoot, path); readErr != nil {
			return nil, readErr
		}
	case !errors.Is(statErr, fs.ErrNotExist):
		return nil, fmt.Errorf("cannot classify '%s' (framework: %s) under run %q: the existing record could not be inspected: %w",
			testCaseID, framework, run, statErr)
	}

	// ENH-263 Decision 9 / Decision 4: a record whose row marks result_reported: false
	// errored and reported no result, so there is nothing to classify. Refuse with the
	// same wording plain triage gives for such a run (BUG-234), naming the errored
	// execute, and write nothing. This REPLACES ENH-257 Decision 6 for records that
	// carry the marker. A record with result_reported: true (including an outcome of
	// error) and a record with no marker at all (written before this change, or by an
	// import) are still classifiable, as before. The refusal comes after the overwrite
	// guard, mirroring the plain-triage ordering, and before any record is built.
	if hit.ResultReported != nil && !*hit.ResultReported {
		return nil, fmt.Errorf("the latest execute for '%s' (framework: %s) errored and reported no result (task: %s); there is no outcome to classify. Have the adapter report a result -- for a command (Tier 1) adapter, declare fail-exit-codes so a failing exit is recorded as a result -- or execute '%s' again.", testCaseID, framework, hit.Task, testCaseID)
	}

	// An errored run under --run (outcome: error, with a reported result -- or with no
	// marker at all, a pre-ENH-263 or imported record) is classifiable (Decision 6):
	// the execution record stores the outcome the same way, so the BUG-234 empty-result
	// refusal -- which reads the result contract -- is NOT applied here. RawResult is
	// the record's raw outcome and is never empty for a readable record.
	rec := &triage.Record{
		Version:      triage.SchemaVersion,
		TestCaseID:   testCaseID,
		Framework:    framework,
		Run:          run,
		Status:       triage.StatusActive,
		Value:        value,
		Summary:      summary,
		Defect:       defect,
		ClassifiedAt: time.Now().UTC().Format(time.RFC3339),
		Snapshot: triage.Snapshot{
			Task:        hit.Task,
			Result:      hit.RawResult,
			CompletedAt: hit.RawCompleted,
			Artefact:    hit.Artefact,
			// ENH-263 Decision 11: a by-run note saves the execution record's own
			// artefact_hash when it has one (a script record), so the note says which
			// version of the test file the triaged result came from. A prime-path or
			// pre-ENH-263 record carries none, so the note saves none. It is still never
			// backfilled from wiring.
			ArtefactHash:         hit.ArtefactHash,
			TestcaseHashAtTriage: testcaseHash,
		},
	}
	if _, werr := triage.Write(projectRoot, rec); werr != nil {
		return nil, werr
	}
	return rec, nil
}

// resolveTriageFrameworkForRun resolves the framework for a by-run classification
// from the frameworks the by-run STATUS view would show a result for: the test case's
// CURRENTLY wired frameworks, plus manual when the run holds a manual result. It then
// keeps only those that actually have a result under the run (rr.overlay). It consults
// wiring and the loaded execution records, so it works with .gtms/results/ absent.
//
// REV-335 CODEX-002: taking candidates from the current wiring (not from every
// framework in rr.overlay) is what keeps a framework whose wiring was REMOVED from
// causing a false ambiguity or a stale inference -- status --run does not show such a
// framework, so triage --run must not offer it either.
//
// REV-336 CODEX-002: an EXPLICIT --framework is held to the SAME set. Returning it
// unchecked let `triage --run --framework <removed-fw>` classify a historical result
// that `status --run --framework <removed-fw>` would hide. So an explicit framework
// must be one of the candidates (current wiring plus manual) AND have a result under
// the run, or it is refused.
//
// With no framework given: zero candidates names the run, one is used, several is an
// ambiguity naming them.
func resolveTriageFrameworkForRun(projectRoot string, rr *RunRead, testCaseID, framework, run string) (string, error) {
	recs, err := wiring.FindAllForTC(projectRoot, testCaseID)
	if err != nil {
		return "", fmt.Errorf("reading wiring records: %w", err)
	}
	seen := make(map[string]bool)
	var candidates []string
	add := func(fw string) {
		fw = pathsafe.SanitizeControlChars(fw)
		if fw == "" || seen[fw] {
			return
		}
		// Only a framework with a result under the run is a candidate (it is what the
		// by-run view shows, and what the caller then classifies).
		if _, ok := rr.overlay[overlayKey(testCaseID, fw)]; !ok {
			return
		}
		seen[fw] = true
		candidates = append(candidates, fw)
	}
	for _, r := range recs {
		add(r.Framework)
	}
	// manual is a candidate only when the run holds a manual result (the add guard
	// enforces this); it never depends on local result contracts.
	add("manual")

	if framework != "" {
		// An explicit framework must be a current candidate with a result under the run,
		// so triage --run never classifies what status --run --framework would not show.
		for _, c := range candidates {
			if c == framework {
				return framework, nil
			}
		}
		return "", fmt.Errorf("no result is recorded for '%s' (framework: %s) under run %q, or that framework is not currently wired.",
			testCaseID, framework, run)
	}

	sort.Strings(candidates)
	switch len(candidates) {
	case 0:
		return "", fmt.Errorf("no result is recorded for '%s' under run %q.", testCaseID, run)
	case 1:
		return candidates[0], nil
	default:
		return "", fmt.Errorf("multiple frameworks have a result for '%s' under run %q (%s). Specify --framework.",
			testCaseID, run, strings.Join(candidates, ", "))
	}
}

// ResolveTriage marks an existing triage record resolved. It depends only on a
// valid test case ID and an existing record: no configuration, spec, wiring,
// automation record, handoff, artefact, or hash is consulted, so a fresh clone
// whose transient handoffs are absent can still close tracked classifications.
//
// With framework set, the exact record is selected. Without it, the sole record
// is resolved; multiple records require --framework, and no record is a clear
// error. Resolution is idempotent: an already-resolved record is returned
// unchanged (alreadyResolved=true) and the file is not rewritten, so repeated
// resolution is byte-for-byte stable.
func ResolveTriage(projectRoot, testCaseID, framework string, sel TriageSelect) (rec *triage.Record, alreadyResolved bool, err error) {
	path, err := selectTriageRecordPath(projectRoot, testCaseID, framework, sel)
	if err != nil {
		return nil, false, err
	}

	rec, err = triage.Read(projectRoot, path)
	if err != nil {
		return nil, false, err
	}

	if rec.Status == triage.StatusResolved {
		// Idempotent: leave the file byte-identical.
		return rec, true, nil
	}

	rec.Status = triage.StatusResolved
	rec.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
	if _, err := triage.Write(projectRoot, rec); err != nil {
		return nil, false, err
	}
	return rec, false, nil
}

// selectTriageRecordPath selects the on-disk path of exactly one triage record
// for (testCaseID, framework) using the shared selection rule, so the write
// surface (--resolve) and the read surface (--show) cannot diverge (ENH-201
// item 13):
//
//   - with framework: the exact record, active or resolved; a missing file is a
//     named no-record error naming the pair.
//   - without framework: the sole record; several records is an ambiguity error
//     naming the candidates (sorted, deterministic); none is a named no-record
//     error naming the test case.
//
// It reads no spec, wiring, or handoff -- selection is independent of execution
// evidence.
// TriageSelect chooses which note of a (test case, framework) the read/resolve
// surface targets (ENH-257 Decision 8). Run selects the note for that run; NoRun
// selects the note with no run name. Both empty/false means "the sole note"; with
// several notes and no selector the caller refuses (naming the choices). The CLI
// guarantees Run and NoRun are never both set.
type TriageSelect struct {
	Run   string
	NoRun bool
}

// selectTriageRecordPath selects the on-disk path of exactly one triage note for
// (testCaseID, framework) under the ENH-257 run selector, so the write surface
// (--resolve) and the read surface (--show) cannot diverge.
//
//   - sel.Run != "": the note for that run (per-run location).
//   - sel.NoRun: the note with no run name (top-level location).
//   - neither: the sole note; several notes is an ambiguity naming the runs (and
//     "(no run)"), or -- when no --framework was given and several frameworks have
//     notes -- the pre-ENH-257 "Specify --framework" ambiguity. None is a named
//     no-record error.
//
// Selection reads no spec, wiring, handoff or execution record -- it is a store
// lookup. The chosen path is then triage.Read, which validates identity, run and
// version.
func selectTriageRecordPath(projectRoot, testCaseID, framework string, sel TriageSelect) (string, error) {
	refs, listErr := triage.ListForTC(projectRoot, testCaseID)
	if listErr != nil {
		return "", listErr
	}

	matched := make([]triage.TCRecordRef, 0, len(refs))
	for _, r := range refs {
		if framework != "" && r.Framework != framework {
			continue
		}
		switch {
		case sel.NoRun:
			if r.Run != "" {
				continue
			}
		case sel.Run != "":
			if r.Run != sel.Run {
				continue
			}
		}
		matched = append(matched, r)
	}

	switch len(matched) {
	case 1:
		return matched[0].Path, nil
	case 0:
		return "", triageNoRecordError(testCaseID, framework, sel)
	default:
		return "", triageAmbiguityError(testCaseID, framework, matched)
	}
}

// triageNoRecordError names the missing note, qualified by whatever the caller
// selected, keeping the pre-ENH-257 wording when no run selector was used so
// existing assertions hold.
func triageNoRecordError(testCaseID, framework string, sel TriageSelect) error {
	switch {
	case sel.NoRun && framework != "":
		return fmt.Errorf("no triage record exists for '%s' (framework: %s) with no run.", testCaseID, framework)
	case sel.NoRun:
		return fmt.Errorf("no triage record exists for '%s' with no run.", testCaseID)
	case sel.Run != "" && framework != "":
		return fmt.Errorf("no triage record exists for '%s' (framework: %s) under run '%s'.", testCaseID, framework, pathsafe.SanitizeControlChars(sel.Run))
	case sel.Run != "":
		return fmt.Errorf("no triage record exists for '%s' under run '%s'.", testCaseID, pathsafe.SanitizeControlChars(sel.Run))
	case framework != "":
		return fmt.Errorf("no triage record exists for '%s' (framework: %s).", testCaseID, framework)
	default:
		return fmt.Errorf("no triage record exists for '%s'.", testCaseID)
	}
}

// triageAmbiguityError refuses when several notes match and no single one was
// selected. When no --framework was given and the notes span several frameworks,
// it keeps the pre-ENH-257 "Specify --framework" message (existing tests). Otherwise
// the ambiguity is across runs, so it names each run and "(no run)" and points at
// --run / --no-run. Framework and run labels come from repository filenames, so
// both are sanitized before display.
func triageAmbiguityError(testCaseID, framework string, matched []triage.TCRecordRef) error {
	fwSet := make(map[string]bool)
	for _, r := range matched {
		fwSet[r.Framework] = true
	}
	if framework == "" && len(fwSet) > 1 {
		frameworks := make([]string, 0, len(fwSet))
		for fw := range fwSet {
			frameworks = append(frameworks, pathsafe.SanitizeControlChars(fw))
		}
		sort.Strings(frameworks)
		return fmt.Errorf("multiple triage records exist for '%s' (%s). Specify --framework.",
			testCaseID, strings.Join(frameworks, ", "))
	}
	runs := make([]string, 0, len(matched))
	for _, r := range matched {
		if r.Run == "" {
			runs = append(runs, "(no run)")
		} else {
			runs = append(runs, pathsafe.SanitizeControlChars(r.Run))
		}
	}
	sort.Strings(runs)
	qual := ""
	if framework != "" {
		qual = fmt.Sprintf(" (framework: %s)", framework)
	}
	return fmt.Errorf("multiple triage notes exist for '%s'%s across runs: %s. Specify --run <name> or --no-run.",
		testCaseID, qual, strings.Join(runs, ", "))
}

// resolveTriageFramework resolves the framework for a classification. A given
// framework is returned as-is. When empty, it is auto-detected from the
// candidates for the TC: the wiring records PLUS the manual framework when proven
// manual execution evidence exists (BUG-193 Fix Direction rule 3). Zero
// candidates is a no-wiring error, one is used, and more than one is an ambiguity
// error naming every candidate (including manual) so the caller can pick with
// --framework.
//
// Manual is a candidate only on PROVEN execution evidence (a terminal manual
// execute handoff whose artefact proves out), never on the mere presence of a
// primed manual template -- a primed-only case therefore has no manual candidate
// and refuses like any un-executed pair.
func resolveTriageFramework(projectRoot string, scan *result.Scan, testCaseID, framework string) (string, error) {
	if framework != "" {
		return framework, nil
	}
	recs, err := wiring.FindAllForTC(projectRoot, testCaseID)
	if err != nil {
		return "", fmt.Errorf("reading wiring records: %w", err)
	}

	// Build the candidate set: wiring frameworks plus a proven manual claim.
	// Sanitize each (the wiring names are trimmed from repository filenames),
	// dedupe (a manual WIRING record and the manual claim must not double-list
	// "manual"), and sort for deterministic diagnostics.
	seen := make(map[string]bool)
	candidates := make([]string, 0, len(recs)+1)
	add := func(fw string) {
		fw = pathsafe.SanitizeControlChars(fw)
		if fw == "" || seen[fw] {
			return
		}
		seen[fw] = true
		candidates = append(candidates, fw)
	}
	for _, r := range recs {
		add(r.Framework)
	}
	if _, ok := manualClaimFromScan(projectRoot, scan, testCaseID); ok {
		add("manual")
	}
	sort.Strings(candidates)

	switch len(candidates) {
	case 0:
		// BUG-193 / REV-170 CLAUDE-002: name both routes to execution evidence.
		// The leading phrase is kept because sibling suites pin it; the manual
		// route is added so a primed-but-unexecuted manual case is not told to
		// automate.
		return "", fmt.Errorf("no wiring record found for '%s' and no manual execution recorded. Automate and execute the test case, or record a manual result with 'gtms execute %s --adapter manual-execute'.", testCaseID, testCaseID)
	case 1:
		return candidates[0], nil
	default:
		return "", fmt.Errorf("multiple frameworks exist for '%s' (%s). Specify --framework.",
			testCaseID, strings.Join(candidates, ", "))
	}
}

// sortedKeys renders the configured value keys as a comma-separated, sorted
// list for error messages.
func sortedKeys(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// insertion sort keeps this dependency-free and the sets are tiny.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j-1] > keys[j]; j-- {
			keys[j-1], keys[j] = keys[j], keys[j-1]
		}
	}
	return strings.Join(keys, ", ")
}
