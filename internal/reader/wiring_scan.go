package reader

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// CON-023 / ENH-145 / ENH-146:
//
// The reader's canonical automation-identity source is now wiring
// (gtms/automation/wiring/*.wiring.yaml) overlaid with the latest
// terminal handoffs (.gtms/results/*.handoff.yaml, status: complete or
// status: error only). Manual-only TCs (no wiring) surface via primed
// manual result templates (gtms/manual/records/*--manual.result.yaml).
//
// This file owns the new scan + overlay + build helpers. status.go,
// gaps.go, map.go all route through these.

// wiringScan returns wiring records keyed by test case ID. Delegates to
// the package-level wiringScanFn seam (defaultWiringScan in production).
func wiringScan(projectRoot string) (map[string][]*wiring.WiringRecord, error) {
	return wiringScanFn(projectRoot)
}

// defaultWiringScan is the production implementation backing wiringScan.
// Scans gtms/automation/wiring/ on disk.
func defaultWiringScan(projectRoot string) (map[string][]*wiring.WiringRecord, error) {
	return wiring.Scan(projectRoot)
}

// overlayHit captures the joined fields from the latest terminal result
// contract for one (testcase, framework) pair.
type overlayHit struct {
	Status string // "complete" | "error"
	Result string // "pass" | "fail" | "skipped" | "error" | ""
	// ExecutedAt is the time the test RAN as displayed (ENH-254): the handoff's
	// executed_at when present, else its completed (else created). It feeds
	// last_executed_here and the EXECUTE-line timestamp.
	ExecutedAt string
	// RecordedAt is when GTMS recorded the result (the handoff's completed). It feeds
	// last_recorded_here and the "loaded" marker, surfaced only when it differs from
	// ExecutedAt (ENH-254 Decision 5).
	RecordedAt  string
	ExecutedBy  string
	Environment string
	Run         string // ENH-240: run label of this result
	Notes       string
	NotesSpill  string
	Summary     string
	Artefact    string
	Attempts    int
	GitCommit   string
	GitBranch   string
	GitDirty    *bool
	Adapter     string // ENH-191: the adapter that produced this result

	// ENH-200 additive fields for triage snapshot capture. These are new and
	// must not change the meaning of the existing fields above (overlayHit is
	// shared with the status/gaps/map overlays). Triage reads these; the
	// status/gaps consumers ignore them.
	Task         string // handoff task ID (rc.Task)
	ArtefactHash string // handoff artefact-hash, or (ENH-263, --run) the execution record's artefact_hash; empty for a prime-path or pre-ENH-263 record
	RawResult    string // rc.Result verbatim: pass|fail|skip|error (NOT reader-normalised)
	RawCompleted string // rc.Completed verbatim (empty when the handoff omitted it)
	// ResultReported is the ENH-263 Decision-9 marker from a --run execution record's
	// result row: non-nil false means the run errored and reported no result, which
	// gtms triage --run refuses. Nil for a handoff-derived hit and for a record with no
	// marker (classified as before).
	ResultReported *bool

	// ENH-243: RunView marks a hit built by the --run reader from a committed
	// execution record, rather than a .gtms/results handoff. A RunView hit carries
	// only the fields a by-run view may show (Result, Summary, Run, Adapter and the
	// two times); Status, git_*, ExecutedBy, Environment and Notes are deliberately
	// left empty. buildPipelineEntry branches on it so the extra fields a handoff
	// carries are never surfaced under --run (Owner Decision 7).
	RunView bool

	// ENH-265: EvidenceCopyRel is the project-relative, forward-slash path of the
	// manual-result copy that belongs to this chosen execution record, derived from
	// the record's own name (Decision 2). It is set only on a manual RunView hit; a
	// handoff-derived overlay, or a non-manual framework, leaves it empty. The
	// evidence reader reads only this copy, and only for the result being shown
	// (Decision 9).
	EvidenceCopyRel string
}

// overlayKey is the canonical map key for the join.
func overlayKey(testCase, framework string) string {
	return testCase + "\x00" + framework
}

// scanTerminalResultsForTC loads every wiring record for one TC and runs
// the overlay scan with that scope. It exists because some single-TC
// reader paths (triage, single-TC status detail) need to consult the
// terminal overlay without scanning the whole project.
//
// Loading all wiring for the TC (rather than only the selected/known
// record) is necessary so the ENH-146 join ladder's "exactly one
// matching wiring" rule sees the TC's full sibling set. A narrower
// wiring set would let rung 4 (unambiguous adapter mapping) wrongly
// accept a frameworkless result against the singleton when two
// currently-existing wiring records for the TC share the same adapter.
func scanTerminalResultsForTC(projectRoot, testCaseID string) (map[string]overlayHit, resultsRefusals, error) {
	recs, err := wiring.FindAllForTC(projectRoot, testCaseID)
	if err != nil {
		return nil, resultsRefusals{}, err
	}
	// Delegate to the single canonical scanner so the wiring join AND the
	// BUG-193 proven-manual claim are applied exactly once, in one place. A
	// manual-only TC (recs empty) still reaches the scanner so its wiring-free
	// manual claim is merged; the scanner keys everything by (tc, framework), so
	// the extra project-wide manual keys it returns are simply not looked up here.
	wiringByTC := map[string][]*wiring.WiringRecord{}
	if len(recs) > 0 {
		wiringByTC[testCaseID] = recs
	}
	overlay, refusals := scanTerminalResults(projectRoot, wiringByTC)
	return overlay, refusals, nil
}

// overlayForTCFromScan is scanTerminalResultsForTC against a scan the caller holds.
func overlayForTCFromScan(projectRoot string, scan *result.Scan, testCaseID string) (map[string]overlayHit, error) {
	recs, err := wiring.FindAllForTC(projectRoot, testCaseID)
	if err != nil {
		return nil, err
	}
	wiringByTC := map[string][]*wiring.WiringRecord{}
	if len(recs) > 0 {
		wiringByTC[testCaseID] = recs
	}
	return overlayFromScan(projectRoot, scan, wiringByTC), nil
}

// resultsRefusals carries the BUG-209 refusals from one shared results-directory
// scan (result.OpenScan) up to the command, which folds them into its
// IdentityDiagnostics. Carrying them from the SAME scan the overlay uses is what
// keeps each command to a single scan of .gtms/results (AC22 / "once per scan").
type resultsRefusals struct {
	handoffs []*result.RefusedHandoffError
	dir      *result.RefusedDirError
}

// refusalsFrom extracts the refusals from an open scan (valid after Close -- they
// are plain error values).
func refusalsFrom(scan *result.Scan) resultsRefusals {
	r := resultsRefusals{dir: scan.DirRefusal}
	for _, ref := range scan.Refusals {
		r.handoffs = append(r.handoffs, ref.Err)
	}
	return r
}

// filterEntriesByRun returns the scan entries whose result contract carries the
// given run (wantRun=="" selects results with no run name). It is the ENH-257
// Decision 11 pre-filter: selecting "latest" over the filtered set yields the
// latest result WITHIN one run, so a no-run triage note is never compared with a
// named-run result and a named-run note is compared only with its own run.
func filterEntriesByRun(entries []result.ScanEntry, wantRun string) []result.ScanEntry {
	out := make([]result.ScanEntry, 0, len(entries))
	for _, e := range entries {
		if e.RC == nil {
			continue
		}
		if string(e.RC.Run) == wantRun {
			out = append(out, e)
		}
	}
	return out
}

