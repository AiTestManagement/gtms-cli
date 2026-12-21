// Package reader implements the built-in local-reader adapter.
// It scans the filesystem for test cases, automation records, and task files
// to provide pipeline visibility without invoking external adapters.
package reader

import (
	"encoding/json"

	"github.com/aitestmanagement/gtms-cli/internal/evidence"
)

// PipelineEntry represents the pipeline status of a single test case.
//
// CON-023 / ENH-146 pinned per-TC JSON shape:
//
//	testcase           — TC ID
//	wired              — at least one wiring record exists for this TC
//	manual_ready       — manual-only TC (no wiring) with a primed manual
//	                     result file at gtms/manual/records/<tc>--manual.result.yaml
//	selected_framework — framework chosen by the hash-currency picker, or
//	                     null when no wiring framework qualifies (wired:false,
//	                     strict-framework miss, or no records)
//	frameworks         — array of per-framework entries (see FrameworkEntry)
//
// Legacy fields are retained as Go-internal carriers (json:"-") so the
// existing CLI formatters can render the table view during the
// transition window. JSON consumers see only the ENH-146 shape.
//
// SelectedFramework on the Go struct stays a `string` (empty when none was
// chosen) so internal comparisons remain straightforward. The JSON contract
// emits `null` for the empty case via a custom (Un)MarshalJSON — see
// PipelineEntry.MarshalJSON / UnmarshalJSON below.
type PipelineEntry struct {
	TestCaseID        string `json:"testcase"`
	Slug              string `json:"slug,omitempty"`
	Title             string `json:"title,omitempty"`
	CreateStatus      string `json:"create_status,omitempty"`
	Wired             bool   `json:"wired"`
	ManualReady       bool   `json:"manual_ready"`
	SelectedFramework string `json:"-"` // emitted via (Un)MarshalJSON as `selected_framework: null|string`
	// RequestedFramework is the EXPLICITLY requested framework for this view
	// (the --framework flag), carried for applyTaskStatus so it can tell a manual
	// view from an unmatched non-manual view (BUG-210 / REV-273). It is only set
	// when the request was strict (strictFramework); defaultFramework alone is not
	// a request. json:"-" AND absent from MarshalJSON, so it changes no JSON output.
	RequestedFramework string           `json:"-"`
	Frameworks         []FrameworkEntry `json:"frameworks"`

	// BUG-193: test-case-level triage carrier for a MANUAL-ONLY test case, whose
	// frameworks[] stays [] (ENH-146) so the manual triage object has no framework
	// entry to nest under. On a WIRED test case the manual triage nests under the
	// synthesised BUG-127 `manual` FrameworkEntry instead and this stays nil, so
	// omitempty keeps default and wired-case JSON byte-identical (the
	// triage-status-gaps-visibility suites assert `has("triage") == false` at this
	// level for wired cases). Populated by AttachTriageToEntries.
	Triage *FrameworkTriage `json:"triage,omitempty"`

	// --- Legacy Go-internal carriers (json:"-") ---
	// These power the existing TTY table renderer in internal/cli/.
	// JSON consumers see only the ENH-146 shape above.
	AutomateStatus        string   `json:"-"`
	ExecuteStatus         string   `json:"-"`
	LastResult            string   `json:"-"`
	LastResultDate        string   `json:"-"`
	LastRunAt             string   `json:"-"`
	LastRecordedHere      string   `json:"-"` // ENH-254: recorded time of the displayed result, set only when it differs from LastRunAt (the time the test ran); drives the detail EXECUTE-line "loaded" marker
	Run                   string   `json:"-"` // ENH-240: run label of the displayed result; copied to the detail entry's EXECUTE line
	Framework             string   `json:"-"`
	// ENH-170 text-renderer carriers (json:"-"): Label is the bracket text for the
	// LAST RESULT column ("manual" | "agent" | "<fw>" | "<fw>, imported"); RunKind is
	// the selected row's kind, which makes the AUTOMATE column read "agent". Taken
	// from the framework entry that matches Framework (the row's framework).
	Label                 string   `json:"-"`
	RunKind               string   `json:"-"`
	Stale                 bool     `json:"-"`
	StaleTestCaseHash     bool     `json:"-"`
	ManualCoverage        string   `json:"-"`
	// ManualStateMark (ENH-253, json:"-") is the row/EXECUTE-line not-recorded marker
	// for a prime-path result the row SHOWS: "not recorded" (filled), "recording not
	// known" (unknown), or "" (prepared/recorded, a filtered-out row, or a row that
	// shows a non-manual result). The reader gates it so the CLI stays thin.
	ManualStateMark       string   `json:"-"`
	AvailableFrameworks   []string `json:"-"`
	DriftDetected         bool     `json:"-"`
	DriftDetectedAt       string   `json:"-"`
	TestCaseHashAtExecute string   `json:"-"`
	// SpecChangedSinceRecorded (ENH-252, json:"-") records WHY DriftDetected was set: true
	// only for the later-edit cause (a `recorded` prime-path result with no execute-time
	// drift lines whose stored hash differs from the current spec). It never reaches JSON --
	// the JSON contract carries only drift_detected and its two optional fields. The CLI
	// plain detail renderer reads it to word the drift line "test case spec changed since
	// this result was recorded"; execute-time drift (this flag false) keeps its timestamp,
	// or "unknown" when the stored drift carries no drift-detected-at. Set only in the plain
	// view's ENH-252 branch (buildPipelineEntry), so it is never true in the by-run view.
	SpecChangedSinceRecorded bool `json:"-"`
	// FilteredOut (ENH-275) marks a row an explicit run-kind or script --framework filter
	// does not select: the screen shows a dash and the folder summary does not count it.
	// status --json conveys the same through selected_framework (null when filtered out). It
	// is never set in the default (no --framework) view.
	FilteredOut bool `json:"-"`
	// Map{LastResult,ExecuteStatus,AutomateStatus} (ENH-275, json:"-") are the UNFILTERED
	// task-applied short fields -- the values the no-filter view shows. The carriers above are
	// FILTERED (they drive the status/detail screen and the folder-summary counts, where an
	// execute task the --framework filter does not show is left out before precedence); these
	// stay as-today so gtms map --json keeps each test case's last_result / execute_status /
	// automate_status under every filter (Decision 11). Set by applyTaskStatus.
	MapLastResult     string `json:"-"`
	MapExecuteStatus  string `json:"-"`
	MapAutomateStatus string `json:"-"`
	// HasInFlightTask (ENH-275, json:"-") records that the test case has a pending or
	// in-progress execute task the --framework filter selects (inFlightTaskCounts). The folder
	// summary's in_flight counts it, independently of ExecuteStatus -- a pending task over an
	// earlier result leaves ExecuteStatus at the result but is still a queued run (Decision 11).
	HasInFlightTask bool `json:"-"`
	// HasActivePrimePathExecute (BUG-236, json:"-") records that the test case has a pending or
	// in-progress Mode-3 (prime-path) execute task, regardless of the --framework filter. It is
	// set uniformly because inFlightTaskCounts never counts a prime-path task under
	// --framework agent, and applyTaskStatus hides/reverts the in-flight prime-path lifecycle
	// under agent -- so neither HasInFlightTask nor ExecuteStatus is a reliable "being run"
	// signal there. The status Next hint leaves such a row out of its working (Decision 13): a
	// test being run is not a test that needs priming. Set by applyTaskStatus; changes no JSON.
	HasActivePrimePathExecute bool `json:"-"`

	// MissingFiles (BUG-245, json:"-") are the in-scope LINKED (Wired) frameworks whose
	// linked test file is missing on disk, in framework-name order. Empty on a FilteredOut
	// row and when nothing in scope is missing. The synthesized manual/prime entry
	// (Wired:false) is never counted -- it has no link record (AC11). Scope follows the
	// --framework filter (Decision 2). Set by computeMissingFiles.
	MissingFiles []MissingArtefactFramework `json:"-"`
	// NameMissingFiles (BUG-245, json:"-") is true when the mark must list the framework
	// names: the test case is linked to two or more frameworks AND no explicit --framework
	// was given (Decision 3). Otherwise the mark is the bare "[missing file]".
	NameMissingFiles bool `json:"-"`
}

