// Package evidence reads and validates the manual-result copy GTMS keeps beside
// each recorded manual result (ENH-265). One Evidence shape is shown by
// gtms status --run and gtms compare (Decision 6). The reader never mutates a
// file, and only the copy of a result being shown is ever read (Decision 9).
package evidence

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/aitestmanagement/gtms-cli/internal/fileguard"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// Step is one step of a manual result as shown in the evidence (Decision 6).
type Step struct {
	Step   string   `yaml:"step"`
	Name   string   `yaml:"name"`
	Status string   `yaml:"status"`
	Notes  string   `yaml:"notes"`
	Defect []string `yaml:"defect"`
}

// Evidence is the one shape gtms status --run and gtms compare show for a manual
// result (Decision 6). A nil *Evidence means "no evidence to show for this side":
// gtms compare encodes it as JSON null; gtms status --run omits the key in the
// non-run views and shows the "no evidence" line / JSON null under --run. The
// three live states a non-nil value can hold are distinguished by its fields:
//   - null (Null()): a shown result with no copy -> MarshalJSON emits `null`;
//   - error (Error set): a copy that could not be read as evidence (Decision 9)
//     -> MarshalJSON emits {path, error} with no steps key;
//   - valid: the read evidence -> path + present optional fields + steps (always
//     present, an empty list when the file has none).
type Evidence struct {
	Path       string
	Error      string
	ExecutedBy string
	SkipReason string
	Defect     []string
	Steps      []Step

	null bool
}

// Null returns the null-sentinel Evidence: a shown result with no copy. It
// serialises as JSON null but is non-nil so a caller under --run can attach it
// to force the `evidence` key to appear (AC14), where a nil pointer would be
// omitted (AC15).
func Null() *Evidence { return &Evidence{null: true} }

// IsNull reports whether e is the null-sentinel.
func (e *Evidence) IsNull() bool { return e != nil && e.null }

// Broken reports whether e is a copy that could not be read as evidence.
func (e *Evidence) Broken() bool { return e != nil && !e.null && e.Error != "" }

