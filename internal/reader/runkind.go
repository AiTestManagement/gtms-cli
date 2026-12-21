package reader

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/evidence"
	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// ENH-170: how each result was run, derived from the adapter that recorded it.
//
// Decision 21: the rule that turns an adapter (plus the framework it ran under)
// into a kind and a result label lives in exactly one place -- classifyRun -- and
// is used by gtms status, gtms map and their --json. A single Go table test
// (runkind_test.go) walks the whole Decision 20 table through it, the unknown
// case included.

// RunKind constants are the four kinds a result can have (Decision 10). The empty
// string is the fifth, "not known", state (Decision 16 last rows, AC7j): no kind
// could be worked out.
const (
	RunKindPerson = "person"
	RunKindAgent  = "agent"
	RunKindScript = "script"
	RunKindImport = "import"
)

// importJunitAdapterName is the reserved adapter name gtms import stamps on an
// imported result (ENH-241). A result whose recording adapter is this name is an
// import (Decision 10). Decision 17 reserves the name so a project cannot give one
// of its own execute adapters the same name and have a real run mislabelled.
const importJunitAdapterName = "import-junit"

// ENH-275: a `--framework` value is one of three kinds of selector in the read views
// (gtms status / gtms map only):
//
//   - "agent"  -- a run-KIND filter: select the stored-"manual" (prime-path) result iff its
//     run kind is agent.
//   - "manual" -- a run-KIND filter: select the stored-"manual" result iff its kind is NOT
//     agent (a person's, or one whose kind is not known: Decision 2/8).
//   - any other value -- a stored-framework filter: it never selects a prime-path result
//     (Decision 9); the prime-path entry shows a dash under it.
//
// manualSelectedByFilter is the ONE predicate both the row builder and the folder summary
// call, so the rows and the summary cannot disagree (Decision 14). kind is a run kind as
// classifyRun returns it ("" when not known, else person/agent/script/import); for a
// prime-path result it is only "" / person / agent. filter is the EXPLICIT --framework
// value (empty means no strict filter -- not this predicate's concern).
func manualSelectedByFilter(filter, kind string) bool {
	switch filter {
	case "agent":
		return kind == RunKindAgent
	case "manual":
		return kind != RunKindAgent
	default:
		return false
	}
}

// isRunKindFilter reports whether a --framework value is a run-kind filter word (agent or
// manual) rather than a stored-framework name.
func isRunKindFilter(filter string) bool {
	return filter == "agent" || filter == "manual"
}

// classifyRun maps the adapter that recorded a result, and the framework it was
// recorded under, to the kind (run_kind in --json) and the bracket label shown in
// the LAST RESULT column and the EXECUTE line (Decisions 10 and 20).
//
//	manual-execute, manual-execute-script | manual      | person  | manual
//	agent-execute,  agent-execute-script  | manual      | agent   | agent
//	import-junit                          | <framework> | import  | <framework>, imported
//	any other execute adapter             | <framework> | script  | <framework>
//	any other adapter                     | manual      | ""      | manual   (not known, AC7j)
//
// It is a pure predicate with no I/O. An empty adapter under framework manual is
// the not-known case; an empty adapter under any other framework is a script's
// framework label with no run_kind (this cannot arise on a real result, which
// always has a recording adapter, but classifyRun stays total).
func classifyRun(adapter, framework string) (kind, bracketLabel string) {
	switch adapter {
	case "manual-execute", "manual-execute-script":
		// Always recorded under framework manual (Decision 2): a person.
		return RunKindPerson, "manual"
	case "agent-execute", "agent-execute-script":
		return RunKindAgent, "agent"
	case importJunitAdapterName:
		return RunKindImport, framework + ", imported"
	}
	if framework == "manual" {
		// Any other adapter under framework manual is of unknown kind (Decision 10
		// last row, AC7j): shown [manual], with no run_kind. Includes the empty
		// adapter (no result yet / no record matched).
		return "", "manual"
	}
	return RunKindScript, framework
}

