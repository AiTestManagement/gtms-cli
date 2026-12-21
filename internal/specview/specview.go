// Package specview renders a test case spec file for `gtms show` (ENH-286): the
// plain form with unsafe characters replaced, the one-line path, and show's own
// JSON. It does no file I/O and no identity work; the caller hands it bytes that
// internal/testcase has already read from the proven owner.
//
// The rules here are for a whole file and are new. pathsafe.SanitizeControlChars
// is a different rule, for one field on one line, and is left as it is.
package specview

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	"github.com/aitestmanagement/gtms-cli/internal/testcase"
)

// Refusal is a reason show prints nothing. Message and Hint are rendered by the
// command as its usual two-line error. Neither ever holds the spec's path.
type Refusal struct {
	Message string
	Hint    string
}

func (r *Refusal) Error() string { return r.Message }

// isDirectionOverride reports the characters that can make a line read as
// something other than what it holds (Decision 17).
func isDirectionOverride(r rune) bool {
	switch {
	case r == 0x061C, r == 0x200E, r == 0x200F:
		return true
	case r >= 0x202A && r <= 0x202E:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// isControl reports C0 controls, DEL and C1 controls.
func isControl(r rune) bool {
	return r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F)
}

// Sanitize applies the whole-file rule of Decision 17, one character at a time.
// Kept as they are: every valid character not listed below, a tab, a line feed,
// a carriage return followed by a line feed, and a byte-order mark anywhere.
// Replaced with one '?' each: every other control character, a lone carriage
// return, each byte that is not valid UTF-8, and the direction-override
// characters. replaced reports whether anything was replaced. A file with none of
// these characters comes back byte for byte.
func Sanitize(data []byte) (out []byte, replaced bool) {
	var b bytes.Buffer
	b.Grow(len(data))
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			b.WriteByte('?')
			replaced = true
		case r == '\t' || r == '\n':
			b.WriteByte(byte(r))
		case r == '\r':
			if i+1 < len(data) && data[i+1] == '\n' {
				b.WriteByte('\r')
			} else {
				b.WriteByte('?')
				replaced = true
			}
		case isControl(r) || isDirectionOverride(r):
			b.WriteByte('?')
			replaced = true
		default:
			b.Write(data[i : i+size])
		}
		if size < 1 {
			size = 1
		}
		i += size
	}
	return b.Bytes(), replaced
}

// PathLine returns abs followed by one line feed, or a refusal when abs is not
// one clean line: when it holds any control character (a tab and line breaks
// included), a byte that is not valid UTF-8, or a direction-override character
// (Decision 18). The refusal never repeats the path.
func PathLine(abs string) ([]byte, error) {
	if !utf8.ValidString(abs) {
		return nil, &Refusal{
			Message: "The path of this spec is not valid UTF-8, so it cannot be printed.",
			Hint:    "Neither --path nor --json can give it. Rename the folder or file that holds the byte.",
		}
	}
	for _, r := range abs {
		if isControl(r) || isDirectionOverride(r) {
			return nil, &Refusal{
				Message: "The path of this spec holds a control or direction character, so --path does not print it.",
				Hint:    "Use --json, which gives the path with such characters escaped.",
			}
		}
	}
	return []byte(abs + "\n"), nil
}

// Document is what `gtms show --json` prints: the four keys of Decision 15.
type Document struct {
	TestCaseID string
	// Path is the spec's path from the project root, with forward slashes.
	Path   string
	Fields testcase.SpecFields
	// Body is the text after the frontmatter, exactly.
	Body []byte
}

// EncodeJSON writes doc with show's own encoder (Decisions 15 and 16). Every
// value is valid UTF-8 written as it is, except that the control characters
// (C0, DEL, C1), the direction-override characters and U+2028/U+2029 are written
// as \u escapes, so the output holds no such character and a decoder gets the
// exact text back. Nothing is replaced. A body or a path that is not valid UTF-8
// is refused: JSON cannot hold it unchanged.
//
// It is deliberately not encoding/json: that leaves DEL, the C1 characters and
// the direction-override characters as they are, and the JSON of status, gaps and
// map, which uses it, must not change.
func EncodeJSON(doc Document) ([]byte, error) {
	if !utf8.Valid(doc.Body) {
		return nil, &Refusal{
			Message: fmt.Sprintf("The spec of test case '%s' is not valid UTF-8, so --json cannot give it unchanged.", doc.TestCaseID),
			Hint:    "Use gtms show with no flag (each such byte shown as '?'), or --raw for the exact bytes.",
		}
	}
	if !utf8.ValidString(doc.Path) {
		return nil, &Refusal{
			Message: "The path of this spec is not valid UTF-8, so it cannot be printed.",
			Hint:    "Neither --path nor --json can give it. Rename the folder or file that holds the byte.",
		}
	}
	f := doc.Fields
	scalars := []struct{ key, value string }{
		{"gtms_schema", f.GTMSSchema},
		{"type", f.Type},
		{"test_type", f.TestType},
		{"test_case_id", f.TestCaseID},
		{"title", f.Title},
		{"requirement", f.Requirement},
		{"priority", f.Priority},
		{"created", f.Created},
		{"updated", f.Updated},
		{"status", f.Status},
	}
	for _, s := range scalars {
		if !utf8.ValidString(s.value) {
			return nil, invalidFrontmatter(doc.TestCaseID)
		}
	}
	for _, t := range f.Tags {
		if !utf8.ValidString(t) {
			return nil, invalidFrontmatter(doc.TestCaseID)
		}
	}

	var b bytes.Buffer
	b.WriteString("{\n")
	b.WriteString(`  "test_case_id": `)
	writeString(&b, doc.TestCaseID)
	b.WriteString(",\n")
	b.WriteString(`  "path": `)
	writeString(&b, doc.Path)
	b.WriteString(",\n")
	b.WriteString(`  "frontmatter": {`)
	first := true
	member := func(key string) {
		if first {
			b.WriteString("\n")
			first = false
		} else {
			b.WriteString(",\n")
		}
		b.WriteString("    ")
		writeString(&b, key)
		b.WriteString(": ")
	}
	for _, s := range scalars {
		if s.value == "" {
			continue
		}
		member(s.key)
		writeString(&b, s.value)
	}
	if len(f.Tags) > 0 {
		member("tags")
		b.WriteString("[")
		for i, t := range f.Tags {
			if i > 0 {
				b.WriteString(", ")
			}
			writeString(&b, t)
		}
		b.WriteString("]")
	}
	if first {
		b.WriteString("},\n")
	} else {
		b.WriteString("\n  },\n")
	}
	b.WriteString(`  "body": `)
	writeString(&b, string(doc.Body))
	b.WriteString("\n}\n")
	return b.Bytes(), nil
}

func invalidFrontmatter(id string) error {
	return &Refusal{
		Message: fmt.Sprintf("The frontmatter of test case '%s' is not valid UTF-8, so --json cannot give it unchanged.", id),
		Hint:    "Use --raw for the exact bytes.",
	}
}

const hexDigits = "0123456789abcdef"

// writeString writes s, which must be valid UTF-8, as a JSON string.
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case isControl(r) || isDirectionOverride(r) || r == 0x2028 || r == 0x2029:
			b.WriteString(`\u`)
			b.WriteByte(hexDigits[(r>>12)&0xF])
			b.WriteByte(hexDigits[(r>>8)&0xF])
			b.WriteByte(hexDigits[(r>>4)&0xF])
			b.WriteByte(hexDigits[r&0xF])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}
