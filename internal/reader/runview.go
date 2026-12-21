package reader

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aitestmanagement/gtms-cli/internal/envlabel"
	"github.com/aitestmanagement/gtms-cli/internal/execution"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// ENH-243: the --run read side.
//
// Under --run every result comes from the committed execution records
// (gtms/execution/*.results.yaml), and nothing else (Owner Decision 2). These
// records are committed, so --run can show results plain status cannot: on a
// fresh clone (where .gtms/results/ is gitignored and gone) and after
// gtms reset (which leaves the execution records). The result contracts under
// .gtms/results/ and the manual result file are never read for a by-run view.
//
// This file owns: validating each execution record (Owner Decision 13,
// stop-on-broken), deciding whether a run name is used anywhere, and selecting
// the result that counts within a run per the one shared ENH-254 order
// (resulttime.More). The selected results are returned as RunView overlay hits,
// which buildPipelineEntry renders with the restricted field set of Decision 7.

// acceptedSchemaVersions is the set of execution-record schema versions GTMS
// writes and will read under --run (Owner Decision 13). Today there is one.
var acceptedSchemaVersions = map[string]bool{"0.1": true}

// RunRecordError is raised when a *.results.yaml file in gtms/execution/ cannot
// be read as an execution record under --run (Owner Decision 13). It stops the
// command: GTMS cannot tell which run or test case a broken record belonged to,
// so carrying on could show a real result as "not run". The message names the
// file and the reason, and never a record ID (ENH-214).
type RunRecordError struct {
	Path   string // project-relative path to the offending file
	Reason string
}

func (e *RunRecordError) Error() string {
	return fmt.Sprintf("cannot read execution record %s: %s", e.Path, e.Reason)
}

// RunRead is the result of scanning the execution records for one run name. It
// is opaque to the CLI: the CLI learns only whether the run was found anywhere
// (Found), then passes it to the PipelineStatusForRun* entry points.
type RunRead struct {
	runName string
	overlay map[string]overlayHit // keyed overlayKey(tc, framework); RunView hits
	found   bool
}

// Found reports whether any readable execution record in the project carries the
// requested run name (Owner Decision 6 / AC10). A valid name that no record
// carries is an error the CLI reports before printing anything.
func (r *RunRead) Found() bool { return r.found }

// LoadRunResults scans every *.results.yaml in gtms/execution/, validates each
// one as a readable execution record (stopping with a *RunRecordError on the
// first broken file, regardless of scope), records which run names are used, and
// builds the RunView overlay for runName: for each (test case, framework) the
// one record chosen by the shared ENH-254 order among that run's records.
func LoadRunResults(projectRoot, runName string) (*RunRead, error) {
	// CODEX-002: resolve gtms/execution through the shared containment boundary
	// before listing it, so a symlink or junction that points outside the project
	// is refused rather than followed. A not-yet-created directory resolves to a
	// path under the root with no error (handled by the IsNotExist branch below).
	relExec := layout.Current().Execution
	dir, _, rerr := pathsafe.ResolveUnderRoot(projectRoot, relExec)
	if rerr != nil {
		return nil, fmt.Errorf("resolving execution directory %s: %w", relExec, rerr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			// No execution records at all: the run cannot be found, but this is not
			// a broken-record error. The CLI turns !Found into the unknown-run message.
			return &RunRead{runName: runName, overlay: map[string]overlayHit{}, found: false}, nil
		}
		return nil, fmt.Errorf("reading execution directory: %w", err)
	}

	type stamped struct {
		cand resulttime.Candidate
		hit  overlayHit
	}
	by := make(map[string]stamped)
	found := false

	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".results.yaml") {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(layout.Current().Execution, name))
		abs := filepath.Join(dir, name)

		// Owner Decision 13: a non-regular file at a *.results.yaml name (a directory,
		// a symlink, a special file) stops the command. Lstat so a symlink is seen as
		// a link, not followed.
		fi, lerr := os.Lstat(abs)
		if lerr != nil {
			return nil, &RunRecordError{Path: rel, Reason: "the file cannot be read"}
		}
		if !fi.Mode().IsRegular() {
			return nil, &RunRecordError{Path: rel, Reason: "it is not a regular file"}
		}

		rf, verr := readableExecutionRecord(abs, name)
		if verr != nil {
			return nil, &RunRecordError{Path: rel, Reason: verr.Error()}
		}

		// A readable record whose run matches is proof the run is used in the
		// project (Owner Decision 6 / AC10) and a candidate for the overlay.
		if rf.Run != runName {
			continue
		}
		found = true

		row := rf.Results[0]
		key := overlayKey(row.TCID, rf.Framework)
		cand := resulttime.NewCandidate(row.ExecutedAt, rf.CompletedAt, "", row.Outcome == "pass", rf.TaskID)
		hit := runOverlayHit(rf, row)
		prev, ok := by[key]
		if !ok || resulttime.More(cand, prev.cand) {
			by[key] = stamped{cand: cand, hit: hit}
		}
	}

	overlay := make(map[string]overlayHit, len(by))
	for k, v := range by {
		overlay[k] = v.hit
	}
	return &RunRead{runName: runName, overlay: overlay, found: found}, nil
}