// noRunOverlayForTC builds the latest NO-RUN result overlay for one test case
// (ENH-257 Decision 11), plus the BUG-209 refusals from the same scan so the
// caller keeps reporting them. It reuses the full ENH-146 join and the proven
// manual claim on the run-filtered entry set, so selection matches the normal
// overlay in every way except that named-run results are excluded.
func noRunOverlayForTC(projectRoot, testCaseID string) (map[string]overlayHit, resultsRefusals, error) {
	recs, err := wiring.FindAllForTC(projectRoot, testCaseID)
	if err != nil {
		return nil, resultsRefusals{}, err
	}
	wiringByTC := map[string][]*wiring.WiringRecord{}
	if len(recs) > 0 {
		wiringByTC[testCaseID] = recs
	}
	scan := result.OpenScan(projectRoot)
	defer scan.Close()
	filtered := filterEntriesByRun(scan.Entries, "")
	out := scanWiringTerminalResultsFrom(filtered, wiringByTC)
	out = mergeManualClaims(out, buildManualClaimsFrom(projectRoot, filtered, testCaseID))
	return out, refusalsFrom(scan), nil
}

// noRunOverlay builds the project-wide latest NO-RUN result overlay for the bulk
// triage list (ENH-257 Decision 11), plus the BUG-209 refusals from the same scan.
func noRunOverlay(projectRoot string, wiringByTC map[string][]*wiring.WiringRecord) (map[string]overlayHit, resultsRefusals) {
	scan := result.OpenScan(projectRoot)
	defer scan.Close()
	filtered := filterEntriesByRun(scan.Entries, "")
	out := scanWiringTerminalResultsFrom(filtered, wiringByTC)
	out = mergeManualClaims(out, buildManualClaimsFrom(projectRoot, filtered, ""))
	return out, refusalsFrom(scan)
}

// scanTerminalResults walks .gtms/results/ and returns the latest
// terminal EXECUTE handoff per (testcase, framework). Non-terminal
// handoffs (status: pending, in-progress) are excluded, and so are
// non-execute commands: gtms automate/create/prime also write terminal
// (complete/error) handoffs, but only `command: execute` results may
// overlay the execute columns (BUG-124). CON-023 / ENH-146
// terminal-handoff discipline.
//
// Each result file is joined to a currently existing wiring record
// using the ENH-146 join precedence ladder (Pin the join precedence):
//
//  1. Explicit `framework` on the result: keep iff (target + framework)
//     resolves to a currently existing wiring record. Otherwise excluded
//     as orphan (Edge Case 5).
//  2. Else `target + artefact-hash` matches exactly one currently
//     existing wiring record → use that framework.
//  3. Else `target + artefact` path matches exactly one currently
//     existing wiring record → use that framework.
//  4. Else unambiguous adapter-to-framework mapping (the TC has exactly
//     one wiring record whose `adapter:` equals the result's adapter) →
//     use that framework.
//  5. Else exclude the result from the overlay.
//
// The reader never guesses: a result overlays a wiring record only when
// the join resolves to exactly one currently existing wiring record. A
// stale or missing-artefact wiring record still counts as "currently
// existing" for join purposes — currency-tier classification is the
// picker's concern, not the overlay's.
//
// "Latest" uses Completed (RFC3339) when set, falling back to Created.
// On a Completed-stamp tie (two terminal handoffs for the same
// (target, framework) written within the same RFC3339 second — common on
// fast CI runners where a re-execute follows the original within one
// wall-clock second), the file's mtime breaks the tie. Filesystem mtime
// is sub-second on every supported platform (ext4 ns, NTFS 100 ns), so
// the genuinely-later handoff wins deterministically. Without this
// tiebreaker, `os.ReadDir` iteration order picks the winner, which on
// ext4 is non-deterministic and causes a passing re-execute to render
// as Error on the dashboard. Bad files are skipped silently; the reader
// must not blind itself to the rest because one handoff is malformed.
func scanTerminalResults(projectRoot string, wiringByTC map[string][]*wiring.WiringRecord) (map[string]overlayHit, resultsRefusals) {
	// BUG-209: the SINGLE results-directory scan for the whole command. Every
	// handoff is read once through the no-follow handle; unsafe leaves become
	// refusals (not rows) and an escaping directory is refused, and those are
	// returned for the command to report. No os.ReadDir of .gtms/results remains.
	scan := result.OpenScan(projectRoot)
	defer scan.Close()
	return overlayFromScan(projectRoot, scan, wiringByTC), refusalsFrom(scan)
}

// overlayFromScan builds the terminal-result overlay from an open scan.
//
// The wiring join is skipped when the project has no wiring (every result would be an
// overlay orphan). BUG-193: the proven-manual claim is wiring-free, so it is merged
// AFTER regardless of wiring.
func overlayFromScan(projectRoot string, scan *result.Scan, wiringByTC map[string][]*wiring.WiringRecord) map[string]overlayHit {
	out := scanWiringTerminalResultsFrom(scan.Entries, wiringByTC)
	out = mergeManualClaims(out, buildManualClaimsFrom(projectRoot, scan.Entries, ""))
	if len(out) == 0 {
		return nil
	}
	return out
}

// scanWiringTerminalResults is the ENH-146 wiring join: it walks .gtms/results/
// and returns the latest terminal EXECUTE handoff per (testcase, framework) that
// joins to a currently existing wiring record. It is the wiring-only half of
// scanTerminalResults; BUG-193's wiring-free manual claim is layered on top by
// the caller. Returns an empty map when the project has no wiring.
func scanWiringTerminalResultsFrom(scanEntries []result.ScanEntry, wiringByTC map[string][]*wiring.WiringRecord) map[string]overlayHit {
	if len(wiringByTC) == 0 {
		return nil
	}

	type stamped struct {
		cand resulttime.Candidate // ENH-254: the shared-rule candidate for this result
		hit  overlayHit
	}
	by := make(map[string]stamped)

	for _, e := range scanEntries {
		rc := e.RC
		if rc == nil {
			continue
		}
		// BUG-130 structural guard: only terminal execute contracts may
		// overlay the execute columns. Non-execute commands (automate/
		// create/prime) also write terminal handoffs via the shared
		// invoker path; without this gate an automate-success handoff
		// renders as a false-green EXECUTE pass (BUG-124). Manual
		// results route through `gtms execute --adapter manual-execute`
		// (command: execute), so they are preserved.
		if !result.IsTerminalExecuteContract(rc) {
			continue
		}
		framework := resolveOverlayFramework(rc, wiringByTC[rc.Target])
		if framework == "" {
			// No unique currently existing wiring record — result is an
			// orphan in the overlay sense. Excluded per ENH-146 §"Pin
			// the join precedence".
			continue
		}
		// ENH-254: the time the test ran for display (executed_at when present, else
		// completed, else created); the recorded time is completed. Selection uses the
		// shared Candidate/More rule, compared as instants -- never text, never mtime.
		timeRan := string(rc.ExecutedAt)
		if timeRan == "" {
			timeRan = rc.Completed
			if timeRan == "" {
				timeRan = rc.Created
			}
		}
		isPass := rc.Status == "complete" && rc.Result == "pass"
		cand := resulttime.NewCandidate(string(rc.ExecutedAt), rc.Completed, rc.Created, isPass, rc.Task)
		key := overlayKey(rc.Target, framework)
		readerResult := rc.Result
		if readerResult == "skip" {
			readerResult = "skipped"
		}
		hit := overlayHit{
			Status:      rc.Status,
			Result:      readerResult,
			ExecutedAt:  timeRan,
			RecordedAt:  rc.Completed,
			ExecutedBy:  rc.ExecutedBy,
			Environment: rc.Environment,
			Run:         string(rc.Run), // ENH-240
			Notes:       rc.Log,
			NotesSpill:  rc.NotesSpill,
			Summary:     rc.Summary,
			Artefact:    rc.Artefact,
			Attempts:    rc.Attempts,
			GitCommit:   rc.GitCommit,
			GitBranch:   rc.GitBranch,
			GitDirty:    rc.GitDirty,
			Adapter:     rc.Adapter, // ENH-191: carry the actual runner
			// ENH-200: raw provenance for triage snapshot capture. RawResult
			// keeps the contract vocabulary (skip, not skipped); RawCompleted
			// is the handoff's `completed` verbatim so triage can omit
			// snapshot.completed_at when the handoff never supplied one.
			Task:         rc.Task,
			ArtefactHash: rc.ArtefactHash,
			RawResult:    rc.Result,
			RawCompleted: rc.Completed,
		}
		prev, ok := by[key]
		if !ok || resulttime.More(cand, prev.cand) {
			by[key] = stamped{cand: cand, hit: hit}
		}
	}

	if len(by) == 0 {
		return nil
	}
	out := make(map[string]overlayHit, len(by))
	for k, v := range by {
		out[k] = v.hit
	}
	return out
}