// applyRunKinds works out run_kind, and the recording adapter and name, for every
// framework entry of a built pipeline entry, then sets the entry-level label/kind
// carriers the text renderers read. It is called once, from buildPipelineEntry, so
// the rule is applied in exactly one place for status, map, detail and their --json
// (Decision 21).
//
//   - A non-manual (script / import) entry: run_kind comes from the recording
//     adapter the overlay already carries (last_run_adapter). executed_by and
//     last_run_adapter are the overlay's -- GTMS's worked-out values (ENH-274), so
//     the plain view and --run agree (AC13a).
//   - The manual entry, plain view: the local result contract is NOT used
//     (Decision 16). last_run_adapter / executed_by / run_kind are cleared, then set
//     only from a committed record matched by content (matchPrimePathRecord) whose
//     kind is known (person / agent). An unknown-kind match (an adapter outside the
//     four) or no match leaves all three empty (AC7b, AC7j).
//   - The manual entry, --run view: the committed record is read directly, so
//     last_run_adapter stays (AC7j); run_kind and executed_by are kept only when the
//     kind is known.
//
// primeIdx is the per-command index of gtms/execution (newPrimeRecordIndex), built
// once per multi-test-case view and reused here so the directory is listed once per
// command, not once per test case (peer-review advisory). It may be nil (the
// single-test-case path), in which case a one-off index is built via
// matchPrimePathRecord. Behaviour is identical either way.
func applyRunKinds(projectRoot, tcID string, entry *PipelineEntry, manual *manualRecord, runMode bool, primeIdx *primeRecordIndex) {
	for i := range entry.Frameworks {
		fe := &entry.Frameworks[i]
		if fe.Framework == "manual" {
			if !runMode {
				fe.LastRunAdapter = ""
				fe.ExecutedBy = ""
				fe.RunKind = ""
				if manual != nil && manual.ArtefactPath != "" {
					abs := filepath.Join(projectRoot, filepath.FromSlash(manual.ArtefactPath))
					var adapter, name string
					var ok bool
					if primeIdx != nil {
						adapter, name, ok = primeIdx.match(tcID, abs)
					} else {
						adapter, name, ok = matchPrimePathRecord(projectRoot, tcID, abs)
					}
					if ok {
						if kind, _ := classifyRun(adapter, "manual"); kind != "" {
							fe.LastRunAdapter = adapter
							fe.ExecutedBy = name
							fe.RunKind = kind
						}
					}
				}
			} else {
				kind, _ := classifyRun(fe.LastRunAdapter, "manual")
				if kind != "" {
					fe.RunKind = kind
				} else {
					fe.RunKind = ""
					fe.ExecutedBy = "" // unknown-kind manual record: no name (AC7j)
				}
			}
			continue
		}
		// Script / import: kind from the overlay adapter, only when a result exists.
		if fe.LastRunAdapter != "" {
			fe.RunKind, _ = classifyRun(fe.LastRunAdapter, fe.Framework)
		}
	}

	// Entry-level carriers from the entry that represents the row (entry.Framework,
	// set to the row's framework even when SelectedFramework is empty on a manual-only
	// default view), else the selected framework.
	rowFw := entry.Framework
	if rowFw == "" {
		rowFw = entry.SelectedFramework
	}
	for i := range entry.Frameworks {
		fe := entry.Frameworks[i]
		if fe.Framework == rowFw {
			_, entry.Label = classifyRun(fe.LastRunAdapter, fe.Framework)
			entry.RunKind = fe.RunKind
			break
		}
	}
}

// cachedRecord is one entry of the per-command index: the parsed execution record
// of a *.results.yaml file (nil when it could not be read), whether it passed the
// Decision-4 gate (BUG-253), whether it also passes the strict by-run check, and the
// paths of its ENH-265 kept copy. It is filled the first time the file is opened and
// reused on every later need (BUG-253 AC3).
type cachedRecord struct {
	rf    *execution.ResultsFile
	valid bool // Decision 4 (BUG-253): exactly one row AND the file name agrees with task_id + tc_id
	// strictValid additionally passes readableExecutionRecord's by-run checks (single
	// YAML document, accepted schema_version, top-level adapter, RFC3339 completed_at,
	// a pass/fail/skip/error outcome, a valid run). The ENH-170 match requires it so a
	// damaged record never wins the kind (CLAUDE-001); the time/run join does NOT, so
	// the relaxed gate of trap 2 still reads the schema-1.0 / no-adapter records.
	strictValid bool
	copyAbs     string
	copyRel     string
}