// MissingArtefactFramework names one in-scope linked (wired) framework whose linked
// test file is missing on disk (BUG-245). Framework is its name; Artefact is its
// linked path (used by the status card's "Missing file:" line). It never reaches
// JSON -- the fields it feeds are all json:"-".
type MissingArtefactFramework struct {
	Framework string
	Artefact  string
}

// MarshalJSON emits the ENH-146 per-TC contract. SelectedFramework
// serialises as `null` when empty (no qualifying wiring) and as the
// literal framework name otherwise.
func (e PipelineEntry) MarshalJSON() ([]byte, error) {
	type pe PipelineEntry
	var sf *string
	if e.SelectedFramework != "" {
		s := e.SelectedFramework
		sf = &s
	}
	return json.Marshal(struct {
		pe
		SelectedFramework *string `json:"selected_framework"`
	}{
		pe:                pe(e),
		SelectedFramework: sf,
	})
}

// UnmarshalJSON parses the ENH-146 contract, accepting either `null` or
// a string for `selected_framework`. `null` (and missing) round-trip back
// to the empty string on the Go struct — including when unmarshalling
// into a reused (non-zero) struct, so a prior populated value never
// leaks past a `null` decode.
func (e *PipelineEntry) UnmarshalJSON(data []byte) error {
	type pe PipelineEntry
	aux := struct {
		*pe
		SelectedFramework *string `json:"selected_framework"`
	}{
		pe: (*pe)(e),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	// Explicitly reset before re-assignment so `null` and missing keys
	// both clear any prior value on a reused struct.
	e.SelectedFramework = ""
	if aux.SelectedFramework != nil {
		e.SelectedFramework = *aux.SelectedFramework
	}
	return nil
}

// FrameworkEntry is one per-framework row inside a PipelineEntry's
// frameworks[] array. CON-023 / ENH-146.
type FrameworkEntry struct {
	Framework       string `json:"framework"`
	Wired           bool   `json:"wired"`        // true for wiring-derived entries; false for the synthesized `manual` result-file entry (BUG-127)
	WiringDrift     string `json:"wiring_drift"` // "" | "testcase" | "artefact" | "both"
	ArtefactPresent bool   `json:"artefact_present"`
	Artefact        string `json:"artefact"`
	// ENH-191: dual-provenance fields. Scoped to wiring-derived entries
	// (Wired: true) only; the synthesized manual entry (BUG-127, Wired: false)
	// gains neither field and its rendering is unchanged.
	WiredAdapter   string `json:"wired_adapter,omitempty"`    // adapter stamped in the wiring record
	LastRunAdapter string `json:"last_run_adapter,omitempty"` // adapter that produced the latest terminal result
	// BUG-102: bootstrap state of the wiring record's artefact-hash.
	// "pending" when artefact-hash is the uninitialised sentinel
	// (wiring.PendingArtefactHash), "ready" when it is a real hash.
	WiringBootstrap string `json:"wiring_bootstrap"`
	// Overlay fields — joined from the latest terminal handoff under
	// .gtms/results/ for (testcase, framework). nil/empty when no
	// terminal result is joined.
	LastExecutedHere string `json:"last_executed_here,omitempty"`
	// LastRecordedHere is when GTMS recorded the latest result (ENH-254 Decision 5). It is
	// present only when it differs from LastExecutedHere (the time the test ran) -- i.e. for a
	// loaded result whose supplied time differs from its recorded time -- so a live run is
	// byte-identical to before this change.
	LastRecordedHere string `json:"last_recorded_here,omitempty"`
	LastStatusHere   string `json:"last_status_here,omitempty"` // "complete" | "error" | ""
	LastResultHere   string `json:"last_result_here,omitempty"` // "pass" | "fail" | "skip" | "error" | ""
	GitCommit        string `json:"git_commit,omitempty"`
	GitBranch        string `json:"git_branch,omitempty"`
	GitDirty         *bool  `json:"git_dirty,omitempty"`
	// Detail-view fields surfaced from the latest terminal result.
	Summary     string `json:"summary,omitempty"`
	LogExcerpt  string `json:"log_excerpt,omitempty"`
	ExecutedBy  string `json:"executed_by,omitempty"`
	Environment string `json:"environment,omitempty"`
	Run         string `json:"run,omitempty"` // ENH-240: run label of the latest finished result; omitted when none
	// ENH-170: how this result was run -- "person" | "agent" | "script" | "import"
	// (Decision 10). Worked out by classifyRun from the recording adapter. Omitted
	// when the kind is not known (no committed record matched in the plain view, or a
	// result recorded under framework manual by an adapter outside the four). Additive
	// and derived: nothing stored changes (Decision 2, AC13).
	RunKind string `json:"run_kind,omitempty"`

	// ENH-253: the recording state of a prime-path result file -- "prepared" |
	// "filled" | "recorded" | "unknown" (Decision 2). Set only on the `manual`
	// framework entry, in the plain views (gtms status single/folder/-r and gtms
	// map, and their --json); present whenever a result file exists. The by-run
	// views carry no state (Decision 7), so it is empty there. Derived from the
	// content match (BUG-258) and the per-command index (BUG-253) -- nothing stored
	// changes.
	ManualResultState string `json:"manual_result_state,omitempty"`

	// ENH-202: the triage classification for THIS (test case, framework) pair,
	// nested here so it can never be attributed to a sibling framework. nil when
	// no triage record exists (or, under a --triage filter, when the record does
	// not match the filter), so default per-TC JSON is unchanged by this field.
	// Populated by AttachTriage (internal/reader/triage_visibility.go); the CLI
	// gates whether it also renders in human output.
	Triage *FrameworkTriage `json:"triage,omitempty"`

	// ENH-265: Evidence is the manual result's steps and notes shown for a single
	// test case under --run (Decisions 6/7). It rides the manual framework entry
	// and is set only by the --run single-test-case detail path
	// (AttachEvidenceToDetailForRun): nil (key omitted) in every other view
	// (AC15); the Null() sentinel (JSON null) for a shown manual result with no
	// copy (AC14); a full object for a readable copy (AC12); or {path,error} for a
	// broken one (AC18).
	Evidence *evidence.Evidence `json:"evidence,omitempty"`
}

// FrameworkTriage is the ENH-202 triage object nested under a FrameworkEntry.
// Its JSON field set mirrors the internal/cli triage read contract
// (triageShowJSON) minus the redundant test_case_id/framework: the object
// already sits under the framework entry it describes, so those would only
// invite cross-framework confusion.
type FrameworkTriage struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	// Run is the note's run (ENH-257); present only when the note has one, so a
	// no-run note's triage object omits it.
	Run          string                  `json:"run,omitempty"`
	Status       string                  `json:"status"`
	Summary      string                  `json:"summary,omitempty"`
	Defect       string                  `json:"defect,omitempty"`
	ClassifiedAt string                  `json:"classified_at"`
	ResolvedAt   string                  `json:"resolved_at,omitempty"`
	Snapshot     FrameworkTriageSnapshot `json:"snapshot"`
	// ResultChangedSinceTriage is ALWAYS present -- true, false, or null. null
	// ("no latest terminal result to compare against") is a distinct state a
	// plain Boolean cannot express, so it carries no omitempty.
	ResultChangedSinceTriage *bool `json:"result_changed_since_triage"`
	// LatestResult is renderer-only (never serialised): the raw latest terminal
	// result used by the single-TC detail view's
	// "Snapshot: <snap>; latest result: <latest|unavailable>" line. Empty when
	// no latest terminal result exists (comparison unavailable).
	LatestResult string `json:"-"`
}

