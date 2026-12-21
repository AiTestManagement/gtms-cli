// Package tapparse classifies TAP (Test Anything Protocol) output lines.
//
// BATS emits TAP-formatted results where:
//
//	ok 1 test name          → pass
//	not ok 2 test name      → fail
//	ok 3 test name # skip R → skip (reason R)
//
// The critical subtlety: skipped tests share the "ok" prefix with passes.
// Naive grep on "^ok" conflates the two, hiding regressions behind tool-
// availability skips (see ENH-091).
//
// Skip marker rule (BUG-197, Owner Decision option 1): an "ok" line is a skip
// when, and only when, it carries the skip marker -- a space, then "#", then a
// space, then the word "skip" in any letter case, then either the end of the
// line or a space. Whatever follows the marker is the reason; a titleless skip
// line is "ok 10 # skip" (the space comes from after the test number). This is
// the single rule the shell classifier adapters/lib/bats-tap.sh also applies,
// so the Go path and the shell path agree on every line. Name and reason split
// at the first valid marker: everything before it (after the number) is the
// name, everything after it is the reason. Known leftover case: a passing test
// whose title itself ends with, or contains, the marker in that exact form
// (e.g. "plain title ends with # skip") is still read as a skip -- the TAP text
// cannot tell it from a real skip with no reason. Quote the text ('# skip') or
// reword the title to avoid it.
package tapparse

import (
	"regexp"
	"strings"
)

// skipMarker matches the BUG-197 skip marker: a space, "#", a space, "skip" in
// any letter case, then a space or end of line. It is deliberately the same
// rule as grep -Eqi ' # skip( |$)' in adapters/lib/bats-tap.sh.
var skipMarker = regexp.MustCompile(`(?i) # skip( |$)`)

// Result classifies a single TAP output line.
type Result int

const (
	// Ignored means the line is not a TAP test result (comment, plan, blank).
	Ignored Result = iota
	// Pass means the test passed.
	Pass
	// Fail means the test failed.
	Fail
	// Skip means the test was skipped (with an optional reason).
	Skip
)

// Line holds the parsed components of a TAP result line.
type Line struct {
	Result Result
	Name   string // test name (empty for non-result lines)
	Reason string // skip reason (empty unless Result == Skip)
}

// Parse classifies a single TAP output line and extracts its components.
func Parse(line string) Line {
	trimmed := strings.TrimSpace(line)

	// Check for "not ok" first (fail).
	if strings.HasPrefix(trimmed, "not ok ") {
		rest := trimmed[len("not ok "):]
		name := extractName(rest)
		return Line{Result: Fail, Name: name}
	}

	// Check for "ok" (pass or skip).
	if strings.HasPrefix(trimmed, "ok ") {
		rest := trimmed[len("ok "):]

		// Check for skip directive: "# skip" (case-insensitive).
		name, reason, isSkip := extractSkip(rest)
		if isSkip {
			return Line{Result: Skip, Name: name, Reason: reason}
		}

		name = extractName(rest)
		return Line{Result: Pass, Name: name}
	}

	return Line{Result: Ignored}
}

// extractSkip checks whether the rest of a TAP line (after "ok ", so the test
// number is still present) carries a skip marker. It applies the BUG-197 marker
// rule via skipMarker and splits name from reason at the first valid marker:
// everything before the marker (after the number) is the name, everything after
// it is the reason. Returns the test name, skip reason, and whether it's a skip.
func extractSkip(rest string) (name, reason string, isSkip bool) {
	// Put back the space that followed "ok", so the marker is matched against
	// the same text the shell classifier greps (the whole line). Without it a
	// numberless "ok # skip" line would lose the space before "#" and read as a
	// pass (REV-324 CLAUDE-001).
	line := " " + rest
	loc := skipMarker.FindStringIndex(line)
	if loc == nil {
		return "", "", false
	}

	// Everything before the first marker is the test number + name.
	name = stripNumber(strings.TrimSpace(line[:loc[0]]))

	// Everything after the marker (the match consumes its trailing space, if
	// any) is the reason.
	reason = strings.TrimSpace(line[loc[1]:])

	return name, reason, true
}

// extractName strips the test number prefix from a TAP result, returning just
// the test name.
func extractName(rest string) string {
	return stripNumber(strings.TrimSpace(rest))
}

// stripNumber removes a leading integer (the TAP test number) from a string.
func stripNumber(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return strings.TrimSpace(s[i:])
}