// runOverlayHit builds the RunView overlay hit for the chosen execution record
// and its single result row. It carries only what Owner Decision 7 allows, and
// computes the two displayed times by the ENH-254 trust rule:
//
//   - executed_at present and trustworthy: the time ran is executed_at, the
//     recorded time is completed_at.
//   - executed_at present but untrustworthy (unreadable, or more than the clock
//     allowance after completed_at): no time ran is shown, and the untrusted value
//     appears nowhere; the recorded time is completed_at.
//   - executed_at absent: the time ran is completed_at, and there is no separate
//     recorded time.
func runOverlayHit(rf *execution.ResultsFile, row execution.TestResult) overlayHit {
	completed := canonicalTime(rf.CompletedAt)

	var executedDisplay string
	if row.ExecutedAt != "" {
		if _, ok := resulttime.TrustworthyTimeRan(row.ExecutedAt, rf.CompletedAt, ""); ok {
			executedDisplay = canonicalTime(row.ExecutedAt)
		} else {
			// Untrusted: never show the supplied value; fall back to the recorded time
			// as the only time, with no "time ran".
			executedDisplay = ""
		}
	} else {
		executedDisplay = completed
	}

	result := row.Outcome
	if result == "skip" {
		result = "skipped"
	}

	// ENH-265: the manual-result copy for this record, found by the record's own
	// name (Decision 2). Only a manual result keeps a copy; for any other framework
	// the field stays empty and no evidence is read.
	evidenceCopyRel := ""
	if rf.Framework == "manual" {
		evidenceCopyRel = filepath.ToSlash(filepath.Join(
			layout.Current().Execution, rf.TaskID+execution.ManualResultFileSuffix(row.TCID)))
	}

	return overlayHit{
		RunView:         true,
		EvidenceCopyRel: evidenceCopyRel,
		Result:          result,
		ExecutedAt:      executedDisplay,
		RecordedAt:      completed,
		Run:             rf.Run,
		Summary:         row.Message,
		Adapter:         rf.Adapter,
		// ENH-170: who GTMS worked out ran the test, from the committed execution
		// record (ENH-274). Under --run the Run by line and executed_by come from
		// here (Decision 12). classifyRun/buildPipelineEntry decides whether to show
		// it: a known kind shows it; an unknown-kind manual record suppresses it.
		ExecutedBy: rf.ExecutedBy,
		// ENH-257: the additive triage fields let `gtms triage --run` read a note's
		// snapshot off the same chosen execution record that status --run selects, so
		// the two commands never pick different results (AC4). RawResult is the RAW
		// contract outcome (pass|fail|skip|error), NOT the skip->skipped display value.
		// ENH-263: Artefact and ArtefactHash now both come from the record (Decision 8):
		// a script record carries its test file's hash, so a by-run triage note saves it
		// (Decision 11); a prime-path or pre-ENH-263 record carries none and the note
		// saves none. ResultReported is the Decision-9 marker, which triage --run reads
		// to refuse a run that reported no result.
		Task:           rf.TaskID,
		RawResult:      row.Outcome,
		RawCompleted:   rf.CompletedAt,
		Artefact:       rf.Artefact,
		ArtefactHash:   rf.ArtefactHash,
		ResultReported: row.ResultReported,
		// ENH-249: the environment the committed record carries, so the --run / --no-run
		// views show it (Decision 9). A non-text value never reaches here -- the record
		// would have been rejected as unreadable in checkNewFieldNodes.
		Environment: rf.Environment,
	}
}