// primeRecordIndex is one listing of gtms/execution for a command (BUG-253
// Decision 1). It is built once -- a single os.ReadDir -- and groups the record
// file NAMES by the test case each names (namedTC), WITHOUT opening any of them. A
// record is opened only when a shown test case asks for it (candidatesForTC), at
// most once, and cached. So a plain view of gtms status / gtms map opens only the
// records of the test cases it shows (AC2), each at most once (AC3), and a view
// with no prime-path result opens none at all (AC4).
//
// CODEX-001 guards are preserved: the directory is resolved through
// pathsafe.ResolveUnderRoot (a symlink or junction pointing outside the project is
// refused, giving an empty index -- never a failure), and each record is Lstat'd
// (no follow) and required to be a regular file before it is read, so a symlink or
// FIFO at a *.results.yaml name is passed over (AC7h). The Decision-4 gate demands
// exactly the name and one row (BUG-253 trap 2): schema_version, a top-level
// adapter and a valid run are NOT required of a plain-view record, so the
// schema-1.0 / no-adapter records the time/run join has always read keep working.
type primeRecordIndex struct {
	dir     string // resolved execution dir ("" when unsafe or absent: empty index)
	relExec string // project-relative execution dir, for copy paths
	byTC    map[string][]string
	cache   map[string]*cachedRecord
}

// primeIndexListDir and primeIndexReadFile are the filesystem seams the per-command
// index reads through, so a Go test can count exactly which records are listed and
// opened (BUG-253 AC1-AC4), the same seam pattern as wiringScanFn. Production uses
// os.ReadDir and os.ReadFile. The index reads a record's bytes once (primeIndexReadFile)
// and from those bytes derives both the lenient Decision-4 parse (the time/run join,
// trap 2) and the strict by-run validity (the ENH-170 match, CLAUDE-001).
var (
	primeIndexListDir  = os.ReadDir
	primeIndexReadFile = os.ReadFile
)

// namedTC returns the test case a *.results.yaml file NAMES, taken from the file
// name alone (BUG-253 Decision 1): the part after the first "--", before the
// ".results.yaml" ending. A GTMS task id is "task-<hex>" and holds no "--", so the
// first "--" always separates the task id from the tc id of a record GTMS wrote;
// the Decision-4 gate (not this grouping) is the authority on whether the name
// agrees with the content, so a non-conforming name simply groups where no lookup
// finds it. "" when the name holds no "--".
func namedTC(name string) string {
	base := strings.TrimSuffix(name, ".results.yaml")
	i := strings.Index(base, "--")
	if i < 0 {
		return ""
	}
	return base[i+2:]
}

// newPrimeRecordIndex lists gtms/execution once and groups the record file names by
// the test case each names, opening nothing. Build it once per command and reuse it
// across the view.
func newPrimeRecordIndex(projectRoot string) *primeRecordIndex {
	relExec := layout.Current().Execution
	idx := &primeRecordIndex{
		relExec: relExec,
		byTC:    map[string][]string{},
		cache:   map[string]*cachedRecord{},
	}
	dir, _, rerr := pathsafe.ResolveUnderRoot(projectRoot, relExec)
	if rerr != nil {
		return idx // unsafe directory: empty index (no match), never a failure
	}
	idx.dir = dir
	entries, derr := primeIndexListDir(dir)
	if derr != nil {
		return idx // absent or unreadable directory: empty index
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".results.yaml") {
			continue
		}
		// Group by the NAME alone -- no stat, no open (AC1/AC4). The file is opened
		// lazily, only if a shown test case asks for it.
		tc := namedTC(name)
		idx.byTC[tc] = append(idx.byTC[tc], name)
	}
	return idx
}

