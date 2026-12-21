package evidence

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode"
)

// BUG-268 AC5: every shape listed under "Not run" in the record's Actual Behavior, and each
// control under "Not a disagreement", with an EXPECTED answer per row -- run against BOTH the
// execute judge (InspectResultShape) and the reader (ReadEvidence). Agreement between the two
// is not enough (both could be wrong together), so each row states the answer the yaml.v3
// decoder actually gives (Decision 1 makes the decoder the authority), and accepted rows also
// state the decoded values. The decoder's actual readings were confirmed against yaml.v3
// v3.0.1 while authoring this fix; where the record's prose prediction differed it is noted.

type ac5Kind int

const (
	ac5Accept ac5Kind = iota
	ac5Placeable
	ac5Unreadable
)

type ac5Row struct {
	name string
	frag string
	kind ac5Kind
	// accept rows:
	wantName   string // expected decoded step[0].name ("" = not checked)
	wantStatus string // expected decoded step[0].status
	wantExecBy string // expected decoded executed_by (checked only when set)
	// refuse rows:
	group    string // unreadable: "steps" | "evidence"
	contains string // substring expected in Detail (placeable) / Message (unreadable)
}

func ac5Rows() []ac5Row {
	return []ac5Row{
		// --- recorded then unreadable on the old build: now refused (could not be read) ---
		{name: "merge-dup-name", frag: "steps:\n  - step: 1\n    status: pass\n    <<: {name: a, name: b}\n", kind: ac5Unreadable, group: "steps"},
		{name: "alias-key-collides", frag: "k: &k name\nsteps:\n  - step: 1\n    name: a\n    *k : b\n    status: pass\n", kind: ac5Unreadable, group: "steps"},
		{name: "merge-alias-to-list", frag: "defaults: &d [{name: good}]\nsteps:\n  - step: 1\n    status: pass\n    <<: *d\n", kind: ac5Unreadable, group: "steps"},
		{name: "merge-list-item-nonmap", frag: "steps:\n  - step: 1\n    status: pass\n    <<: [{notes: ok}, 123]\n", kind: ac5Unreadable, group: "steps"},
		{name: "execby-int-tag", frag: "executed_by: !!int abc\nsteps:\n", kind: ac5Unreadable, group: "evidence"},
		{name: "notes-bool-tag", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n    notes: !!bool abc\n", kind: ac5Unreadable, group: "steps"},
		{name: "name-binary-bad", frag: "steps:\n  - step: 1\n    name: !!binary not!base64\n    status: pass\n", kind: ac5Unreadable, group: "steps"},
		{name: "defect-int-tag", frag: "defect: [!!int abc]\nsteps:\n", kind: ac5Unreadable, group: "evidence"},

		// --- accepted though no usable field on the old build: now refused (placeable) ---
		{name: "name-binary-empty", frag: "steps:\n  - step: 1\n    name: !!binary \"\\n\"\n    status: pass\n", kind: ac5Placeable, contains: "name is missing"},
		{name: "status-binary-3bytes", frag: "steps:\n  - step: 1\n    name: a\n    status: !!binary pass\n", kind: ac5Placeable, contains: "pass, fail or skip"},
		{name: "tagstr-merge", frag: "steps:\n  - step: 1\n    status: pass\n    !!str << : {name: good}\n", kind: ac5Placeable, contains: "name is missing"},
		{name: "custom-tag-merge", frag: "steps:\n  - step: 1\n    status: pass\n    !custom << : {name: good}\n", kind: ac5Placeable, contains: "name is missing"},
		{name: "merge-tag-other", frag: "steps:\n  - step: 1\n    status: pass\n    !!merge other : {name: good}\n", kind: ac5Placeable, contains: "name is missing"},
		{name: "alias-name-anchor-other", frag: "k: &name other\nsteps:\n  - step: 1\n    *name : ok\n    status: pass\n", kind: ac5Placeable, contains: "name is missing"},

		// --- refused on the old build though the decoder reads good: now accepted ---
		{name: "quoted-merge-on-good", frag: "steps:\n  - step: 1\n    name: check\n    status: pass\n    \"<<\": {notes: [x]}\n", kind: ac5Accept, wantName: "check", wantStatus: "pass"},
		{name: "alias-key-is-name", frag: "k: &k name\nsteps:\n  - step: 1\n    *k : ok\n    status: pass\n", kind: ac5Accept, wantName: "ok", wantStatus: "pass"},
		{name: "status-binary-pass", frag: "steps:\n  - step: 1\n    name: a\n    status: !!binary cGFzcw==\n", kind: ac5Accept, wantName: "a", wantStatus: "pass"},
		{name: "binary-key-name", frag: "steps:\n  - step: 1\n    !!binary bmFtZQ== : good\n    status: pass\n", kind: ac5Accept, wantName: "good", wantStatus: "pass"},
		{name: "alias-beside-name", frag: "k: &name other\nsteps:\n  - step: 1\n    name: good\n    *name : x\n    status: pass\n", kind: ac5Accept, wantName: "good", wantStatus: "pass"},

		// --- top level ---
		{name: "top-merge-execby-list", frag: "<<: {executed_by: [a]}\nsteps:\n", kind: ac5Placeable, contains: "executed_by"},
		{name: "top-quoted-merge", frag: "\"<<\": {executed_by: [a]}\nsteps:\n", kind: ac5Accept, wantExecBy: ""},

		// --- REV-414 CLAUDE-001 / CODEX-001: a map with a NON-STRING key decodes to
		// map[interface{}]interface{}, and must be judged wrong-kind with BUG-263's own
		// message (Decision 6), not the could-not-be-read form. One row per judged field.
		{name: "map-nonstr-executed_by", frag: "executed_by: {1: a}\nsteps:\n", kind: ac5Placeable, contains: "executed_by must be text"},
		{name: "map-nonstr-skip_reason", frag: "skip_reason: {1: a}\nsteps:\n", kind: ac5Placeable, contains: "skip_reason must be text"},
		{name: "map-nonstr-top-defect", frag: "defect: {1: a}\nsteps:\n", kind: ac5Placeable, contains: "defect must be a list"},
		{name: "map-nonstr-top-defect-item", frag: "defect: [{1: a}]\nsteps:\n", kind: ac5Placeable, contains: "defect must be a list"},
		{name: "map-nonstr-step", frag: "steps:\n  - step: {1: a}\n    name: n\n    status: pass\n", kind: ac5Placeable, contains: "step 1: step must be text"},
		{name: "map-nonstr-name", frag: "steps:\n  - step: 1\n    name: {1: a}\n    status: pass\n", kind: ac5Placeable, contains: "step 1: name must be text"},
		{name: "map-nonstr-status", frag: "steps:\n  - step: 1\n    name: n\n    status: {1: a}\n", kind: ac5Placeable, contains: "step 1: status must be one of pass, fail or skip"},
		{name: "map-nonstr-notes", frag: "steps:\n  - step: 1\n    name: n\n    status: pass\n    notes: {1: a}\n", kind: ac5Placeable, contains: "step 1: notes must be text"},
		{name: "map-nonstr-step-defect-item", frag: "steps:\n  - step: 1\n    name: n\n    status: pass\n    defect: [{1: a}]\n", kind: ac5Placeable, contains: "step 1: defect must be a list"},

		// --- controls: not a disagreement ---
		{name: "multi-document", frag: "steps:\n  - step: 1\n    name: a\n    status: pass\n---\nsteps:\n  - step: 9\n    status: fail\n", kind: ac5Accept, wantName: "a", wantStatus: "pass"},
		{name: "null-long-form-tag", frag: "executed_by: !<tag:yaml.org,2002:null>\nsteps:\n", kind: ac5Accept, wantExecBy: ""},
		{name: "merge-long-form-tag", frag: "steps:\n  - step: 1\n    status: pass\n    !<tag:yaml.org,2002:merge> << : {name: good}\n", kind: ac5Accept, wantName: "good", wantStatus: "pass"},
	}
}

func TestBUG268_AC5_DecoderAuthority(t *testing.T) {
	for _, r := range ac5Rows() {
		r := r
		t.Run(r.name, func(t *testing.T) {
			data := []byte(shapeHeader + r.frag)

			// Side 1: the execute judge.
			f, err := InspectResultShape(data)
			if err != nil {
				t.Fatalf("InspectResultShape error: %v", err)
			}
			// Side 2: the reader.
			abs, rel := writeCopy(t, shapeHeader+r.frag)
			ev := ReadEvidence(abs, rel, wantPass())

			switch r.kind {
			case ac5Accept:
				if f != nil {
					t.Fatalf("row %q should be ACCEPTED by execute, got fault %q", r.name, f.Detail())
				}
				if ev == nil || ev.Broken() || ev.IsNull() {
					t.Fatalf("row %q should be valid evidence for the reader, got %+v", r.name, ev)
				}
				if r.wantName != "" || r.wantStatus != "" {
					if len(ev.Steps) == 0 {
						t.Fatalf("row %q: expected a step, got none", r.name)
					}
					if r.wantName != "" && ev.Steps[0].Name != r.wantName {
						t.Fatalf("row %q: step0 name = %q, want %q", r.name, ev.Steps[0].Name, r.wantName)
					}
					if r.wantStatus != "" && ev.Steps[0].Status != r.wantStatus {
						t.Fatalf("row %q: step0 status = %q, want %q", r.name, ev.Steps[0].Status, r.wantStatus)
					}
				}
				if r.wantExecBy != "" && ev.ExecutedBy != r.wantExecBy {
					t.Fatalf("row %q: executed_by = %q, want %q", r.name, ev.ExecutedBy, r.wantExecBy)
				}
			case ac5Placeable:
				if f == nil || f.Unreadable {
					t.Fatalf("row %q should be a PLACEABLE fault, got %+v", r.name, f)
				}
				if r.contains != "" && !strings.Contains(f.Detail(), r.contains) {
					t.Fatalf("row %q: detail %q should contain %q", r.name, f.Detail(), r.contains)
				}
				if ev == nil || !ev.Broken() {
					t.Fatalf("row %q should be a broken copy for the reader, got %+v", r.name, ev)
				}
			case ac5Unreadable:
				if f == nil || !f.Unreadable {
					t.Fatalf("row %q should be an UNREADABLE fault, got %+v", r.name, f)
				}
				if f.Group != r.group {
					t.Fatalf("row %q: group = %q, want %q", r.name, f.Group, r.group)
				}
				if !strings.Contains(f.Detail(), "could not be read") || !strings.Contains(f.Detail(), r.group) {
					t.Fatalf("row %q: detail %q must say %q could not be read", r.name, f.Detail(), r.group)
				}
				if f.Message == "" {
					t.Fatalf("row %q: an unreadable fault must carry a non-empty reason", r.name)
				}
				if f.StepNote() != "" {
					t.Fatalf("row %q: an unreadable fault must carry no step note", r.name)
				}
				if ev == nil || !ev.Broken() {
					t.Fatalf("row %q should be a broken copy for the reader, got %+v", r.name, ev)
				}
			}
		})
	}
}

// REV-414 CLAUDE-001 / CODEX-001 (Decision 6 + Decision 7 / BUG-263 AC9): a map with a
// non-string key in a judged field is refused with BUG-263's placeable message AND the step
// hint on the execute side, and the reader gives the 025c57654 wording byte for byte. The
// reader reference is the generic wrong-kind phrase the 025c57654 reader prints
// ("the copy is not valid YAML or has a field of the wrong kind: <yaml error>"); its typed
// decode (the all-fields copyFile struct) is reproduced byte-identically by legacyShape
// (same fields, tags and order; same yaml.v3 v3.0.1; same Step struct), so the error text is
// identical for identical bytes -- confirmed by comparing the two struct definitions against
// a 025c57654 checkout.
func TestBUG268_NonStringKeyMap_MessageAndLegacyReader(t *testing.T) {
	const legacyWrongKindPrefix = "the copy is not valid YAML or has a field of the wrong kind:"
	cases := []struct {
		name, frag, wantMsg string
		inSteps             bool
	}{
		{"executed_by", "executed_by: {1: a}\nsteps:\n", "executed_by must be text", false},
		{"skip_reason", "skip_reason: {1: a}\nsteps:\n", "skip_reason must be text", false},
		{"top-defect", "defect: {1: a}\nsteps:\n", "defect must be a list", false},
		{"top-defect-item", "defect: [{1: a}]\nsteps:\n", "defect must be a list", false},
		{"step", "steps:\n  - step: {1: a}\n    name: n\n    status: pass\n", "step 1: step must be text", true},
		{"name", "steps:\n  - step: 1\n    name: {1: a}\n    status: pass\n", "step 1: name must be text", true},
		{"status", "steps:\n  - step: 1\n    name: n\n    status: {1: a}\n", "step 1: status must be one of pass, fail or skip", true},
		{"notes", "steps:\n  - step: 1\n    name: n\n    status: pass\n    notes: {1: a}\n", "step 1: notes must be text", true},
		{"step-defect-item", "steps:\n  - step: 1\n    name: n\n    status: pass\n    defect: [{1: a}]\n", "step 1: defect must be a list", true},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			data := []byte(shapeHeader + c.frag)
			// Execute side: BUG-263's placeable message (never the could-not-be-read form).
			f, err := InspectResultShape(data)
			if err != nil || f == nil {
				t.Fatalf("%q should be a placeable fault, got f=%v err=%v", c.name, f, err)
			}
			if f.Unreadable {
				t.Fatalf("%q must NOT be the could-not-be-read form: %q", c.name, f.Detail())
			}
			if f.Detail() != c.wantMsg {
				t.Fatalf("%q: detail = %q, want %q", c.name, f.Detail(), c.wantMsg)
			}
			if c.inSteps && f.StepNote() == "" {
				t.Fatalf("%q: a steps fault must carry the 'Each step needs ...' hint", c.name)
			}
			if !c.inSteps && f.StepNote() != "" {
				t.Fatalf("%q: a top-level fault must not carry the hint", c.name)
			}
			// Reader side: the 025c57654 wrong-kind wording (byte-for-byte prefix).
			abs, rel := writeCopy(t, shapeHeader+c.frag)
			ev := ReadEvidence(abs, rel, wantPass())
			if ev == nil || !ev.Broken() {
				t.Fatalf("%q should be a broken copy, got %+v", c.name, ev)
			}
			if !strings.HasPrefix(ev.Error, legacyWrongKindPrefix) {
				t.Fatalf("%q: reader error %q should start with the 025c57654 wording %q", c.name, ev.Error, legacyWrongKindPrefix)
			}
		})
	}
}

