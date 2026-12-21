package reader

import (
	"testing"
)

// BUG-270 AC9: an execution record with a second document -- even a well-formed one -- is
// still refused by the by-run views, with the message it gives today. Routing the two-
// document decode through internal/yamldecode (which returns io.EOF unchanged) must not
// change this.
func TestBUG270_AC9_SecondDocumentInExecutionRecordStillRefused(t *testing.T) {
	// A valid single-document record would pass; appending a second, well-formed document
	// must be refused as "it holds more than one YAML document".
	const first = "schema_version: \"1\"\n" +
		"task_id: task-1\n" +
		"framework: bats\n" +
		"adapter: bats-runner\n" +
		"completed_at: 2026-01-01T00:00:00Z\n" +
		"results:\n  - tc_id: tc-1\n    outcome: pass\n"
	data := []byte(first + "---\nsecond: document\n")
	_, err := validateExecutionRecordBytes(data, "task-1--tc-1.results.yaml")
	if err == nil {
		t.Fatal("a second document must be refused by the by-run check")
	}
	if got := err.Error(); got != "it holds more than one YAML document" {
		t.Fatalf("message changed from today's: got %q", got)
	}
}