// stepJSON is the per-step JSON shape: step, name, status, and notes/defect only
// when present.
type stepJSON struct {
	Step   string   `json:"step"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Notes  string   `json:"notes,omitempty"`
	Defect []string `json:"defect,omitempty"`
}

// MarshalJSON renders the three states (null / error / valid) per Decision 6/9.
func (e *Evidence) MarshalJSON() ([]byte, error) {
	if e == nil || e.null {
		return []byte("null"), nil
	}
	if e.Error != "" {
		return json.Marshal(struct {
			Path  string `json:"path"`
			Error string `json:"error"`
		}{Path: e.Path, Error: e.Error})
	}
	steps := make([]stepJSON, 0, len(e.Steps))
	for _, s := range e.Steps {
		steps = append(steps, stepJSON{Step: s.Step, Name: s.Name, Status: s.Status, Notes: s.Notes, Defect: s.Defect})
	}
	return json.Marshal(struct {
		Path       string     `json:"path"`
		ExecutedBy string     `json:"executed_by,omitempty"`
		SkipReason string     `json:"skip_reason,omitempty"`
		Defect     []string   `json:"defect,omitempty"`
		Steps      []stepJSON `json:"steps"`
	}{
		Path:       e.Path,
		ExecutedBy: e.ExecutedBy,
		SkipReason: e.SkipReason,
		Defect:     e.Defect,
		Steps:      steps,
	})
}

// Want carries what the execution record says the copy must agree with
// (Decision 6): the test case, the raw result (pass|fail|skip), and the run (""
// for a record with no run). Run agreement (owner, 2026-12-03 "Accept unnamed
// copy"): a copy with no run name -- any of the five ENH-240 forms (absent,
// empty, null, ~, "") all unmarshal to "" -- agrees with a record of ANY run; a
// named copy must equal the record's run.
type Want struct {
	TestCaseID string
	RawResult  string // pass | fail | skip (the record row's raw outcome)
	Run        string // "" when the record has no run
}

// copyHead carries the contract fields and run of the copy, the ones the four
// existing checks and run agreement own (Decision 8 / BUG-263). They are typed as
// strings, so a wrong-kind contract field is a YAML unmarshal error here
// (rejected, Decision 9). executed_by, skip_reason, defect and steps are
// DELIBERATELY absent: judging them is InspectResultShape's job, so a wrong-kind
// one of those does not error at this decode but is named by the shared judge.
type copyHead struct {
	TestCase     string `yaml:"test_case_id"`
	TestCaseHash string `yaml:"test_case_hash"`
	Framework    string `yaml:"framework"`
	Result       string `yaml:"result"`
	Run          string `yaml:"run"`
}

// legacyShape is the exact typed decode the reader used at 025c57654 (before
// BUG-263). It exists ONLY to reproduce, byte for byte, the wording the old
// reader gave for a refused copy (REV-411 CLAUDE-003 / FINDING 1 / AC9): the
// shared judge still decides accept or refuse (Decision 4), but a refused copy's
// Error text goes back to what it was. Its field set and tags match the old
// struct so a wrong-kind yaml error reads identically.
type legacyShape struct {
	TestCase     string   `yaml:"test_case_id"`
	TestCaseHash string   `yaml:"test_case_hash"`
	Framework    string   `yaml:"framework"`
	Result       string   `yaml:"result"`
	Run          string   `yaml:"run"`
	ExecutedBy   string   `yaml:"executed_by"`
	SkipReason   string   `yaml:"skip_reason"`
	Defect       []string `yaml:"defect"`
	Steps        []Step   `yaml:"steps"`
}

// legacyRefusalReason reproduces the 025c57654 reader's Error text for a copy the
// judge refuses. It returns the old phrase, or "" when the OLD reader would have
// ACCEPTED the copy (the judge is stricter) -- in which case the caller uses the
// new wording. The old reader decoded the typed struct first (so any wrong-kind
// field, alias-resolved and merge-expanded by yaml, became the generic message
// with its yaml detail), then ran an inline step loop over the typed steps (null
// items dropped, so the step number here is the old typed-index number). This
// reproduces both, in that order.
// legacyRefusalReasonSafe is legacyRefusalReason made safe for a BUG-268 case-4 shape (a
// merge beside a list/map key), on which the old typed decode it reproduces would itself
// PANIC. The guarded decode now catches that panic rather than crashing, so this helper
// detects it explicitly: when decoding the legacy shape is a caught panic it returns ""
// (BUG-270 Decision 2 / BUG-268 Decision 7: no old message for a shape that crashed the old
// reader, so the caller falls back to the new wording). An ordinary YAML error still yields
// the old wording, byte for byte (AC8). This is why ReadEvidence can reach for the old
// wording for a PLACEABLE fault whose bytes also hold a panic shape without crashing.
func legacyRefusalReasonSafe(data []byte) string {
	var ls legacyShape
	if err := yamldecode.Unmarshal(data, &ls); yamldecode.IsPanic(err) {
		return ""
	}
	return legacyRefusalReason(data)
}

func legacyRefusalReason(data []byte) string {
	var ls legacyShape
	if err := yamldecode.Unmarshal(data, &ls); err != nil {
		return fmt.Sprintf("the copy is not valid YAML or has a field of the wrong kind: %v", err)
	}
	for i, s := range ls.Steps {
		if s.Step == "" {
			return fmt.Sprintf("step %d in the copy is missing step", i+1)
		}
		if s.Name == "" {
			return fmt.Sprintf("step %d in the copy is missing name", i+1)
		}
		if s.Status == "" {
			return fmt.Sprintf("step %d in the copy is missing status", i+1)
		}
		switch s.Status {
		case "pass", "fail", "skip":
		default:
			return fmt.Sprintf("step %d in the copy has status %q, not pass, fail or skip", i+1, s.Status)
		}
	}
	return ""
}

// ReadEvidence reads and validates the copy at copyAbs (shown to the caller as
// copyRel) against want. It returns:
//   - nil                 when no copy exists at copyAbs (the caller shows "no
//     evidence" / null);
//   - &Evidence{Error:..} when the copy is a link / not a regular file, is not
//     valid YAML, is missing a required field, is not framework manual, has a
//     wrong-kind field or bad step, or disagrees with the record (Decision 9);
//   - a valid *Evidence   otherwise (Decision 6; lenient on empty/missing
//     optionals and unknown extras, AC18a).
//
// ReadEvidence never mutates a file.
func ReadEvidence(copyAbs, copyRel string, want Want) *Evidence {
	ok, perr := fileguard.InspectPlain(copyAbs)
	if perr != nil {
		if np, is := fileguard.AsNotPlain(perr); is {
			return brokenf(copyRel, "the copy %s", np.Reason)
		}
		// CODEX-003 (REV-348): name only the project-relative copyRel and a
		// path-free cause, never os.PathError.Path (an absolute path).
		return brokenf(copyRel, "the copy could not be inspected: %s", pathsafe.ErrorCauseNoPath(perr))
	}
	if !ok {
		return nil // no copy
	}

	data, err := os.ReadFile(copyAbs)
	if err != nil {
		return brokenf(copyRel, "the copy could not be read: %s", pathsafe.ErrorCauseNoPath(err))
	}
	var head copyHead
	if err := yamldecode.Unmarshal(data, &head); err != nil {
		// BUG-270 Decision 2: a decoder panic (a merge beside a list/map key at the top of
		// the copy) is caught by the guarded decode and surfaces here as an ordinary error
		// with a plain reason, never a panic or a stack.
		return brokenf(copyRel, "the copy is not valid YAML or has a field of the wrong kind: %v", err)
	}

	// Required fields (Decision 6).
	if head.TestCase == "" {
		return brokenf(copyRel, "the copy is missing test_case_id")
	}
	if head.TestCaseHash == "" {
		return brokenf(copyRel, "the copy is missing test_case_hash")
	}
	if head.Framework == "" {
		return brokenf(copyRel, "the copy is missing framework")
	}
	if head.Result == "" {
		return brokenf(copyRel, "the copy is missing result")
	}
	if head.Framework != "manual" {
		return brokenf(copyRel, "the copy framework %q is not manual", head.Framework)
	}

	// Agreement with the execution record (Decision 6).
	if head.TestCase != want.TestCaseID {
		return brokenf(copyRel, "the copy test_case_id %q does not match the execution record", head.TestCase)
	}
	if head.Result != want.RawResult {
		return brokenf(copyRel, "the copy result %q does not match the execution record", head.Result)
	}
	// Run agreement (owner, 2026-12-03 "Accept unnamed copy"): a copy with no run
	// name agrees with a record of ANY run. This is the ENH-240 R4 path, where
	// `gtms execute --run X` on a result file that has no run: line records run X
	// but leaves the file (and so the copy) with no run. A NAMED copy must still
	// match the record's run.
	if head.Run != "" && head.Run != want.Run {
		return brokenf(copyRel, "the copy run %q does not match the execution record", head.Run)
	}

	// executed_by, skip_reason, defect and steps (BUG-263 Decision 4): the ONE
	// judge gtms execute uses, so an accepted file here is a recordable file there
	// and a refused file there is an unreadable copy here. The judge decides accept
	// or refuse; the WORDS of a refusal go back to the 025c57654 reader's wording
	// for every copy that reader also refused (AC9 / REV-411 CLAUDE-003). A copy the
	// old reader accepted but the judge now refuses (none among the fifteen shapes,
	// nor the alias/merge rows -- the legacy decode catches each) keeps the new
	// wording.
	// BUG-268 Decision 1: ONE decode decides accept/reject AND produces the display values,
	// so gtms execute and the reader cannot disagree. On accept, vals holds the values the
	// decoder gives (the reader shows exactly what the judge judged).
	vals, f := inspectAndDecode(data)
	if f != nil {
		if f.Unreadable {
			// Decision 6/7: the decoder could not read a part of the copy (a cycle, a caught
			// panic, a merge of the wrong kind, a bad tag, ...). A plain reason, never panic
			// text; the old reader's wording is NOT consulted here because it can itself
			// panic on the same bytes.
			return brokenf(copyRel, "%s", f.Message)
		}
		// AC9: a copy the 025c57654 reader refused reads back with that reader's wording,
		// byte for byte. The judge still decides accept/reject (Decision 4); only the words
		// are pinned. legacyRefusalReasonSafe returns "" when the old reader accepted, in
		// which case the new wording is used.
		if legacy := legacyRefusalReasonSafe(data); legacy != "" {
			return brokenf(copyRel, "%s", legacy)
		}
		return brokenf(copyRel, "the copy has a fault: %s", f.Detail())
	}

	return &Evidence{
		Path:       copyRel,
		ExecutedBy: vals.ExecutedBy,
		SkipReason: vals.SkipReason,
		Defect:     vals.Defect,
		Steps:      vals.Steps,
	}
}

// brokenf builds an error-evidence naming the copy and the reason.
func brokenf(copyRel, format string, args ...interface{}) *Evidence {
	return &Evidence{Path: copyRel, Error: fmt.Sprintf(format, args...)}
}
