// Package task manages task file CRUD and state machine transitions.
// Task files are markdown with YAML frontmatter stored under gtms/tasks/{status}/.
package task

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/adrg/frontmatter"
	"gopkg.in/yaml.v3"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// TaskFile represents a GTMS task file with YAML frontmatter.
type TaskFile struct {
	ID          string `yaml:"id"`
	Type        string `yaml:"type"`   // create, automate, execute
	Target      string `yaml:"target"` // requirement ID or test case ID
	Adapter     string `yaml:"adapter"`
	Status      string `yaml:"status"`  // pending, in-progress, in-review, complete, error
	Created     string `yaml:"created"` // ISO 8601
	Branch      string `yaml:"branch"`
	Error       string `yaml:"error,omitempty"`
	Reference   string `yaml:"reference,omitempty"`   // create: --reference flag value; automate: test case source path
	Framework   string `yaml:"framework,omitempty"`   // automate only
	Environment string `yaml:"environment,omitempty"` // ENH-125: target environment (--env flag); rides task → record
	ExecutedBy  string `yaml:"executed_by,omitempty"` // ENH-125: resolved identity (--executed-by | env var | git user.name); rides task → record
	Run         string `yaml:"run,omitempty"`         // ENH-240: run label (--run flag, effective name); rides task → handoff + execution record
	ExecutedAt  string `yaml:"executed_at,omitempty"` // ENH-254: --executed-at flag value (validated, whole-second UTC Z); rides task → handoff + execution record, and survives to async completion
	// ENH-263 / REV-391 (CLAUDE-001, CODEX-001): the link record's artefact path and
	// hash as the execute resolved them AT LAUNCH, captured on the GTMS-owned task file
	// where no adapter can overwrite them. They are the ONE source for the committed
	// execution record's artefact and artefact_hash, for synchronous AND background runs
	// -- so a link record changed between launch and finalisation (link --refresh,
	// re-automate, another shell accepting a drift) can never make the record name the
	// wrong version. Execute + script path only; a manual/prime execute and an import
	// leave them empty. Never re-derived from the link record at write time.
	ArtefactPath string `yaml:"artefact_path,omitempty"`
	ArtefactHash string `yaml:"artefact_hash,omitempty"`
}

// ValidStatuses lists all valid task status values.
var ValidStatuses = []string{"pending", "in-progress", "in-review", "complete", "error"}

// Create writes a new task file to gtms/tasks/{status}/ with YAML frontmatter and body content.
// Returns the filepath of the created file.
func Create(projectRoot string, tf *TaskFile, body string) (string, error) {
	if tf.ID == "" {
		return "", fmt.Errorf("task ID is required")
	}
	if tf.Type == "" {
		return "", fmt.Errorf("task type is required")
	}
	if tf.Target == "" {
		return "", fmt.Errorf("task target is required")
	}
	if tf.Status == "" {
		tf.Status = "pending"
	}
	if !isValidStatus(tf.Status) {
		return "", fmt.Errorf("invalid status: %s", tf.Status)
	}
	if tf.Created == "" {
		tf.Created = time.Now().UTC().Format(time.RFC3339)
	}

	// Ensure the status directory exists
	dir := filepath.Join(layout.TasksDir(projectRoot), tf.Status)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("creating task directory: %w", err)
	}

	// Build filename: task-{uuid}-{command}-{target}.md
	filename := tf.Filename()
	path := filepath.Join(dir, filename)

	// Marshal frontmatter
	fm, err := yaml.Marshal(tf)
	if err != nil {
		return "", fmt.Errorf("marshalling task frontmatter: %w", err)
	}

	// Write file with frontmatter and body
	content := fmt.Sprintf("---\n%s---\n%s", string(fm), body)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("writing task file: %w", err)
	}

	return path, nil
}

// Read parses a task file from the given path, extracting YAML frontmatter.
func Read(path string) (*TaskFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening task file: %w", err)
	}
	defer f.Close()

	var tf TaskFile
	_, err = frontmatter.Parse(f, &tf)
	if err != nil {
		return nil, fmt.Errorf("parsing task frontmatter: %w", err)
	}

	return &tf, nil
}