// resolveOverlayFramework runs the ENH-146 join precedence ladder against
// the wiring records currently on disk for one TC. Returns the framework
// name to overlay this result against, or "" to exclude it.
//
// tcWiring is the set of currently existing wiring records for the
// result's TC (nil/empty → the TC has no wiring; the result is an orphan
// regardless of which ladder rung the caller would have tried).
func resolveOverlayFramework(rc *result.ResultContract, tcWiring []*wiring.WiringRecord) string {
	if rc == nil || len(tcWiring) == 0 {
		return ""
	}

	// Rung 1: explicit framework, verified against currently existing wiring.
	if rc.Framework != "" {
		for _, w := range tcWiring {
			if w.Framework == rc.Framework {
				return rc.Framework
			}
		}
		// Explicit framework, but no matching wiring → orphan. Don't fall
		// through to subsequent rungs (the user/adapter has told us which
		// framework this result belongs to and the wiring is gone).
		return ""
	}

	// Rung 2: unique target+artefact-hash match.
	// ENH-151: pending hashes must never be used as join keys. A result
	// carrying "pending" (defensive — should not occur) or a wiring record
	// with "pending" artefact-hash must not match on this rung.
	if rc.ArtefactHash != "" && !wiring.IsPendingArtefactHash(rc.ArtefactHash) {
		if fw, ok := uniqueWiringFramework(tcWiring, func(w *wiring.WiringRecord) bool {
			return !wiring.IsPendingArtefactHash(w.ArtefactHash) && w.ArtefactHash == rc.ArtefactHash
		}); ok {
			return fw
		}
	}

	// Rung 3: unique target+artefact path match.
	if rc.Artefact != "" {
		if fw, ok := uniqueWiringFramework(tcWiring, func(w *wiring.WiringRecord) bool {
			return w.Artefact == rc.Artefact
		}); ok {
			return fw
		}
	}

	// Rung 4: unambiguous adapter mapping for this TC.
	if rc.Adapter != "" {
		if fw, ok := uniqueWiringFramework(tcWiring, func(w *wiring.WiringRecord) bool {
			return w.Adapter == rc.Adapter
		}); ok {
			return fw
		}
	}

	// Rung 5: exclude.
	return ""
}

// uniqueWiringFramework returns the framework of the single wiring record
// in tcWiring that satisfies `match`. Returns ("", false) when zero or
// multiple records match — the caller falls through to the next rung.
func uniqueWiringFramework(tcWiring []*wiring.WiringRecord, match func(*wiring.WiringRecord) bool) (string, bool) {
	var found *wiring.WiringRecord
	for _, w := range tcWiring {
		if !match(w) {
			continue
		}
		if found != nil {
			// Ambiguous — multiple wiring records match. The ladder rule
			// is "exactly one"; ambiguity falls through to the next rung.
			return "", false
		}
		found = w
	}
	if found == nil {
		return "", false
	}
	return found.Framework, true
}

// BUG-193: proven-manual claim.
//
// A manual-only test case is wiring-free by design (CON-023), so the ENH-146
// wiring join above can never surface its execution result. The manual claim
// closes that gap WITHOUT inventing wiring: it admits the manual framework's
// latest terminal execute handoff into the overlay only when that handoff's
// artefact can be PROVEN to be the canonical in-project manual result file for
// the same (test case, framework: manual) pair. The durable execution file is
// never consulted -- it corroborates but does not authorise (BUG-193 Evidence
// authority). This lives in wiring_scan.go, the one file allowed to walk
// .gtms/results/, so triage inherits exactly one result-selection mechanism.

