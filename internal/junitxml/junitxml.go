// Package junitxml reads the common core of the JUnit XML interchange format for
// `gtms import` (ENH-241 Decision 2, ADR-026). It reads a <testsuites> or
// <testsuite> root, suites nested inside suites, and <testcase> elements with
// <failure>, <error>, <skipped> and <properties>. Anything else in the file is
// ignored. GTMS does not add code for one tool's dialect.
//
// The reader is defensive about untrusted input (ADR-026, ENH-241 Decision 4):
// it enforces size limits and an element-nesting-depth limit, rejects a
// document that declares XML entities (so a file cannot pull in outside content
// -- Go's encoding/xml does not resolve external entities, and this guard refuses
// an entity declaration outright), rejects a document with more than one root or
// stray text outside the root, and refuses a file that is not well-formed or has
// no JUnit root. It never writes, and makes no network calls.
//
// It reads the file as a stream (ENH-268): the whole file is never loaded into
// memory and no filtered copy of it is built. Two limits apply (ENH-268 Decisions
// 1-3): the bytes OUTSIDE complete <system-out>/<system-err> elements must be
// within MaxFileSizeBytes (console output does not count), and the whole file
// must be within MaxWholeFileBytes. The streaming reader lives in
// junitxml_stream.go.
package junitxml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// MaxFileSizeBytes is the largest size an import will read for the bytes OUTSIDE
// <system-out> and <system-err> (ENH-241 Decision 4; ENH-268 Decisions 1, 3).
// Console output does not count towards it. A file whose remaining bytes exceed
// it fails the import.
const MaxFileSizeBytes int64 = 10 * 1024 * 1024 // 10 MiB

// MaxWholeFileBytes is the largest whole file an import will read, whatever it
// holds (ENH-268 Decision 2). Once console output does not count towards
// MaxFileSizeBytes, this fixed limit bounds the worst case. A larger file fails
// the import.
const MaxWholeFileBytes int64 = 100 * 1024 * 1024 // 100 MiB

// MaxNestingDepth is the deepest element nesting an import will read (ENH-241
// Decision 4; the limit is set by the PRP). A document nesting deeper fails.
const MaxNestingDepth = 100

// Report is the parsed JUnit document: its top-level suites.
type Report struct {
	Suites []Suite
}

// Suite is a <testsuite> (or a child of <testsuites>): its name, its timestamp
// attribute (verbatim, validated by the caller), and its children -- nested
// suites and test cases together, in document order (so a consumer can recover
// the file order of tests across nesting, which Decision 9 needs).
type Suite struct {
	Name      string
	Timestamp string
	Children  []SuiteChild
}

// SuiteChild is one ordered child of a suite: exactly one of Suite or Case is
// non-nil.
type SuiteChild struct {
	Suite *Suite
	Case  *Case
}

// Case is a <testcase>: its name and classname attributes, its own properties
// (suite properties are deliberately not carried -- Decision 5), and at most one
// of each outcome marker. A nil marker means that element was absent.
type Case struct {
	Name       string
	Classname  string
	Properties []Property
	Failure    *Marker
	Error      *Marker
	Skipped    *Marker
}

// Property is one <property> of a <testcase>.
type Property struct {
	Name  string
	Value string
}

// Marker is a <failure>, <error> or <skipped>: its message attribute and its
// character-data text.
type Marker struct {
	Message string
	Text    string
}

// ErrNoJUnitRoot is returned when the document is well-formed XML but its root
// element is neither <testsuites> nor <testsuite>.
var ErrNoJUnitRoot = fmt.Errorf("the file has no JUnit root (expected a <testsuites> or <testsuite> root)")

// passthroughCharset lets the decoder accept a declared encoding without an
// external charset table: the bytes are treated as given (UTF-8). This keeps the
// reader dependency-free while not failing on a file that declares, e.g.,
// encoding="UTF-8".
func passthroughCharset(_ string, input io.Reader) (io.Reader, error) { return input, nil }

