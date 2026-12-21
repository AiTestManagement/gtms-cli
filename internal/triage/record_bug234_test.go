package triage

import (
	"os"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// BUG-234 AC5: GTMS never writes a triage record its own reader refuses. Write
// validates with the same rules as Read, so every shape Read rejects is
// rejected by Write (writing nothing), and every shape Write accepts reads
// back. A name/body identity mismatch stays a Read-only concern: Write derives
// the file name from the record's own identity, so it cannot produce one.

// validBUG234Record returns a well-formed active version-1 record for mutation.
func validBUG234Record() *Record {
	return &Record{
		Version:      SchemaVersion,
		TestCaseID:   "tc-11111111",
		Framework:    "bats",
		Status:       StatusActive,
		Value:        "environment",
		ClassifiedAt: "2026-08-27T09:00:00Z",
		Snapshot:     Snapshot{Task: "task-11111111", Result: "fail"},
	}
}

func triageDirFileCount(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(layout.TriageDir(root))
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("read triage dir: %v", err)
	}
	return len(entries)
}

func TestBUG234_WriteRejectsRecordReadWouldReject(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *Record)
	}{
		{"empty test_case_id", func(r *Record) { r.TestCaseID = "" }}, // refused by Path (not a filename component)
		{"framework not a filename component", func(r *Record) { r.Framework = "a/b" }},
		{"empty status", func(r *Record) { r.Status = "" }},
		{"bad status", func(r *Record) { r.Status = "banana" }},
		{"empty value", func(r *Record) { r.Value = "" }},
		{"empty classified_at", func(r *Record) { r.ClassifiedAt = "" }},
		{"empty snapshot.task", func(r *Record) { r.Snapshot.Task = "" }},
		{"empty snapshot.result", func(r *Record) { r.Snapshot.Result = "" }},
		{"bad snapshot.result", func(r *Record) { r.Snapshot.Result = "exploded" }},
		{"active with resolved_at", func(r *Record) { r.ResolvedAt = "2026-08-27T10:00:00Z" }},
		{"resolved without resolved_at", func(r *Record) { r.Status = StatusResolved }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			rec := validBUG234Record()
			c.mutate(rec)

			path, err := Write(root, rec)
			if err == nil {
				t.Fatalf("Write accepted a record Read would refuse (%s); wrote %s", c.name, path)
			}
			if path != "" {
				t.Fatalf("Write returned a path on failure (%s): %s", c.name, path)
			}
			if n := triageDirFileCount(t, root); n != 0 {
				t.Fatalf("a refused write must leave no file; found %d (%s)", n, c.name)
			}
		})
	}
}

func TestBUG234_WriteAcceptedRecordsRoundTrip(t *testing.T) {
	build := []struct {
		name   string
		mutate func(r *Record)
	}{
		{"pass", func(r *Record) { r.Snapshot.Result = "pass" }},
		{"fail", func(r *Record) { r.Snapshot.Result = "fail" }},
		{"skip", func(r *Record) { r.Snapshot.Result = "skip" }},
		{"error", func(r *Record) { r.Snapshot.Result = "error" }},
		{"resolved", func(r *Record) {
			r.Status = StatusResolved
			r.ResolvedAt = "2026-08-27T10:00:00Z"
		}},
	}
	for _, c := range build {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			rec := validBUG234Record()
			c.mutate(rec)

			path, err := Write(root, rec)
			if err != nil {
				t.Fatalf("Write refused a valid record (%s): %v", c.name, err)
			}
			got, err := Read(root, path)
			if err != nil {
				t.Fatalf("Read refused a record Write accepted (%s): %v", c.name, err)
			}
			if got.Snapshot.Result != rec.Snapshot.Result || got.Status != rec.Status {
				t.Fatalf("round-trip mismatch (%s): got %+v", c.name, got)
			}
		})
	}
}

// TestBUG234_LegacyEmptyResultMessageDeletable pins the Owner Decision 2
// diagnostic: an otherwise-valid record with an empty snapshot.result is
// refused on read with advice to delete the named file, distinct from every
// other malformed-record message.
func TestBUG234_LegacyEmptyResultMessageDeletable(t *testing.T) {
	root := t.TempDir()
	body := validRecordBody("tc-11111111", "bats")
	body = strings.Replace(body, "  result: fail\n", "  result: \"\"\n", 1)
	p := writeTriageFile(t, root, "tc-11111111--bats.triage.yaml", body)

	_, err := Read(root, p)
	if err == nil {
		t.Fatalf("expected a refusal for an empty snapshot.result")
	}
	msg := err.Error()
	for _, want := range []string{p, "snapshot.result", "no result", "delete"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("legacy message %q must contain %q", msg, want)
		}
	}
}
