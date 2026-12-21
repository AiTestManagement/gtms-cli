package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const validHash = "0123456789abcdef"

func writeCopy(t *testing.T, body string) (abs, rel string) {
	t.Helper()
	dir := t.TempDir()
	abs = filepath.Join(dir, "task-11111111--tc-aaaaaaaa.manual-result.yaml")
	if err := os.WriteFile(abs, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return abs, "gtms/execution/task-11111111--tc-aaaaaaaa.manual-result.yaml"
}

func wantPass() Want { return Want{TestCaseID: "tc-aaaaaaaa", RawResult: "pass", Run: "a"} }

// A full, valid copy reads back as an object with the fixed fields (Decision 6).
func TestReadEvidence_Valid(t *testing.T) {
	body := `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
executed_by: "alice"
defect: ["DEF-100"]
steps:
  - step: "1"
    name: "Open the basket"
    status: pass
    notes: "RUN-A-NOTE"
    defect: ["DEF-200"]
`
	abs, rel := writeCopy(t, body)
	ev := ReadEvidence(abs, rel, wantPass())
	if ev == nil || ev.Broken() || ev.IsNull() {
		t.Fatalf("want a valid evidence, got %+v", ev)
	}
	if ev.Path != rel || ev.ExecutedBy != "alice" || len(ev.Defect) != 1 || len(ev.Steps) != 1 {
		t.Fatalf("unexpected evidence: %+v", ev)
	}
	s := ev.Steps[0]
	if s.Step != "1" || s.Name != "Open the basket" || s.Status != "pass" || s.Notes != "RUN-A-NOTE" || len(s.Defect) != 1 {
		t.Fatalf("unexpected step: %+v", s)
	}
	// MarshalJSON: steps present, optionals present, no unknown keys.
	b, _ := json.Marshal(ev)
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["steps"]; !ok {
		t.Fatal("steps key must be present")
	}
	if _, ok := m["error"]; ok {
		t.Fatal("a valid evidence must not carry error")
	}
}

// AC18d: the five "no run" forms of a copy all agree with a record that has no run.
func TestReadEvidence_NoRunFormsAgree(t *testing.T) {
	forms := map[string]string{
		"absent":       "",
		"empty":        "run:\n",
		"null":         "run: null\n",
		"tilde":        "run: ~\n",
		"empty-quoted": `run: ""` + "\n",
	}
	for name, runLine := range forms {
		t.Run(name, func(t *testing.T) {
			body := `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
` + runLine
			abs, rel := writeCopy(t, body)
			ev := ReadEvidence(abs, rel, Want{TestCaseID: "tc-aaaaaaaa", RawResult: "pass", Run: ""})
			if ev == nil || ev.Broken() {
				t.Fatalf("no-run form %q should agree with a no-run record, got %+v", name, ev)
			}
		})
	}
}

// CLAUDE-001 (owner, 2026-12-03 "Accept unnamed copy"): an unnamed copy agrees
// with a record of ANY run; a named copy must match the record's run.
func TestReadEvidence_UnnamedCopyAgreesWithAnyRun(t *testing.T) {
	unnamed := `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
`
	// Unnamed copy against a named record (the ENH-240 R4 path): valid.
	abs, rel := writeCopy(t, unnamed)
	if ev := ReadEvidence(abs, rel, Want{TestCaseID: "tc-aaaaaaaa", RawResult: "pass", Run: "a"}); ev == nil || ev.Broken() {
		t.Fatalf("an unnamed copy should agree with a named record, got %+v", ev)
	}
	// Named copy against the same named record: valid.
	named := `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
`
	abs, rel = writeCopy(t, named)
	if ev := ReadEvidence(abs, rel, Want{TestCaseID: "tc-aaaaaaaa", RawResult: "pass", Run: "a"}); ev == nil || ev.Broken() {
		t.Fatalf("a named copy matching the record should be valid, got %+v", ev)
	}
	// Named copy against a DIFFERENT named record: broken.
	if ev := ReadEvidence(abs, rel, Want{TestCaseID: "tc-aaaaaaaa", RawResult: "pass", Run: "b"}); ev == nil || !ev.Broken() {
		t.Fatalf("a named copy that disagrees on run must be broken, got %+v", ev)
	}
}

// AC18a lenient: steps with no value, missing optionals, and unknown extras are
// accepted; the extras are not surfaced.
func TestReadEvidence_Lenient(t *testing.T) {
	body := `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
team_field: "EXTRA-VALUE"
reviewed: true
`
	abs, rel := writeCopy(t, body)
	ev := ReadEvidence(abs, rel, wantPass())
	if ev == nil || ev.Broken() {
		t.Fatalf("lenient copy should be valid, got %+v", ev)
	}
	if len(ev.Steps) != 0 {
		t.Fatalf("steps should be empty, got %d", len(ev.Steps))
	}
	b, _ := json.Marshal(ev)
	js := string(b)
	for _, bad := range []string{"team_field", "EXTRA-VALUE", "reviewed"} {
		if contains(js, bad) {
			t.Fatalf("extra field %q leaked into JSON: %s", bad, js)
		}
	}
	// steps still present as [].
	if !contains(js, `"steps":[]`) && !contains(js, `"steps": []`) {
		t.Fatalf("steps must serialise as an empty list: %s", js)
	}
}

// AC18 strict cases (mirror tc-c3098adb): each is a broken copy.
func TestReadEvidence_StrictRejections(t *testing.T) {
	cases := map[string]string{
		"not-yaml": `: not yaml: [`,
		"missing-hash": `test_case_id: tc-aaaaaaaa
framework: manual
result: pass
run: "a"
`,
		"framework-not-manual": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: bats
result: pass
run: "a"
`,
		"wrong-tc": `test_case_id: tc-00000000
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
`,
		"wrong-result": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: fail
run: "a"
`,
		"wrong-run": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "zz"
`,
		"executed_by-wrong-kind": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
executed_by: [alice]
`,
		"step-missing-name": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    status: pass
`,
		"step-bad-status": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    name: "Open the basket"
    status: maybe
`,
		"defect-nested-list": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
defect: ["DEF-1", [nested]]
`,
		"step-missing-step": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - name: "Open the basket"
    status: pass
`,
		"step-missing-status": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    name: "Open the basket"
`,
		"step-name-wrong-kind": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    name: [a, b]
    status: pass
`,
		"step-status-wrong-kind": `test_case_id: tc-aaaaaaaa
test_case_hash: ` + validHash + `
framework: manual
result: pass
run: "a"
steps:
  - step: "1"
    name: "Open the basket"
    status: [pass]
`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			abs, rel := writeCopy(t, body)
			ev := ReadEvidence(abs, rel, wantPass())
			if ev == nil || !ev.Broken() {
				t.Fatalf("case %q should be broken evidence, got %+v", name, ev)
			}
			if ev.Path != rel || ev.Error == "" {
				t.Fatalf("broken evidence must name the path and carry an error: %+v", ev)
			}
			// JSON of a broken copy carries path + error and no steps key.
			b, _ := json.Marshal(ev)
			var m map[string]interface{}
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			if _, ok := m["steps"]; ok {
				t.Fatalf("broken evidence must have no steps key: %s", string(b))
			}
			if m["error"] == nil || m["path"] == nil {
				t.Fatalf("broken evidence JSON must have path and error: %s", string(b))
			}
		})
	}
}