// BUG-268 AC6: valid merges still work -- a nested merge list in which the earlier entry
// wins, a merge where a field written out wins over a merged one (also when the merged one is
// of the wrong kind), and a shared default used many times with no cycle.
func TestBUG268_AC6_ValidMerges(t *testing.T) {
	cases := []struct{ name, frag, wantName, wantStatus string }{
		{"nested-merge-earlier-wins", "steps:\n  - step: 1\n    status: pass\n    <<: [{<<: {name: first}}, {name: second}]\n", "first", "pass"},
		{"direct-wins-over-merged", "steps:\n  - step: 1\n    name: good\n    status: pass\n    <<: {name: merged}\n", "good", "pass"},
		{"direct-wins-over-wrong-kind-merged", "steps:\n  - step: 1\n    name: good\n    status: pass\n    <<: {name: [bad]}\n", "good", "pass"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			f, err := InspectResultShape([]byte(shapeHeader + c.frag))
			if err != nil || f != nil {
				t.Fatalf("case %q should be accepted, got fault=%v err=%v", c.name, f, err)
			}
			abs, rel := writeCopy(t, shapeHeader+c.frag)
			ev := ReadEvidence(abs, rel, wantPass())
			if ev == nil || ev.Broken() || len(ev.Steps) == 0 {
				t.Fatalf("case %q should read back valid, got %+v", c.name, ev)
			}
			if ev.Steps[0].Name != c.wantName || ev.Steps[0].Status != c.wantStatus {
				t.Fatalf("case %q: step0 = {%q,%q}, want {%q,%q}", c.name, ev.Steps[0].Name, ev.Steps[0].Status, c.wantName, c.wantStatus)
			}
		})
	}
}