// mergeManualClaims folds proven manual claims into an existing overlay with
// ADD-IF-ABSENT semantics: a genuine manual WIRING record's join (resolveOverlay
// Framework rung 1) already keyed overlayKey(tc,"manual") and must win, so the
// synthesized claim only fills a key the wiring join left empty. Never weakens
// the orphan rule for any other framework -- a non-manual handoff is never a
// manual claim.
func mergeManualClaims(out, manual map[string]overlayHit) map[string]overlayHit {
	if len(manual) == 0 {
		return out
	}
	if out == nil {
		out = make(map[string]overlayHit, len(manual))
	}
	for k, v := range manual {
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return out
}

// buildManualClaims walks .gtms/results/ for terminal manual execute handoffs and
// returns the latest proven manual claim per test case, keyed overlayKey(tc,
// "manual"). When tcFilter is non-empty only that test case is considered.
//
// A handoff yields a claim only when it names framework: manual, is a terminal
// execute contract, and its artefact proves out via manualArtefactProven. The
// claim copies the handoff's Task, RawResult, RawCompleted, Artefact and
// ArtefactHash verbatim so triage snapshots the selected execution, not the
// editable manual template. "Latest" uses Completed (RFC3339) falling back to
// Created, with filesystem mtime breaking an equal-second tie -- identical to the
// wiring join's rule.
func buildManualClaimsFrom(projectRoot string, scanEntries []result.ScanEntry, tcFilter string) map[string]overlayHit {
	type stamped struct {
		cand resulttime.Candidate
		hit  overlayHit
	}
	by := make(map[string]stamped)

	for _, e := range scanEntries {
		rc := e.RC
		if rc == nil {
			continue
		}
		// framework: manual is the authority (BUG-193): the adapter NAME
		// manual-execute is never treated as a framework, so the handoff's
		// framework field -- corrected from the manual template to "manual" -- is
		// what admits the claim.
		if rc.Framework != "manual" {
			continue
		}
		if !result.IsTerminalExecuteContract(rc) {
			continue
		}
		if tcFilter != "" && rc.Target != tcFilter {
			continue
		}
		if !manualClaimAdmissible(e.Base, rc) {
			continue
		}
		if !manualArtefactProven(projectRoot, rc) {
			continue
		}
		timeRan := string(rc.ExecutedAt)
		if timeRan == "" {
			timeRan = rc.Completed
			if timeRan == "" {
				timeRan = rc.Created
			}
		}
		isPass := rc.Status == "complete" && rc.Result == "pass"
		cand := resulttime.NewCandidate(string(rc.ExecutedAt), rc.Completed, rc.Created, isPass, rc.Task)
		readerResult := rc.Result
		if readerResult == "skip" {
			readerResult = "skipped"
		}
		hit := overlayHit{
			Status:       rc.Status,
			Result:       readerResult,
			ExecutedAt:   timeRan,
			RecordedAt:   rc.Completed,
			Adapter:      rc.Adapter,
			Artefact:     rc.Artefact,
			Run:          string(rc.Run), // ENH-240 CODEX-005: carry run for the manual entry
			Environment:  rc.Environment, // ENH-249 T1: carry environment for the manual/agent entry (plain view + folder/map JSON)
			Task:         rc.Task,
			ArtefactHash: rc.ArtefactHash,
			RawResult:    rc.Result,
			RawCompleted: rc.Completed,
		}
		key := overlayKey(rc.Target, "manual")
		prev, ok := by[key]
		if !ok || resulttime.More(cand, prev.cand) {
			by[key] = stamped{cand: cand, hit: hit}
		}
	}

	if len(by) == 0 {
		return nil
	}
	out := make(map[string]overlayHit, len(by))
	for k, v := range by {
		out[k] = v.hit
	}
	return out
}

// manualArtefactProven reports whether rc's artefact is the canonical in-project
// manual result file for rc's test case: the exact pair path
// <parent>/manual/records/<tc>--manual.result.yaml, present as a regular file
// (not a directory and not a symlink), parseable as YAML, and whose body
// identifies the same test case and framework: manual. Any other artefact --
// out-of-project, a different test case, a directory, malformed, a non-manual
// body, a byte-identical copy at a non-canonical path, or a symlink -- fails the
// proof (BUG-193 verification item 8 / tc-c78c0008).
func manualArtefactProven(projectRoot string, rc *result.ResultContract) bool {
	if rc == nil || rc.Target == "" {
		return false
	}
	// REV-170 CLAUDE-003: the target comes from handoff YAML. Refuse separators,
	// dot segments and control characters BEFORE it is joined into a path, so a
	// crafted target cannot steer the proof outside the records directory.
	if err := pathsafe.ValidateFilenameComponent(rc.Target, "handoff target"); err != nil {
		return false
	}
	recordsDir := filepath.ToSlash(filepath.Join(layout.Current().Manual, "records")) + "/"
	canonicalRel := filepath.ToSlash(filepath.Join(layout.Current().Manual, "records", rc.Target+"--manual.result.yaml"))
	if !strings.HasPrefix(canonicalRel, recordsDir) || filepath.ToSlash(rc.Artefact) != canonicalRel {
		return false
	}
	// Lstat the LEXICAL path (not Stat) so a symlink at the canonical leaf is
	// seen as a link and refused; IsRegular() also refuses a directory and a
	// missing file.
	lexical := filepath.Join(projectRoot, filepath.FromSlash(canonicalRel))
	fi, statErr := os.Lstat(lexical)
	if statErr != nil || !fi.Mode().IsRegular() {
		return false
	}
	// REV-170 CODEX-003: an ancestor symlink or junction (e.g. manual/records
	// pointing outside the project) passes the leaf Lstat, so resolve the
	// candidate through the shared containment boundary and read only the
	// canonical in-project target it yields.
	abs, _, resolveErr := pathsafe.ResolveUnderRoot(projectRoot, canonicalRel)
	if resolveErr != nil {
		return false
	}
	mr, parseErr := parseManualResultFile(abs)
	if parseErr != nil || mr == nil {
		return false
	}
	return mr.TestCaseID == rc.Target && mr.Framework == "manual"
}

// manualClaimAdmissible is the REV-170 CODEX-002 provenance gate for a manual
// handoff, applied ONLY on the manual-claim path so wired-framework authority
// is untouched. A claim is admitted only when every value that will be copied
// into a triage snapshot or printed by the classification is classifiable and
// format-safe: a non-empty result in the contract vocabulary, a non-empty
// filename-safe task that agrees with the handoff filename, a completed stamp
// that is empty or RFC3339, and an artefact hash that is empty or free of
// separators and control characters.
func manualClaimAdmissible(fileName string, rc *result.ResultContract) bool {
	if rc == nil {
		return false
	}
	if rc.Result == "" || result.Validate(rc) != nil {
		return false
	}
	if pathsafe.ValidateFilenameComponent(rc.Task, "handoff task") != nil {
		return false
	}
	if fileName != rc.Task+".handoff.yaml" {
		return false
	}
	if rc.Completed != "" {
		if _, err := time.Parse(time.RFC3339, rc.Completed); err != nil {
			return false
		}
	}
	if rc.ArtefactHash != "" && pathsafe.ValidateFilenameComponent(rc.ArtefactHash, "artefact hash") != nil {
		return false
	}
	return true
}

// manualClaimFromScan returns the proven manual claim for one test case, or
// (zero, false). Used by triage framework inference (resolveTriageFramework) so
// proven manual evidence is a first-class candidate alongside wiring frameworks.
func manualClaimFromScan(projectRoot string, scan *result.Scan, testCaseID string) (overlayHit, bool) {
	claims := buildManualClaimsFrom(projectRoot, scan.Entries, testCaseID)
	hit, ok := claims[overlayKey(testCaseID, "manual")]
	return hit, ok
}

// manualRecord captures the parsed contents of one
// gtms/manual/records/*--manual.result.yaml file plus the drift fields
// surfaced under ENH-117.
type manualRecord struct {
	TestCaseID            string
	TestCaseHash          string
	Framework             string
	Result                string // "pass" | "fail" | "skipped" | "" (primed but not run)
	Run                   string // ENH-253: the live file's run label verbatim (unnormalised), for the unknown-state run-compatibility rule
	DriftDetected         bool
	DriftDetectedAt       string
	TestCaseHashAtExecute string
	ArtefactPath          string // project-relative path to the manual result file
}

// scanManualByTC returns parsed manual result records keyed by TC ID.
// Manual TCs may not exist; missing dir returns nil. Files that fail
// to parse are silently skipped.
func scanManualByTC(projectRoot string) map[string]*manualRecord {
	dir := filepath.Join(projectRoot, layout.Current().Manual, "records")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	out := make(map[string]*manualRecord)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "--manual.result.yaml") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		mr, err := parseManualResultFile(path)
		if err != nil {
			continue
		}
		if mr.TestCaseID == "" {
			continue
		}
		out[mr.TestCaseID] = &manualRecord{
			TestCaseID:            mr.TestCaseID,
			TestCaseHash:          mr.TestCaseHash,
			Framework:             "manual",
			Result:                normaliseManualResult(mr.Result),
			Run:                   mr.Run,
			DriftDetected:         mr.DriftDetected,
			DriftDetectedAt:       mr.DriftDetectedAt,
			TestCaseHashAtExecute: mr.TestCaseHashAtExecute,
			ArtefactPath:          filepath.ToSlash(filepath.Join(layout.Current().Manual, "records", e.Name())),
		}
	}
	return out
}

// manualExecutionLastRunAt joins a manual pipeline entry to the canonical
// committed execution timestamp needed by BUG-044's recordSupersedes
// reconciliation (BUG-162 Symptom B). The manual result FILE deliberately
// carries no timestamp (CON-020 4-field contract), so the run-at is recovered
// from gtms/execution/*.results.yaml -- which, unlike the .gtms/results/
// handoffs, is COMMITTED and therefore survives the fresh-checkout scenario
// that makes Symptom B routine.
//
// It returns the newest trustworthy `completed_at` for the TC, canonicalized to
// whole-second UTC "Z" (see the return statement for why), or "" when no
// trustworthy candidate exists (leaving LastRunAt empty so the existing
// conservative error-task-wins path stays in force).
//
// Contract (BUG-162 PRP decisions log B1-B6):
//   - Candidate identity (B1): a results file is a candidate only if it holds a
//     row whose tc_id == tcID, its framework (file-level or that row's) is
//     "manual", and that row's outcome (normalised skip->skipped) equals
//     normalisedOutcome (the current manual result file's outcome).
//   - Validation (B2): the candidate must also have a completed_at that parses
//     as RFC3339. A file that fails to parse or fails any check is skipped
//     individually; the scan CONTINUES to older candidates.
//   - Ordering (B3/B4): candidates are ranked by PARSED completed_at, newest
//     wins. Never filesystem mtime.
//   - Tie-break (B5): equal completed_at -> the greatest-lexical FILENAME wins
//     (embeds the task id; machine-independent, unlike mtime).
//
// ENH-240 CODEX (cycle-3 refix): it also returns the top-level run label of the winning
// committed execution record. That record carries the EFFECTIVE run the execution was
// filed under (Owner Decision 3 rows 1-4 and --reassign-run) -- so a result file with no
// run executed with --run b reports b here, which the result FILE would not. It is
// committed, so a fresh clone has it. "" when no matching record exists (show no run).
//
// ENH-254: the winner is now chosen by the shared latest-by-time-ran rule
// (resulttime.More) over the committed records -- the time the test ran (a row's
// executed_at when present, else its completed_at), then the recorded time, then the
// non-pass-over-pass level (a no-op here since all candidates share one outcome), then the
// greatest task ID. It also returns the winning row's executed_at (the time the test ran, ""
// when none was supplied) so a loaded manual result can show both times and the "loaded"
// marker (AC18). runAt stays the canonicalized recorded time (completed_at) so the
// recordSupersedes chronology is unchanged.
// BUG-253: the body now lives on the per-command index (primeRecordIndex.lastRunAt),
// which reads only tcID's own records by file name instead of scanning the whole
// execution folder. This standalone form builds a one-off index and keeps the direct
// signature for the BUG-162 tests; folder and single-test-case views pass a shared
// index to buildPipelineEntry, so the directory is listed once per command.
func manualExecutionLastRunAt(projectRoot, tcID, normalisedOutcome string) (runAt, run, execAt, env string) {
	return newPrimeRecordIndex(projectRoot).lastRunAt(tcID, normalisedOutcome)
}

