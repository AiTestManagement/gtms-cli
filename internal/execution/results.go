// Package execution manages per-test execution results (CON-016 schema).
//
// These files are distinct from the ADR-005 handoff contracts in internal/result.
// Handoff contracts (.gtms/results/*.handoff.yaml) are transient GTMS-adapter
// protocol files. Per-test results (gtms/execution/*.results.yaml) are committed
// pipeline state that carries rich test outcome data.
//
// ENH-109 introduces this package as the foundational data layer for the
// convention-based pipeline.
package execution

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// ResultsFile represents a per-test execution results file.
// Filename convention: task-{id}--tc-{id}.results.yaml
// Location: gtms/execution/
//
// The Results array is future-proofed for batch execute (one invocation,
// multiple TCs). In v1, every execute task produces exactly one entry.
type ResultsFile struct {
	SchemaVersion string `yaml:"schema_version"`
	TaskID        string `yaml:"task_id"`
	Framework     string `yaml:"framework"`
	Adapter       string `yaml:"adapter"`
	Run           string `yaml:"run,omitempty"`         // ENH-240: run label; one run per execute, top-level beside framework/adapter
	ExecutedBy    string `yaml:"executed_by,omitempty"` // ENH-274: who GTMS worked out ran the test (--executed-by -> GTMS_EXECUTED_BY -> git user.name); top-level, one per record; omitted when none was worked out
	Environment   string `yaml:"environment,omitempty"` // ENH-249: the environment GTMS worked out this result belongs to (--env, or the primed result file's value); top-level, one per record; omitted when none. Never an adapter's value. A non-text value makes the by-run readers stop (see reader/runview.go).
	StartedAt     string `yaml:"started_at"`
	CompletedAt   string `yaml:"completed_at"`
	Artefact      string `yaml:"artefact,omitempty"`
	// ENH-263: the small facts about what ran, all optional (a record without them
	// reads as before). ArtefactHash (a script's test file) and TestCaseHash (a
	// prime-path spec) are the two mutually-exclusive hashes -- a record carries one,
	// never both, and both come from the link record / manual result file the execute
	// used, never from the result contract. GitCommit/GitDirty are the project state
	// when GTMS recorded the result; both are absent together when there is no commit,
	// and the record never carries a branch. Record keys are underscore-cased (the
	// handoff and wiring use the hyphen forms artefact-hash / git-commit).
	ArtefactHash string       `yaml:"artefact_hash,omitempty"`
	TestCaseHash string       `yaml:"test_case_hash,omitempty"`
	GitCommit    string       `yaml:"git_commit,omitempty"`
	GitDirty     *bool        `yaml:"git_dirty,omitempty"` // *bool so "clean" (false) is distinct from "absent" (nil); never set without GitCommit
	Results      []TestResult `yaml:"results"`
}

// TestResult represents one test case result within an execution.
type TestResult struct {
	TCID    string `yaml:"tc_id"`
	Outcome string `yaml:"outcome"` // pass, fail, skip, error
	// ENH-263: whether the run reported a result. true for a reported pass/fail/skip
	// or a result of error; false for a run that errored and reported no result (same
	// outcome "error", told apart only by this marker). *bool so false is distinct
	// from absent (an import and a pre-ENH-263 record carry none). gtms triage --run
	// refuses a row whose ResultReported is explicitly false (ENH-257 Decision 6 is
	// replaced for records that carry the marker).
	ResultReported *bool                  `yaml:"result_reported,omitempty"`
	StartedAt      string                 `yaml:"started_at,omitempty"`
	ExecutedAt     string                 `yaml:"executed_at,omitempty"` // ENH-254: the time the test ran (supplied via --executed-at or a Tier 2 adapter), whole-second UTC "Z"; omitted when none was supplied
	DurationMS     int                    `yaml:"duration_ms,omitempty"`
	Message        string                 `yaml:"message,omitempty"`
	StackTrace     string                 `yaml:"stack_trace,omitempty"`
	Stdout         string                 `yaml:"stdout,omitempty"`
	Stderr         string                 `yaml:"stderr,omitempty"`
	Attachments    []Attachment           `yaml:"attachments,omitempty"`
	Steps          []Step                 `yaml:"steps,omitempty"`
	Retries        []Retry                `yaml:"retries,omitempty"`
	Links          []Link                 `yaml:"links,omitempty"`
	Framework      string                 `yaml:"framework,omitempty"`
	Adapter        string                 `yaml:"adapter,omitempty"`
	SourceFormat   string                 `yaml:"source_format,omitempty"`
	Extras         map[string]interface{} `yaml:"extras,omitempty"`
}

// Attachment describes a file attachment (screenshot, video, trace, etc.).
type Attachment struct {
	Type     string `yaml:"type"`
	Path     string `yaml:"path"`
	MimeType string `yaml:"mime_type,omitempty"`
}