// ParseFile reads path (following a symlink) as a stream, enforcing both the
// results limit (maxBytes, applied to the bytes outside <system-out>/<system-err>
// -- ENH-268 Decisions 1, 3) and the whole-file limit (MaxWholeFileBytes --
// Decision 2). A missing file, a dangling symlink, a directory, a non-regular
// file, an unreadable file, or a file over either limit each return an error. The
// file is never read whole into memory and no filtered copy is built (Decision 7
// / AC11), and it is read exactly ONCE: streamParse validates the document and
// builds the Report in a single streaming pass, so a file that changes while it
// is being read cannot pass validation on one copy and be decoded from another.
//
// The path is OPENED FIRST and then checked through the open handle (CODEX-006 /
// CLAUDE-001): there is no stat-then-open window in which the path could be
// swapped for a blocking special file, and on Unix the open is non-blocking so a
// FIFO cannot hang the open (see openForRead). A symlink to a regular file is
// still followed.
func ParseFile(path string, maxBytes int64) (*Report, error) {
	f, err := openForRead(path)
	if err != nil {
		return nil, readError(err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, readError(err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("the path is a directory, not a file")
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("the path is not a regular file")
	}

	resultsLimit := maxBytes
	if resultsLimit <= 0 {
		resultsLimit = MaxFileSizeBytes
	}

	// The whole-file limit is checked from the opened handle's size before reading
	// (ENH-268 Decision 2), and again while reading by the counting reader inside
	// the stream chain, so a file that grows after it is opened cannot get past it.
	if info.Size() > MaxWholeFileBytes {
		return nil, wholeFileMessage(MaxWholeFileBytes)
	}

	return streamParse(f, resultsLimit, MaxWholeFileBytes)
}

// readError turns a file I/O error into a PATH-FREE message (CODEX-004). An
// os.PathError carries the raw path, which on some platforms can hold control
// characters; its underlying .Err (e.g. "no such file or directory") names the
// cause without the path. The caller already names the file safely.
func readError(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) && pe.Err != nil {
		return fmt.Errorf("cannot read the file: %v", pe.Err)
	}
	return fmt.Errorf("cannot read the file: %v", err)
}

// utf8BOM is the UTF-8 byte-order mark some tools (notably .NET) write at the
// start of a file.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// xmlEncodingRE extracts the encoding attribute's value. It is applied ONLY to
// the leading XML declaration (not the whole file), so an encoding="..." string
// inside a comment or CDATA payload is never mistaken for the document's encoding
// (CLAUDE-001 / CODEX-005). See encodingFromInst in junitxml_stream.go.
var xmlEncodingRE = regexp.MustCompile(`(?i)\bencoding\s*=\s*["']([^"']+)["']`)

// Parse reads JUnit XML from the in-memory data, with no size limit. It goes
// through the same single-pass streaming reader ParseFile uses (ENH-268):
// streamParse validates the document (UTF-8, a single root, nesting, the prolog
// rules, no entity declaration) and builds the Report in one pass. It returns an
// error for a non-UTF-8 file, malformed XML (including more than one root or text
// outside the root), a missing JUnit root, over-depth nesting, or an entity
// declaration.
func Parse(data []byte) (*Report, error) {
	return streamParse(bytes.NewReader(data), noByteLimit, noByteLimit)
}

// isXMLSpace reports whether b is XML white space (the characters that may
// separate "DOCTYPE" from the document type name).
func isXMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// --- internal XML binding types ---

type xmlTestsuites struct {
	XMLName xml.Name       `xml:"testsuites"`
	Suites  []xmlTestsuite `xml:"testsuite"`
}

// xmlTestsuite captures its children (nested suites and test cases) in document
// order via a custom unmarshaller, so the interleaving of direct test cases and
// nested suites is preserved (CODEX-003 / Decision 9).
type xmlTestsuite struct {
	Name      string
	Timestamp string
	children  []xmlChild
}

type xmlChild struct {
	suite *xmlTestsuite
	tc    *xmlTestcase
}

// UnmarshalXML reads the suite's attributes and then its children in order,
// keeping each <testsuite> and <testcase> in the sequence it appears. Other
// elements (including suite-level <properties>) are skipped.
func (s *xmlTestsuite) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	for _, a := range start.Attr {
		switch a.Name.Local {
		case "name":
			s.Name = a.Value
		case "timestamp":
			s.Timestamp = a.Value
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "testsuite":
				sub := &xmlTestsuite{}
				if err := d.DecodeElement(sub, &t); err != nil {
					return err
				}
				s.children = append(s.children, xmlChild{suite: sub})
			case "testcase":
				tc := &xmlTestcase{}
				if err := d.DecodeElement(tc, &t); err != nil {
					return err
				}
				s.children = append(s.children, xmlChild{tc: tc})
			default:
				if err := d.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if t.Name.Local == start.Name.Local {
				return nil
			}
		}
	}
}

type xmlTestcase struct {
	Name       string        `xml:"name,attr"`
	Classname  string        `xml:"classname,attr"`
	Properties []xmlProperty `xml:"properties>property"`
	Failure    *xmlMarker    `xml:"failure"`
	Error      *xmlMarker    `xml:"error"`
	Skipped    *xmlMarker    `xml:"skipped"`
}

type xmlProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type xmlMarker struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

// The converters build their results with composite literals and local slices
// only -- no `value.Field = ...` assignments. Building by composite literal keeps
// the package out of the ADR-024 effect guard's global field-name taint set
// (internal/testcase/adr024_effect_guard_test.go): a struct-field write whose
// right-hand side reads a commonly-named field can seed that guard's module-wide
// field taint and surface as a false positive on unrelated code.

func convertSuites(in []xmlTestsuite) []Suite {
	if len(in) == 0 {
		return nil
	}
	out := make([]Suite, 0, len(in))
	for i := range in {
		out = append(out, convertSuite(&in[i]))
	}
	return out
}

func convertSuite(s *xmlTestsuite) Suite {
	var children []SuiteChild
	for _, ch := range s.children {
		switch {
		case ch.suite != nil:
			sub := convertSuite(ch.suite)
			children = append(children, SuiteChild{Suite: &sub})
		case ch.tc != nil:
			c := convertCase(*ch.tc)
			children = append(children, SuiteChild{Case: &c})
		}
	}
	return Suite{
		Name:      s.Name,
		Timestamp: strings.TrimSpace(s.Timestamp),
		Children:  children,
	}
}

func convertCase(c xmlTestcase) Case {
	var props []Property
	for _, p := range c.Properties {
		props = append(props, Property{Name: p.Name, Value: p.Value})
	}
	return Case{
		Name:       c.Name,
		Classname:  c.Classname,
		Properties: props,
		Failure:    convertMarker(c.Failure),
		Error:      convertMarker(c.Error),
		Skipped:    convertMarker(c.Skipped),
	}
}

func convertMarker(m *xmlMarker) *Marker {
	if m == nil {
		return nil
	}
	return &Marker{Message: m.Message, Text: m.Text}
}
