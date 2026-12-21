package junitxml

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// This file holds the ENH-268 tests: the streaming reader's byte edges, the
// whole-file growth check, bad content inside a skipped element, the whole
// safety set run THROUGH ParseFile (the file-reading path), and the two ways
// AC11 is checked (source shape and behaviour).

// writeFile writes content to a temp file and returns its path.
func writeFile(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, content, 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// consoleSkipLen is the exact number of bytes the reader leaves out of the 10 MiB
// for a <system-out> element with a payload of consoleLen bytes: the start tag,
// the payload and the end tag.
func consoleSkipLen(consoleLen int) int {
	return len("<system-out>") + consoleLen + len("</system-out>")
}

// buildNonSkippedTarget builds a valid single-<testsuite> file whose bytes OUTSIDE
// its one <system-out> element total exactly nonSkipped. The console payload is a
// run of consoleLen 'x'. Padding is a comment (counted, outside the skip).
func buildNonSkippedTarget(t *testing.T, nonSkipped, consoleLen int) []byte {
	t.Helper()
	head := `<testsuite name="s"><testcase name="t">`
	console := "<system-out>" + strings.Repeat("x", consoleLen) + "</system-out>"
	midTail := `</testcase>`
	end := `</testsuite>`
	fixedNon := len(head) + len(midTail) + len(end)
	padLen := nonSkipped - fixedNon
	if padLen < len("<!---->") {
		t.Fatalf("nonSkipped %d too small for fixed structure %d", nonSkipped, fixedNon)
	}
	pad := "<!--" + strings.Repeat("x", padLen-len("<!---->")) + "-->"
	content := head + console + midTail + pad + end
	if got := len(content) - consoleSkipLen(consoleLen); got != nonSkipped {
		t.Fatalf("builder arithmetic off: non-skipped=%d want=%d", got, nonSkipped)
	}
	return []byte(content)
}

// TestParseFile_ResultsLimitEdge covers AC4: exactly MaxFileSizeBytes outside the
// skipped elements imports; one byte more is refused with the results-limit
// message (names the limit, says console output is ignored), and nothing about
// the skipped element counts.
func TestParseFile_ResultsLimitEdge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds ~10 MiB fixtures; skipped in -short")
	}
	dir := t.TempDir()
	target := int(MaxFileSizeBytes)

	okPath := writeFile(t, dir, "edge-ok.xml", buildNonSkippedTarget(t, target, 2048))
	if _, err := ParseFile(okPath, MaxFileSizeBytes); err != nil {
		t.Fatalf("exactly %d non-skipped bytes should import: %v", target, err)
	}

	overPath := writeFile(t, dir, "edge-over.xml", buildNonSkippedTarget(t, target+1, 2048))
	_, err := ParseFile(overPath, MaxFileSizeBytes)
	if err == nil {
		t.Fatalf("one byte over the results limit should be refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "10485760") {
		t.Errorf("results-limit message should name 10485760: %q", msg)
	}
	// "10485760" must not be followed by another digit (tc-41f318ba / tc-0f146f24).
	if i := strings.Index(msg, "10485760"); i >= 0 && i+8 < len(msg) {
		if c := msg[i+8]; c >= '0' && c <= '9' {
			t.Errorf("10485760 is followed by a digit in %q", msg)
		}
	}
	if !strings.Contains(msg, "system-out") || !strings.Contains(msg, "system-err") {
		t.Errorf("results-limit message should name system-out and system-err: %q", msg)
	}
}