type manualResultFM struct {
	TestCaseID            string `yaml:"test_case_id"`
	TestCaseHash          string `yaml:"test_case_hash"`
	Framework             string `yaml:"framework"`
	Result                string `yaml:"result"`
	// Run is the live manual result file's run label (ENH-253): used to decide
	// whether an execution record under some run could be this file's record (the
	// `unknown` state's run-compatibility rule, Decision 2). A file with no `run:`
	// line is compatible with a record under any run or none.
	Run                   string `yaml:"run"`
	DriftDetected         bool   `yaml:"drift-detected"`
	DriftDetectedAt       string `yaml:"drift-detected-at"`
	TestCaseHashAtExecute string `yaml:"test_case_hash_at_execute"`
}

func parseManualResultFile(path string) (*manualResultFM, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var fm manualResultFM
	if err := yamldecode.Unmarshal(data, &fm); err != nil {
		return nil, err
	}
	return &fm, nil
}

// normaliseManualResult maps the manual result file's `result:` to the
// reader vocabulary (legacy: "skipped" rather than "skip", and "" stays
// "" so deriveManualCoverage classifies as "prepared").
func normaliseManualResult(r string) string {
	switch r {
	case "skip":
		return "skipped"
	default:
		return r
	}
}

// buildPipelineEntry assembles the ENH-146 pinned PipelineEntry shape
// for one TC. It populates both the new JSON-visible fields
// (Wired, ManualReady, SelectedFramework, Frameworks[]) and the
// legacy Go-internal carriers (AutomateStatus, ExecuteStatus, etc.)
// that the CLI table formatter still consumes.
func buildPipelineEntry(
	projectRoot string,
	tc testCaseFrontmatter,
	wiringRecs []*wiring.WiringRecord,
	overlay map[string]overlayHit,
	manual *manualRecord,
	defaultFramework string,
	strictFramework bool,
	runMode bool,
	// primeIdx is the optional per-command index of gtms/execution (ENH-170
	// peer-review advisory): a multi-test-case view passes one so the directory is
	// listed once per command, not once per test case. Omitted (or nil) on the
	// single-test-case path, where applyRunKinds builds a one-off index; behaviour is
	// identical either way. Variadic so the pre-existing 8-argument call sites (the
	// runview review tests, run-mode callers that never consult it) compile unchanged.
	primeIdx ...*primeRecordIndex,
) PipelineEntry {
	entry := PipelineEntry{
		TestCaseID:     tc.ID,
		Slug:           deriveSlug(tc),
		Title:          tc.Title,
		CreateStatus:   deriveCreateStatus(tc),
		AutomateStatus: "none",
		ExecuteStatus:  "none",
		LastResult:     "none",
	}

	// BUG-253: the shared per-command index of gtms/execution (nil on the 8-argument
	// callers). lookupLastRunAt reads only tc.ID's own records through it, so the
	// execution folder is listed once per command and each record opened at most once
	// across the (up to two) time/run joins and the ENH-170 match. When no index is
	// supplied (never on the non-run path in production), it falls back to a one-off.
	var idx *primeRecordIndex
	if len(primeIdx) > 0 {
		idx = primeIdx[0]
	}
	lookupLastRunAt := func(outcome string) (string, string, string, string) {
		if idx != nil {
			return idx.lastRunAt(tc.ID, outcome)
		}
		return manualExecutionLastRunAt(projectRoot, tc.ID, outcome)
	}
	// REV-273: carry the EXPLICITLY requested framework so applyTaskStatus can
	// distinguish a manual view from an unmatched non-manual view. A request is
	// explicit only under strictFramework; defaultFramework on its own (the
	// non-strict default view) is not a request. Set here so every caller
	// (status, detail, map) gets it through the one shared builder.
	if strictFramework {
		entry.RequestedFramework = defaultFramework
	}

	// Classify every wiring record so the picker can rank them. ENH-205: hash the
	// spec via the proven owner path already carried on tc.SourceFile (set by the
	// snapshot for migrated reads, by scanTestCases for legacy reads, by the
	// resolved owner for detail) rather than resolving the spec by filename walk
	// per record. This removes the per-record legacy resolver from the shared
	// entry-builder, so status/map/detail no longer reach it through here.
	classifications := make([]Classification, len(wiringRecs))
	for i, w := range wiringRecs {
		classifications[i] = classifyWiringForSpec(projectRoot, tc.SourceFile, w)
	}

	// Render per-framework entries (in lexical order for deterministic JSON).
	frameworks := make([]FrameworkEntry, 0, len(wiringRecs))
	for i, w := range wiringRecs {
		c := classifications[i]
		// BUG-102: derive bootstrap state from artefact-hash sentinel.
		bootstrap := "ready"
		if wiring.IsPendingArtefactHash(w.ArtefactHash) {
			bootstrap = "pending"
		}
		fe := FrameworkEntry{
			Framework:       w.Framework,
			Wired:           true,
			WiringDrift:     driftLabel(c),
			ArtefactPresent: c.ArtefactPresent,
			Artefact:        w.Artefact,
			WiringBootstrap: bootstrap,
			WiredAdapter:    w.Adapter, // ENH-191: wiring-derived provenance
		}
		if hit, ok := overlay[overlayKey(w.TestCase, w.Framework)]; ok {
			applyOverlayHitToFramework(&fe, hit)
		}
		frameworks = append(frameworks, fe)
	}
	// Sort frameworks lexically for deterministic JSON output.
	sortFrameworksByName(frameworks)
	entry.Frameworks = frameworks
	entry.Wired = len(wiringRecs) > 0

	// BUG-127: a recorded manual/prime result is first-class regardless of
	// wiring. ManualReady is a per-TC signal keyed on the presence of a manual
	// result file, NOT on the TC being un-wired -- a primed+executed result on a
	// case that later graduates to automate must still surface.
	entry.ManualReady = manual != nil

	// ENH-243: under --run a manual result comes from the committed execution
	// records, not the manual result file (Owner Decision 2). manualRunHit is that
	// record's run overlay hit, when the run has a manual result for this TC. The
	// automate/create state below still comes from the manual file (Owner Decision 7:
	// create and automate state is unchanged by --run), while the result fields are
	// taken from manualRunHit. When the file is gone (a fresh clone, or the tester
	// deleted it) but the run has a manual record, entry.ManualReady is still set from
	// that record so the manual result remains visible.
	var manualRunHit *overlayHit
	if runMode {
		if h, ok := overlay[overlayKey(tc.ID, "manual")]; ok && h.RunView {
			hit := h
			manualRunHit = &hit
			entry.ManualReady = true
		}
	}

	// BUG-127 / BUG-206: model the manual result as a first-class
	// FrameworkEntry so it is visible in --json and selectable via
	// --framework manual (frameworks[] is otherwise built only from wiring
	// records). BUG-127 added this for WIRED cases; BUG-206 extends it to
	// manual-only (unwired) cases per the binding JSON state table, replacing
	// ENH-146's "empty frameworks[] whenever wired:false" rule. The row shape
	// is Owner Decision 7: Wired:false, the manual artefact, and the recorded
	// outcome -- no provenance or timestamp fields. The legacy carriers below
	// still populate the text renderer for the manual-only case.
	// DUP GUARD: a manual WIRING record (CON-023 Edge Case 1) already produced a
	// Framework=="manual" entry via the wiringRecs loop above; do not add a second.
	// ENH-243: under --run the entry is synthesized when the manual FILE exists
	// (automate state) OR the run carries a manual record (manualRunHit, e.g. after
	// the file was deleted). The result fields come from manualRunHit (Owner
	// Decision 7); none means "not run".
	if manual != nil || manualRunHit != nil {
		hasManual := false
		for _, fe := range entry.Frameworks {
			if fe.Framework == "manual" {
				hasManual = true
				break
			}
		}
		if !hasManual {
			me := FrameworkEntry{
				Framework: "manual",
				Wired:     false, // synthesized result-file entry, not a wiring record
			}
			if manual != nil {
				me.Artefact = manual.ArtefactPath
				me.ArtefactPresent = true // scanManualByTC parsed the file, so it exists
			}
			if runMode {
				// Result fields from the run record only (Owner Decision 7); applyOverlay
				// HitToFramework on a RunView hit leaves out status/git/env/log. No hit ->
				// not run (no result fields).
				if manualRunHit != nil {
					applyOverlayHitToFramework(&me, *manualRunHit)
				}
			} else if manual.Result != "" {
				me.LastResultHere = manual.Result
				me.LastStatusHere = "complete"
				if manual.Result == "skipped" {
					me.LastStatusHere = "skipped"
				}
				// ENH-240 (cycle-3 refix): the manual entry's run comes from the COMMITTED
				// execution record (the effective run the execution was filed under, Owner
				// Decision 3 rows 1-4 / --reassign-run) -- not the result file, which stays
				// unnamed in row 4. Only set when there is a finished result. map/gaps strip
				// it. A primed-but-not-executed file (manual.Result=="") shows no run.
				lastRunAt, run, execAt, env := lookupLastRunAt(manual.Result)
				if run != "" {
					me.Run = run
				}
				// ENH-249 T1: the environment the execution was filed under, from the same
				// committed record, so the plain single test case view (screen + --json) and
				// the folder/map JSON carry it for a manual/agent result (Decision 9 / AC17a).
				me.Environment = env
				// ENH-254 (AC18): a loaded manual result (its committed record carries an
				// executed_at that differs from completed_at) shows both times; a live or
				// equal-time manual result gains neither key, exactly as before.
				if execAt != "" && execAt != lastRunAt {
					me.LastExecutedHere = execAt
					me.LastRecordedHere = lastRunAt
				}
			}
			entry.Frameworks = append(entry.Frameworks, me)
			sortFrameworksByName(entry.Frameworks)
		}
	}

	// Manual-only TC (no wiring) with a primed/recorded manual result: populate
	// the legacy AUTOMATE / LAST RESULT / EXECUTE carriers so the CLI table
	// formatter and downstream consumers don't see "none". Mirrors what the
	// pre-cutover deriveAutomateStatus / deriveExecuteResult returned for
	// framework=manual records. (ManualReady is set above, regardless of wiring.)
	// ENH-243: automate carrier (AutomateStatus=manual, Framework=manual) comes from
	// the file (or the run record when the file is gone); the result carriers come
	// from the run record under --run, else the manual file (Owner Decisions 2 and 7).
	// The row-level manual carriers for an unwired manual-only test case are populated
	// UNCONDITIONALLY of any --framework filter, so gtms map --json keeps this test case's
	// last_result / execute_status / automate_status under every filter (ENH-275 Decision
	// 11). The filter does not blank these carriers; it only sets entry.FilteredOut
	// (reconcileRunKindFilter), which makes the screen show a dash and the folder summary
	// skip the row while --json still reads the carriers.
	if !entry.Wired && (manual != nil || manualRunHit != nil) {
		entry.AutomateStatus = "manual"
		entry.Framework = "manual"
		if runMode {
			if manualRunHit != nil {
				entry.LastResult = legacyResultLabel(*manualRunHit)
				entry.ExecuteStatus = legacyExecuteStatus(*manualRunHit)
				entry.Run = manualRunHit.Run
				entry.LastRunAt = manualRunHit.ExecutedAt
				if manualRunHit.RecordedAt != "" && manualRunHit.RecordedAt != manualRunHit.ExecutedAt {
					entry.LastRecordedHere = manualRunHit.RecordedAt
				}
			}
			// else: no run result -> LastResult stays "none" (rendered as "not run").
		} else if manual.Result != "" {
			entry.LastResult = manual.Result
			if manual.Result == "skipped" {
				entry.ExecuteStatus = "skipped"
			} else {
				entry.ExecuteStatus = "complete"
			}
			// BUG-162 Symptom B: recover the committed execution timestamp so
			// applyTaskStatus' recordSupersedes can fire on the manual path.
			// ENH-240 (cycle-3 refix): the same committed record carries the effective run
			// (AC10a); from the execution record, not the result file (Decision 3 row 4).
			lastRunAt, run, execAt, _ := lookupLastRunAt(manual.Result)
			entry.LastRunAt = lastRunAt
			entry.Run = run
			// ENH-254: the detail EXECUTE line shows the time the test ran + a "loaded"
			// marker for a loaded manual result; LastRunAt becomes the time ran and
			// LastRecordedHere the recorded time, only when they differ.
			if execAt != "" && execAt != lastRunAt {
				entry.LastRunAt = execAt
				entry.LastRecordedHere = lastRunAt
			}
		}
	}

	// BUG-206: explicit `--framework manual` on a manual-ONLY (unwired) case
	// selects the synthesized manual row so --json emits
	// selected_framework: "manual". Mirrors the wired `--framework manual` path
	// below (which is gated on entry.Wired). Default and non-manual strict views
	// keep selected_framework null; the manual result is never auto-selected.
	// ENH-243 (CODEX-003): under --run the manual file may be gone; a manual run
	// record (manualRunHit) also makes the manual framework selectable.
	// ENH-275: both run-kind filters (manual and agent) provisionally select the prime-path
	// manual entry; reconcileRunKindFilter clears it again when the kind does not match.
	if !entry.Wired && (manual != nil || manualRunHit != nil) && strictFramework && isRunKindFilter(defaultFramework) {
		entry.SelectedFramework = "manual"
	}

	// Picker selects per-TC.
	if entry.Wired {
		picked, pickedClass, _ := pickWiring(projectRoot, wiringRecs, classifications, defaultFramework, strictFramework)
		if picked != nil {
			entry.SelectedFramework = picked.Framework
			entry.Framework = picked.Framework

			// Legacy carriers — keep the table renderer happy.
			// "complete" matches the legacy deriveAutomateStatus output for
			// status: accepted, so map.go's automated-count predicate
			// (e.AutomateStatus == "complete" || "developed") still hits.
			entry.AutomateStatus = "complete"
			if picked.Framework == "manual" {
				entry.AutomateStatus = "manual"
			}
			if hit, ok := overlay[overlayKey(picked.TestCase, picked.Framework)]; ok {
				entry.LastResult = legacyResultLabel(hit)
				// BUG-085: LastResultDate intentionally NOT populated on the
				// wiring overlay path. LastRunAt is the canonical post-cutover
				// stage-time carrier (rendered via formatRunAt as
				// "YYYY-MM-DD HH:MM UTC"). Populating both produced a doubled
				// timestamp on the EXECUTE detail line and an RFC3339 leak in
				// the overview LAST RESULT cell.
				entry.LastRunAt = hit.ExecutedAt
				// ENH-254: carry the recorded time for the EXECUTE-line "loaded" marker,
				// only when it differs from the time the test ran.
				if hit.RecordedAt != "" && hit.RecordedAt != hit.ExecutedAt {
					entry.LastRecordedHere = hit.RecordedAt
				}
				entry.Run = hit.Run // ENH-240: run label of the displayed result
				entry.ExecuteStatus = legacyExecuteStatus(hit)
			}
			entry.Stale = pickedClass.StaleTestcaseHash || pickedClass.StaleArtefactHash
			entry.StaleTestCaseHash = pickedClass.StaleTestcaseHash
		}
	}

	// BUG-127: explicit `--framework manual` on a WIRED case. pickWiring only
	// sees wiring records, so it cannot select a manual RESULT file; resolve it
	// here. PRECEDENCE GUARD `SelectedFramework != "manual"`: if a manual WIRING
	// record exists the picker already selected it (with overlay carriers) -- that
	// wiring-derived selection wins and must not be overwritten with result-file
	// values. Placed before the drift block below so its
	// `SelectedFramework == "manual"` gate fires and manual drift surfaces here.
	// ENH-243 (CODEX-003): under --run the manual file may be gone; a manual run
	// record (manualRunHit) makes the manual framework selectable on a wired TC too,
	// and supplies the result fields (Owner Decisions 2 and 7).
	if entry.Wired && strictFramework && isRunKindFilter(defaultFramework) && (manual != nil || manualRunHit != nil) && entry.SelectedFramework != "manual" {
		entry.SelectedFramework = "manual"
		entry.Framework = "manual"
		entry.AutomateStatus = "manual"
		if runMode {
			if manualRunHit != nil {
				entry.LastResult = legacyResultLabel(*manualRunHit)
				entry.ExecuteStatus = legacyExecuteStatus(*manualRunHit)
				entry.Run = manualRunHit.Run
				entry.LastRunAt = manualRunHit.ExecutedAt
				if manualRunHit.RecordedAt != "" && manualRunHit.RecordedAt != manualRunHit.ExecutedAt {
					entry.LastRecordedHere = manualRunHit.RecordedAt
				}
			}
			// else: not run -> LastResult stays as set (none/complete from picker); but
			// since we just selected manual, reset the result carriers to "not run".
			if manualRunHit == nil {
				entry.LastResult = "none"
				entry.ExecuteStatus = "none"
				entry.Run = ""
				entry.LastRunAt = ""
				entry.LastRecordedHere = ""
			}
		} else if manual.Result != "" {
			entry.LastResult = manual.Result
			if manual.Result == "skipped" {
				entry.ExecuteStatus = "skipped"
			} else {
				entry.ExecuteStatus = "complete"
			}
			// BUG-162 Symptom B: same execution-timestamp join on the BUG-127
			// wired-plus-`--framework manual` selection path. BUG-127 stays closed.
			// ENH-240 (cycle-3 refix): run from the committed execution record (the
			// override previously never set it).
			lastRunAt, run, execAt, _ := lookupLastRunAt(manual.Result)
			entry.LastRunAt = lastRunAt
			entry.Run = run
			if execAt != "" && execAt != lastRunAt {
				entry.LastRunAt = execAt
				entry.LastRecordedHere = lastRunAt
			}
		}
	}

	// Manual-coverage sub-state. ENH-253 (Decision 2): the plain view now reports the
	// four-valued recording state (prepared/filled/recorded/unknown), worked out from
	// the content match (BUG-258) over the shared per-command index. The by-run views
	// are unchanged and carry no state (Decision 7), so runMode keeps the ENH-134
	// prepared/recorded carrier derived straight from the file.
	if manual != nil {
		// state is the ENH-253 four-valued recording state in the plain view, and ""
		// in the by-run view (Decision 7). It gates the ENH-252 later-edit drift mark
		// in the drift block below.
		var state string
		if runMode {
			switch manual.Result {
			case "":
				entry.ManualCoverage = ManualStatePrepared
			default:
				entry.ManualCoverage = ManualStateRecorded
			}
		} else {
			state = manualResultState(projectRoot, tc.ID, manual, idx)
			entry.ManualCoverage = state
			for i := range entry.Frameworks {
				if entry.Frameworks[i].Framework == "manual" {
					entry.Frameworks[i].ManualResultState = state
				}
			}
			// The screen mark shows only for a prime-path result the row SHOWS (the
			// same gate [drift] uses below). The CLI additionally suppresses it on a
			// filtered-out row (which shows a dash). JSON always carries the state.
			if (state == ManualStateFilled || state == ManualStateUnknown) &&
				(!entry.Wired || entry.SelectedFramework == "manual") {
				if state == ManualStateFilled {
					entry.ManualStateMark = "not recorded"
				} else {
					entry.ManualStateMark = "recording not known"
				}
			}
		}
		// Drift diagnostics surface from the manual file ONLY when the
		// picker selected manual (or the TC is manual-only). When a
		// non-manual framework is the selected wiring, the manual file's
		// drift signal must NOT bleed into the selected framework's row
		// — that would falsely flag drift against the bats/playwright
		// artefact-hash chain. (BUG-079 follow-up under CON-023.)
		if !entry.Wired || entry.SelectedFramework == "manual" {
			entry.DriftDetected = manual.DriftDetected
			entry.DriftDetectedAt = manual.DriftDetectedAt
			entry.TestCaseHashAtExecute = manual.TestCaseHashAtExecute
			// ENH-252: a recorded prime-path result whose spec was edited AFTER it was
			// recorded carries the same drift mark, with no time and no second hash --
			// none were recorded, and GTMS does not invent them from the read time
			// (Decision 4). The execute-time read above already covers a spec edited
			// BEFORE recording and keeps its stamped time/hash, so this fires only when
			// the file holds no execute-time drift (!entry.DriftDetected). It is a plain-
			// view mark only (!runMode -> state is empty in the by-run view, Decision 7)
			// and only for a result GTMS knows was recorded with a comparable hash.
			if !runMode && !entry.DriftDetected && state == ManualStateRecorded &&
				specChangedSinceRecorded(tc.SourceFile, manual.TestCaseHash) {
				entry.DriftDetected = true
				// REV-399: record the cause so the CLI words this line as a later spec
				// edit. An execute-time drift that happens to carry no drift-detected-at
				// never reaches here (it is gated out by !entry.DriftDetected), so its
				// line keeps the existing "unknown" wording.
				entry.SpecChangedSinceRecorded = true
			}
		}
	}

	// Available frameworks across all wiring records (for BUG-043 signal).
	if names := frameworksByName(wiringRecs); names != nil {
		entry.AvailableFrameworks = names
	}

	// ENH-170: work out how each result was run (run_kind), the recording adapter
	// and the name, and the entry-level label/kind the renderers read. One call, one
	// rule, for status / map / detail and their --json (Decision 21). The shared index
	// (BUG-253, resolved at the top of this function) lists gtms/execution once per
	// command and caches each opened record; nil on the 8-argument callers.
	applyRunKinds(projectRoot, tc.ID, &entry, manual, runMode, idx)

	// ENH-275: decide whether an explicit --framework filter selects this row, and mark it
	// FilteredOut when it does not. applyRunKinds has set every frameworks[] entry's RunKind,
	// so this reads the manual entry's kind for a run-kind filter. It never blanks the legacy
	// carriers (map --json keeps them, Decision 11) and never touches frameworks[]; it only
	// sets FilteredOut (screen dash + folder-count skip) and clears SelectedFramework so
	// status --json reports null. The in-flight-task case is finalised in applyTaskStatus,
	// which runs after this on the plain path.
	reconcileRunKindFilter(&entry, strictFramework)

	// BUG-245: work out which linked (wired) frameworks in scope have a missing test
	// file, so the status/map rows and the card can show the "[missing file]" mark.
	computeMissingFiles(&entry, strictFramework)

	return entry
}