// FrameworkTriageSnapshot is the execution-provenance snapshot copied from the
// triage record. Field set matches the triage read contract's snapshot.
type FrameworkTriageSnapshot struct {
	Task                 string `json:"task"`
	Result               string `json:"result"`
	CompletedAt          string `json:"completed_at,omitempty"`
	Artefact             string `json:"artefact,omitempty"`
	ArtefactHash         string `json:"artefact_hash,omitempty"`
	TestcaseHashAtTriage string `json:"testcase_hash_at_triage,omitempty"`
}

// PipelineDetailEntry provides detailed pipeline information for a single test case.
//
// CON-023 / ENH-146: the JSON-visible shape mirrors the per-TC shape from
// PipelineEntry (testcase / wired / manual_ready / selected_framework /
// frameworks[]) plus detail-only metadata (tags, per-stage dates).
//
// Result-contract carve-outs:
//   - summary / log_excerpt / executed_by / environment / git_commit /
//     git_branch / git_dirty surface inside the selected framework's
//     entry under frameworks[] (per FrameworkEntry).
//   - notes / notes_spill remain top-level detail fields because the CLI
//     text renderer prints the diagnostic `Notes:` block under the
//     file-paths section. Source: the latest terminal result contract's
//     `log` and `notes-spill` for the selected framework.
//
// Legacy table-renderer carriers (automate_status / execute_status /
// last_result / last_result_date / framework / stale / manual_coverage /
// available_frameworks / artefact_path / last_run_path / last_run_at)
// are retained on the Go struct (json:"-") so the CLI text formatter
// compiles, but are no longer emitted in --json.
//
// SelectedFramework on the Go struct stays a `string`; the JSON contract
// emits `null` for the empty case via (Un)MarshalJSON below.
type PipelineDetailEntry struct {
	TestCaseID        string           `json:"testcase"`
	Slug              string           `json:"slug,omitempty"`
	Title             string           `json:"title,omitempty"`
	Requirement       string           `json:"requirement,omitempty"`
	CreateStatus      string           `json:"create_status,omitempty"`
	Wired             bool             `json:"wired"`
	ManualReady       bool             `json:"manual_ready"`
	SelectedFramework string           `json:"-"` // emitted via (Un)MarshalJSON as `selected_framework: null|string`
	Frameworks        []FrameworkEntry `json:"frameworks"`

	// BUG-193: test-case-level triage carrier for a MANUAL-ONLY test case (see
	// PipelineEntry.Triage). nil on wired cases, so wired-case detail JSON is
	// unchanged. Populated by AttachTriageToDetail.
	Triage *FrameworkTriage `json:"triage,omitempty"`

	Tags []string `json:"tags,omitempty"`
	// Per-stage timestamps for the detail view.
	// CreateDate:   date-only, sourced from test-case frontmatter `created:`.
	// AutomateDate: date-only, derived from the LOCAL mtime of the selected
	//               wiring-record file. Reflects "last regenerated on this
	//               machine" — on a fresh clone (git checkout rewrites mtimes
	//               on MINGW64 and most Linux distros) it will equal checkout
	//               date, not commit date.
	CreateDate   string `json:"create_date,omitempty"`
	AutomateDate string `json:"automate_date,omitempty"`
	// ENH-077/ENH-123: diagnostic notes payload kept TOP-LEVEL on the
	// detail entry (not inside frameworks[]) so the CLI text renderer
	// prints the `Notes:` block under the file-paths section without
	// reaching into the nested array. Sourced from the latest terminal
	// result contract's `log:` / `notes-spill:` for the selected framework.
	// (Per-framework summary / log_excerpt / executed_by / environment /
	// git_* live in frameworks[] via FrameworkEntry.)
	Notes      string `json:"notes,omitempty"`
	NotesSpill string `json:"notes_spill,omitempty"`
	// BUG-079: manual-drift diagnostic fields (audit/diagnostic; raw RFC3339
	// timestamps per the audit-field rendering rule).
	DriftDetected         bool   `json:"drift_detected,omitempty"`
	DriftDetectedAt       string `json:"drift_detected_at,omitempty"`
	TestCaseHashAtExecute string `json:"test_case_hash_at_execute,omitempty"`
	// SpecChangedSinceRecorded (ENH-252, json:"-") mirrors the PipelineEntry carrier: it
	// records that DriftDetected was set by the later-edit cause, so the CLI plain detail
	// renderer words the line "test case spec changed since this result was recorded"
	// rather than a timestamp or "unknown". Never serialised.
	SpecChangedSinceRecorded bool `json:"-"`

	// --- Legacy Go-internal carriers (json:"-") ---
	// These power the CLI text renderer in internal/cli/status.go's
	// runStatusDetail. JSON consumers see only the ENH-146 shape above
	// (plus the diagnostic-notes / manual-drift carve-outs).
	AutomateStatus      string   `json:"-"`
	ExecuteStatus       string   `json:"-"`
	LastResult          string   `json:"-"`
	LastResultDate      string   `json:"-"`
	Framework           string   `json:"-"`
	ArtefactPath        string   `json:"-"`
	LastRunPath         string   `json:"-"`
	LastRunAt           string   `json:"-"`
	// ENH-170 detail-view carriers (json:"-"): Label is the EXECUTE-line bracket
	// text; RunKind drives the "Agent testing" AUTOMATE wording; RunBy is the name
	// shown on the one "Run by:" line (from the committed record only, Decision 18),
	// empty when no name is known or the kind is not known.
	Label               string   `json:"-"`
	RunKind             string   `json:"-"`
	RunBy               string   `json:"-"`
	LastRecordedHere    string   `json:"-"` // ENH-254: recorded time of the displayed result, set only when it differs from LastRunAt; drives the EXECUTE-line "loaded" marker
	Run                 string   `json:"-"` // ENH-240: run label of the displayed result; rendered on the EXECUTE line when non-empty
	Environment         string   `json:"-"` // ENH-249: environment of the displayed result; rendered on the EXECUTE line (after the run) when non-empty. JSON carries it via FrameworkEntry.Environment, not here.
	Stale               bool     `json:"-"`
	StaleTestCaseHash   bool     `json:"-"`
	ManualCoverage      string   `json:"-"`
	ManualStateMark     string   `json:"-"` // ENH-253: "not recorded" | "recording not known" | "" for the single-view EXECUTE-line suffix
	AvailableFrameworks []string `json:"-"`
	FilteredOut         bool     `json:"-"` // ENH-275: the --framework filter does not select this view (screen shows dashes)
	// MissingFiles (BUG-245, json:"-") are the in-scope linked frameworks whose file is
	// missing, in framework-name order (copied from the PipelineEntry). The card uses it to
	// end the shown framework's "Automation:" line with " (file missing)" and to print a
	// "Missing file:" line for each OTHER in-scope linked framework whose file is missing.
	MissingFiles []MissingArtefactFramework `json:"-"`
}

