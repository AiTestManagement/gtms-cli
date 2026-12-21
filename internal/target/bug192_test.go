package target

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BUG-192: trailing Unicode space separators (Zs) after a test-case ID.

func TestBUG192_TrimTrailingSpaceSeparators(t *testing.T) {
	zs := []rune{0x0020, 0x00A0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004,
		0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200A, 0x202F, 0x205F, 0x3000}
	for _, r := range zs {
		assert.Equal(t, "tc-1", TrimTrailingSpaceSeparators("tc-1"+string(r)), "U+%04X", r)
	}
	assert.Equal(t, "tc-1", TrimTrailingSpaceSeparators("tc-1  "), "several in a row")
	// Not in Zs: never trimmed.
	for _, r := range []rune{'\t', '\r', '\n', 0x2028, 0x2029, 0x200B, 0xFEFF} {
		in := "tc-1" + string(r)
		assert.Equal(t, in, TrimTrailingSpaceSeparators(in), "U+%04X", r)
	}
	assert.Equal(t, " tc-1", TrimTrailingSpaceSeparators(" tc-1"), "leading never trimmed")
}

func TestBUG192_Classify_PaddedTestCaseID(t *testing.T) {
	root := seedCases(t, []string{"feature/nested"}, nil)
	for _, pad := range []string{" ", " ", " ", " ", "  "} {
		res, err := Classify(root, "tc-11111111"+pad)
		require.NoError(t, err, "pad %q", pad)
		assert.Equal(t, KindTCID, res.Kind)
		assert.Equal(t, "tc-11111111", res.Target)
		assert.Equal(t, "tc-11111111", res.TCID)
	}
	// uppercase and .md compose with the padding
	res, err := Classify(root, "TC-11111111.md ")
	require.NoError(t, err)
	assert.Equal(t, "tc-11111111", res.TCID)
	// folder-qualified keeps its qualifier
	res, err = Classify(root, "feature/nested/tc-11111111 ")
	require.NoError(t, err)
	assert.Equal(t, KindTCID, res.Kind)
	assert.Equal(t, "feature/nested/tc-11111111", res.Target)
	assert.Equal(t, "tc-11111111", res.TCID)
}

func TestBUG192_Classify_PaddedRejections(t *testing.T) {
	root := seedCases(t, []string{"feature", "other", "tc-33333333"}, nil)
	cases := map[string]string{
		"tc-11111111\t":               "<U+0009>",
		"tc-11111111\r":               "<U+000D>",
		"tc-11111111\n":               "<U+000A>",
		"tc-11111111 ":                "<U+2028>",
		"tc-11111111​":                "<U+200B>",
		" tc-11111111":                "<U+00A0>tc-11111111",
		"other ":                      "other<U+00A0>",
		"feature ":                    "feature<U+0020>",
		"tc-1111 1111":                "tc-1111<U+0020>1111",
		"tc-33333333 ":                "tc-33333333<U+00A0>",
		"tc-11111111/ ":               "tc-11111111/<U+00A0>",
		"tc-11111111\\ ":              "tc-11111111/<U+00A0>", // backslash is normalised to a slash in the echo
		"/ ":                          "<U+00A0>",
		strings.Repeat("a", 56) + " ": "<U+00A0>",
	}
	for in, want := range cases {
		_, err := Classify(root, in)
		require.Error(t, err, "%q", in)
		assert.Contains(t, err.Error(), want, "%q", in)
		assert.NotContains(t, err.Error(), " ", "%q: raw NBSP leaked", in)
	}
	// The unpadded folder name keeps existence-first.
	res, err := Classify(root, "tc-33333333")
	require.NoError(t, err)
	assert.Equal(t, KindFolder, res.Kind)
}

func TestBUG192_Classify_UnsafePaddedStillRejectedBeforeTC(t *testing.T) {
	root := seedCases(t, []string{"feature"}, nil)
	_, err := Classify(root, "../tc-11111111 ")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "path traversal")
	assert.NotContains(t, err.Error(), " ")
	for _, in := range []string{"gtms/test/cases/tc-11111111 ", "cases/tc-11111111 "} {
		_, err = Classify(root, in)
		require.Error(t, err, in)
		assert.Contains(t, err.Error(), "don't include")
		assert.NotContains(t, err.Error(), " ")
	}
}