// open reads and gates one record the first time it is asked for, then caches it so
// every later need reuses the single open (BUG-253 AC3). It applies the CODEX-001
// Lstat guard and the Decision-4 gate.
func (idx *primeRecordIndex) open(name string) *cachedRecord {
	if rec, ok := idx.cache[name]; ok {
		return rec
	}
	rec := idx.load(name)
	idx.cache[name] = rec
	return rec
}

func (idx *primeRecordIndex) load(name string) *cachedRecord {
	rec := &cachedRecord{}
	if idx.dir == "" {
		return rec
	}
	abs := filepath.Join(idx.dir, name)
	// CODEX-001: Lstat (no follow) and require a regular file before reading, as
	// LoadRunResults does. A symlink, FIFO, directory or other non-ordinary file at a
	// *.results.yaml name is passed over -- a symlink could lead outside the project
	// and a FIFO could block gtms status, so neither is read (AC7h).
	if fi, lerr := os.Lstat(abs); lerr != nil || !fi.Mode().IsRegular() {
		return rec
	}
	data, derr := primeIndexReadFile(abs)
	if derr != nil {
		return rec // unreadable: passed over (AC7h)
	}
	// Lenient parse for the time/run join and the Decision-4 gate (trap 2): plain
	// yaml.Unmarshal, as execution.Read does -- it reads the first document and does
	// not require schema_version, adapter or a valid run.
	var rf execution.ResultsFile
	if uerr := yamldecode.Unmarshal(data, &rf); uerr != nil {
		return rec // not valid YAML: passed over (AC7h)
	}
	rec.rf = &rf
	// Decision 4 (BUG-253): a file is a record of a test case only when it has exactly
	// one result row AND its name equals task_id + "--" + tc_id + ".results.yaml". The
	// name is COMPARED with the content (trap 1), never matched to an id shape. Nothing
	// else is demanded (trap 2): no schema_version, adapter or run check here.
	if len(rf.Results) != 1 {
		return rec
	}
	tcID := rf.Results[0].TCID
	if name != rf.TaskID+execution.ResultsFileSuffix(tcID) {
		return rec
	}
	rec.valid = true
	// CLAUDE-001: the ENH-170 match additionally requires the strict by-run checks,
	// computed from the SAME bytes so the record is opened once (AC3). A damaged record
	// (bad/absent schema_version or adapter, a second YAML document, an unparseable
	// completed_at, an invalid run) therefore never wins the match, as before this
	// change (AC7h, Decision 5); the time/run join above keeps the relaxed gate.
	if _, verr := validateExecutionRecordBytes(data, name); verr == nil {
		rec.strictValid = true
	}
	rec.copyRel = filepath.ToSlash(filepath.Join(idx.relExec, rf.TaskID+execution.ManualResultFileSuffix(tcID)))
	rec.copyAbs = filepath.Join(idx.dir, rf.TaskID+execution.ManualResultFileSuffix(tcID))
	return rec
}

// candidatesForTC returns the gated records whose file name names tcID (BUG-253
// Decision 1): the only files opened are those ending "--<tcID>.results.yaml", each
// opened at most once, and only the ones that pass the Decision-4 gate are returned.
func (idx *primeRecordIndex) candidatesForTC(tcID string) []*cachedRecord {
	if idx == nil || tcID == "" {
		return nil
	}
	var out []*cachedRecord
	for _, name := range idx.byTC[tcID] {
		rec := idx.open(name)
		if rec == nil || !rec.valid {
			continue
		}
		out = append(out, rec)
	}
	return out
}