// MarshalJSON emits the ENH-146 per-TC detail contract. SelectedFramework
// serialises as `null` when empty.
func (d PipelineDetailEntry) MarshalJSON() ([]byte, error) {
	type pd PipelineDetailEntry
	var sf *string
	if d.SelectedFramework != "" {
		s := d.SelectedFramework
		sf = &s
	}
	return json.Marshal(struct {
		pd
		SelectedFramework *string `json:"selected_framework"`
	}{
		pd:                pd(d),
		SelectedFramework: sf,
	})
}

// UnmarshalJSON parses the ENH-146 detail contract, accepting either
// `null` or a string for `selected_framework`. `null` and missing keys
// both clear any prior value when decoding into a reused struct.
func (d *PipelineDetailEntry) UnmarshalJSON(data []byte) error {
	type pd PipelineDetailEntry
	aux := struct {
		*pd
		SelectedFramework *string `json:"selected_framework"`
	}{
		pd: (*pd)(d),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	d.SelectedFramework = ""
	if aux.SelectedFramework != nil {
		d.SelectedFramework = *aux.SelectedFramework
	}
	return nil
}

// GapReport contains all coverage gap categories.
//
// CON-023 / ENH-146: gap categories rebuilt on the wiring model.
//
//	NoTests           — requirements with no TCs linked (unchanged)
//	NoAutomation      — TCs with no wiring records (manual TCs included)
//	CurrentlyFailing  — wiring units whose latest terminal result is "fail"
//	                    (manual rows excluded — manual fail surfaces via
//	                    NoAutomation.ManualCoverage and the status detail view)
//	ExecutionErrors   — wiring units whose latest terminal handoff has
//	                    status: error (adapter failure, disjoint from
//	                    CurrentlyFailing per ENH-130; manual rows excluded)
//	RuntimeSkipped    — wiring units whose latest terminal result is "skipped"
//	                    (manual rows excluded)
//	StaleTestCaseHash — wiring units where testcase-hash differs (ENH-117)
//	StaleArtefactHash — wiring units where artefact-hash differs (NEW)
//	MissingArtefact   — wiring units whose artefact path does not resolve (NEW)
//	DriftDetected     — manual TCs with drift-detected: true in result file
//	                    (the one category that IS manual-row-driven; checked
//	                    regardless of --framework filter, since spec drift
//	                    against a manual record is a maintenance signal
//	                    independent of the user's chosen wiring framework)
//
// Counting discipline: each gap category produces at most one entry per TC.
// Multiple matching wiring records on the same TC are deduped — the TC
// appears once per category. Strict --framework filtering (ENH-082)
// restricts the result-based wiring-unit categories (CurrentlyFailing,
// ExecutionErrors, RuntimeSkipped, StaleTestCaseHash, StaleArtefactHash,
// MissingArtefact) to wiring records of the requested framework.
// DriftDetected is excluded from --framework filtering.
//
// Retired (no longer surfaced): SpecButNoRecord, NeverExecuted, StaleExecution.
// "Not run here" is not a gap — it's the expected state on a fresh clone.
type GapReport struct {
	TotalTestCases    int        `json:"total_test_cases"`
	NoTests           []GapEntry `json:"no_tests"`
	NoAutomation      []GapEntry `json:"no_automation"`
	CurrentlyFailing  []GapEntry `json:"currently_failing"`
	ExecutionErrors   []GapEntry `json:"execution_errors"`
	RuntimeSkipped    []GapEntry `json:"runtime_skipped"`
	StaleTestCaseHash []GapEntry `json:"stale_testcase_hash"`
	StaleArtefactHash []GapEntry `json:"stale_artefact_hash"`
	MissingArtefact   []GapEntry `json:"missing_artefact"`
	DriftDetected     []GapEntry `json:"drift_detected"`

	// ENH-202: the failure-specific triage partition for detailed gaps. These
	// partition the existing CurrentlyFailing population exactly:
	// CurrentlyFailingTriaged + CurrentlyFailingUntriaged == len(CurrentlyFailing).
	// A failing TC is triaged only when its applicable active classification
	// corresponds to a framework whose latest result is fail (a resolved record
	// counts as untriaged). Always emitted, including zero -- no omitempty.
	CurrentlyFailingTriaged   int `json:"currently_failing_triaged"`
	CurrentlyFailingUntriaged int `json:"currently_failing_untriaged"`

	// Legacy Go-internal carriers (json:"-") — kept temporarily so
	// existing CLI formatters compile during the transition. Always nil.
	NeverExecuted   []GapEntry `json:"-"`
	SpecButNoRecord []GapEntry `json:"-"`
	StaleExecution  []GapEntry `json:"-"`
}

// GapEntry represents a single item in a gap category.
type GapEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Since string `json:"since,omitempty"`
	// ENH-134: manual-coverage sub-state. Populated on NoAutomation entries
	// to disambiguate no-coverage from prepared-as-manual from recorded-as-manual.
	ManualCoverage string `json:"manual_coverage,omitempty"`
}