// TestParseFile_WholeFileEdge covers AC5: a file of exactly MaxWholeFileBytes
// imports when what is left is tiny; one byte more is refused with the whole-file
// message, which differs from the results-limit message.
func TestParseFile_WholeFileEdge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds ~100 MiB fixtures; skipped in -short")
	}
	dir := t.TempDir()

	head := `<testsuite name="s"><testcase name="t"><system-out>`
	tail := `</system-out></testcase></testsuite>`
	consoleLen := int(MaxWholeFileBytes) - len(head) - len(tail)
	content := make([]byte, 0, int(MaxWholeFileBytes))
	content = append(content, head...)
	content = append(content, bytes.Repeat([]byte("x"), consoleLen)...)
	content = append(content, tail...)
	if int64(len(content)) != MaxWholeFileBytes {
		t.Fatalf("fixture is %d bytes, want %d", len(content), MaxWholeFileBytes)
	}

	okPath := writeFile(t, dir, "whole-ok.xml", content)
	if _, err := ParseFile(okPath, MaxFileSizeBytes); err != nil {
		t.Fatalf("exactly %d whole-file bytes should import: %v", MaxWholeFileBytes, err)
	}

	overPath := writeFile(t, dir, "whole-over.xml", append(content, 'x'))
	_, err := ParseFile(overPath, MaxFileSizeBytes)
	if err == nil {
		t.Fatalf("one byte over the whole-file limit should be refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "104857600") {
		t.Errorf("whole-file message should name 104857600: %q", msg)
	}
	if msg == resultsLimitMessage(MaxFileSizeBytes).Error() {
		t.Errorf("whole-file message must differ from the results-limit message")
	}
}

// growingReader emits prefix, then an unbounded stream of 'x'. It models a file
// that keeps growing while it is being read.
type growingReader struct {
	prefix []byte
	i      int
}

func (g *growingReader) Read(p []byte) (int, error) {
	if g.i < len(g.prefix) {
		n := copy(p, g.prefix[g.i:])
		g.i += n
		return n, nil
	}
	for j := range p {
		p[j] = 'x'
	}
	return len(p), nil
}

// TestStreamParse_GrowingReaderRefused covers AC6: a file that grows past the
// whole-file limit while it is being read is refused, by the "while reading"
// counter rather than the before-reading stat. The single-pass reader detects it
// mid-decode, so the check cannot be bypassed by the file changing after a first
// pass.
func TestStreamParse_GrowingReaderRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("reads ~100 MiB; skipped in -short")
	}
	g := &growingReader{prefix: []byte(`<testsuite name="s"><system-out>`)}
	_, err := streamParse(g, MaxFileSizeBytes, MaxWholeFileBytes)
	if err == nil {
		t.Fatalf("a reader that grows past the whole-file limit should be refused")
	}
	if !strings.Contains(err.Error(), "104857600") {
		t.Errorf("want the whole-file message, got %q", err.Error())
	}
}

