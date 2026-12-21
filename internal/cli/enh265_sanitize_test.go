package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/evidence"
)

// ENH-265 CODEX-001 (REV-348): evidence text is scrubbed of control characters
// before screen rendering in status --run and compare, so a note/name/defect
// carrying ESC (C0), a C1 control, or an embedded newline cannot forge or
// manipulate the terminal. JSON output is unaffected.
func TestENH265_EvidenceControlCharsSanitizedOnScreen(t *testing.T) {
	const esc = "\x1b"  // C0 ESC
	const c1 = "\u009c" // C1 control
	const nl = "\n"
	ev := &evidence.Evidence{
		Path:       "gtms/execution/task-11112222--tc-33334444.manual-result.yaml",
		ExecutedBy: "ali" + esc + "ce",
		SkipReason: "sk" + c1 + "ip",
		Defect:     []string{"DEF-" + nl + "1"},
		Steps: []evidence.Step{{
			Step:   "1",
			Name:   "Open" + esc + "basket",
			Status: "pass",
			Notes:  "note" + c1 + "here" + nl + "forged",
			Defect: []string{"DEF-" + esc + "2"},
		}},
	}

	// Screen: status renderer.
	var status bytes.Buffer
	renderRunEvidence(&status, ev)
	// Screen: compare renderer.
	var compare bytes.Buffer
	renderCompareSideEvidence(&compare, "A", ev)

	for name, out := range map[string]string{"status": status.String(), "compare": compare.String()} {
		for _, bad := range []string{esc, c1} {
			if strings.Contains(out, bad) {
				t.Fatalf("%s screen output still contains a control character: %q", name, out)
			}
		}
		// The embedded newline must not have forged an extra content line: the raw
		// "forged" token stays on the same (sanitised) line as "note", so the control
		// newline inside the field was replaced, not emitted.
		if strings.Contains(out, "note"+nl+"forged") {
			t.Fatalf("%s screen output kept an embedded newline inside a field: %q", name, out)
		}
		// Sanitisation replaces control runes with '?', so a scrubbed value shows. The
		// step name, note, defect and skip reason are rendered on both surfaces: the
		// step name here, and the note/defect/skip-reason scrubbing is covered by the
		// control-character absence check above (their raw ESC/C1 would otherwise show).
		if !strings.Contains(out, "Open?basket") {
			t.Fatalf("%s screen output should show the scrubbed step name: %q", name, out)
		}
	}

	// ENH-170 Decision 18 (owner-approved 2026-12-09) for status, and ENH-279
	// Decision 11 for compare: neither evidence block prints the "Executed by:" line
	// or the name typed into the result file. The one name on screen is the recorded
	// one, shown on the line under the row (compareSideLine), whose own control-char
	// scrubbing is covered by TestENH279_SideLineNameMadeSafe and the acceptance spec
	// tc-4aa20823. Here we only assert the evidence blocks no longer carry the name.
	for name, out := range map[string]string{"status": status.String(), "compare": compare.String()} {
		if strings.Contains(out, "ali?ce") || strings.Contains(out, "ali"+esc+"ce") || strings.Contains(out, "Executed by:") {
			t.Fatalf("%s evidence block must not print the executed_by name or 'Executed by:' line: %q", name, out)
		}
	}

	// JSON is unchanged: the raw control characters survive the marshal.
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var round map[string]interface{}
	if err := json.Unmarshal(raw, &round); err != nil {
		t.Fatal(err)
	}
	if round["executed_by"] != "ali"+esc+"ce" {
		t.Fatalf("JSON must keep the raw evidence text unchanged, got %q", round["executed_by"])
	}
}

// F1 (REV-348 test-reviewer): a multi-line note (a YAML block scalar) keeps its
// line breaks on screen in status and compare, rather than collapsing to one line
// with '?' in place of the newline. JSON is unchanged.
func TestENH265_EvidenceMultiLineNoteKeepsLines(t *testing.T) {
	ev := &evidence.Evidence{
		Path:       "gtms/execution/task-11112222--tc-33334444.manual-result.yaml",
		SkipReason: "why-one\r\nwhy-two",
		Steps: []evidence.Step{{
			Step:   "1",
			Name:   "Open",
			Status: "pass",
			Notes:  "first-line\nsecond-line",
		}},
	}

	var status bytes.Buffer
	renderRunEvidence(&status, ev)
	var compare bytes.Buffer
	renderCompareSideEvidence(&compare, "A", ev)

	for name, out := range map[string]string{"status": status.String(), "compare": compare.String()} {
		// Both note lines survive as distinct lines, not joined with '?'.
		if strings.Contains(out, "first-line?second-line") {
			t.Fatalf("%s collapsed the multi-line note: %q", name, out)
		}
		if !strings.Contains(out, "first-line\n") || !strings.Contains(out, "second-line\n") {
			t.Fatalf("%s did not keep both note lines: %q", name, out)
		}
		// CRLF in the skip reason is treated as one break, so no stray CR remains.
		if strings.Contains(out, "\r") {
			t.Fatalf("%s kept a carriage return: %q", name, out)
		}
		if !strings.Contains(out, "why-one\n") || !strings.Contains(out, "why-two\n") {
			t.Fatalf("%s did not keep both skip-reason lines: %q", name, out)
		}
	}
}

// L1 (REV-348 test-reviewer): a note that ends in a newline (a `|` block scalar)
// must not print a trailing blank indented line; a blank line in the MIDDLE is
// kept. L2: a tab inside a note line shows as spaces, not '?'.
func TestENH265_EvidenceNoteTrailingNewlineAndTab(t *testing.T) {
	ev := &evidence.Evidence{
		Path: "gtms/execution/task-11112222--tc-33334444.manual-result.yaml",
		Steps: []evidence.Step{{
			Step:   "1",
			Name:   "Open",
			Status: "pass",
			// Ends in a newline (block scalar), has a blank line in the middle, and
			// a tab between two words.
			Notes: "top\n\nmid\tcol\n",
		}},
	}

	var status bytes.Buffer
	renderRunEvidence(&status, ev)
	var compare bytes.Buffer
	renderCompareSideEvidence(&compare, "A", ev)

	for name, spec := range map[string]struct{ out, indent string }{
		"status":  {status.String(), "    "},    // step-note indent in status
		"compare": {compare.String(), "      "}, // step-note indent in compare
	} {
		out := spec.out
		// L1: no trailing blank indented line (would be the indent followed by a
		// bare newline, right after the last note line).
		if strings.Contains(out, "col\n"+spec.indent+"\n") {
			t.Fatalf("%s printed a trailing blank note line: %q", name, out)
		}
		// The blank line in the middle is kept (an empty indented line between
		// "top" and "mid").
		if !strings.Contains(out, "top\n"+spec.indent+"\n") {
			t.Fatalf("%s dropped the middle blank line: %q", name, out)
		}
		// L2: the tab shows as spaces, not '?'.
		if strings.Contains(out, "mid?col") {
			t.Fatalf("%s scrubbed a tab to '?': %q", name, out)
		}
		if !strings.Contains(out, "mid    col") {
			t.Fatalf("%s did not expand the tab to spaces: %q", name, out)
		}
	}
}