// canonicalTime normalises an RFC3339 time to whole-second UTC "Z". A value that
// does not parse is returned unchanged (readability already guarantees
// completed_at parses; a displayed executed_at has passed the trust parse).
func canonicalTime(s string) string {
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.UTC().Format(time.RFC3339)
}

// readableExecutionRecord reads and validates one execution record per Owner
// Decision 13. It returns the parsed record when every condition holds, or an
// error whose message is the human reason the file is not a readable record.
// name is the base file name, used to check the task ID and test case ID in the
// name match the content.
func readableExecutionRecord(abs, name string) (*execution.ResultsFile, error) {
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("the file cannot be read")
	}
	return validateExecutionRecordBytes(data, name)
}

// validateExecutionRecordBytes is the by-run record check applied to bytes already
// in hand, so a caller that has read the file once (the BUG-253 plain-view index)
// can reuse the read to decide strict validity without opening the file again
// (AC3). readableExecutionRecord is this plus the os.ReadFile.
func validateExecutionRecordBytes(data []byte, name string) (*execution.ResultsFile, error) {
	// CODEX-003: a *.results.yaml is a single document. yaml.Unmarshal would read
	// only the first document and silently ignore a malformed or extra second one,
	// so an execution record is read with a decoder and the file is broken unless it
	// holds exactly one document (a second Decode must return io.EOF).
	dec := yamldecode.NewDecoder(bytes.NewReader(data))
	var rf execution.ResultsFile
	if derr := dec.Decode(&rf); derr != nil {
		return nil, fmt.Errorf("it is not valid YAML")
	}
	var extra interface{}
	switch derr := dec.Decode(&extra); {
	case derr == io.EOF:
		// Exactly one document, as required.
	case derr == nil:
		return nil, fmt.Errorf("it holds more than one YAML document")
	default:
		return nil, fmt.Errorf("its trailing content is not a valid YAML document")
	}
	if !acceptedSchemaVersions[rf.SchemaVersion] {
		return nil, fmt.Errorf("its schema_version %q is not one GTMS writes", rf.SchemaVersion)
	}
	if rf.TaskID == "" {
		return nil, fmt.Errorf("it has no task_id")
	}
	if rf.Framework == "" {
		return nil, fmt.Errorf("it has no framework")
	}
	if rf.Adapter == "" {
		return nil, fmt.Errorf("it has no top-level adapter")
	}
	if rf.CompletedAt == "" {
		return nil, fmt.Errorf("it has no completed_at")
	}
	if _, perr := time.Parse(time.RFC3339, rf.CompletedAt); perr != nil {
		return nil, fmt.Errorf("its completed_at %q is not a readable time", rf.CompletedAt)
	}
	if len(rf.Results) != 1 {
		return nil, fmt.Errorf("it must have exactly one result row, found %d", len(rf.Results))
	}
	row := rf.Results[0]
	if row.TCID == "" {
		return nil, fmt.Errorf("its result row has no tc_id")
	}
	switch row.Outcome {
	case "pass", "fail", "skip", "error":
	default:
		return nil, fmt.Errorf("its result outcome %q is not pass, fail, skip or error", row.Outcome)
	}
	// ENH-263 Decision 14 (REV-391 CLAUDE-004 / CODEX-002): a new field that holds a
	// value it cannot hold makes the record one GTMS cannot read, treated exactly as
	// ENH-243 Decision 13 treats any unreadable record (the command stops, naming the
	// file). The check reads the YAML NODES, not the decoded struct, so an empty, null
	// or non-text value is caught as a fault rather than silently read as a missing key
	// -- the same node-tag rule `run` uses above. A record with none of the new keys
	// reads as before.
	if ferr := checkNewFieldNodes(data); ferr != nil {
		return nil, ferr
	}
	// CODEX-001 (cycle 3): validate the run from the YAML NODE, not the decoded
	// string. yaml.v3 coerces an unquoted number, yes/no value or date into a
	// string that would slip past IsValidName, but the run-label contract rejects
	// those forms, so such a record is broken (Owner Decision 13). ClassifyRunBytes
	// applies the same node-tag rule the manual result reader uses.
	if _, _, rErr := runlabel.ClassifyRunBytes(data); rErr != nil {
		return nil, fmt.Errorf("its run value is not a valid run name (quote it and follow the run-name rule)")
	}
	expected := rf.TaskID + execution.ResultsFileSuffix(row.TCID)
	if name != expected {
		return nil, fmt.Errorf("the task ID or test case ID in the file name does not match the content")
	}
	return &rf, nil
}