// Step represents a per-step breakdown within a test.
type Step struct {
	Name       string `yaml:"name"`
	Outcome    string `yaml:"outcome"`
	DurationMS int    `yaml:"duration_ms,omitempty"`
}

// Retry represents a prior attempt when the framework retried a test.
type Retry struct {
	Outcome    string `yaml:"outcome"`
	DurationMS int    `yaml:"duration_ms,omitempty"`
	Message    string `yaml:"message,omitempty"`
}

// Link is an external URL reference (trace viewer, CI page, etc.).
type Link struct {
	Label string `yaml:"label"`
	URL   string `yaml:"url"`
}

// Write writes a per-test results file to gtms/execution/.
// The filename is task-{id}--tc-{id}.results.yaml, derived from the first
// TestResult entry's TCID. Returns the absolute filepath of the written file.
func Write(projectRoot string, rf *ResultsFile) (string, error) {
	if rf.TaskID == "" {
		return "", fmt.Errorf("results file task ID is required")
	}
	if len(rf.Results) == 0 {
		return "", fmt.Errorf("results file must contain at least one test result")
	}
	if len(rf.Results) != 1 {
		return "", fmt.Errorf("batch execution results (N=%d) not yet supported; write one ResultsFile per test case", len(rf.Results))
	}

	// Derive TC ID from the first result entry for the filename
	tcID := rf.Results[0].TCID
	if tcID == "" {
		return "", fmt.Errorf("first test result must have a tc_id")
	}

	// BUG-058: reject identifiers containing path separators or traversal sequences
	// before they are used in filename construction.
	if err := pathsafe.ValidateFilenameComponent(rf.TaskID, "task ID"); err != nil {
		return "", err
	}
	if err := pathsafe.ValidateFilenameComponent(tcID, "test case ID"); err != nil {
		return "", err
	}

	dir := layout.ExecutionDir(projectRoot)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("creating execution directory: %w", err)
	}

	filename := fmt.Sprintf("%s--%s.results.yaml", rf.TaskID, tcID)
	path := filepath.Join(dir, filename)

	data, err := yaml.Marshal(rf)
	if err != nil {
		return "", fmt.Errorf("marshalling results file: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", fmt.Errorf("writing results file: %w", err)
	}

	return path, nil
}

// Read parses a per-test results file from the given path.
func Read(path string) (*ResultsFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading results file: %w", err)
	}

	var rf ResultsFile
	if err := yamldecode.Unmarshal(data, &rf); err != nil {
		return nil, fmt.Errorf("parsing results file: %w", err)
	}

	return &rf, nil
}

// ResultsFilePath returns the expected path for a results file given
// a project root, task ID, and test case ID.
//
// BUG-058: validates that taskID and tcID are safe filename components.
func ResultsFilePath(projectRoot, taskID, tcID string) (string, error) {
	if err := pathsafe.ValidateFilenameComponent(taskID, "task ID"); err != nil {
		return "", err
	}
	if err := pathsafe.ValidateFilenameComponent(tcID, "test case ID"); err != nil {
		return "", err
	}
	return filepath.Join(layout.ExecutionDir(projectRoot), taskID+ResultsFileSuffix(tcID)), nil
}

// ResultsFileSuffix returns the part of a per-test results filename that names
// the test case. Every record ResultsFilePath produces for tcID ends in it, so a
// directory scan can rule out another test case's records from the name alone,
// without opening them.
func ResultsFileSuffix(tcID string) string {
	return "--" + tcID + ".results.yaml"
}

// ManualResultFileSuffix returns the part of a manual-result copy filename that
// names the test case (ENH-265 Decision 2). A copy sits beside an execution
// record under the same task+tc name, with this ending in place of the
// ResultsFileSuffix ending, so the copy for a record is found by name alone and
// a scan can rule out another test case's copies without opening them.
func ManualResultFileSuffix(tcID string) string {
	return "--" + tcID + ".manual-result.yaml"
}

// ManualResultFilePath returns the expected path of the manual-result copy for a
// given project root, task ID and test case ID (ENH-265 Decision 2). It mirrors
// ResultsFilePath: same directory, same task+tc name, with the manual-result
// ending. BUG-058: both identifiers are validated as safe filename components.
func ManualResultFilePath(projectRoot, taskID, tcID string) (string, error) {
	if err := pathsafe.ValidateFilenameComponent(taskID, "task ID"); err != nil {
		return "", err
	}
	if err := pathsafe.ValidateFilenameComponent(tcID, "test case ID"); err != nil {
		return "", err
	}
	return filepath.Join(layout.ExecutionDir(projectRoot), taskID+ManualResultFileSuffix(tcID)), nil
}
