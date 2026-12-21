package specview

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestENH286_SanitizeDecision17 holds one case for each line of Decision 17.
func TestENH286_SanitizeDecision17(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		want     string
		replaced bool
	}{
		{"escape", "a\x1b[31mb", "a?[31mb", true},
		{"bell", "a\x07b", "a?b", true},
		{"nul", "a\x00b", "a?b", true},
		{"del", "a\x7fb", "a?b", true},
		{"c1 U+0085", "a\xc2\x85b", "a?b", true},
		{"c1 U+009B", "a\xc2\x9bb", "a?b", true},
		{"c1 U+0080", "a\xc2\x80b", "a?b", true},
		{"lone cr", "a\rover\n", "a?over\n", true},
		{"cr at end", "a\r", "a?", true},
		{"invalid byte", "a\xffb", "a?b", true},
		{"two invalid bytes", "a\xff\xfeb", "a??b", true},
		{"truncated sequence", "a\xe2\x80b", "a??b", true},
		{"U+061C", "a؜b", "a?b", true},
		{"U+200E", "a‎b", "a?b", true},
		{"U+200F", "a‏b", "a?b", true},
		{"U+202A", "a‪b", "a?b", true},
		{"U+202E", "a‮b", "a?b", true},
		{"U+2066", "a⁦b", "a?b", true},
		{"U+2069", "a⁩b", "a?b", true},
		{"tab kept", "a\tb", "a\tb", false},
		{"lf kept", "a\nb\n", "a\nb\n", false},
		{"crlf kept", "a\r\nb\r\n", "a\r\nb\r\n", false},
		{"bom at start kept", "\xef\xbb\xbfa", "\xef\xbb\xbfa", false},
		{"bom inside kept", "a\xef\xbb\xbfb", "a\xef\xbb\xbfb", false},
		{"zwnj zwj kept", "a‌b‍c", "a‌b‍c", false},
		{"text with 0x80-0x9F bytes kept", "\xc3\x89\xc4\x81 caf\xc3\xa9 \xe6\x97\xa5", "\xc3\x89\xc4\x81 caf\xc3\xa9 \xe6\x97\xa5", false},
		{"U+FFFD itself kept", "a\xef\xbf\xbdb", "a\xef\xbf\xbdb", false},
		{"U+2028 kept", "a b", "a b", false},
		{"empty", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, replaced := Sanitize([]byte(c.in))
			assert.Equal(t, c.want, string(got))
			assert.Equal(t, c.replaced, replaced)
		})
	}
}

// TestENH286_SanitizeKeepsLinesAndCountsOneEach is the record's example: CRLF,
// an escape sequence and a tab.
func TestENH286_SanitizeKeepsLinesAndCountsOneEach(t *testing.T) {
	in := []byte("esc \x1b[31mred\r\ntab \tkept\r\ncr \rover\r\nend")
	got, replaced := Sanitize(in)
	require.True(t, replaced)
	assert.NotContains(t, string(got), "\x1b")
	assert.Contains(t, string(got), "?[31m")
	assert.Contains(t, string(got), "\t")
	assert.Equal(t, bytes.Count(in, []byte("\n")), bytes.Count(got, []byte("\n")))
	assert.Equal(t, 2, strings.Count(string(got), "?"))
}

func TestENH286_PathLine(t *testing.T) {
	ok, err := PathLine("/p/gtms/test/cases/my specs/tc-1.md")
	require.NoError(t, err)
	assert.Equal(t, "/p/gtms/test/cases/my specs/tc-1.md\n", string(ok))

	for name, p := range map[string]string{
		"lf":     "/p/bad\nname/tc-1.md",
		"tab":    "/p/a\tb/tc-1.md",
		"cr":     "/p/a\rb/tc-1.md",
		"del":    "/p/a\x7fb/tc-1.md",
		"c1":     "/p/a\u0085b/tc-1.md",
		"U+202E": "/p/a‮b/tc-1.md",
		"U+2067": "/p/a⁧b/tc-1.md",
	} {
		t.Run(name, func(t *testing.T) {
			out, err := PathLine(p)
			require.Error(t, err)
			assert.Nil(t, out)
			var r *Refusal
			require.True(t, errors.As(err, &r))
			assert.Contains(t, r.Message+r.Hint, "--json")
			assert.NotContains(t, r.Message+r.Hint, "tc-1.md")
			assert.NotContains(t, r.Message+r.Hint, "/p/")
		})
	}

	out, err := PathLine("/p/x\xffy/tc-1.md")
	require.Error(t, err)
	assert.Nil(t, out)
	var r *Refusal
	require.True(t, errors.As(err, &r))
	assert.Contains(t, r.Message, "not valid UTF-8")
	assert.NotContains(t, r.Message+r.Hint, "\xff")
	assert.NotContains(t, r.Message+r.Hint, "Use --json")
}

func fullFields() testcase.SpecFields {
	return testcase.SpecFields{
		GTMSSchema: "test-case/v2", Type: "Test Case Spec", TestType: "Functional",
		TestCaseID: "tc-11111111", Title: "case", Requirement: "R", Priority: "Medium",
		Created: "2026-12-08", Updated: "2026-12-09", Status: "Draft",
		Tags: []string{"smoke", "login"},
	}
}