// Move physically moves a task file from its current status directory to a new one.
// It also updates the Status field in the frontmatter.
func Move(projectRoot string, tf *TaskFile, newStatus string) error {
	if !isValidStatus(newStatus) {
		return fmt.Errorf("invalid status: %s", newStatus)
	}

	oldStatus := tf.Status
	if oldStatus == newStatus {
		return nil // no-op
	}

	// Build old and new paths
	filename := tf.Filename()
	tasksDir := layout.TasksDir(projectRoot)
	oldPath := filepath.Join(tasksDir, oldStatus, filename)
	newDir := filepath.Join(tasksDir, newStatus)
	newPath := filepath.Join(newDir, filename)

	// Ensure new directory exists
	if err := os.MkdirAll(newDir, 0755); err != nil {
		return fmt.Errorf("creating target directory: %w", err)
	}

	// Read the current file to get the body
	oldFile, err := os.Open(oldPath)
	if err != nil {
		return fmt.Errorf("opening task file for move: %w", err)
	}

	var oldTF TaskFile
	body, err := frontmatter.Parse(oldFile, &oldTF)
	oldFile.Close()
	if err != nil {
		return fmt.Errorf("parsing task file for move: %w", err)
	}

	// Update status
	tf.Status = newStatus

	// Re-write with updated frontmatter
	fm, err := yaml.Marshal(tf)
	if err != nil {
		return fmt.Errorf("marshalling updated frontmatter: %w", err)
	}

	content := fmt.Sprintf("---\n%s---\n%s", string(fm), string(body))
	if err := os.WriteFile(newPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("writing moved task file: %w", err)
	}

	// Remove old file
	if err := os.Remove(oldPath); err != nil {
		return fmt.Errorf("removing old task file: %w", err)
	}

	return nil
}

// List returns all task files matching the given statuses.
// If no statuses are specified, all statuses are scanned.
func List(projectRoot string, statuses ...string) ([]*TaskFile, error) {
	if len(statuses) == 0 {
		statuses = ValidStatuses
	}

	var results []*TaskFile

	tasksDir := layout.TasksDir(projectRoot)
	for _, status := range statuses {
		dir := filepath.Join(tasksDir, status)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}

			path := filepath.Join(dir, entry.Name())
			tf, err := Read(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", path, err)
				continue
			}
			// Use directory name as canonical status
			tf.Status = status
			results = append(results, tf)
		}
	}

	return results, nil
}

// FindByTarget finds a task by type and target across the given statuses.
// If no statuses are specified, checks pending and in-progress.
func FindByTarget(projectRoot, taskType, target string, statuses ...string) (*TaskFile, error) {
	if len(statuses) == 0 {
		statuses = []string{"pending", "in-progress"}
	}

	tasks, err := List(projectRoot, statuses...)
	if err != nil {
		return nil, err
	}

	for _, tf := range tasks {
		if tf.Type == taskType && tf.Target == target {
			return tf, nil
		}
	}

	return nil, nil // not found is not an error
}

// primeScanReadDir is the seam the completed-prime scan uses to list
// gtms/tasks/complete/. Tests swap it to count listings, so a folder execute can be shown
// to scan the directory once, not once per test case (BUG-249 CLAUDE-003, mirroring the
// BUG-253 counting-reader pattern).
var primeScanReadDir = os.ReadDir

// canonicalTaskID matches a GTMS task ID: "task-" and eight lowercase hex characters
// (internal/id generates 8 hex, filenames prefix "task-"). A prime task whose ID is not
// canonical is left out of the completed-prime scan (BUG-249 CODEX-002).
var canonicalTaskID = regexp.MustCompile(`^task-[0-9a-f]{8}$`)

// completedPrime is one validated completed prime task: its target, its run (empty when
// the prime carried no run), and the ordering keys (created time, task ID).
type completedPrime struct {
	target, run, created, id string
}

// extractFrontmatter returns the YAML frontmatter block of a task file (the bytes between
// the opening and closing --- fences), with CRLF normalised to LF. ok is false when the
// file does not open with a --- fence or has no closing fence.
func extractFrontmatter(data []byte) (fm []byte, ok bool) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, false
	}
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			return []byte(strings.Join(lines[1:i], "\n") + "\n"), true
		}
	}
	return nil, false
}