// TestCountingReader_Edge is the precise, cheap boundary check behind AC5: exactly
// limit bytes are accepted; one more trips the sentinel.
func TestCountingReader_Edge(t *testing.T) {
	read := func(total, limit int64) error {
		c := &countingReader{r: bytes.NewReader(bytes.Repeat([]byte("x"), int(total))), limit: limit}
		buf := make([]byte, 7)
		for {
			_, err := c.Read(buf)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	if err := read(100, 100); err != nil {
		t.Errorf("exactly the limit should be accepted: %v", err)
	}
	if err := read(101, 100); err == nil {
		t.Errorf("one byte over the limit should trip the sentinel")
	}
}

// TestParseFile_BadContentInsideSkip covers AC7: inside a skipped element, invalid
// UTF-8, malformed markup, and over-depth nesting each still refuse the import.
func TestParseFile_BadContentInsideSkip(t *testing.T) {
	dir := t.TempDir()

	// Invalid UTF-8 inside <system-out>.
	bad := []byte(`<testsuite name="s"><testcase name="t"><system-out>`)
	bad = append(bad, 0xFF)
	bad = append(bad, []byte(`</system-out></testcase></testsuite>`)...)
	if _, err := ParseFile(writeFile(t, dir, "utf8.xml", bad), MaxFileSizeBytes); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("invalid UTF-8 inside a skipped element should refuse, got %v", err)
	}

	// Malformed markup inside <system-out> (an element left open when the skip ends).
	malformed := []byte(`<testsuite name="s"><testcase name="t"><system-out><open></system-out></testcase></testsuite>`)
	if _, err := ParseFile(writeFile(t, dir, "malformed.xml", malformed), MaxFileSizeBytes); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("malformed markup inside a skipped element should refuse, got %v", err)
	}

	// Nesting past the limit inside <system-out>.
	var b strings.Builder
	b.WriteString(`<testsuite name="s"><testcase name="t"><system-out>`)
	for i := 0; i < MaxNestingDepth+5; i++ {
		b.WriteString("<d>")
	}
	for i := 0; i < MaxNestingDepth+5; i++ {
		b.WriteString("</d>")
	}
	b.WriteString(`</system-out></testcase></testsuite>`)
	if _, err := ParseFile(writeFile(t, dir, "deep.xml", []byte(b.String())), MaxFileSizeBytes); err == nil || !strings.Contains(err.Error(), "deeper than the limit") {
		t.Errorf("over-depth nesting inside a skipped element should refuse, got %v", err)
	}

	// A raw '<' in console text starts markup that cannot be well-formed here.
	rawLT := []byte(`<testsuite name="s"><testcase name="t"><system-out>a < b</system-out></testcase></testsuite>`)
	if _, err := ParseFile(writeFile(t, dir, "rawlt.xml", rawLT), MaxFileSizeBytes); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("a raw '<' inside a skipped element should refuse, got %v", err)
	}

	// A raw '&' in console text is not a valid entity reference.
	rawAmp := []byte(`<testsuite name="s"><testcase name="t"><system-out>a & b</system-out></testcase></testsuite>`)
	if _, err := ParseFile(writeFile(t, dir, "rawamp.xml", rawAmp), MaxFileSizeBytes); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("a raw '&' inside a skipped element should refuse, got %v", err)
	}
}

// TestParseFile_SafetySetThroughStream covers AC8: every refusal the reader makes
// is still made THROUGH ParseFile (the streaming file-reading path), and a leading
// UTF-8 BOM is still accepted.
func TestParseFile_SafetySetThroughStream(t *testing.T) {
	dir := t.TempDir()
	bom := []byte{0xEF, 0xBB, 0xBF}

	type tc struct {
		name    string
		data    []byte
		wantErr string // "" means the import must succeed
	}
	manyDeep := func() []byte {
		var b strings.Builder
		b.WriteString("<testsuites>")
		for i := 0; i < MaxNestingDepth+5; i++ {
			b.WriteString(`<testsuite name="x">`)
		}
		for i := 0; i < MaxNestingDepth+5; i++ {
			b.WriteString("</testsuite>")
		}
		b.WriteString("</testsuites>")
		return []byte(b.String())
	}
	cases := []tc{
		{"invalid-utf8", []byte{0x3C, 0x61, 0xFF, 0x3E}, "UTF-8"},
		{"declared-encoding", []byte(`<?xml version="1.0" encoding="ISO-8859-1"?><testsuite name="s"/>`), "UTF-8"},
		{"utf16-bom", []byte{0xFF, 0xFE, 0x3C, 0x00}, "UTF-8"},
		{"malformed", []byte(`<testsuite><testcase></testsuite>`), "well-formed"},
		{"no-junit-root", []byte(`<other><x/></other>`), "JUnit root"},
		{"system-out-root", []byte(`<system-out>x</system-out>`), "JUnit root"},
		{"over-depth", manyDeep(), "deeper than the limit"},
		{"entity-decl", []byte(`<?xml version="1.0"?><!DOCTYPE testsuites [ <!ENTITY xxe SYSTEM "file:///etc/passwd"> ]><testsuites/>`), "entities"},
		{"second-root", []byte(`<testsuite name="a"/><testsuite name="b"/>`), "well-formed"},
		{"text-outside-root", []byte(`<testsuite name="a"/>trailing junk`), "well-formed"},
		{"decl-not-first", []byte(`<?xml version="1.0"?><?xml version="1.0"?><testsuite name="s"/>`), "well-formed"},
		{"two-doctype", []byte(`<!DOCTYPE a><!DOCTYPE b><testsuite name="s"/>`), "well-formed"},
		{"doctype-no-boundary", []byte(`<!DOCTYPEfoo><testsuite name="s"/>`), "well-formed"},
		{"non-doctype-directive", []byte(`<!SOMETHING><testsuite name="s"/>`), "well-formed"},
		{"directive-after-root", []byte(`<testsuite name="s"/><!DOCTYPE testsuites>`), "well-formed"},
		{"bom-accepted", append(append([]byte{}, bom...), []byte(`<?xml version="1.0" encoding="UTF-8"?><testsuite name="s"><testcase name="t"/></testsuite>`)...), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := writeFile(t, dir, c.name+".xml", c.data)
			_, err := ParseFile(p, MaxFileSizeBytes)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("want success, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("want error containing %q, got %v", c.wantErr, err)
			}
		})
	}
}

