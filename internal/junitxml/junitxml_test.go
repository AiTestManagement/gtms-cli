package junitxml

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// casesOf returns a suite's direct test cases (its Case children) in order.
func casesOf(s Suite) []Case {
	var out []Case
	for _, ch := range s.Children {
		if ch.Case != nil {
			out = append(out, *ch.Case)
		}
	}
	return out
}

// suitesOf returns a suite's nested suites (its Suite children) in order.
func suitesOf(s Suite) []Suite {
	var out []Suite
	for _, ch := range s.Children {
		if ch.Suite != nil {
			out = append(out, *ch.Suite)
		}
	}
	return out
}

func TestParse_CommonCoreShapes(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<testsuites>
  <testsuite name="outer" timestamp="2026-11-20T08:00:00Z">
    <testsuite name="inner">
      <testcase name="t1" classname="c">
        <properties><property name="gtms" value="tc-a1b2c3d4"/></properties>
        <failure message="boom">detail</failure>
      </testcase>
      <testcase name="t2">
        <skipped/>
      </testcase>
      <testcase name="t3">
        <error message="bang"/>
      </testcase>
      <testcase name="t4"/>
    </testsuite>
  </testsuite>
</testsuites>`)
	rep, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rep.Suites) != 1 {
		t.Fatalf("want 1 top suite, got %d", len(rep.Suites))
	}
	outer := rep.Suites[0]
	if outer.Timestamp != "2026-11-20T08:00:00Z" {
		t.Errorf("outer timestamp = %q", outer.Timestamp)
	}
	if len(suitesOf(outer)) != 1 {
		t.Fatalf("want 1 nested suite, got %d", len(suitesOf(outer)))
	}
	inner := suitesOf(outer)[0]
	cases := casesOf(inner)
	if len(cases) != 4 {
		t.Fatalf("want 4 cases, got %d", len(cases))
	}
	if cases[0].Failure == nil || cases[0].Failure.Message != "boom" {
		t.Errorf("case 0 failure = %+v", cases[0].Failure)
	}
	if cases[0].Failure.Text != "detail" {
		t.Errorf("case 0 failure text = %q", cases[0].Failure.Text)
	}
	if len(cases[0].Properties) != 1 || cases[0].Properties[0].Value != "tc-a1b2c3d4" {
		t.Errorf("case 0 properties = %+v", cases[0].Properties)
	}
	if cases[1].Skipped == nil {
		t.Errorf("case 1 should be skipped")
	}
	if cases[2].Error == nil || cases[2].Error.Message != "bang" {
		t.Errorf("case 2 error = %+v", cases[2].Error)
	}
	if cases[3].Failure != nil || cases[3].Error != nil || cases[3].Skipped != nil {
		t.Errorf("case 3 should be a bare pass")
	}
}

func TestParse_SingleTestsuiteRoot(t *testing.T) {
	data := []byte(`<testsuite name="s"><testcase name="t"/></testsuite>`)
	rep, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rep.Suites) != 1 || len(casesOf(rep.Suites[0])) != 1 {
		t.Fatalf("unexpected shape: %+v", rep)
	}
}

func TestParse_MultipleRootsRejected(t *testing.T) {
	// A valid root followed by a second top-level element is not a well-formed XML
	// document and must be refused (CODEX-004 / AC19).
	_, err := Parse([]byte(`<testsuite name="a"/><testsuite name="b"/>`))
	if err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Fatalf("want multiple-root refusal, got %v", err)
	}
	// Non-whitespace text after the root is also refused.
	_, err = Parse([]byte(`<testsuite name="a"/>trailing junk`))
	if err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Fatalf("want trailing-text refusal, got %v", err)
	}
	// Trailing whitespace and a comment after the root are fine.
	if _, err := Parse([]byte("<testsuite name=\"a\"/>\n  <!-- ok -->\n")); err != nil {
		t.Errorf("trailing whitespace/comment should be accepted: %v", err)
	}
}

func TestParse_CRLFInText(t *testing.T) {
	// XML normalises CRLF to LF in character data; the reader must preserve the
	// text so the caller can split it into lines (Decision 9).
	data := []byte("<testsuite name=\"s\"><testcase name=\"t\"><failure>\r\n   line one\r\nline two</failure></testcase></testsuite>")
	rep, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	text := casesOf(rep.Suites[0])[0].Failure.Text
	if strings.Contains(text, "\r") {
		t.Errorf("text should carry no CR after XML normalisation: %q", text)
	}
	if !strings.Contains(text, "line one") || !strings.Contains(text, "line two") {
		t.Errorf("text lost content: %q", text)
	}
}

func TestParse_MessageEntityNewline(t *testing.T) {
	data := []byte(`<testsuite name="s"><testcase name="t"><failure message="  first&#10;second  "/></testcase></testsuite>`)
	rep, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	msg := casesOf(rep.Suites[0])[0].Failure.Message
	if !strings.Contains(msg, "\n") {
		t.Errorf("entity &#10; should decode to a newline in the attribute: %q", msg)
	}
}

func TestParse_UTF8BOM(t *testing.T) {
	bom := string([]byte{0xEF, 0xBB, 0xBF})
	// A BOM, an XML declaration and valid content is read (TR-1; .NET writes a BOM).
	rep, err := Parse([]byte(bom + `<?xml version="1.0" encoding="UTF-8"?><testsuite name="s"><testcase name="t"/></testsuite>`))
	if err != nil {
		t.Fatalf("a leading UTF-8 BOM should be stripped and the file read: %v", err)
	}
	if len(rep.Suites) != 1 || len(casesOf(rep.Suites[0])) != 1 {
		t.Fatalf("unexpected shape after BOM strip: %+v", rep)
	}
	// A file that is only a BOM is refused (no root).
	if _, err := Parse([]byte(bom)); err == nil {
		t.Errorf("a file that is only a BOM should be refused")
	}
	// A BOM in the middle is refused (it is non-whitespace text outside the root).
	if _, err := Parse([]byte(`<testsuite name="s"/>` + bom)); err == nil {
		t.Errorf("a BOM in the middle of the file should be refused")
	}
}

func TestParse_NonUTF8Refused(t *testing.T) {
	// A UTF-16 (LE) byte-order mark.
	if _, err := Parse([]byte{0xFF, 0xFE, 0x3C, 0x00}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("a UTF-16 BOM should be refused as not UTF-8, got %v", err)
	}
	// An XML declaration naming a non-UTF-8 encoding.
	_, err := Parse([]byte(`<?xml version="1.0" encoding="ISO-8859-1"?><testsuite name="s"/>`))
	if err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("a non-UTF-8 declared encoding should be refused, got %v", err)
	}
	// Bytes that are not valid UTF-8.
	if _, err := Parse([]byte{0x3C, 0x61, 0xFF, 0x3E}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("invalid UTF-8 bytes should be refused, got %v", err)
	}
}

func TestParse_DirectivePlacement(t *testing.T) {
	// A DOCTYPE in the prolog (before the root) with no entities is accepted.
	if _, err := Parse([]byte(`<!DOCTYPE testsuites><testsuite name="s"/>`)); err != nil {
		t.Errorf("a prolog DOCTYPE with no entities should be accepted: %v", err)
	}
	// A directive after the root is refused (CODEX-005).
	if _, err := Parse([]byte(`<testsuite name="s"/><!DOCTYPE testsuites>`)); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("a directive after the root should be refused, got %v", err)
	}
	// A non-DOCTYPE directive is refused.
	if _, err := Parse([]byte(`<!SOMETHING><testsuite name="s"/>`)); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("a non-DOCTYPE directive should be refused, got %v", err)
	}
}

func TestParse_EncodingOnlyFromLeadingDeclaration(t *testing.T) {
	// The leading declaration has no encoding attribute; an encoding="UTF-16"
	// string inside a CDATA payload must NOT be read as the document's encoding
	// (CLAUDE-001 / CODEX-005).
	data := []byte(`<?xml version="1.0"?>
<testsuites><testsuite name="s"><testcase name="t"><properties><property name="gtms" value="tc-a1b2c3d4"/></properties><failure><![CDATA[expected <?xml version="1.0" encoding="UTF-16"?>]]></failure></testcase></testsuite></testsuites>`)
	rep, err := Parse(data)
	if err != nil {
		t.Fatalf("an encoding string inside CDATA must not be treated as the declaration: %v", err)
	}
	if len(rep.Suites) != 1 {
		t.Fatalf("unexpected shape: %+v", rep)
	}
}

func TestParse_PrologGrammar(t *testing.T) {
	// DOCTYPE without a token boundary is refused (CODEX-004).
	if _, err := Parse([]byte(`<!DOCTYPEfoo><testsuite name="s"/>`)); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("DOCTYPE without a boundary should be refused, got %v", err)
	}
	// More than one DOCTYPE is refused.
	if _, err := Parse([]byte(`<!DOCTYPE a><!DOCTYPE b><testsuite name="s"/>`)); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("repeated DOCTYPE should be refused, got %v", err)
	}
	// A second XML declaration (not first) is refused.
	if _, err := Parse([]byte(`<?xml version="1.0"?><?xml version="1.0"?><testsuite name="s"/>`)); err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Errorf("a second XML declaration should be refused, got %v", err)
	}
	// A valid prolog -- declaration, then one DOCTYPE, then the root -- is accepted.
	if _, err := Parse([]byte(`<?xml version="1.0"?><!DOCTYPE testsuites><testsuite name="s"/>`)); err != nil {
		t.Errorf("a valid prolog should be accepted: %v", err)
	}
}

func TestParse_NoJUnitRoot(t *testing.T) {
	_, err := Parse([]byte(`<other><x/></other>`))
	if err == nil || !strings.Contains(err.Error(), "JUnit root") {
		t.Fatalf("want no-JUnit-root error, got %v", err)
	}
}

func TestParse_MalformedXML(t *testing.T) {
	_, err := Parse([]byte(`<testsuite><testcase></testsuite>`))
	if err == nil || !strings.Contains(err.Error(), "well-formed") {
		t.Fatalf("want malformed error, got %v", err)
	}
}

func TestParse_EntityDeclarationRefused(t *testing.T) {
	// A document that declares an entity (the classic external-content vector) is
	// refused outright (Decision 4).
	data := []byte(`<?xml version="1.0"?>
<!DOCTYPE testsuites [ <!ENTITY xxe SYSTEM "file:///etc/passwd"> ]>
<testsuites><testsuite name="s"><testcase name="&xxe;"/></testsuite></testsuites>`)
	_, err := Parse(data)
	if err == nil || !strings.Contains(err.Error(), "entities") {
		t.Fatalf("want entity-refusal error, got %v", err)
	}
}

func TestParse_DepthLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<testsuites>`)
	for i := 0; i < MaxNestingDepth+5; i++ {
		b.WriteString(`<testsuite name="x">`)
	}
	for i := 0; i < MaxNestingDepth+5; i++ {
		b.WriteString(`</testsuite>`)
	}
	b.WriteString(`</testsuites>`)
	_, err := Parse([]byte(b.String()))
	if err == nil || !strings.Contains(err.Error(), "deeper than the limit") {
		t.Fatalf("want depth-limit error, got %v", err)
	}
}