// BUG-268 AC12: the refusal message has no control character taken from the file, and the
// execute-side wording never advises fixing "the copy"; a key literally called "the copy",
// written twice, is still named in the message.
func TestBUG268_AC12_MessageHygiene(t *testing.T) {
	// No control characters in any refused row's Detail (execute message is the rel path +
	// Detail + optional step note).
	for _, r := range ac5Rows() {
		if r.kind == ac5Accept {
			continue
		}
		f, _ := InspectResultShape([]byte(shapeHeader + r.frag))
		if f == nil {
			t.Fatalf("row %q expected a fault", r.name)
		}
		for _, ru := range f.Detail() + f.StepNote() {
			if unicode.IsControl(ru) {
				t.Fatalf("row %q: message %q carries a control character", r.name, f.Detail())
			}
		}
	}

	// A key literally called "the copy", written twice, is named -- the word "copy" here is
	// the file's own key, not advice to fix a copy (Decision 6 / AC12).
	body := shapeHeader + "steps:\n  - step: 1\n    name: a\n    status: pass\n    \"the copy\": 1\n    \"the copy\": 2\n"
	f, _ := InspectResultShape([]byte(body))
	if f == nil || f.Unreadable {
		t.Fatalf("a duplicated 'the copy' key should be a placeable fault, got %+v", f)
	}
	if f.Field != "the copy" || !strings.Contains(f.Detail(), "the copy is set twice") {
		t.Fatalf("the duplicated key must be named: field=%q detail=%q", f.Field, f.Detail())
	}
}

