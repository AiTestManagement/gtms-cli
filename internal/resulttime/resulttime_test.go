package resulttime

import (
	"testing"
	"time"
)

// ENH-254: the shared rule's Go-owned coverage -- the exact 5-minute boundary with a
// controlled clock, the two tie levels (non-pass over pass on a full tie, then greatest
// task ID), and the validation/trust resolver.

func mustParse(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return ts
}

func TestParseSupplied(t *testing.T) {
	accept := map[string]string{
		"2026-11-26T17:07:00Z":       "2026-11-26T17:07:00Z",
		"2026-11-26T18:07:00+01:00":  "2026-11-26T17:07:00Z", // offset -> UTC
		"2026-11-26T17:07:00.5Z":     "2026-11-26T17:07:00Z", // fractional -> same whole second
		"2026-11-26T10:00:00+05:00":  "2026-11-26T05:00:00Z",
		"1999-12-31T23:59:59Z":       "1999-12-31T23:59:59Z",
	}
	for in, want := range accept {
		got, err := ParseSupplied(in)
		if err != nil {
			t.Errorf("ParseSupplied(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseSupplied(%q) = %q, want %q", in, got, want)
		}
	}
	reject := []string{
		"",                      // empty
		"2026-11-26T17:07:00",   // no zone
		"2026-11-26",            // date only
		"yesterday",             // not a time
		"2026-11-26 17:07:00Z",  // space, not T
		"12345",                 // not a time
	}
	for _, in := range reject {
		if _, err := ParseSupplied(in); err == nil {
			t.Errorf("ParseSupplied(%q) accepted a bad value", in)
		}
	}
}

func TestWithinAllowance_FiveMinuteBoundary(t *testing.T) {
	now := mustParse(t, "2026-11-26T12:00:00Z") // controlled clock
	cases := []struct {
		name     string
		supplied time.Time
		want     bool
	}{
		{"past is always within", mustParse(t, "2020-01-01T00:00:00Z"), true},
		{"equal to now", now, true},
		{"four minutes ahead", now.Add(4 * time.Minute), true},
		{"exactly five minutes ahead (inclusive)", now.Add(5 * time.Minute), true},
		{"one second past five minutes", now.Add(5*time.Minute + time.Second), false},
		{"one nanosecond past five minutes", now.Add(5*time.Minute + time.Nanosecond), false},
		{"six minutes ahead", now.Add(6 * time.Minute), false},
	}
	for _, c := range cases {
		if got := WithinAllowance(c.supplied, now); got != c.want {
			t.Errorf("%s: WithinAllowance = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTrustworthyTimeRan(t *testing.T) {
	// executed_at within allowance of completed -> trustworthy, equals executed_at.
	if got, ok := TrustworthyTimeRan("2026-11-26T17:07:00Z", "2026-11-26T17:09:00Z", ""); !ok || !got.Equal(mustParse(t, "2026-11-26T17:07:00Z")) {
		t.Errorf("executed_at within allowance should be trustworthy: ok=%v got=%v", ok, got)
	}
	// executed_at more than 5 min after completed -> untrustworthy (no fallback to completed).
	if _, ok := TrustworthyTimeRan("2999-01-01T00:00:00Z", "2026-11-26T17:07:00Z", ""); ok {
		t.Error("executed_at far ahead of completed must be untrustworthy")
	}
	// executed_at unparseable -> untrustworthy.
	if _, ok := TrustworthyTimeRan("yesterday", "2026-11-26T17:07:00Z", ""); ok {
		t.Error("unparseable executed_at must be untrustworthy")
	}
	// no executed_at, parseable completed -> completed is the time ran.
	if got, ok := TrustworthyTimeRan("", "2026-11-12T09:00:00Z", ""); !ok || !got.Equal(mustParse(t, "2026-11-12T09:00:00Z")) {
		t.Errorf("absent executed_at should fall back to completed: ok=%v got=%v", ok, got)
	}
	// no executed_at, unparseable completed -> untrustworthy (Decision 7 fail-closed).
	if _, ok := TrustworthyTimeRan("", "yesterday", ""); ok {
		t.Error("unparseable completed must be untrustworthy")
	}
	// REV-316 CODEX-003: executed_at present but completed MISSING -> untrustworthy (there is
	// nothing to bound the executed_at against); it must NOT fall back to the unbounded time.
	if _, ok := TrustworthyTimeRan("2999-01-01T00:00:00Z", "", ""); ok {
		t.Error("executed_at with no recorded time must be untrustworthy (REV-316 CODEX-003)")
	}
	// REV-316 CODEX-003: executed_at present but completed MALFORMED -> untrustworthy.
	if _, ok := TrustworthyTimeRan("2026-11-26T17:07:00Z", "yesterday", ""); ok {
		t.Error("executed_at with an unreadable recorded time must be untrustworthy (REV-316 CODEX-003)")
	}
	// empty completed, parseable created -> created fallback (ancient handoff).
	if got, ok := TrustworthyTimeRan("", "", "2026-01-01T00:00:00Z"); !ok || !got.Equal(mustParse(t, "2026-01-01T00:00:00Z")) {
		t.Errorf("empty completed should fall back to created: ok=%v got=%v", ok, got)
	}
}

func TestMore_Level1_TimeRan(t *testing.T) {
	later := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T00:00:00Z", "", false, "task-a")
	earlier := NewCandidate("2026-11-26T17:07:00Z", "2026-11-30T00:00:00Z", "", true, "task-b")
	if !More(later, earlier) {
		t.Error("the later time the test ran must rank above the earlier one, whatever the outcome")
	}
	if More(earlier, later) {
		t.Error("ordering must be strict")
	}
	// Trustworthy time outranks an untrustworthy one, even if the untrustworthy is a pass.
	trust := NewCandidate("", "2026-11-20T00:00:00Z", "", false, "task-c")              // fail, trustworthy (completed)
	untrust := NewCandidate("2999-01-01T00:00:00Z", "2026-11-30T00:00:00Z", "", true, "task-d") // pass, untrustworthy
	if !More(trust, untrust) {
		t.Error("a trustworthy-timed result must outrank one with no trustworthy time")
	}
}

func TestMore_Level2_RecordedTime(t *testing.T) {
	// Equal time ran; later recorded time wins (tc-ee7f588a recorded-time level).
	a := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T10:00:00Z", "", true, "task-a")
	b := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T09:00:00Z", "", true, "task-b")
	if !More(a, b) {
		t.Error("on equal time-ran, the later recorded time must win")
	}
}

func TestMore_Level3_NonPassOverPassOnFullTie(t *testing.T) {
	// Equal time ran AND equal recorded time: a non-pass outranks a pass (AC17).
	pass := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T10:00:00Z", "", true, "task-same")
	fail := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T10:00:00Z", "", false, "task-same")
	if !More(fail, pass) {
		t.Error("on a full tie, a result that did not pass must outrank a pass")
	}
	if More(pass, fail) {
		t.Error("ordering must be strict on the non-pass level")
	}
}

func TestMore_Level4_GreatestTaskID(t *testing.T) {
	// Full tie including outcome: the greatest task ID in text order wins (AC17).
	hi := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T10:00:00Z", "", true, "task-zzzz9999")
	lo := NewCandidate("2026-11-27T17:07:00Z", "2026-11-30T10:00:00Z", "", true, "task-aaaa1111")
	if !More(hi, lo) {
		t.Error("on a complete tie, the greatest task ID in text order must win")
	}
	if More(lo, hi) {
		t.Error("ordering must be strict on the task-ID level")
	}
}