// readCompletedPrime reads and validates one prime task file (BUG-249 Decision 3 /
// CODEX-002). It returns ok=false -- the task is silently left out, exactly like an
// unreadable one -- when the file cannot be read or parsed, is not a prime task, has a
// non-canonical task ID, a created time that is not RFC3339, or a run value that is not
// text or breaks the run-name rule. A prime with no run, a bare run:, run: null/~ or
// run: "" is valid with run == "". The run is classified by runlabel.ClassifyRunBytes --
// the SAME tag-based rule ENH-240 applies to a result file's run value -- so an unquoted
// number / yes-no / date is rejected as not-text, not coerced into a name.
func readCompletedPrime(path string) (completedPrime, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return completedPrime{}, false
	}
	fm, ok := extractFrontmatter(data)
	if !ok {
		return completedPrime{}, false
	}
	var tf TaskFile
	if uErr := yamldecode.Unmarshal(fm, &tf); uErr != nil {
		return completedPrime{}, false
	}
	if tf.Type != "prime" {
		return completedPrime{}, false
	}
	if !canonicalTaskID.MatchString(tf.ID) {
		return completedPrime{}, false
	}
	if _, terr := time.Parse(time.RFC3339, tf.Created); terr != nil {
		return completedPrime{}, false
	}
	run, hasName, rErr := runlabel.ClassifyRunBytes(fm)
	if rErr != nil {
		return completedPrime{}, false // not text, or breaks the name rule
	}
	if !hasName {
		run = ""
	}
	return completedPrime{target: tf.Target, run: run, created: tf.Created, id: tf.ID}, true
}

// scanCompletedPrimes lists gtms/tasks/complete/ ONCE (through primeScanReadDir) and
// returns, for each target, its latest completed prime -- latest by created time, and on a
// tie the greatest task ID. Invalid or unreadable task files are silently skipped
// (readCompletedPrime). Only the complete/ directory is read: a failed prime (error/)
// neither establishes nor erases a run.
func scanCompletedPrimes(projectRoot string) map[string]completedPrime {
	out := map[string]completedPrime{}
	dir := filepath.Join(layout.TasksDir(projectRoot), "complete")
	entries, err := primeScanReadDir(dir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		cp, ok := readCompletedPrime(filepath.Join(dir, entry.Name()))
		if !ok || cp.target == "" {
			continue
		}
		cur, seen := out[cp.target]
		if !seen || cp.created > cur.created || (cp.created == cur.created && cp.id > cur.id) {
			out[cp.target] = cp
		}
	}
	return out
}

// LatestCompletePrimeRun reports the run label of the latest COMPLETED prime of target
// (BUG-249 Decision 3), used by the single execute path. It returns the chosen task's run
// and known=true only when that prime carried a non-empty, valid run; otherwise
// ("", false), which the caller treats exactly as today (recorded under no run). This does
// NOT use List (List prints a warning naming an unreadable file, and BUG-249 requires the
// unreadable file's name never to reach the user).
func LatestCompletePrimeRun(projectRoot, target string) (run string, known bool) {
	cp, ok := scanCompletedPrimes(projectRoot)[target]
	if !ok || cp.run == "" {
		return "", false
	}
	return cp.run, true
}

// CompletedPrimeRuns returns, for every target with a completed prime, the run of its
// latest completed prime (empty when that prime carried no run), from a SINGLE scan of
// gtms/tasks/complete/. The folder execute path calls it once before its loop so a folder
// of N test cases lists the directory once, not once per test case (BUG-249 CLAUDE-003).
// Membership distinguishes the cases: present with a non-empty value means a known run;
// present with "" means the latest completed prime carried no run; absent means no
// completed prime. All three outside the "known run" case are treated as today.
func CompletedPrimeRuns(projectRoot string) map[string]string {
	all := scanCompletedPrimes(projectRoot)
	out := make(map[string]string, len(all))
	for target, cp := range all {
		out[target] = cp.run
	}
	return out
}

// Filename returns the canonical filename for this task file.
// It sanitizes the target to prevent path traversal and double extensions.
func (tf *TaskFile) Filename() string {
	return fmt.Sprintf("%s-%s-%s.md", tf.ID, tf.Type, sanitizeTarget(tf.Target))
}

// sanitizeTarget cleans a target string for safe use in filenames.
// Replaces path separators with hyphens (preserving directory components for uniqueness),
// and removes .md extension to prevent double .md.md.
func sanitizeTarget(target string) string {
	// Normalize backslashes to forward slashes
	target = strings.ReplaceAll(target, "\\", "/")

	// Strip .md extension to prevent double .md.md
	target = strings.TrimSuffix(target, ".md")

	// Replace path separators with hyphens (keeps directory components for uniqueness)
	target = strings.ReplaceAll(target, "/", "-")

	return target
}

// isValidStatus checks whether a status string is valid.
func isValidStatus(status string) bool {
	for _, s := range ValidStatuses {
		if s == status {
			return true
		}
	}
	return false
}