// reportStrings flattens every string a Report carries, so a test can assert that
// no content of a skipped element leaked into it.
func reportStrings(r *Report) []string {
	var out []string
	var walkSuite func(s Suite)
	walkCase := func(c Case) {
		out = append(out, c.Name, c.Classname)
		for _, p := range c.Properties {
			out = append(out, p.Name, p.Value)
		}
		for _, m := range []*Marker{c.Failure, c.Error, c.Skipped} {
			if m != nil {
				out = append(out, m.Message, m.Text)
			}
		}
	}
	walkSuite = func(s Suite) {
		out = append(out, s.Name, s.Timestamp)
		for _, ch := range s.Children {
			if ch.Suite != nil {
				walkSuite(*ch.Suite)
			}
			if ch.Case != nil {
				walkCase(*ch.Case)
			}
		}
	}
	for _, s := range r.Suites {
		walkSuite(s)
	}
	return out
}

// TestParseFile_SkippedContentNotInReport covers AC11 (behaviour): nothing the
// reader returns holds the content of a skipped element, and markup nested in a
// skipped element (a ghost <testcase>/<failure>) does not leak into the report nor
// turn the enclosing test into a fail. Mirrors tc-4292ddb9 vg.
func TestParseFile_SkippedContentNotInReport(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`<testsuite name="s"><testcase name="a" classname="c">` +
		`<system-out>SENTINEL<testcase name="ghost"><properties><property name="gtms" value="tc-cccccccc"/></properties><failure message="ghostfail"/></testcase></system-out>` +
		`</testcase></testsuite>`)
	rep, err := ParseFile(writeFile(t, dir, "ghost.xml", data), MaxFileSizeBytes)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, s := range reportStrings(rep) {
		if strings.Contains(s, "SENTINEL") || strings.Contains(s, "ghost") || strings.Contains(s, "tc-cccccccc") {
			t.Fatalf("skipped-element content leaked into the report: %q", s)
		}
	}
	cases := casesOf(rep.Suites[0])
	if len(cases) != 1 {
		t.Fatalf("want 1 case (the ghost must not appear), got %d", len(cases))
	}
	if cases[0].Name != "a" || cases[0].Failure != nil {
		t.Fatalf("test a should stay a bare pass, got %+v", cases[0])
	}
}

