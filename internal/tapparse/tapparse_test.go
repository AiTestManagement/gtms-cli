package tapparse

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParse_Pass(t *testing.T) {
	line := Parse("ok 1 test name here")
	assert.Equal(t, Pass, line.Result)
	assert.Equal(t, "test name here", line.Name)
	assert.Empty(t, line.Reason)
}

func TestParse_PassMultiDigitNumber(t *testing.T) {
	line := Parse("ok 42 another test")
	assert.Equal(t, Pass, line.Result)
	assert.Equal(t, "another test", line.Name)
}

func TestParse_Fail(t *testing.T) {
	line := Parse("not ok 2 test name here")
	assert.Equal(t, Fail, line.Result)
	assert.Equal(t, "test name here", line.Name)
	assert.Empty(t, line.Reason)
}

func TestParse_FailMultiDigitNumber(t *testing.T) {
	line := Parse("not ok 99 failing test")
	assert.Equal(t, Fail, line.Result)
	assert.Equal(t, "failing test", line.Name)
}

func TestParse_Skip(t *testing.T) {
	line := Parse("ok 3 test name here # skip jq not available")
	assert.Equal(t, Skip, line.Result)
	assert.Equal(t, "test name here", line.Name)
	assert.Equal(t, "jq not available", line.Reason)
}

func TestParse_SkipUppercase(t *testing.T) {
	line := Parse("ok 4 test name # SKIP reason text")
	assert.Equal(t, Skip, line.Result)
	assert.Equal(t, "test name", line.Name)
	assert.Equal(t, "reason text", line.Reason)
}

func TestParse_SkipMixedCase(t *testing.T) {
	line := Parse("ok 5 test name # Skip PowerShell not available on this host")
	assert.Equal(t, Skip, line.Result)
	assert.Equal(t, "test name", line.Name)
	assert.Equal(t, "PowerShell not available on this host", line.Reason)
}

func TestParse_SkipNoName(t *testing.T) {
	line := Parse("ok 10 # skip")
	assert.Equal(t, Skip, line.Result)
	assert.Empty(t, line.Name)
	assert.Empty(t, line.Reason)
}

func TestParse_SkipEmptyReason(t *testing.T) {
	line := Parse("ok 7 some test # skip")
	assert.Equal(t, Skip, line.Result)
	assert.Equal(t, "some test", line.Name)
	assert.Empty(t, line.Reason)
}

func TestParse_Comment(t *testing.T) {
	line := Parse("# this is a comment")
	assert.Equal(t, Ignored, line.Result)
	assert.Empty(t, line.Name)
}

func TestParse_PlanLine(t *testing.T) {
	line := Parse("1..42")
	assert.Equal(t, Ignored, line.Result)
}

func TestParse_BlankLine(t *testing.T) {
	line := Parse("")
	assert.Equal(t, Ignored, line.Result)
}

func TestParse_WhitespaceOnly(t *testing.T) {
	line := Parse("   ")
	assert.Equal(t, Ignored, line.Result)
}

func TestParse_LeadingWhitespace(t *testing.T) {
	line := Parse("  ok 1 test with indent")
	assert.Equal(t, Pass, line.Result)
	assert.Equal(t, "test with indent", line.Name)
}

func TestParse_PassWithHashInName(t *testing.T) {
	// A test name containing "#" but not "# skip" should be a pass.
	line := Parse("ok 1 test with # comment in name")
	assert.Equal(t, Pass, line.Result)
	assert.Equal(t, "test with # comment in name", line.Name)
}

func TestParse_SkipMarkerSplitsNameAndReason(t *testing.T) {
	// A skip is detected only at the BUG-197 marker -- a space, "#", a space,
	// "skip" (any case), then a space or end of line. The first valid marker is
	// the name/reason boundary: here " # skip " splits "my test" from the reason.
	line := Parse("ok 1 my test # skip (jq not available)")
	assert.Equal(t, Skip, line.Result)
	assert.Equal(t, "my test", line.Name)
	assert.Equal(t, "(jq not available)", line.Reason)
}

// TestParse_SkipMarkerRule is the table that pins the Go path to the BUG-197
// marker rule and the BUG-239 first-valid-marker name/reason split, so the Go
// parser and the shell classifier (adapters/lib/bats-tap.sh) agree on every
// line. It covers AC1-AC5 of BUG-239.
func TestParse_SkipMarkerRule(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		result Result
		tcName string
		reason string
	}{
		// BUG-239 AC2: name/reason follow the first valid marker.
		{"titleless skip", "ok 10 # skip", Skip, "", ""},
		// REV-324 CLAUDE-001: a numberless line matches the shell classifier.
		{"numberless skip", "ok # skip", Skip, "", ""},
		{"numberless skip with reason", "ok # skip reason", Skip, "", "reason"},
		{"real skip no reason", "ok 4 real skip no reason # skip", Skip, "real skip no reason", ""},
		{"quoted marker then real skip", "ok 1 quotes '# skip' then skips # skip reason", Skip, "quotes '# skip' then skips", "reason"},
		{"first of two markers wins", "ok 9 handles # skip lines # skip why", Skip, "handles", "lines # skip why"},
		{"quoted markers only is a pass", "ok 1 skip regex matches both lowercase '# skip' and uppercase '# SKIP'", Pass, "skip regex matches both lowercase '# skip' and uppercase '# SKIP'", ""},

		// BUG-239 AC1 / BUG-197 AC2 leftover lines: still Skip (TAP text cannot
		// tell them from a real skip with no reason).
		{"leftover: title ends with marker", "ok 7 plain title ends with # skip", Skip, "plain title ends with", ""},
		{"leftover: marker mid-title", "ok 8 handles # skip lines well", Skip, "handles", "lines well"},

		// AC3: not ok is Fail whatever skip text it carries.
		{"not ok with skip text", "not ok 2 my test # skip reason", Fail, "my test # skip reason", ""},

		// AC4: marker matched in any letter case.
		{"uppercase marker", "ok 3 t # SKIP r", Skip, "t", "r"},
		{"mixed-case marker", "ok 3 t # Skip r", Skip, "t", "r"},

		// Marker boundary: "skip" must be followed by a space or end of line.
		{"skips is not a marker", "ok 5 counts the # skips", Pass, "counts the # skips", ""},
		// A "#" not preceded by a space is not a marker.
		{"hash without leading space", "ok 6 value#skip here", Pass, "value#skip here", ""},

		// AC5: non-result lines are Ignored.
		{"plan line", "1..42", Ignored, "", ""},
		{"comment line", "# a comment", Ignored, "", ""},
		{"blank line", "", Ignored, "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := Parse(tc.line)
			assert.Equal(t, tc.result, line.Result, "result")
			assert.Equal(t, tc.tcName, line.Name, "name")
			assert.Equal(t, tc.reason, line.Reason, "reason")
		})
	}
}