// FolderSummaryEntry represents aggregate pipeline counts for one folder.
//
// ENH-089 added Passing/Failing/Errored/InFlight to drive icon selection in
// the renderer (priority rule: ✗ > ● > ○ > ✓). Existing fields
// (Created/DraftCount/Automated/Executed) retain the same names and JSON
// keys for backward compatibility with existing JSON consumers and BATS
// assertions.
type FolderSummaryEntry struct {
	Folder     string `json:"folder"`
	Created    int    `json:"created"`
	DraftCount int    `json:"draft_count"`
	Automated  int    `json:"automated"`
	Executed   int    `json:"executed"`
	// ENH-089: per-stage outcome breakdown for icon-forward summary.
	// Passing, Failing, Errored count TCs whose selected automation record
	// has the matching last-formal-result. InFlight counts TCs with an
	// active execute task in gtms/tasks/in-progress/.
	Passing  int `json:"passing"`
	Failing  int `json:"failing"`
	Errored  int `json:"errored"`
	Skipped  int `json:"skipped"`
	InFlight int `json:"in_flight"`
	// BUG-043: count of TCs that have automation records under other frameworks
	// but not the requested --framework. Zero when no framework filter is active.
	FrameworkMismatch int `json:"framework_mismatch"`
	// ENH-134: manual-coverage sub-state counts.
	ManualPrepared int `json:"manual_prepared,omitempty"`
	ManualRecorded int `json:"manual_recorded,omitempty"`
	// ENH-253: the two new recording-state counts of the plain folder summary.
	// manual_recorded above now counts only truly recorded results; manual_filled
	// counts typed-in-but-not-recorded results and manual_unknown counts results
	// whose recording cannot be established. Each is left out when zero (Decision 4).
	// They are NOT added to the --run / --no-run summary (AC13a).
	ManualFilled  int `json:"manual_filled,omitempty"`
	ManualUnknown int `json:"manual_unknown,omitempty"`
	// ENH-202: per-folder count of test cases with at least one applicable
	// active triage classification (deduped once per TC, framework-aware).
	// It is a *int and json-omitempty so the ROOT status-summary JSON gains
	// `triaged` ONLY under --show-triage (the CLI sets the pointer then, and
	// leaves it nil otherwise -- see tc-db0624fc step 8). A non-nil pointer to
	// 0 still serialises, so a requested zero count is visible.
	Triaged *int `json:"triaged,omitempty"`
}