// computeMissingFiles fills entry.MissingFiles / entry.NameMissingFiles (BUG-245):
// the linked (Wired) frameworks in scope whose artefact file is missing on disk, and
// whether the mark must name them. Scope follows the --framework filter (Decision 2):
// with an explicit --framework <fw> only that framework is in scope; otherwise every
// linked framework of the test case is. The synthesized manual/prime entry (Wired:false)
// is never counted -- it has no link record, so a prime-path manual/agent result never
// gets the mark even when its result file is gone (AC11). frameworks[] is already sorted
// by name, so MissingFiles is in name order.
//
// It does NOT gate on FilteredOut (CLAUDE-001 / REV-405): applyTaskStatus runs AFTER
// buildPipelineEntry and can clear FilteredOut back to false (under --framework manual
// with an active or errored-with-no-result Mode-3 execute task; status.go FilteredOut
// flip), so an early FilteredOut return here would drop the mark on an old-shape `manual`
// link record whose file is missing -- a row that is in fact shown. Hiding the mark on a
// genuinely filtered row (Decision 2) is the renderers' job: the status table appends it
// only on a non-filtered row, the map EXECUTE cell only when !FilteredOut, and the card
// only when it prints the Automation: line (which a filtered detail does not). The
// carriers are json:"-" and gaps does not read them, so filling them on a filtered row
// leaks nothing into --json or gaps (AC12).
func computeMissingFiles(entry *PipelineEntry, strictFramework bool) {
	// A run-kind filter (agent/manual) and a script-framework name both reach here as a
	// strict request; RequestedFramework is set only under strictFramework. Under such a
	// request the scope is that one framework name (a wired framework literally named
	// "manual" -- the old-shape link record of Decision 2 -- is in scope under
	// --framework manual, which is the only way the mark fires under a run-kind filter).
	strict := strictFramework && entry.RequestedFramework != ""
	wiredCount := 0
	var missing []MissingArtefactFramework
	for _, fe := range entry.Frameworks {
		if !fe.Wired {
			continue // synthesized manual/prime entry: no link record
		}
		wiredCount++
		if strict && fe.Framework != entry.RequestedFramework {
			continue // out of scope under an explicit --framework filter
		}
		if !fe.ArtefactPresent {
			missing = append(missing, MissingArtefactFramework{
				Framework: fe.Framework,
				Artefact:  fe.Artefact,
			})
		}
	}
	entry.MissingFiles = missing
	// Decision 3: list the framework names only when the test case is linked to two or
	// more frameworks AND no explicit --framework was given.
	entry.NameMissingFiles = wiredCount >= 2 && !strict
}