// checkNewFieldNodes validates the ENH-263 fields from the YAML nodes (REV-391
// CLAUDE-004 / CODEX-002). It inspects presence and the scalar tag the way the run
// field is validated, so a value that decodes the same as a missing key -- an empty
// string, a null, or a non-text scalar -- is caught as a Decision-14 fault rather than
// read as absent (which would let, for example, a null result_reported slip a
// no-result run onto the legacy triage path). It returns the human reason the record
// cannot be read, or nil when the fields are sound or absent.
func checkNewFieldNodes(data []byte) error {
	var doc yaml.Node
	if err := yamldecode.Unmarshal(data, &doc); err != nil {
		// The main decode already classified YAML validity; do not double-report.
		return nil
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	var artefactHash, testCaseHash, gitCommit, gitDirty, results, environment *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		switch root.Content[i].Value {
		case "artefact_hash":
			artefactHash = root.Content[i+1]
		case "test_case_hash":
			testCaseHash = root.Content[i+1]
		case "git_commit":
			gitCommit = root.Content[i+1]
		case "git_dirty":
			gitDirty = root.Content[i+1]
		case "results":
			results = root.Content[i+1]
		case "environment":
			environment = root.Content[i+1]
		}
	}

	// ENH-249 (Decision 7 / AC16): a top-level environment that is not text -- a list, a
	// mapping, a number or a yes/no value -- makes the record unreadable, by the same rule
	// the result file and the execute path apply (envlabel.ClassifyEnvNode). Absent, null or
	// empty reads as no environment, so a record written before this change reads as today.
	if _, _, fault := envlabel.ClassifyEnvNode(environment); fault {
		return fmt.Errorf("its environment is not text")
	}

	if artefactHash != nil && !isHex16Scalar(artefactHash) {
		return fmt.Errorf("its artefact_hash is not 16 hexadecimal characters")
	}
	if testCaseHash != nil && !isHex16Scalar(testCaseHash) {
		return fmt.Errorf("its test_case_hash is not 16 hexadecimal characters")
	}
	if artefactHash != nil && testCaseHash != nil {
		return fmt.Errorf("it has both artefact_hash and test_case_hash")
	}
	if gitCommit != nil {
		if gitCommit.Kind != yaml.ScalarNode || gitCommit.Tag != "!!str" || gitCommit.Value == "" {
			return fmt.Errorf("its git_commit is empty or not text")
		}
	}
	if gitDirty != nil {
		if gitDirty.Kind != yaml.ScalarNode || gitDirty.Tag != "!!bool" {
			return fmt.Errorf("its git_dirty is not true or false")
		}
		if gitCommit == nil {
			return fmt.Errorf("it has git_dirty but no git_commit")
		}
	}
	if results != nil && results.Kind == yaml.SequenceNode && len(results.Content) > 0 {
		row := results.Content[0]
		if row.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(row.Content); i += 2 {
				if row.Content[i].Value == "result_reported" {
					rr := row.Content[i+1]
					if rr.Kind != yaml.ScalarNode || rr.Tag != "!!bool" {
						return fmt.Errorf("its result_reported is not true or false")
					}
				}
			}
		}
	}
	return nil
}

// isHex16Scalar reports whether node is a quoted-or-plain string scalar holding 16
// lowercase hex characters -- a real artefact-hash / test_case_hash value. A non-string
// scalar (an unquoted number a hash must not be written as), a null, a list or a
// mapping is not.
func isHex16Scalar(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && node.Tag == "!!str" && wiring.IsRealArtefactHash(node.Value)
}