func TestParseFile_SizeLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.xml")
	// A valid root followed by padding beyond the limit.
	payload := "<testsuite name=\"s\"></testsuite>" + strings.Repeat("<!-- pad -->", 1000)
	if err := os.WriteFile(path, []byte(payload), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := ParseFile(path, 50) // 50-byte limit
	if err == nil || !strings.Contains(err.Error(), "import limit") {
		t.Fatalf("want size-limit error, got %v", err)
	}
}

func TestParseFile_MissingAndDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := ParseFile(filepath.Join(dir, "nope.xml"), MaxFileSizeBytes); err == nil {
		t.Errorf("want error for missing file")
	}
	if _, err := ParseFile(dir, MaxFileSizeBytes); err == nil {
		t.Errorf("want error for a directory target")
	}
}

func TestParseFile_Unreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an unreadable file cannot be set up reliably on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "r.xml")
	if err := os.WriteFile(path, []byte(`<testsuite name="s"/>`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0644)
	if _, err := ParseFile(path, MaxFileSizeBytes); err == nil {
		t.Errorf("want error for an unreadable file")
	}
}

func TestParseFile_SymlinkFollowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.xml")
	if err := os.WriteFile(real, []byte(`<testsuite name="s"><testcase name="t"/></testsuite>`), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.xml")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create symlink on this platform: %v", err)
	}
	if _, err := ParseFile(link, MaxFileSizeBytes); err != nil {
		t.Errorf("a symlink to a file should be followed: %v", err)
	}

	dangling := filepath.Join(dir, "dangling.xml")
	if err := os.Symlink(filepath.Join(dir, "gone.xml"), dangling); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	if _, err := ParseFile(dangling, MaxFileSizeBytes); err == nil {
		t.Errorf("a dangling symlink should fail")
	}
}
