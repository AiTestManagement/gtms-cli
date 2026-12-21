package config

import (
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// BUG-270 AC9: library errors for hostile-but-not-crashing YAML still surface with the
// message they give today, through the guarded decode (not swallowed, not turned into a
// panic). gtms.config is a representative read path.

func TestBUG270_AC9_DuplicateKey(t *testing.T) {
	data := []byte("project:\n  name: p\n  repo: r\nguidance: true\nguidance: false\n")
	_, err := LoadFromBytes(data)
	if err == nil {
		t.Fatal("a key written twice must still be an error")
	}
	if yamldecode.IsPanic(err) {
		t.Fatalf("a duplicate key is a library error, not a caught panic: %q", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "Failed to parse gtms.config") {
		t.Fatalf("lost today's gtms.config prefix: %q", msg)
	}
	if !strings.Contains(msg, "already defined") {
		t.Fatalf("message changed from today's library wording: %q", msg)
	}
}