// --- BUG-268 AC7 / AC8: no file crashes a command or makes it run without end. Run in a
// SEPARATE PROCESS with a time limit so a stack overflow or hang fails the test without
// taking the test run down with it (the record's Automated Test Recommendations). ---

func bug268CrashShapes() map[string]string {
	m := map[string]string{
		"self-cycle":         "steps:\n  - &a\n    step: 1\n    name: check\n    status: pass\n    <<: *a\n",
		"self-cycle-noname":  "steps:\n  - &a\n    step: 1\n    status: pass\n    <<: *a\n",
		"two-mapping-cycle":  "steps:\n  - &a\n    step: 1\n    name: check\n    status: pass\n    <<:\n      inner: 1\n      <<: *a\n",
		"list-key-and-merge": "steps:\n  - step: 1\n    status: pass\n    [a]: 1\n    <<: {name: good}\n",
		"fanout":             buildFanoutTail(40),
		"excessive-alias":    buildFanoutTail(60),
	}
	return m
}

func buildFanoutTail(n int) string {
	s := "m0: &m0 {note_a: 1}\n"
	for i := 1; i <= n; i++ {
		s += fmt.Sprintf("m%d: &m%d {<<: [*m%d, *m%d]}\n", i, i, i-1, i-1)
	}
	s += fmt.Sprintf("steps:\n  - step: 1\n    name: check\n    status: pass\n    <<: [*m%d, *m%d]\n", n, n)
	return s
}