// GapsFolderSummaryEntry represents aggregate gap counts for one folder.
//
// NotExecuted is retained on the JSON shape for compatibility but is no
// longer populated. CON-023 / ENH-146 retired "not run here" as a gap;
// counts always render as zero. The field will be removed in a later ENH.
type GapsFolderSummaryEntry struct {
	Folder       string `json:"folder"`
	Created      int    `json:"created"`
	NotAutomated int    `json:"not_automated"`
	NotExecuted  int    `json:"not_executed"`
	Failing      int    `json:"failing"`
	Skipped      int    `json:"skipped"`
	// BUG-043: count of TCs that have automation records under other frameworks
	// but not the requested --framework. Zero when no framework filter is active.
	FrameworkMismatch int `json:"framework_mismatch"`
	// ENH-134: manual-coverage sub-state counts.
	ManualPrepared int `json:"manual_prepared,omitempty"`
	ManualRecorded int `json:"manual_recorded,omitempty"`
	// ENH-253: recording-state counts, following the same correction as the status
	// folder summary so gaps, status and map never disagree (Decision 4 / AC17).
	ManualFilled  int `json:"manual_filled,omitempty"`
	ManualUnknown int `json:"manual_unknown,omitempty"`
	// ENH-117: count of TCs with stale testcase-hash.
	StaleTestCaseHash int `json:"stale_testcase_hash,omitempty"`
	// BUG-079: count of TCs with drift-detected: true in their manual result file.
	DriftDetected int `json:"drift_detected,omitempty"`
	// ENH-202: folder-wide triage partition. For every folder row,
	// Triaged + Untriaged == Created, independent of execution result: a TC with
	// one or more applicable active classifications is triaged (once), otherwise
	// untriaged; a resolved record is not active and counts as untriaged. Both
	// fields are ALWAYS emitted, including explicit zero -- no omitempty -- so a
	// consumer never has to distinguish absent from zero.
	Triaged   int `json:"triaged"`
	Untriaged int `json:"untriaged"`
}