// A missing copy is "no evidence" (nil), not a broken copy.
func TestReadEvidence_Missing(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "task-11111111--tc-aaaaaaaa.manual-result.yaml")
	ev := ReadEvidence(abs, "gtms/execution/task-11111111--tc-aaaaaaaa.manual-result.yaml", wantPass())
	if ev != nil {
		t.Fatalf("a missing copy must be nil (no evidence), got %+v", ev)
	}
}

// A directory at the copy path is a broken copy (not a regular file).
func TestReadEvidence_NotRegular(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "task-11111111--tc-aaaaaaaa.manual-result.yaml")
	if err := os.Mkdir(abs, 0755); err != nil {
		t.Fatal(err)
	}
	ev := ReadEvidence(abs, "gtms/execution/task-11111111--tc-aaaaaaaa.manual-result.yaml", wantPass())
	if ev == nil || !ev.Broken() {
		t.Fatalf("a directory at the copy path must be broken, got %+v", ev)
	}
}

// A symlink at the copy path is a broken copy (Decision 9, read side).
func TestReadEvidence_Symlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.yaml")
	if err := os.WriteFile(target, []byte("x: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(dir, "task-11111111--tc-aaaaaaaa.manual-result.yaml")
	if err := os.Symlink(target, abs); err != nil {
		t.Skipf("cannot create a symlink on this platform/privilege: %v", err)
	}
	ev := ReadEvidence(abs, "gtms/execution/task-11111111--tc-aaaaaaaa.manual-result.yaml", wantPass())
	if ev == nil || !ev.Broken() {
		t.Fatalf("a symlink at the copy path must be broken, got %+v", ev)
	}
}

func TestEvidence_NullMarshalsNull(t *testing.T) {
	b, err := json.Marshal(Null())
	if err != nil || string(b) != "null" {
		t.Fatalf("Null() must marshal as null, got %q (%v)", string(b), err)
	}
	var nilEv *Evidence
	b, _ = json.Marshal(nilEv)
	if string(b) != "null" {
		t.Fatalf("a nil *Evidence must marshal as null, got %q", string(b))
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
