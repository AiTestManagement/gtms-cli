package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadGuidanceFromFile(t *testing.T) {
	// Create a temp project root with .gtms/guidance.yaml
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0755))

	content := "create: |\n  custom guidance for create\n"
	require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte(content), 0644))

	cfg := LoadGuidance(dir)
	assert.Contains(t, cfg["create"], "custom guidance for create")
}

func TestLoadGuidanceFallbackWhenMissing(t *testing.T) {
	dir := t.TempDir()
	cfg := LoadGuidance(dir)

	// Should return defaults
	assert.Contains(t, cfg["create"], "gtms status")
	assert.Contains(t, cfg["automate"], "gtms execute")
	assert.Contains(t, cfg["execute"], "gtms gaps")
	assert.Contains(t, cfg["init"], "gtms create")
}

func TestLoadGuidanceFallbackWhenMalformed(t *testing.T) {
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0755))

	// Write invalid YAML
	require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte("{{invalid yaml"), 0644))

	cfg := LoadGuidance(dir)
	// Should fall back to defaults
	assert.Contains(t, cfg["create"], "gtms status")
}

func TestDefaultGuidanceHasAllKeys(t *testing.T) {
	cfg := DefaultGuidance()
	for _, key := range []string{"init", "create", "prime", "automate", "execute"} {
		assert.NotEmpty(t, cfg[key], "default guidance should have key %q", key)
	}
}

// --- BUG-080: prime guidance key and per-key fallback ---

func TestDefaultGuidanceHasPrimeKey(t *testing.T) {
	cfg := DefaultGuidance()
	assert.Contains(t, cfg, "prime", "DefaultGuidance must contain a 'prime' key")
	assert.Contains(t, cfg["prime"], "manual-execute",
		"prime guidance should reference manual-execute adapter")
}

func TestLoadGuidanceFallsBackPerKeyForMissingPrime(t *testing.T) {
	// A user-customised guidance.yaml with only "automate:" should still
	// return a "prime" key sourced from DefaultGuidance().
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0755))

	content := "automate: |\n  custom automate guidance\n"
	require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte(content), 0644))

	cfg := LoadGuidance(dir)
	// User value preserved
	assert.Contains(t, cfg["automate"], "custom automate guidance",
		"user's automate guidance must be preserved")
	// Default prime key filled in
	assert.Contains(t, cfg, "prime",
		"missing prime key must be filled from DefaultGuidance()")
	assert.Contains(t, cfg["prime"], "manual-execute",
		"fallback prime guidance should reference manual-execute")
}

func TestLoadGuidancePreservesUserKeysOverDefaults(t *testing.T) {
	// When a user file has a "prime:" key, it should NOT be overwritten.
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0755))

	content := "prime: |\n  my custom prime guidance\n"
	require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte(content), 0644))

	cfg := LoadGuidance(dir)
	assert.Contains(t, cfg["prime"], "my custom prime guidance",
		"user's prime guidance must win over defaults")
}

// --- BUG-252: built-in text is ASCII; shipped-text recognition; RawGuidanceBlock ---

// TestDefaultGuidanceASCII_BUG252 pins Decision 7/AC14: the built-in text of all five
// blocks (init, create, prime, automate, execute) is plain ASCII.
func TestDefaultGuidanceASCII_BUG252(t *testing.T) {
	cfg := DefaultGuidance()
	for _, key := range []string{"init", "create", "prime", "automate", "execute"} {
		for i, b := range []byte(cfg[key]) {
			require.Less(t, b, byte(128),
				"block %q byte %d is non-ASCII (%d)", key, i, b)
		}
	}
	// Decision 6: the built-in create block says "stamp", not "record".
	assert.Contains(t, cfg["create"], "stamp a manual result template")
	assert.NotContains(t, cfg["create"], "record a manual test result")
}

// The recognition fixtures are derived from DefaultGuidance so their internal spacing is
// always the shipped spacing (CODEX-002 forbids collapsing it, so a hand-typed fixture with
// the wrong space count would wrongly read as edited). Only Decision 6's four differences are
// then applied via the transform helpers.

// emdash writes the historical long dash (U+2014) without putting it in the source.
func emdash(s string) string { return strings.ReplaceAll(s, "--", "\u2014") }

func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

func padded(s string) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if ln != "" {
			lines[i] = ln + "  "
		}
	}
	return strings.Join(lines, "\n")
}