// reconcileRunKindFilter sets entry.FilteredOut for an explicit --framework filter that does
// not select the row. It acts only under a strict filter (RequestedFramework non-empty); the
// default view leaves every row selected. For a run-kind filter (agent/manual) a prime-path
// result is selected by kind (the shared predicate); for a script framework's name the row is
// selected only when the picker chose that framework (SelectedFramework == the name). A row
// that is not selected is marked FilteredOut and its SelectedFramework is cleared, but the
// legacy carriers are left in place so gtms map --json keeps the test case's short result
// fields (Decision 11).
func reconcileRunKindFilter(entry *PipelineEntry, strictFramework bool) {
	if !strictFramework || entry.RequestedFramework == "" {
		return
	}
	req := entry.RequestedFramework
	selected := false
	if isRunKindFilter(req) {
		for _, fe := range entry.Frameworks {
			if fe.Framework == "manual" {
				selected = manualSelectedByFilter(req, fe.RunKind)
				break
			}
		}
	} else {
		// A script framework's name selects the row only when the picker chose it.
		selected = entry.SelectedFramework == req
	}
	if selected {
		return
	}
	entry.FilteredOut = true
	entry.SelectedFramework = "" // status --json reports selected_framework: null
}

// applyOverlayHitToFramework copies the joined overlay fields onto a
// FrameworkEntry. A RunView hit (ENH-243) carries only the by-run fields Owner
// Decision 7 allows -- the result, summary, run, adapter and the two times -- so
// the status, git, executed-by, environment and log fields are deliberately
// left empty and never surface under --run. A normal (terminal-handoff) hit
// keeps every field, exactly as before.
func applyOverlayHitToFramework(fe *FrameworkEntry, hit overlayHit) {
	fe.LastExecutedHere = hit.ExecutedAt
	// ENH-254: surface the recorded time only when it differs from the time the
	// test ran (a loaded result); a live run leaves it empty.
	if hit.RecordedAt != "" && hit.RecordedAt != hit.ExecutedAt {
		fe.LastRecordedHere = hit.RecordedAt
	}
	fe.Summary = hit.Summary
	fe.Run = hit.Run // ENH-240
	// ENH-191: last-run adapter from the overlay.
	if hit.Adapter != "" {
		fe.LastRunAdapter = hit.Adapter
	}

	if hit.RunView {
		// ENH-243 Owner Decision 7: the execution record has no status column, and a
		// by-run entry carries no last_status_here. The result is the record's outcome
		// directly (skip already normalised to skipped by the run reader).
		fe.LastResultHere = hit.Result
		// ENH-170: executed_by is a field a by-run result may carry (Decision 12). It
		// comes from the committed execution record (ENH-274). buildPipelineEntry
		// clears it again for an unknown-kind manual record (AC7j).
		fe.ExecutedBy = hit.ExecutedBy
		// ENH-249 Decision 9 / AC17a: a by-run entry carries the environment from the
		// committed record, the same key the plain view sets below from the handoff.
		fe.Environment = hit.Environment
		return
	}

	fe.LastStatusHere = hit.Status
	if hit.Status == "complete" {
		fe.LastResultHere = hit.Result
	}
	fe.GitCommit = hit.GitCommit
	fe.GitBranch = hit.GitBranch
	fe.GitDirty = hit.GitDirty
	fe.LogExcerpt = hit.Notes
	fe.ExecutedBy = hit.ExecutedBy
	fe.Environment = hit.Environment
}