// match implements Decision 16 for the plain view against the per-command index: it
// finds the committed execution record whose kept copy (ENH-265) matches the
// current manual result file, and returns that record's adapter and executed_by. ok
// is false when no record matches -- the commonest case being a result file primed
// and not yet executed, or edited after it was recorded.
//
// The match (Decision 16):
//   - only a gated record (BUG-253 Decision 4) whose own framework is "manual" is a
//     candidate, and only records whose file name names tcID are opened at all;
//   - the record's kept copy must be an ordinary readable file that agrees with
//     the record on the test case, the result and the run (ENH-265 Decision 6,
//     checked by evidence.ReadEvidence);
//   - the copy and the live result file must be byte-identical after the four
//     top-level GTMS-maintained lines are removed from both (test_case_hash plus the
//     three drift lines; see stripGTMSMaintainedLines). gtms prime --update-hash and
//     a drift-warned execute change only those lines (BUG-258);
//   - among several matches, the latest by the shared ENH-254 order wins
//     (resulttime.More -- no second copy of that order, AC7g).
//
// It never fails the caller: any unreadable, missing, odd or disagreeing file is
// passed over, so the plain view does not break on damage (AC7h, AC7b).
func (idx *primeRecordIndex) match(tcID, manualFileAbs string) (adapter, executedBy string, ok bool) {
	if idx == nil || tcID == "" || manualFileAbs == "" {
		return "", "", false
	}
	candidates := idx.candidatesForTC(tcID)
	if len(candidates) == 0 {
		return "", "", false
	}
	live, err := os.ReadFile(manualFileAbs)
	if err != nil {
		return "", "", false
	}
	liveStripped := stripGTMSMaintainedLines(live)

	var best resulttime.Candidate
	var bestAdapter, bestExecutedBy string
	found := false

	for _, c := range candidates {
		rf := c.rf
		// CLAUDE-001: the match uses only records that also pass the strict by-run
		// check, so ENH-170 keeps passing over a damaged record even though the
		// relaxed Decision-4 gate (for the time/run join) would admit it (AC7h).
		if !c.strictValid {
			continue
		}
		// Only a record of the framework manual can be matched (Decision 16).
		if rf.Framework != "manual" {
			continue
		}
		row := rf.Results[0]

		// CODEX-001 (REV-397): a row whose run reported no result (ENH-263
		// result_reported: false) cannot be the source of the file's result, so it can
		// never make the file `recorded`. Pass it over, as hasUnknownCandidate does for
		// the `unknown` path, so such a file is `filled`.
		if row.ResultReported != nil && !*row.ResultReported {
			continue
		}

		// ENH-265 Decision 6 agreement (tc, result, run); also rejects a missing,
		// unreadable, non-regular or invalid copy. nil = no copy; Broken = unusable.
		ev := evidence.ReadEvidence(c.copyAbs, c.copyRel, evidence.Want{
			TestCaseID: tcID,
			RawResult:  row.Outcome,
			Run:        rf.Run,
		})
		if ev == nil || ev.Broken() {
			continue
		}

		// CODEX-001: ReadEvidence already inspected the copy as a plain file (it
		// returns Broken for a link or non-regular copy, caught above). Re-check with a
		// no-follow Lstat before reading the bytes, so the byte read cannot follow a
		// symlink or block on a FIFO. An unsafe copy is passed over (AC7h).
		if cfi, clerr := os.Lstat(c.copyAbs); clerr != nil || !cfi.Mode().IsRegular() {
			continue
		}
		copyBytes, cerr := os.ReadFile(c.copyAbs)
		if cerr != nil {
			continue
		}
		if !bytes.Equal(liveStripped, stripGTMSMaintainedLines(copyBytes)) {
			// Only the GTMS-maintained lines may differ (AC7i; BUG-258 adds the three
			// drift lines to that set); any other change -> no match.
			continue
		}

		cand := resulttime.NewCandidate(row.ExecutedAt, rf.CompletedAt, "", row.Outcome == "pass", rf.TaskID)
		if !found || resulttime.More(cand, best) {
			best = cand
			bestAdapter = rf.Adapter
			bestExecutedBy = rf.ExecutedBy
			found = true
		}
	}
	if !found {
		return "", "", false
	}
	return bestAdapter, bestExecutedBy, true
}