// builtinCreateRecord is the built-in create block with the older "record" wording.
func builtinCreateRecord() string {
	return strings.Replace(DefaultGuidance()["create"],
		"-- stamp a manual result template", "-- record a manual test result", 1)
}

// withTip appends a Tip line to a (no-tip) create block.
func withTip(block, tip string) string {
	return strings.TrimRight(block, "\n") + "\n" + tip + "\n"
}

const (
	tipGtmsManual    = "Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template"
	tipGtmsSkeleton  = "Tip: edit gtms/adapters/create-skeleton.sh to customise the test case template"
	tipTestingManual = "Tip: edit testing/adapters/manual-create-script.sh to customise the test case template"
)

func TestIsShippedPrimeText_BUG252(t *testing.T) {
	base := DefaultGuidance()["prime"]
	shipped := []string{
		base,
		emdash(base), // v0.2.0 long-dash form, and the form init --demo wrote then
		crlf(base),
		padded(base),
		crlf(emdash(base)),
	}
	for i, s := range shipped {
		assert.True(t, IsShippedPrimeText(s), "shipped prime form %d should be recognised", i)
	}
	edited := []string{
		// tc-3dc0b1f6: shipped text with a real id and an added sentinel word -> edited.
		"gtms execute tc-11111111 --adapter manual-execute  -- PRIME_SENTINEL_BUG080\n" +
			"gtms status tc-11111111                            -- see detail for this test case\n",
		"OUR TEAM: tell Sam when you have primed\n",
		base + "extra line\n",
		"gtms execute <tc-id> --adapter agent-execute  -- record the agent's result\n",
		// CODEX-002: internal spacing is an edit (one space before -- instead of two).
		strings.Replace(base, "manual-execute  --", "manual-execute --", 1),
		// CODEX-002: a leading space is an edit.
		" " + base,
		// CODEX-002: a leading blank line is an edit.
		"\n" + base,
	}
	for i, s := range edited {
		assert.False(t, IsShippedPrimeText(s), "edited prime form %d must NOT be recognised", i)
	}
}

func TestIsShippedCreateText_BUG252(t *testing.T) {
	stamp := DefaultGuidance()["create"] // three lines, "stamp", no Tip
	record := builtinCreateRecord()
	// Each entry pairs a shipped create block with the project GTMS folder it names.
	shipped := []struct {
		block  string
		parent string
	}{
		{stamp, "gtms"},                        // this fix, built-in (no Tip)
		{record, "gtms"},                       // older built-in wording (no Tip)
		{withTip(record, tipGtmsManual), "gtms"},    // v0.4.1 scaffolded file
		{withTip(record, tipGtmsSkeleton), "gtms"},  // v0.2.0 scaffolded file
		{withTip(stamp, tipGtmsManual), "gtms"},     // this fix scaffolded file
		{withTip(stamp, tipTestingManual), "testing"}, // renamed GTMS folder
	}
	for i, sc := range shipped {
		for _, s := range []string{sc.block, emdash(sc.block), crlf(sc.block), padded(sc.block), crlf(emdash(sc.block))} {
			assert.True(t, IsShippedCreateText(s, sc.parent), "shipped create form %d should be recognised", i)
		}
	}

	edited := []string{
		"OUR TEAM: add the case to the board\nTip: ours, keep it\n",
		withTip(record, tipGtmsManual) + "extra\n",
		"gtms status _demo                -- see the pipeline dashboard\nor\ngtms create smoke\n",
		// CODEX-002: internal spacing is an edit.
		strings.Replace(stamp, "--framework manual   --", "--framework manual --", 1),
		// CODEX-002: a leading blank line is an edit.
		"\n" + stamp,
		// CODEX-001: Tip paths outside gtms/ or the project folder are the user's edit.
		withTip(stamp, "Tip: read the handbook"),
		withTip(stamp, "Tip: edit docs/adapters/manual-create-script.sh to customise the test case template"),
		withTip(stamp, "Tip: edit a/b/adapters/manual-create-script.sh to customise the test case template"),
		withTip(stamp, "Tip: edit /x/adapters/manual-create-script.sh to customise the test case template"),
		withTip(stamp, "Tip: edit ../x/adapters/manual-create-script.sh to customise the test case template"),
	}
	for i, s := range edited {
		// "gtms" project: none of these is shipped text.
		assert.False(t, IsShippedCreateText(s, "gtms"), "edited create form %d must NOT be recognised", i)
	}

	// CODEX-001: the renamed-folder Tip is only shipped for THAT project's folder. In a
	// "gtms" project a `testing/adapters/...` Tip is the user's edit; and `docs/...` is an
	// edit even in a "testing" project.
	assert.False(t, IsShippedCreateText(withTip(stamp, tipTestingManual), "gtms"),
		"a testing/ Tip in a gtms project is an edit")
	assert.False(t, IsShippedCreateText(withTip(stamp, "Tip: edit docs/adapters/manual-create-script.sh to customise the test case template"), "testing"),
		"an unrelated Tip folder is an edit even in a renamed project")
}