// legacyResultLabel maps an overlayHit to the legacy LastResult
// vocabulary the TTY renderer expects: "pass" | "fail" | "skipped" |
// "error" | "none". Adapter-error executions (status: error, no
// result) map to "error" — keeps existing test expectations.
func legacyResultLabel(hit overlayHit) string {
	if hit.Status == "error" {
		return "error"
	}
	if hit.Result != "" {
		return hit.Result
	}
	return "none"
}

// legacyExecuteStatus maps an overlayHit to the legacy ExecuteStatus
// vocabulary: "complete" | "error" | "skipped" | "none".
//
// ENH-130 / CON-023: status (adapter execution) and result (test outcome)
// are orthogonal. The legacy carrier collapses them into a single column,
// so both "adapter failure" (status: error) and "test outcome error"
// (status: complete, result: error) must render as "error" — matching
// the pre-cutover PipelineDetail mapping that surfaced last-dev-result=error
// as ExecuteStatus=error.
func legacyExecuteStatus(hit overlayHit) string {
	if hit.Status == "error" {
		return "error"
	}
	if hit.Result == "error" {
		return "error"
	}
	if hit.Result == "skipped" {
		return "skipped"
	}
	if hit.Result != "" {
		return "complete"
	}
	return "none"
}

// sortFrameworksByName sorts a FrameworkEntry slice lexically by
// framework name. Used for deterministic JSON output.
func sortFrameworksByName(fws []FrameworkEntry) {
	for i := 0; i < len(fws); i++ {
		for j := i + 1; j < len(fws); j++ {
			if fws[i].Framework > fws[j].Framework {
				fws[i], fws[j] = fws[j], fws[i]
			}
		}
	}
}