// lastRunAt is the BUG-253 scoped form of manualExecutionLastRunAt: it returns the
// canonicalised recorded time, the validated run and the row's executed_at of the
// latest committed framework-manual record of tcID with the given outcome, reading
// only that test case's own records through the per-command index. The selection is
// the BUG-162/ENH-254 rule, unchanged; only the set of files opened is narrowed to
// the ones the file name names for tcID and gated by Decision 4.
func (idx *primeRecordIndex) lastRunAt(tcID, normalisedOutcome string) (runAt, run, execAt, env string) {
	if idx == nil || tcID == "" || normalisedOutcome == "" {
		return "", "", "", ""
	}
	var best resulttime.Candidate
	var bestRunAt, bestRun, bestExec, bestEnv string
	found := false

	for _, c := range idx.candidatesForTC(tcID) {
		rf := c.rf
		row := rf.Results[0] // Decision 4: exactly one row, and it is tcID's.
		// Framework may be declared file-level or per-row; accept either.
		fw := row.Framework
		if fw == "" {
			fw = rf.Framework
		}
		if fw != "manual" {
			continue
		}
		if normaliseManualResult(row.Outcome) != normalisedOutcome {
			continue
		}
		// B2: completed_at must be present and RFC3339-parseable.
		parsed, pErr := time.Parse(time.RFC3339, rf.CompletedAt)
		if pErr != nil {
			continue
		}
		cand := resulttime.NewCandidate(row.ExecutedAt, rf.CompletedAt, "", normalisedOutcome == "pass", rf.TaskID)
		if !found || resulttime.More(cand, best) {
			best = cand
			found = true
			// Canonicalize completed_at to whole-second UTC "Z" so recordSupersedes'
			// comparison (entry.LastRunAt >= task.Created) stays chronologically correct.
			bestRunAt = parsed.UTC().Format(time.RFC3339)
			bestExec = row.ExecutedAt
			// ENH-240 (cycle-3 refix): a committed execution record is hand-editable, so
			// its run is kept for display only when it passes the shared run-name rule.
			if runlabel.IsValidName(rf.Run) {
				bestRun = rf.Run
			} else {
				bestRun = ""
			}
			// ENH-249 T1: the environment the execution was filed under, from the same
			// committed record, for the plain manual entry (screen + folder/map JSON).
			// A non-text environment never decodes into the string field, so a damaged
			// record contributes no environment here.
			bestEnv = rf.Environment
		}
	}

	if !found {
		return "", "", "", ""
	}
	return bestRunAt, bestRun, bestExec, bestEnv
}

// matchPrimePathRecord is the single-call form of the match: it builds a one-off
// index and matches against it. It keeps the direct API for tests. Multi-test-case
// views build the index once (newPrimeRecordIndex) and reuse it through
// applyRunKinds.
func matchPrimePathRecord(projectRoot, tcID, manualFileAbs string) (adapter, executedBy string, ok bool) {
	return newPrimeRecordIndex(projectRoot).match(tcID, manualFileAbs)
}

// Manual-result-state constants (ENH-253 Decision 2): the recording state of a
// prime-path (framework manual) result file, as the plain read views report it.
const (
	ManualStatePrepared = "prepared" // the file is stamped and holds no result
	ManualStateFilled   = "filled"   // the file holds a result, no record's kept copy matches it, and no record could be its record
	ManualStateRecorded = "recorded" // the file matches the kept copy of a usable framework-manual execution record (the match of ENH-170 Decision 16 / BUG-258)
	ManualStateUnknown  = "unknown"  // the file holds a result, no copy matches, and a record exists that could be its record but cannot settle it
)

// manualResultState derives the ENH-253 recording state of one prime-path result
// file. It returns "" when no result file exists, else one of the four constants
// above (Decision 2). idx is the shared per-command index (BUG-253); when nil a
// one-off index is built (the single-test-case path), so the directory is listed
// once per command and each record opened at most once -- the same records the
// match already opens, so this adds no execution-record reads to the per-TC plain
// view (Decision 8 / AC16).
func manualResultState(projectRoot, tcID string, manual *manualRecord, idx *primeRecordIndex) string {
	if manual == nil {
		return "" // no result file -> no state (AC1)
	}
	if manual.Result == "" {
		return ManualStatePrepared // stamped, no result typed in (AC1)
	}
	// A non-empty result:, including an invalid value like "maybe", is past here:
	// something is typed in (AC17b).
	if idx == nil {
		idx = newPrimeRecordIndex(projectRoot)
	}
	abs := filepath.Join(projectRoot, filepath.FromSlash(manual.ArtefactPath))
	if _, _, ok := idx.match(tcID, abs); ok {
		return ManualStateRecorded // the file matches a usable record's kept copy (BUG-258 match)
	}
	if idx.hasUnknownCandidate(tcID, abs, manual.Result, manual.Run) {
		return ManualStateUnknown
	}
	return ManualStateFilled
}