func TestRawGuidanceBlock_BUG252(t *testing.T) {
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0o755))

	// Missing file.
	_, ok := RawGuidanceBlock(dir, "prime")
	assert.False(t, ok, "missing file -> not present")

	// Present key returns its raw value; absent key -> not present.
	content := "prime: |\n  custom prime\n"
	require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte(content), 0o644))
	v, ok := RawGuidanceBlock(dir, "prime")
	assert.True(t, ok)
	assert.Contains(t, v, "custom prime")
	_, ok = RawGuidanceBlock(dir, "create")
	assert.False(t, ok, "absent key -> not present (no default merge)")

	// Empty-document and unparseable forms behave as no file (AC12).
	for _, c := range []string{"", "  \n\n", "# only a comment\n", "null\n", "~\n", "---\n", "{not yaml\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(gtmsDir, "guidance.yaml"), []byte(c), 0o644))
		_, ok := RawGuidanceBlock(dir, "prime")
		assert.False(t, ok, "empty-document/unparseable form %q -> not present", c)
	}
}

// TestRawGuidanceBlock_Unreadable covers AC12's "a file that cannot be read" on platforms
// where chmod can make a file unreadable (not Windows).
func TestRawGuidanceBlock_Unreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 000 does not deny read on Windows")
	}
	// CLAUDE-001: root bypasses the 0o000 permission, so the read succeeds and the
	// assertion would fail (as in internal/cli/bug167_duplicate_scope_test.go).
	if os.Geteuid() == 0 {
		t.Skip("running as root: chmod 000 does not deny read")
	}
	dir := t.TempDir()
	gtmsDir := filepath.Join(dir, ".gtms")
	require.NoError(t, os.MkdirAll(gtmsDir, 0o755))
	path := filepath.Join(gtmsDir, "guidance.yaml")
	require.NoError(t, os.WriteFile(path, []byte("prime: |\n  x\n"), 0o644))
	require.NoError(t, os.Chmod(path, 0o000))
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	_, ok := RawGuidanceBlock(dir, "prime")
	assert.False(t, ok, "unreadable file -> not present")
}

// --- BUG-216 (AC5): empty-document and control guidance files ---

// TestLoadGuidanceEmptyDocumentFormsFallBackToDefaults loads each of the six
// empty-document forms that previously left the parsed map nil and panicked the
// per-key fallback, plus the two control forms that already worked, and asserts
// the result is non-nil and holds every default key with its default value.
func TestLoadGuidanceEmptyDocumentFormsFallBackToDefaults(t *testing.T) {
	defaults := DefaultGuidance()

	cases := []struct {
		name    string
		content string
	}{
		// Empty-document forms: yaml.Unmarshal returns no error and a nil map.
		{"comment", "# only a comment\n"},
		{"empty", ""},
		{"null", "null\n"},
		{"tilde", "~\n"},
		{"whitespace", "  \n\n"},
		{"docstart", "---\n"},
		// Control forms that already fell back before the fix:
		// "{}" is a non-nil empty mapping; "- a" is an unmarshal error that
		// returns DefaultGuidance() early.
		{"emptymap", "{}\n"},
		{"toplevellist", "- a\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			gtmsDir := filepath.Join(dir, ".gtms")
			require.NoError(t, os.MkdirAll(gtmsDir, 0755))
			require.NoError(t, os.WriteFile(
				filepath.Join(gtmsDir, "guidance.yaml"), []byte(tc.content), 0644))

			cfg := LoadGuidance(dir)

			require.NotNil(t, cfg, "LoadGuidance must never return a nil map")
			for key, want := range defaults {
				assert.Equal(t, want, cfg[key],
					"key %q must hold its default value", key)
			}
		})
	}
}
