// Package resulttime is the single home for ENH-254's time handling: validating a
// supplied "time the test ran", and the shared rule that orders execute results by the
// time the test ran (compared as instants, never as text and never by file mtime).
//
// Every consumer that picks a "latest" execute result -- the reader selectors
// (internal/reader), the bulk already-passing skip (internal/cli), triage
// (internal/reader) -- and the invoker that validates and stores the time
// (internal/adapter, internal/cli) call into here, so the rule lives in exactly one
// place (ENH-254 Decisions 3 and 4).
package resulttime

import (
	"fmt"
	"time"
)

// Allowance is the clock allowance (ENH-254 Decision 3): a supplied time is accepted
// when it is no more than this far AFTER its reference instant (the command start for a
// flag; the recorded time for an adapter's value; the result's own completed for a
// reader trust check). A past time is always allowed. The boundary is inclusive: exactly
// Allowance ahead is accepted, one moment beyond is refused.
const Allowance = 5 * time.Minute

// ParseSupplied parses a supplied executed_at/`--executed-at` value. It requires a full
// RFC3339 time with an explicit zone (Z or an offset); a value with no zone, a bare date,
// a space instead of T, or any text that is not a time is rejected. Fractional seconds are
// accepted. It returns the instant as a whole-second UTC "Z" string (a fractional time is
// stored as the same second), matching every other GTMS time.
//
// ParseSupplied does NOT apply the clock allowance -- the caller measures that against its
// own reference instant via WithinAllowance, because the reference differs (command start
// vs recorded time).
func ParseSupplied(s string) (string, error) {
	if s == "" {
		return "", fmt.Errorf("executed_at is empty: give an RFC3339 time with a zone, e.g. 2026-11-26T17:07:00Z")
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "", fmt.Errorf("executed_at %q is not an RFC3339 time with a zone: give one like 2026-11-26T17:07:00Z or 2026-11-26T18:07:00+01:00", s)
	}
	return t.UTC().Format(time.RFC3339), nil
}

// WithinAllowance reports whether supplied is no more than Allowance after ref. A supplied
// time before or equal to ref is always within; one up to Allowance ahead is within; one
// beyond is not. ref is normally the command-start (flag) or the recorded time (adapter).
func WithinAllowance(supplied, ref time.Time) bool {
	return !supplied.After(ref.Add(Allowance))
}

// TrustworthyTimeRan resolves the instant a result's test ran, fail-closed (ENH-254
// Decision 4 / Decision 7). Given the stored executed_at, completed and created strings of
// one result:
//
//   - When executed_at is present (a non-empty stored string): it must parse as RFC3339, and
//     completed must ALSO parse (there is otherwise nothing to bound executed_at against), and
//     executed_at must be no more than Allowance after completed. Then that instant is the
//     trustworthy time the test ran. If executed_at does not parse, completed is missing or
//     unreadable, or executed_at is more than Allowance after completed, the result has NO
//     trustworthy time (ok=false) -- it does NOT fall back to completed, so a hand-edited or
//     impossible executed_at can never take over (REV-316 CODEX-003).
//   - When executed_at is absent (empty): the time the test ran is completed when it parses;
//     when completed is empty, created is the fallback (an ancient handoff); a completed that
//     is present but cannot be parsed yields NO trustworthy time (Decision 7: a time that
//     cannot be read does not count as latest).
//
// ok=false means "no trustworthy time": such a result never outranks one that has a
// trustworthy time, and can never make a test case already passing.
func TrustworthyTimeRan(executedAt, completed, created string) (t time.Time, ok bool) {
	if executedAt != "" {
		te, err := time.Parse(time.RFC3339, executedAt)
		if err != nil {
			return time.Time{}, false
		}
		// REV-316 CODEX-003: executed_at is only trustworthy when it can be bounded by the
		// clock allowance against its own recorded time. If completed is missing or cannot
		// be read, there is nothing to bound it against, so it is untrustworthy (fail
		// closed) -- it does NOT fall back to the unbounded executed_at.
		tc, cerr := time.Parse(time.RFC3339, completed)
		if cerr != nil {
			return time.Time{}, false
		}
		if !WithinAllowance(te, tc) {
			return time.Time{}, false
		}
		return te.UTC(), true
	}
	if completed != "" {
		tc, err := time.Parse(time.RFC3339, completed)
		if err != nil {
			return time.Time{}, false
		}
		return tc.UTC(), true
	}
	if created != "" {
		if tcr, err := time.Parse(time.RFC3339, created); err == nil {
			return tcr.UTC(), true
		}
	}
	return time.Time{}, false
}

// Candidate is one execute result's inputs to the shared order (ENH-254 Decision 4). Build
// it from a handoff overlay or a committed execution record via NewCandidate, then rank with
// More.
type Candidate struct {
	TimeRan     time.Time // trustworthy time the test ran (valid only when HasTime)
	HasTime     bool      // a trustworthy time the test ran exists
	RecordedAt  time.Time // when GTMS recorded the result (valid only when HasRecorded)
	HasRecorded bool
	IsPass      bool   // the test outcome was a pass
	TaskID      string // the result's task ID (final tie-break)
}

// NewCandidate builds a Candidate from stored strings. executedAt/completed/created feed
// TrustworthyTimeRan; completed also feeds RecordedAt (the recorded time), parsed as an
// instant.
func NewCandidate(executedAt, completed, created string, isPass bool, taskID string) Candidate {
	c := Candidate{IsPass: isPass, TaskID: taskID}
	if t, ok := TrustworthyTimeRan(executedAt, completed, created); ok {
		c.TimeRan = t
		c.HasTime = true
	}
	if completed != "" {
		if rt, err := time.Parse(time.RFC3339, completed); err == nil {
			c.RecordedAt = rt.UTC()
			c.HasRecorded = true
		}
	}
	return c
}

// More reports whether a ranks strictly above b ("more latest") under the shared order
// (ENH-254 Decision 4), so the chosen current result is the candidate for which More holds
// against every other:
//
//  1. the time the test ran, later instant wins; a candidate with a trustworthy time outranks
//     one without;
//  2. then the time GTMS recorded the result, later wins;
//  3. then, on a full tie, a result that did not pass outranks a pass;
//  4. then the greatest task ID in text order.
func More(a, b Candidate) bool {
	// Level 1: trustworthy time the test ran.
	if a.HasTime != b.HasTime {
		return a.HasTime
	}
	if a.HasTime && b.HasTime && !a.TimeRan.Equal(b.TimeRan) {
		return a.TimeRan.After(b.TimeRan)
	}
	// Level 2: time GTMS recorded the result.
	if a.HasRecorded != b.HasRecorded {
		return a.HasRecorded
	}
	if a.HasRecorded && b.HasRecorded && !a.RecordedAt.Equal(b.RecordedAt) {
		return a.RecordedAt.After(b.RecordedAt)
	}
	// Level 3: non-pass outranks pass on a full tie.
	if a.IsPass != b.IsPass {
		return !a.IsPass
	}
	// Level 4: greatest task ID in text order.
	return a.TaskID > b.TaskID
}