// hasUnknownCandidate reports whether the test case has an execution record that
// could be the record of this file's typed-in result but whose record/kept-copy
// pair cannot settle it (ENH-253 Decision 2's `unknown` rule). It is consulted only
// after match() has already failed (so no candidate's copy is byte-equal to the live
// file). fileResultNorm is the live file's normalised result and fileRun its `run:`
// line ("" when it has none).
//
// A record makes the state unknown when:
//   - it cannot be read at all (unparseable YAML: rec.rf == nil) -- it may have been
//     this file's record and nothing in it can be compared (AC6); or
//   - it is a plausible candidate (a readable, Decision-4-valid, framework-manual
//     record of the same result and a compatible run, whose row did report a result)
//     AND its kept copy is unusable: missing, unreadable, a link / non-regular file,
//     or disagreeing with the record on the test case, result or run (AC6).
//
// A record that could not be this file's record never makes it unknown: a readable
// record of another test case, framework, result or run, or one whose run reported no
// result (ENH-263 result_reported: false), or a plausible candidate whose kept copy
// IS usable (the pair is fine; the match merely failed on content -- a later edit).
// With only such records, or none, the state is `filled` (AC6a).
func (idx *primeRecordIndex) hasUnknownCandidate(tcID, manualFileAbs, fileResultNorm, fileRun string) bool {
	if idx == nil || tcID == "" {
		return false
	}
	for _, name := range idx.byTC[tcID] {
		rec := idx.open(name)
		if rec == nil {
			continue
		}
		if rec.rf == nil {
			// A record named for this test case that cannot be read at all: it may
			// have been this file's record (AC6; tc-5d3b0c70 step 6).
			return true
		}
		if !rec.valid {
			// Readable but Decision-4-invalid (wrong row count, or the row names
			// another test case): not a record of this file (AC6a; tc-9bf1536b step 8).
			continue
		}
		rf := rec.rf
		if rf.Framework != "manual" {
			continue // another framework is never a prime-path record (tc-9bf1536b step 7)
		}
		row := rf.Results[0] // Decision 4: exactly one row, and it is tcID's.
		if row.ResultReported != nil && !*row.ResultReported {
			continue // the run reported no result (ENH-263; tc-9bf1536b steps 3-4)
		}
		if normaliseManualResult(row.Outcome) != fileResultNorm {
			continue // a record of another result cannot be this file's (tc-9bf1536b step 1)
		}
		if !manualRunCompatible(fileRun, rf.Run) {
			continue // a record under another run than the file names (tc-9bf1536b step 2)
		}
		// Plausible candidate: examine the record/kept-copy pair, mirroring match().
		ev := evidence.ReadEvidence(rec.copyAbs, rec.copyRel, evidence.Want{
			TestCaseID: tcID,
			RawResult:  row.Outcome,
			Run:        rf.Run,
		})
		if ev == nil || ev.Broken() {
			return true // no copy, or an unusable one (tc-5d3b0c70 steps 1-3; AC6)
		}
		// CODEX-001 parity with match(): re-check the copy as a plain file before trust.
		if cfi, clerr := os.Lstat(rec.copyAbs); clerr != nil || !cfi.Mode().IsRegular() {
			return true
		}
		if _, cerr := os.ReadFile(rec.copyAbs); cerr != nil {
			return true
		}
		// The pair is usable and simply does not match the live file (match already
		// failed on content): a later edit. This record contributes `filled`, not
		// unknown (tc-bbc39037 step 6). Keep scanning other records.
	}
	return false
}

// manualRunCompatible reports whether an execution record under recordRun could be
// the record of a live manual file whose `run:` line is fileRun (ENH-253 Decision 2,
// mirroring ENH-265 Decision 6 / lastRunAt). A file with no run line is compatible
// with a record under any run or none; a file with a run line only with a record
// under that same run. An invalid record run is treated as no run.
func manualRunCompatible(fileRun, recordRun string) bool {
	if fileRun == "" {
		return true
	}
	if !runlabel.IsValidName(recordRun) {
		return false
	}
	return recordRun == fileRun
}

