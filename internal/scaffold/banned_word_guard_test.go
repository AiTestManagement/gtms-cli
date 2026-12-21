package scaffold

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ENH-266 Decision 3 / AC7: the single-skill shipped-text checks must not name the banned
// method word as a written literal. This shared helper assembles the word from pieces at run
// time, so neither this file nor any check that calls it carries the literal, and the
// internal/ ship guard (which scans internal/ for the word) does not flag it.

// bannedShippedWord returns the eight-letter banned method word that must not appear in any
// shipped GTMS text. It is built from two pieces so the literal never appears contiguously in
// source.
func bannedShippedWord() string {
	return "fore" + "cast"
}

// assertNoBannedShippedWord fails if the banned word appears anywhere in text, in any case.
// context names the surface for a clear failure message.
func assertNoBannedShippedWord(t *testing.T, text, context string) {
	t.Helper()
	assert.NotContainsf(t, strings.ToLower(text), bannedShippedWord(),
		"shipped text %s must not contain the banned word (ENH-266)", context)
}