// ENH-200 / CON-040: the old triage read/result model (TriageInfo,
// TriageEntry, TriageResult) is retired. Triage now writes structured records
// via internal/triage; the reader orchestration lives in triage.go
// (ClassifyTriage / ResolveTriage). The read/show model is ENH-201.

// testCaseFrontmatter represents the YAML frontmatter of a test case file.
type testCaseFrontmatter struct {
	ID          string `yaml:"test_case_id"`
	Title       string `yaml:"title"`
	Requirement string `yaml:"requirement"`
	Priority    string `yaml:"priority,omitempty"`
	Type        string
	Status      string   `yaml:"status,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
	Created     string   `yaml:"created,omitempty"`
	SourceFile  string   `yaml:"-"` // populated by scanner, not from YAML
}

// automationFrontmatter represents the YAML frontmatter of an automation record.
// ENH-123: field names align with pipeline.RecordCommon + pipeline.AutomationRecord.
//
// CON-023 / ENH-145 / ENH-146 (transitional carrier):
//
// Post-cutover, automationFrontmatter is no longer parsed from any
// .automation.md file — production reader paths route through wiring +
// the terminal-result overlay. scanAutomationRecords (status.go) still
// builds this struct from wiring + overlay so PipelineFolderSummary and a
// few legacy gap classifiers keep compiling. The fields below are NOT a
// wire schema; they are an in-memory adapter between the new wiring layer
// and the not-yet-migrated folder-summary code.
//
// TODO(CON-023): retire LastDevResult, Cycle, Defect when the legacy
// migration bridge is removed. These fields are dropped from the wiring
// schema (CON-023 Q #20) and the new picker never consults them; they
// linger only so the transitional carrier survives the worktree window.
// LastDevResult was the historical "last development outcome" stamp,
// Cycle was the bumped-by-`automate --force` counter the legacy picker
// used as a tie-breaker (now replaced by hash-currency + framework
// precedence), and Defect was the per-record defect link list. All three
// are pinned to zero-values by scanAutomationRecords today.
type automationFrontmatter struct {
	TestCase  string `yaml:"testcase"`
	Framework string `yaml:"framework"`
	Status    string `yaml:"status"`
	Artefact  string `yaml:"artefact"`
	Adapter   string `yaml:"adapter"`
	// LastDevResult: retired field — TODO(CON-023): remove when the
	// legacy migration bridge is retired (see scanAutomationRecords).
	LastDevResult    string `yaml:"last-dev-result"`
	Result           string `yaml:"result"`            // was last-formal-result
	ExecutedArtefact string `yaml:"executed_artefact"` // was last-formal-run
	ExecutedAt       string `yaml:"executed_at"`       // RFC3339 UTC timestamp (was last-formal-run-at)
	ExecutedBy       string `yaml:"executed_by"`       // CI runner identity or tester name
	Environment      string `yaml:"environment"`       // target environment (staging, production, etc.)
	ArtefactHash     string `yaml:"artefact-hash"`
	TestCaseHash     string `yaml:"testcase-hash"` // ENH-117: spec content hash at record-write time
	Notes            string `yaml:"notes"`         // ENH-077/ENH-123: diagnostic output (was log)
	NotesSpill       string `yaml:"notes-spill"`   // ENH-077/ENH-123: relative path to full notes (was log-spill)
	Summary          string `yaml:"summary"`       // CON-023: lifted from the retired automation record onto the result-contract overlay
	Attempts         int    `yaml:"attempts"`
	// Cycle: retired field — TODO(CON-023): remove when the legacy
	// migration bridge is retired. Picker uses hash-currency +
	// framework precedence; no counter survives.
	Cycle int `yaml:"cycle"`
	// Defect: retired field — TODO(CON-023): remove when the legacy
	// migration bridge is retired. Triage app-wrong appends to
	// gtms/triage-history/<tc>.md instead.
	Defect []string `yaml:"defect"` // ENH-123: array of defect IDs (was string)
}

// taskFrontmatter represents the YAML frontmatter of a task file.
type taskFrontmatter struct {
	ID      string `yaml:"id"`
	Type    string `yaml:"type"`
	Target  string `yaml:"target"`
	Adapter string `yaml:"adapter"`
	Status  string `yaml:"status"`
	Created string `yaml:"created"`
	Branch  string `yaml:"branch"`
}

// MapReport contains the full traceability map grouped by requirement.
type MapReport struct {
	Groups   []RequirementGroup `json:"groups"`
	Unlinked []MapEntry         `json:"unlinked"`
	Summary  MapSummary         `json:"summary"`
}

// RequirementGroup represents one requirement and all its test cases.
type RequirementGroup struct {
	Requirement string     `json:"requirement"`
	TestCases   []MapEntry `json:"test_cases"`
}

// MapEntry represents one test case in the traceability map.
//
// CON-023 / ENH-145 / ENH-146 — Phase 3D wiring cutover:
//
// The compact carriers (AutomateStatus / ExecuteStatus / LastResult /
// ArtefactPath / Stale / ManualCoverage / AvailableFrameworks / drift
// fields) remain on the JSON contract because they are pipeline-stage
// labels the existing human and JSON consumers depend on — not legacy
// automation-record lifecycle fields. They are now derived from wiring
// + the latest terminal result overlay rather than from the retired
// .automation.md surface.
//
// The new fields (Wired / ManualReady / SelectedFramework / Frameworks[])
// mirror PipelineEntry's ENH-146 shape so map JSON consumers see the
// same wiring-unit identity surface as `gtms status --json`.
//
// Multi-framework discipline: Frameworks[] enumerates every wired
// framework for the TC; the compact LastResult / ExecuteStatus carry
// the worst-of-frameworks outcome so a picker-selected pass cannot
// hide a sibling framework's fail / error / skipped on the human row.
//
// SelectedFramework stays a Go `string` (empty when none qualified)
// for ergonomic internal use; the JSON contract emits `null` for the
// empty case via MapEntry.MarshalJSON / UnmarshalJSON.
type MapEntry struct {
	TestCaseID     string `json:"test_case_id"`
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	CreateStatus   string `json:"create_status"`
	AutomateStatus string `json:"automate_status"`
	ExecuteStatus  string `json:"execute_status"`
	LastResult     string `json:"last_result"`
	ArtefactPath   string `json:"artefact_path,omitempty"`
	Stale          bool   `json:"stale,omitempty"`
	// ENH-134: manual-coverage sub-state (same semantics as PipelineEntry).
	ManualCoverage string `json:"manual_coverage,omitempty"`
	// ManualStateMark (ENH-253, json:"-") is the row not-recorded marker for a
	// prime-path result the map row shows: "not recorded" | "recording not known" | "".
	ManualStateMark string `json:"-"`
	// BUG-043: frameworks available across all automation records for this TC.
	AvailableFrameworks []string `json:"available_frameworks,omitempty"`
	// BUG-079: drift diagnostic fields (same semantics as PipelineEntry).
	DriftDetected         bool   `json:"drift_detected,omitempty"`
	DriftDetectedAt       string `json:"drift_detected_at,omitempty"`
	TestCaseHashAtExecute string `json:"test_case_hash_at_execute,omitempty"`

	// CON-023 / ENH-146 wiring shape — mirrors PipelineEntry.
	Wired             bool             `json:"wired"`
	ManualReady       bool             `json:"manual_ready"`
	SelectedFramework string           `json:"-"` // emitted via (Un)MarshalJSON as `selected_framework: null|string`
	Frameworks        []FrameworkEntry `json:"frameworks"`

	// ENH-170 text-renderer carrier (json:"-"): the row's kind, so the AUTOMATE
	// stage reads "agent" for an agent's result. automate_status stays "manual" in
	// --json (AC13); run_kind is carried on the framework entry inside Frameworks[].
	RunKind string `json:"-"`

	// FilteredOut (ENH-275, json:"-"): the row is not selected by an explicit --framework
	// filter, so the map SCREEN shows a dash for it; last_result / execute_status /
	// automate_status above stay UNFILTERED so map --json keeps them (Decision 11).
	FilteredOut bool `json:"-"`

	// MissingFiles / NameMissingFiles (BUG-245, json:"-"): the missing-file mark carriers,
	// copied from the PipelineEntry this MapEntry was built from, so the map EXECUTE cell
	// carries the same "[missing file]" mark as the status LAST RESULT cell. json:"-" so
	// map --json is unchanged (AC12).
	MissingFiles     []MissingArtefactFramework `json:"-"`
	NameMissingFiles bool                       `json:"-"`

	// FrameworkTag (BUG-235, json:"-") names the frameworks that produced the EXECUTE
	// icon's worst recorded result, in framework-name order. It is non-empty ONLY when the
	// row is linked to two or more wired frameworks, no explicit --framework filter is in
	// force, the icon shows a recorded result (not "—"), and the task state did not change
	// the icon away from that recorded result (Decision 4). The CLI renders it as " [a, b]"
	// after the icon and the ⚠, before every bracketed mark (Decision 2 / AC8). The names
	// come from the worst-of-frameworks calculation, never from SelectedFramework. json:"-"
	// so map --json gains no key (AC10).
	FrameworkTag []string `json:"-"`
}

// MarshalJSON emits the ENH-146 per-TC map entry contract.
// SelectedFramework serialises as `null` when empty (no qualifying
// wiring) and as the literal framework name otherwise. Mirrors
// PipelineEntry.MarshalJSON.
func (e MapEntry) MarshalJSON() ([]byte, error) {
	type me MapEntry
	var sf *string
	if e.SelectedFramework != "" {
		s := e.SelectedFramework
		sf = &s
	}
	return json.Marshal(struct {
		me
		SelectedFramework *string `json:"selected_framework"`
	}{
		me:                me(e),
		SelectedFramework: sf,
	})
}

// UnmarshalJSON parses the ENH-146 map entry contract, accepting either
// `null` or a string for `selected_framework`. `null` and missing keys
// both clear any prior value on a reused struct. Mirrors
// PipelineEntry.UnmarshalJSON.
func (e *MapEntry) UnmarshalJSON(data []byte) error {
	type me MapEntry
	aux := struct {
		*me
		SelectedFramework *string `json:"selected_framework"`
	}{
		me: (*me)(e),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	e.SelectedFramework = ""
	if aux.SelectedFramework != nil {
		e.SelectedFramework = *aux.SelectedFramework
	}
	return nil
}

// MapSummary provides aggregate statistics for the traceability map.
type MapSummary struct {
	TotalRequirements int `json:"total_requirements"`
	TotalTestCases    int `json:"total_test_cases"`
	Automated         int `json:"automated"`
	Executed          int `json:"executed"`
	UnlinkedCount     int `json:"unlinked_count"`
}