// gtmsMaintainedLinePrefixes are the top-level YAML keys GTMS itself maintains on a
// manual result file after the ENH-265 kept copy is taken, and that the content match
// therefore leaves out of the comparison (Decision 16; BUG-258):
//
//   - test_case_hash             -- rewritten by gtms prime --update-hash
//     (internal/cli/prime.go testcaseHashRe).
//   - drift-detected,
//     drift-detected-at,
//     test_case_hash_at_execute  -- appended by the built-in and script execute
//     adapters when the spec changed since prime
//     (internal/adapter/builtin_action.go); the same three lines gtms prime
//     --update-hash strips (internal/cli/prime.go driftFieldRe).
//
// None is a prefix of another: the ':' right after "hash" keeps "test_case_hash:"
// distinct from "test_case_hash_at_execute:", and the '-' keeps "drift-detected:"
// distinct from "drift-detected-at:", so each needs its own entry.
var gtmsMaintainedLinePrefixes = [][]byte{
	[]byte("test_case_hash:"),
	[]byte("drift-detected:"),
	[]byte("drift-detected-at:"),
	[]byte("test_case_hash_at_execute:"),
}

// driftLinePrefixes are the three lines GTMS appends on a drift-warned execute. The
// scaffolded script adapters append them after a blank line (`printf '\ndrift-...'`,
// internal/scaffold/templates.go) and remove only the drift lines on a repeat, so blank
// lines accumulate before the block. An empty line directly before a dropped drift line
// is therefore dropped too (BUG-258 round 2).
var driftLinePrefixes = [][]byte{
	[]byte("drift-detected:"),
	[]byte("drift-detected-at:"),
	[]byte("test_case_hash_at_execute:"),
}

func hasAnyPrefix(b []byte, prefixes [][]byte) bool {
	for _, p := range prefixes {
		if bytes.HasPrefix(b, p) {
			return true
		}
	}
	return false
}

// stripGTMSMaintainedLines removes the top-level GTMS-maintained lines (see
// gtmsMaintainedLinePrefixes) from YAML bytes, preserving every other byte, so two
// manual result files that differ only in those GTMS lines compare equal (Decision 16,
// BUG-258). Without this, the three drift lines an execute appends to the live file --
// but not to the kept copy, which was taken before the adapter ran (ENH-265) -- would
// turn an agent's drift-warned result into one of unknown kind (AC7i, BUG-258). No line
// a person or an agent types is removed: an edit to the result, a step, a note or any
// other field still breaks the match.
//
// Two further differences GTMS itself causes are ignored, on both sides (BUG-258
// round 2, owner decision 2026-12-13): (a) every empty line directly before a dropped
// drift line -- the scaffolded scripts insert one and accumulate more on each repeat --
// and (b) empty lines at the very end of the file, which also makes a missing or extra
// final newline immaterial (CLAUDE-002). Nothing else is loosened: a change to any other
// line still breaks the match (AC4).
func stripGTMSMaintainedLines(b []byte) []byte {
	lines := bytes.SplitAfter(b, []byte("\n")) // keep the trailing \n on each piece
	out := make([][]byte, 0, len(lines))
	for _, ln := range lines {
		trimmed := bytes.TrimRight(ln, "\r\n")
		if hasAnyPrefix(trimmed, gtmsMaintainedLinePrefixes) {
			// (a) an empty line directly before a dropped drift line is dropped too.
			if hasAnyPrefix(trimmed, driftLinePrefixes) {
				for len(out) > 0 && len(bytes.TrimRight(out[len(out)-1], "\r\n")) == 0 {
					out = out[:len(out)-1]
				}
			}
			continue
		}
		out = append(out, ln)
	}
	res := bytes.Join(out, nil)
	// (b) empty lines at the very end of the file are ignored, which also makes a
	// missing or extra final newline immaterial (CLAUDE-002).
	return bytes.TrimRight(res, "\r\n")
}
