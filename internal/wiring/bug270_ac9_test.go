package wiring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BUG-270 AC9: a link record with a field GTMS does not know is still refused, with the
// message it gives today (the strict-decode "field ... not found" surfaced under the
// "parsing wiring record" prefix). Routing the decode through internal/yamldecode must not
// change this.
func TestBUG270_AC9_UnknownFieldInLinkRecordStillRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tc-1--bats.wiring.yaml")
	body := "testcase: tc-1\n" +
		"testcase-hash: 0123456789abcdef\n" +
		"framework: bats\n" +
		"adapter: bats-runner\n" +
		"artefact: test/x.bats\n" +
		"artefact-hash: fedcba9876543210\n" +
		"bogus: 1\n" // the field GTMS does not know
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Read(path)
	if err == nil {
		t.Fatal("an unknown field must be refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "parsing wiring record") {
		t.Fatalf("message lost its today's prefix: %q", msg)
	}
	if !strings.Contains(msg, "field bogus not found") {
		t.Fatalf("message no longer names the unknown field as today: %q", msg)
	}
}