// TestBUG268_NoCrashNoHang_SeparateProcess runs the inspector in a child process for each
// pathological shape and asserts it ends within the time limit, does not crash, and refuses.
func TestBUG268_NoCrashNoHang_SeparateProcess(t *testing.T) {
	if os.Getenv("GTMS_BUG268_HELPER") != "" {
		return // we are the child; the helper test below does the work
	}
	for name := range bug268CrashShapes() {
		name := name
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestBUG268HelperInspect", "-test.v")
			cmd.Env = append(os.Environ(), "GTMS_BUG268_HELPER="+name)
			out, err := cmd.CombinedOutput()
			if ctx.Err() == context.DeadlineExceeded {
				t.Fatalf("shape %q did not finish within the time limit (hang):\n%s", name, out)
			}
			s := string(out)
			for _, bad := range []string{"panic", "goroutine", "fatal error", "stack overflow", "runtime error", "unhashable"} {
				if strings.Contains(s, bad) {
					t.Fatalf("shape %q crashed (%q in output):\n%s", name, bad, out)
				}
			}
			if !strings.Contains(s, "RESULT: REFUSED") {
				t.Fatalf("shape %q should be refused; child output:\n%s (err=%v)", name, out, err)
			}
			if !strings.Contains(s, "READ: BROKEN") {
				t.Fatalf("shape %q should read back as a broken copy; child output:\n%s", name, out)
			}
		})
	}
}

// TestBUG268HelperInspect is the child-process worker. It runs only when GTMS_BUG268_HELPER
// names a shape, inspects it via BOTH the execute judge and the reader, and prints the
// outcome. A crash here (stack overflow / panic) dies in the CHILD, so the parent survives.
func TestBUG268HelperInspect(t *testing.T) {
	name := os.Getenv("GTMS_BUG268_HELPER")
	if name == "" {
		t.Skip("not a helper invocation")
	}
	frag, ok := bug268CrashShapes()[name]
	if !ok {
		t.Fatalf("unknown shape %q", name)
	}
	data := []byte(shapeHeader + frag)
	f, _ := InspectResultShape(data)
	if f != nil {
		fmt.Println("RESULT: REFUSED")
	} else {
		fmt.Println("RESULT: ACCEPTED")
	}
	abs, rel := writeCopy(t, shapeHeader+frag)
	ev := ReadEvidence(abs, rel, wantPass())
	if ev != nil && ev.Broken() {
		fmt.Println("READ: BROKEN")
	} else {
		fmt.Printf("READ: %+v\n", ev)
	}
}