// TestParseFile_StripVsConsoleEquivalence covers AC1/AC10 at the reader level: the
// same file with and without large console output produces an identical Report.
func TestParseFile_StripVsConsoleEquivalence(t *testing.T) {
	dir := t.TempDir()
	stripped := `<testsuite name="s" timestamp="2026-12-01T22:00:00Z">` +
		`<testcase name="a" classname="c"><properties><property name="gtms" value="tc-aaaaaaaa"/></properties></testcase>` +
		`<testcase name="b" classname="c"><failure message="B broke">detail</failure></testcase>` +
		`</testsuite>`
	big := `<testsuite name="s" timestamp="2026-12-01T22:00:00Z">` +
		`<testcase name="a" classname="c"><properties><property name="gtms" value="tc-aaaaaaaa"/></properties>` +
		`<system-out>` + strings.Repeat("x", 4096) + `</system-out>` +
		`<system-err><![CDATA[` + strings.Repeat("y", 4096) + `]]></system-err></testcase>` +
		`<testcase name="b" classname="c"><failure message="B broke">detail</failure>` +
		`<x:system-out xmlns:x="urn:x">` + strings.Repeat("z", 4096) + `</x:system-out></testcase>` +
		`</testsuite>`
	repS, err := ParseFile(writeFile(t, dir, "stripped.xml", []byte(stripped)), MaxFileSizeBytes)
	if err != nil {
		t.Fatalf("stripped: %v", err)
	}
	repB, err := ParseFile(writeFile(t, dir, "big.xml", []byte(big)), MaxFileSizeBytes)
	if err != nil {
		t.Fatalf("big: %v", err)
	}
	if !reflect.DeepEqual(repS, repB) {
		t.Fatalf("console output changed the Report:\nstripped=%+v\nbig=%+v", repS, repB)
	}
}

// TestSource_NoWholeFileRead covers AC11 (source shape): the file-reading path and
// its streaming reader call neither io.ReadAll nor os.ReadFile, and ParseFile
// reads the handle ONCE -- it does not Seek (a second pass would reopen the
// check-then-use gap F1 closed). Match the CALL form (with the open paren) so a
// mention in a doc comment is not a false positive; a real call always has it.
func TestSource_NoWholeFileRead(t *testing.T) {
	for _, f := range []string{"junitxml.go", "junitxml_stream.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("reading %s: %v", f, err)
		}
		for _, banned := range []string{"io.ReadAll(", "os.ReadFile(", ".Seek("} {
			if bytes.Contains(src, []byte(banned)) {
				t.Errorf("%s must not use %s on the import path (single streaming pass)", f, strings.TrimSuffix(banned, "("))
			}
		}
	}
}

// TestUTF8Reader_SplitMultibyteAndInvalid checks the incremental validator passes a
// multibyte rune split across reads through unchanged, and rejects a stray byte.
func TestUTF8Reader_SplitMultibyteAndInvalid(t *testing.T) {
	// A 3-byte rune (U+6E2C) split 2/1 across two underlying reads.
	rune3 := []byte("測")
	split := &chunkReader{chunks: [][]byte{rune3[:2], rune3[2:]}}
	u := &utf8Reader{src: split}
	got, err := io.ReadAll(u)
	if err != nil {
		t.Fatalf("split multibyte should pass: %v", err)
	}
	if !bytes.Equal(got, rune3) {
		t.Fatalf("bytes changed: got %x want %x", got, rune3)
	}

	bad := &chunkReader{chunks: [][]byte{{0x61, 0xFF, 0x62}}}
	if _, err := io.ReadAll(&utf8Reader{src: bad}); err == nil {
		t.Fatalf("a stray 0xFF should be rejected")
	}
}

// chunkReader returns each chunk on a successive Read, then io.EOF.
type chunkReader struct {
	chunks [][]byte
	i      int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if c.i >= len(c.chunks) {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[c.i])
	if n < len(c.chunks[c.i]) {
		c.chunks[c.i] = c.chunks[c.i][n:]
		return n, nil
	}
	c.i++
	return n, nil
}

// sanity: ensure the message helpers are distinct and name their limits (AC4/AC5/
// Decision 6), independent of the large-file tests above.
func TestLimitMessagesDistinct(t *testing.T) {
	rl := resultsLimitMessage(MaxFileSizeBytes).Error()
	wf := wholeFileMessage(MaxWholeFileBytes).Error()
	if rl == wf {
		t.Fatalf("the two limit messages must differ")
	}
	if !strings.Contains(rl, fmt.Sprintf("%d", MaxFileSizeBytes)) {
		t.Errorf("results message should name its limit: %q", rl)
	}
	if !strings.Contains(wf, fmt.Sprintf("%d", MaxWholeFileBytes)) {
		t.Errorf("whole-file message should name its limit: %q", wf)
	}
}