// A padded argument refused by the folder-safety checks keeps its trailing
// padding visible in the echo (Owner Decision 4): the refusal is built from the
// raw argument, not from the trimmed value.
func TestBUG192_Classify_UnsafePaddedEchoKeepsPadding(t *testing.T) {
	root := seedCases(t, []string{"feature"}, nil)
	cases := map[string][]string{
		"tc-a8 72e651 ":            {"tc-a8<U+0020>72e651<U+00A0>"},
		"tc-a872e651\t ":           {"<U+0009>", "<U+00A0>"},
		"../tc-11111111 ":          {"path traversal", "<U+00A0>"},
		"cases/tc-11111111 ":       {"don't include", "tc-11111111<U+00A0>"},
		"gtms/test/cases/tc-1111 ": {"don't include", "tc-1111<U+00A0>"},
	}
	for in, wants := range cases {
		_, err := Classify(root, in)
		require.Error(t, err, in)
		for _, want := range wants {
			assert.Contains(t, err.Error(), want, in)
		}
	}
}

func TestBUG192_TrimPaddedTestCaseID(t *testing.T) {
	assert.Equal(t, "tc-1", TrimPaddedTestCaseID("tc-1 "))
	assert.Equal(t, "TC-1.md", TrimPaddedTestCaseID("TC-1.md "))
	assert.Equal(t, "f/tc-1", TrimPaddedTestCaseID("f/tc-1 "))
	assert.Equal(t, "foo ", TrimPaddedTestCaseID("foo "), "non-TC unchanged")
	assert.Equal(t, "tc-1/ ", TrimPaddedTestCaseID("tc-1/ "), "separator unchanged")
	assert.Equal(t, "tc-1\t", TrimPaddedTestCaseID("tc-1\t"))
}

func TestBUG192_RenderInvisible(t *testing.T) {
	assert.Equal(t, "my<U+0020>folder", RenderInvisible("my folder"))
	assert.Equal(t, "tc-1<U+00A0>", RenderInvisible("tc-1 "))
	assert.Equal(t, "a<U+0009>b<U+200B>", RenderInvisible("a\tb​"))
	assert.Equal(t, "<U+007F>", RenderInvisible("\x7f"))
	long := RenderInvisible(strings.Repeat("x", 100))
	assert.Equal(t, strings.Repeat("x", 40)+"...", long)
	longPad := RenderInvisible(strings.Repeat("x", 56) + " ")
	assert.True(t, strings.HasSuffix(longPad, "<U+00A0>"), longPad)
	assert.Contains(t, longPad, "...")
}

// U+2800 BRAILLE PATTERN BLANK renders as an empty cell, so it is shown as a
// code point, before and beyond the truncation boundary (REV-296 CODEX-002).
func TestBUG192_RenderInvisible_BrailleBlank(t *testing.T) {
	assert.Equal(t, "tc-a872e651<U+2800>", RenderInvisible("tc-a872e651⠀"))
	long := RenderInvisible(strings.Repeat("x", 56) + "⠀")
	assert.True(t, strings.HasSuffix(long, "<U+2800>"), long)
	assert.Contains(t, long, "...")
}

func TestBUG192_ReservedPrefixExampleRendersRune(t *testing.T) {
	_, err := ValidateFolderArg("gtms/test/cases/a b")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a<U+00A0>b")
}

// REV-293 CODEX-001: default-ignorable runes that unicode.IsPrint accepts must
// still render as code points, before and after the truncation cut.
func TestBUG192_RenderInvisible_DefaultIgnorable(t *testing.T) {
	for _, r := range []rune{0x034F, 0xFE0F, 0x115F, 0x3164, 0x180B} {
		assert.Equal(t, "tc-1"+fmt.Sprintf("<U+%04X>", r), RenderInvisible("tc-1"+string(r)), "U+%04X", r)
	}
	long := strings.Repeat("x", 60) + string(rune(0x034F))
	out := RenderInvisible(long)
	assert.Contains(t, out, "...")
	assert.True(t, strings.HasSuffix(out, "<U+034F>"), out)
	// Ordinary visible text is untouched.
	assert.Equal(t, "tc-abc123", RenderInvisible("tc-abc123"))
}

// REV-293 CLAUDE-001: the Classify-less callers (gaps, prime, triage) share the
// existence-first refusal.
func TestBUG192_TrimPaddedTestCaseIDChecked(t *testing.T) {
	root := seedCases(t, []string{"tc-33333333"}, nil)
	_, err := TrimPaddedTestCaseIDChecked(root, "tc-33333333\u00a0")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "<U+00A0>")

	got, err := TrimPaddedTestCaseIDChecked(root, "tc-44444444\u00a0")
	require.NoError(t, err)
	assert.Equal(t, "tc-44444444", got)

	got, err = TrimPaddedTestCaseIDChecked(root, "tc-33333333")
	require.NoError(t, err, "unpadded folder-named arg is untouched")
	assert.Equal(t, "tc-33333333", got)
}
