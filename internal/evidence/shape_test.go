package evidence

import (
	"strings"
	"testing"
	"unicode"
)

// BUG-263 AC4 / AC4a: one table, each row run against BOTH the execute check
// (InspectResultShape, which EligibleForShapeCheck feeds on the execute path) and
// the reader (ReadEvidence), so the two give the same accept/reject answer for
// every row (Decision 4). Every row carries valid contract fields and a run, so
// only the four judged fields vary; the reader's contract and agreement checks
// pass and the shared judge decides.

const shapeHeader = `test_case_id: tc-aaaaaaaa
test_case_hash: 0123456789abcdef
framework: manual
result: pass
run: "a"
`

type shapeRow struct {
	name     string
	frag     string // lines appended after the header
	refused  bool
	field    string // expected Fault.Field (refused rows)
	stepNum  int    // expected Fault.StepNum (refused rows)
	inSteps  bool   // expected Fault.InSteps (refused rows)
	contains string // optional substring expected in Fault.Message
}

func shapeRows() []shapeRow {
	return []shapeRow{
		// ---- accepted (the accepted list of the record) ----
		{name: "no-steps-key", frag: "", refused: false},
		{name: "steps-empty", frag: "steps:\n", refused: false},
		{name: "steps-null", frag: "steps: null\n", refused: false},
		{name: "steps-empty-list", frag: "steps: []\n", refused: false},
		{name: "good-step", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n", refused: false},
		{name: "null-item-then-good", frag: "steps:\n  -\n  - step: 2\n    name: b\n    status: pass\n", refused: false},
		{name: "extra-top-field", frag: "team: x\nsteps:\n  - step: 1\n    name: a\n    status: pass\n", refused: false},
		{name: "extra-step-field", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    evidence: shot.png\n", refused: false},
		{name: "number-and-bool-text", frag: "steps:\n  - step: 1\n    name: false\n    status: pass\n    notes: 5\n    defect: [5]\n", refused: false},
		{name: "spaces-step-name", frag: "steps:\n  - step: '   '\n    name: '  '\n    status: pass\n", refused: false},
		{name: "executed_by-empty", frag: "executed_by: \"\"\n", refused: false},
		{name: "executed_by-null", frag: "executed_by: null\n", refused: false},
		{name: "skip_reason-text", frag: "skip_reason: not applicable\n", refused: false},
		{name: "defect-null", frag: "defect: null\n", refused: false},
		{name: "defect-list", frag: "defect: [DEF-1, DEF-2]\n", refused: false},

		// ---- refused: top-level (shapes 1-4) ----
		{name: "executed_by-list", frag: "executed_by: [a, b]\n", refused: true, field: "executed_by", contains: "text"},
		{name: "executed_by-map", frag: "executed_by: {a: b}\n", refused: true, field: "executed_by", contains: "text"},
		{name: "skip_reason-list", frag: "skip_reason: [a]\n", refused: true, field: "skip_reason", contains: "text"},
		{name: "skip_reason-map", frag: "skip_reason: {a: b}\n", refused: true, field: "skip_reason", contains: "text"},
		{name: "defect-scalar", frag: "defect: broken\n", refused: true, field: "defect", contains: "list"},
		{name: "defect-map", frag: "defect: {a: b}\n", refused: true, field: "defect", contains: "list"},
		{name: "defect-nested", frag: "defect: [DEF-1, [x]]\n", refused: true, field: "defect", contains: "list"},
		{name: "defect-quoted-empty", frag: "defect: \"\"\n", refused: true, field: "defect", contains: "list"},
		{name: "steps-scalar", frag: "steps: later\n", refused: true, field: "steps", inSteps: true, contains: "list"},
		{name: "steps-map", frag: "steps: {a: b}\n", refused: true, field: "steps", inSteps: true, contains: "list"},
		{name: "steps-quoted-empty", frag: "steps: \"\"\n", refused: true, field: "steps", inSteps: true, contains: "list"},

		// ---- refused: step items (shapes 5-15) ----
		{name: "item-scalar", frag: "steps:\n  - justtext\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "block"},
		{name: "item-list", frag: "steps:\n  - [a, b]\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "block"},
		{name: "step-missing", frag: "steps:\n  - name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "missing"},
		{name: "step-empty", frag: "steps:\n  - step: \"\"\n    name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "missing"},
		{name: "step-null", frag: "steps:\n  - step: null\n    name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "missing"},
		{name: "step-list", frag: "steps:\n  - step: [1]\n    name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "text"},
		{name: "step-map", frag: "steps:\n  - step: {a: b}\n    name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "text"},
		{name: "name-missing", frag: "steps:\n  - step: 1\n    status: pass\n", refused: true, field: "name", stepNum: 1, inSteps: true, contains: "missing"},
		{name: "name-list", frag: "steps:\n  - step: 1\n    name: [a, b]\n    status: pass\n", refused: true, field: "name", stepNum: 1, inSteps: true, contains: "text"},
		{name: "name-map", frag: "steps:\n  - step: 1\n    name: {a: b}\n    status: pass\n", refused: true, field: "name", stepNum: 1, inSteps: true, contains: "text"},
		{name: "status-missing", frag: "steps:\n  - step: 1\n    name: a\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "missing"},
		{name: "status-list", frag: "steps:\n  - step: 1\n    name: a\n    status: [pass]\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "pass, fail or skip"},
		{name: "status-map", frag: "steps:\n  - step: 1\n    name: a\n    status: {a: b}\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "pass, fail or skip"},
		{name: "status-error", frag: "steps:\n  - step: 1\n    name: a\n    status: error\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "pass, fail or skip"},
		{name: "status-passed", frag: "steps:\n  - step: 1\n    name: a\n    status: passed\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "pass, fail or skip"},
		{name: "status-Pass", frag: "steps:\n  - step: 1\n    name: a\n    status: Pass\n", refused: true, field: "status", stepNum: 1, inSteps: true, contains: "pass, fail or skip"},
		{name: "notes-list", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    notes: [x]\n", refused: true, field: "notes", stepNum: 1, inSteps: true, contains: "text"},
		{name: "notes-map", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    notes: {a: b}\n", refused: true, field: "notes", stepNum: 1, inSteps: true, contains: "text"},
		{name: "step-defect-scalar", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    defect: broken\n", refused: true, field: "defect", stepNum: 1, inSteps: true, contains: "list"},
		{name: "step-defect-nested", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    defect: [D1, [x]]\n", refused: true, field: "defect", stepNum: 1, inSteps: true, contains: "list"},
		{name: "dup-key", frag: "steps:\n  - step: 1\n    step: 2\n    name: a\n    status: pass\n", refused: true, field: "step", stepNum: 1, inSteps: true, contains: "twice"},

		// numbering: a null item is counted, so the bad step is step 2.
		{name: "null-item-then-bad", frag: "steps:\n  -\n  - step: 2\n    status: pass\n", refused: true, field: "name", stepNum: 2, inSteps: true, contains: "missing"},

		// ---- REV-411 CODEX-004: a duplicated empty key is refused ----
		{name: "empty-key-twice", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    \"\": 1\n    \"\": 2\n", refused: true, field: "", stepNum: 1, inSteps: true, contains: "twice"},

		// ---- REV-411 CLAUDE-002 / CODEX-003: aliases and merge keys ----
		// Valid aliases the typed decode reads: all accepted.
		{name: "alias-step-item", frag: "steps:\n  - &gs\n    step: 1\n    name: a\n    status: pass\n  - *gs\n", refused: false},
		{name: "alias-scalar-name", frag: "defaults: &nm somename\nsteps:\n  - step: 1\n    name: *nm\n    status: pass\n", refused: false},
		{name: "aliased-steps-list", frag: "shared: &ss\n  - step: 1\n    name: a\n    status: pass\nsteps: *ss\n", refused: false},
		{name: "merge-good-name", frag: "steps:\n  - <<: {name: good}\n    step: 1\n    status: pass\n", refused: false},
		// A merge that supplies one of the fifteen bad shapes is refused, naming the merged field.
		{name: "merge-bad-notes-step", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    <<: {notes: [x]}\n", refused: true, field: "notes", stepNum: 1, inSteps: true, contains: "text"},
		{name: "merge-bad-executed_by-top", frag: "<<: {executed_by: [a]}\nsteps:\n", refused: true, field: "executed_by", contains: "text"},
	}
}

func TestInspectResultShape_And_ReadEvidence_Agree(t *testing.T) {
	for _, r := range shapeRows() {
		r := r
		t.Run(r.name, func(t *testing.T) {
			data := []byte(shapeHeader + r.frag)

			// Execute check.
			f, err := InspectResultShape(data)
			if err != nil {
				t.Fatalf("InspectResultShape error: %v", err)
			}
			if r.refused && f == nil {
				t.Fatalf("row %q should be refused by the execute check, but was accepted", r.name)
			}
			if !r.refused && f != nil {
				t.Fatalf("row %q should be accepted by the execute check, got fault %q", r.name, f.Detail())
			}

			// Reader.
			abs, rel := writeCopy(t, shapeHeader+r.frag)
			ev := ReadEvidence(abs, rel, wantPass())
			if r.refused {
				if ev == nil || !ev.Broken() {
					t.Fatalf("row %q should be a broken copy for the reader, got %+v", r.name, ev)
				}
			} else {
				if ev == nil || ev.Broken() || ev.IsNull() {
					t.Fatalf("row %q should be valid evidence for the reader, got %+v", r.name, ev)
				}
			}

			// AC4a: a refused row names the field, the step and its number, and
			// marks a steps fault. A bare "wrong kind" is not enough.
			if r.refused {
				if f.Field != r.field {
					t.Fatalf("row %q: field = %q, want %q (detail %q)", r.name, f.Field, r.field, f.Detail())
				}
				if f.StepNum != r.stepNum {
					t.Fatalf("row %q: stepNum = %d, want %d", r.name, f.StepNum, r.stepNum)
				}
				if f.InSteps != r.inSteps {
					t.Fatalf("row %q: inSteps = %v, want %v", r.name, f.InSteps, r.inSteps)
				}
				if r.contains != "" && !strings.Contains(f.Message, r.contains) {
					t.Fatalf("row %q: message %q should contain %q", r.name, f.Message, r.contains)
				}
				// A steps fault carries the step note; a top-level one does not.
				if r.inSteps && f.StepNote() == "" {
					t.Fatalf("row %q: a steps fault must carry the step note", r.name)
				}
				if !r.inSteps && f.StepNote() != "" {
					t.Fatalf("row %q: a non-steps fault must not carry the step note", r.name)
				}
			}
		})
	}
}

// REV-411 CLAUDE-002 / CODEX-003 (finding E): the judge refuses EXACTLY when the
// old typed yaml.v3 decode could not read the kept copy. legacyRefusalReason
// returns "" only when that old decode + inline loop accepted the file, so
// (legacyRefusalReason != "") is the old reader's refuse decision. Every row,
// including the alias/merge/dup rows, must agree with the judge -- otherwise the
// two could drift (Decision 4).
func TestInspectResultShape_MatchesLegacyTypedDecode(t *testing.T) {
	for _, r := range shapeRows() {
		r := r
		t.Run(r.name, func(t *testing.T) {
			data := []byte(shapeHeader + r.frag)
			f, err := InspectResultShape(data)
			if err != nil {
				t.Fatalf("InspectResultShape error: %v", err)
			}
			judgeRefuses := f != nil
			legacyRefuses := legacyRefusalReason(data) != ""
			if judgeRefuses != legacyRefuses {
				t.Fatalf("row %q: judge refuses=%v but the old typed decode refuses=%v -- they must agree (fault=%v)",
					r.name, judgeRefuses, legacyRefuses, f)
			}
		})
	}
}

// REV-411 CLAUDE-003 / FINDING 1 (finding A / AC9): a copy the reader refused at
// 025c57654 reads back with byte-identical Error text. The judge still decides
// accept/reject (Decision 4); only the words are pinned. The null-item row is the
// telling one: the old reader numbered steps by the typed index (null items
// dropped), so a faulty step after a null item reads "step 1", while execute
// (new numbering) says step 2.
func TestReadEvidence_LegacyWording(t *testing.T) {
	cases := []struct {
		name, frag, wantError string
		wantPrefix            bool
	}{
		{name: "missing-step", frag: "steps:\n  - name: a\n    status: pass\n", wantError: "step 1 in the copy is missing step"},
		{name: "missing-name", frag: "steps:\n  - step: 1\n    status: pass\n", wantError: "step 1 in the copy is missing name"},
		{name: "missing-status", frag: "steps:\n  - step: 1\n    name: a\n", wantError: "step 1 in the copy is missing status"},
		{name: "bad-status-value", frag: "steps:\n  - step: 1\n    name: a\n    status: maybe\n", wantError: `step 1 in the copy has status "maybe", not pass, fail or skip`},
		// Old typed numbering: the null item is dropped, so the bad step is "step 1".
		{name: "null-then-bad-is-step-1", frag: "steps:\n  -\n  - step: 2\n    status: pass\n", wantError: "step 1 in the copy is missing name"},
		// Wrong-kind shapes read as the generic message with the yaml detail.
		{name: "executed_by-list", frag: "executed_by: [a, b]\n", wantError: "the copy is not valid YAML or has a field of the wrong kind:", wantPrefix: true},
		{name: "steps-scalar", frag: "steps: later\n", wantError: "the copy is not valid YAML or has a field of the wrong kind:", wantPrefix: true},
		{name: "dup-step-key", frag: "steps:\n  - step: 1\n    step: 2\n    name: a\n    status: pass\n", wantError: "the copy is not valid YAML or has a field of the wrong kind:", wantPrefix: true},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			abs, rel := writeCopy(t, shapeHeader+c.frag)
			ev := ReadEvidence(abs, rel, wantPass())
			if ev == nil || !ev.Broken() {
				t.Fatalf("row %q should be a broken copy, got %+v", c.name, ev)
			}
			if c.wantPrefix {
				if !strings.HasPrefix(ev.Error, c.wantError) {
					t.Fatalf("row %q: error %q should start with %q", c.name, ev.Error, c.wantError)
				}
			} else if ev.Error != c.wantError {
				t.Fatalf("row %q: error = %q, want byte-identical %q", c.name, ev.Error, c.wantError)
			}
		})
	}
}

// AC4a: the step note contains the exact contractual substring.
func TestFault_StepNote_Contract(t *testing.T) {
	f := &Fault{Field: "name", StepNum: 1, InSteps: true, Message: "is missing"}
	if !strings.Contains(f.StepNote(), "Each step needs step, name and status") {
		t.Fatalf("step note %q missing the contractual substring", f.StepNote())
	}
	if f.Location() != "step 1: name" {
		t.Fatalf("location = %q, want %q", f.Location(), "step 1: name")
	}
	top := &Fault{Field: "executed_by", Message: "must be text"}
	if top.Location() != "executed_by" {
		t.Fatalf("top-level location = %q, want %q", top.Location(), "executed_by")
	}
	if top.StepNote() != "" {
		t.Fatalf("top-level fault must not carry a step note")
	}
}

// AC11: text taken from the file is cleaned of control characters before it
// reaches a message. yaml rejects a raw control byte at parse time, so the way a
// control char reaches a value is a double-quoted escape (\x1b etc.) that yaml
// decodes into a real control rune; the message must still carry none.
func TestInspectResultShape_SanitisesControlChars(t *testing.T) {
	bodies := []string{
		// A bad status value with an escaped ESC: yaml decodes "er\x1bror" to a
		// value holding a real ESC rune.
		shapeHeader + "steps:\n  - step: 1\n    name: a\n    status: \"er\\x1bror\"\n",
		// A duplicated step key whose name holds an escaped BEL (\x07).
		shapeHeader + "steps:\n  - \"ba\\x07d\": 1\n    \"ba\\x07d\": 2\n    name: a\n    status: pass\n",
	}
	for i, body := range bodies {
		f, err := InspectResultShape([]byte(body))
		if err != nil {
			t.Fatalf("body %d: error %v", i, err)
		}
		if f == nil {
			t.Fatalf("body %d: expected a fault", i)
		}
		for _, r := range f.Detail() {
			if unicode.IsControl(r) {
				t.Fatalf("body %d: fault detail %q carries a control character", i, f.Detail())
			}
		}
	}
}