func decodeObject(t *testing.T, out []byte) map[string]any {
	t.Helper()
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(out))
	require.NoError(t, dec.Decode(&m))
	require.False(t, dec.More(), "exactly one JSON document")
	return m
}

func TestENH286_EncodeJSONShape(t *testing.T) {
	body := "\r\n## Test Objective\r\n\r\nx\r\n"
	out, err := EncodeJSON(Document{TestCaseID: "tc-11111111", Path: "gtms/test/cases/demo/tc-11111111-case.md", Fields: fullFields(), Body: []byte(body)})
	require.NoError(t, err)
	m := decodeObject(t, out)
	assert.Len(t, m, 4)
	assert.Equal(t, "tc-11111111", m["test_case_id"])
	assert.Equal(t, "gtms/test/cases/demo/tc-11111111-case.md", m["path"])
	assert.Equal(t, body, m["body"])
	fm := m["frontmatter"].(map[string]any)
	assert.Len(t, fm, 11)
	for k, v := range map[string]string{
		"gtms_schema": "test-case/v2", "type": "Test Case Spec", "test_type": "Functional",
		"test_case_id": "tc-11111111", "title": "case", "requirement": "R", "priority": "Medium",
		"created": "2026-12-08", "updated": "2026-12-09", "status": "Draft",
	} {
		assert.Equal(t, v, fm[k], k)
	}
	assert.Equal(t, []any{"smoke", "login"}, fm["tags"])
	assert.True(t, bytes.HasSuffix(out, []byte("}\n")))
}

func TestENH286_EncodeJSONLeavesOutEmptyFieldsAndEmptyBody(t *testing.T) {
	f := fullFields()
	f.Updated, f.Status, f.Tags = "", "", nil
	out, err := EncodeJSON(Document{TestCaseID: "tc-22222222", Path: "p.md", Fields: f, Body: []byte{}})
	require.NoError(t, err)
	m := decodeObject(t, out)
	fm := m["frontmatter"].(map[string]any)
	assert.NotContains(t, fm, "updated")
	assert.NotContains(t, fm, "status")
	assert.NotContains(t, fm, "tags")
	assert.Equal(t, "", m["body"])

	out, err = EncodeJSON(Document{TestCaseID: "tc-22222222", Path: "p.md", Body: nil})
	require.NoError(t, err)
	m = decodeObject(t, out)
	assert.Empty(t, m["frontmatter"].(map[string]any))
}

// TestENH286_EncodeJSONEscapesAndLosesNothing is Decision 16, on the raw bytes and
// on the decoded values.
func TestENH286_EncodeJSONEscapesAndLosesNothing(t *testing.T) {
	body := "esc \x1b[31m\ndel \x7f\nc1 \u0085\nbidi ‮txt\ntext É\ntab \tx\nquote \" back \\     <&>\n"
	f := fullFields()
	f.Title = "a‮b"
	path := "gtms/test/cases/a‮b/tc-11111111-case.md"
	out, err := EncodeJSON(Document{TestCaseID: "tc-11111111", Path: path, Fields: f, Body: []byte(body)})
	require.NoError(t, err)

	for i, c := range out {
		if c < 0x20 && c != '\n' {
			t.Fatalf("byte 0x%02x at %d in the JSON", c, i)
		}
	}
	assert.NotContains(t, string(out), "\x7f")
	for r := rune(0x80); r <= 0x9f; r++ {
		assert.NotContains(t, string(out), string(r))
	}
	for _, r := range []rune{0x061c, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069} {
		assert.NotContains(t, string(out), string(r))
	}
	assert.NotContains(t, string(out), "?")
	assert.Contains(t, string(out), "<&>", "no HTML escaping")
	assert.Contains(t, string(out), "É", "ordinary text written as it is")

	m := decodeObject(t, out)
	assert.Equal(t, body, m["body"])
	assert.Equal(t, path, m["path"])
	assert.Equal(t, "a‮b", m["frontmatter"].(map[string]any)["title"])
}

func TestENH286_EncodeJSONRefusesInvalidUTF8(t *testing.T) {
	out, err := EncodeJSON(Document{TestCaseID: "tc-22222222", Path: "p.md", Body: []byte("bad \xff\n")})
	require.Error(t, err)
	assert.Nil(t, out)
	assert.Contains(t, err.Error(), "not valid UTF-8")

	out, err = EncodeJSON(Document{TestCaseID: "tc-66666666", Path: "gtms/test/cases/x\xffy/tc-66666666-case.md", Body: []byte("ok")})
	require.Error(t, err)
	assert.Nil(t, out)
	var r *Refusal
	require.True(t, errors.As(err, &r))
	assert.Contains(t, r.Message, "not valid UTF-8")
	assert.NotContains(t, r.Message+r.Hint, "\xff")
}

// TestENH286_SharedJSONUnchanged guards Decision 16's build condition: show's
// escaping is its own; encoding/json, which status, gaps and map use, still writes
// these characters as they are.
func TestENH286_SharedJSONUnchanged(t *testing.T) {
	b, err := json.Marshal("‮\u0085\x7f")
	require.NoError(t, err)
	assert.Equal(t, "\"‮\u0085\x7f\"", string(b))
}
