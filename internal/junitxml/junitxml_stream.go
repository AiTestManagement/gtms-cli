package junitxml

// This file holds the streaming reader for `gtms import` (ENH-268). The import
// reads a JUnit file as a stream, counting only the bytes OUTSIDE complete
// <system-out> and <system-err> elements against the 10 MiB results limit
// (Decisions 1, 3), while a separate 100 MiB whole-file limit bounds the worst
// case (Decision 2). The file is never read whole into memory and no filtered
// copy of it is built (Decision 7 / AC11): ParseFile and Parse both go through
// streamParse, which reads the file ONCE -- a token decoder over a validating
// reader both validates and builds the Report in one pass -- so neither calls
// io.ReadAll or os.ReadFile and there is no check-then-use gap between a
// validating pass and a decoding pass.
//
// Every safety rule the reader enforced before still holds, now on the stream:
// UTF-8 (incrementally, via utf8Reader, because encoding/xml can silently
// substitute U+FFFD for bad bytes), a declared non-UTF-8 encoding, well-formed
// XML, a single root, no text outside the root, the element-nesting-depth limit
// (counted inside skipped content too -- Decision 5 / AC7), no entity
// declaration, and the prolog rules. A leading UTF-8 byte-order mark is still
// accepted (BUG-242).

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// noByteLimit is the limit scanStream/decodeStream use when there is no size
// limit to apply (the in-memory Parse path). It is large enough never to trip on
// real input, and small enough that `counter.n > limit` never overflows.
const noByteLimit = int64(1) << 62

// errWholeFileTooBig and errNotUTF8 are internal sentinels the reader chain
// returns to the decoder; scanStream/decodeStream translate them (and the sticky
// flags on the readers) into the user-facing messages.
var (
	errWholeFileTooBig = errors.New("junitxml: whole-file limit exceeded")
	errNotUTF8         = errors.New("junitxml: not valid UTF-8")
)

// countingReader counts the bytes read from the underlying reader and refuses to
// go past limit (ENH-268 Decision 2, "again while reading"). Exactly limit bytes
// are allowed; one more trips errWholeFileTooBig. After a trip, n is the total
// read so far and exceeded is sticky.
type countingReader struct {
	r        io.Reader
	limit    int64
	n        int64
	exceeded bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	m, err := c.r.Read(p)
	c.n += int64(m)
	if c.n > c.limit {
		c.exceeded = true
		return m, errWholeFileTooBig
	}
	return m, err
}

// utf8Reader passes the underlying byte stream through unchanged while rejecting
// invalid UTF-8 (errNotUTF8). It hands the caller exactly the bytes it was given,
// in order, whatever length of slice the caller reads with (down to one byte), so
// it never caps a hand-out at a character boundary. It holds back only the bytes
// of an incomplete trailing multibyte sequence between reads FROM THE SOURCE, so a
// rune split across two source reads is not mistaken for invalid input. failed is
// sticky.
//
// validated is the heart of the fix for BUG-250: it counts the leading bytes of
// hold that are already confirmed to be complete, valid UTF-8. The invariant is
// that hold[:validated] is complete valid UTF-8 ending on a rune boundary, and
// 0 <= validated <= len(hold). A previous Read may have handed out only part of a
// multibyte rune when the caller's slice was shorter than the valid prefix,
// leaving that rune's continuation bytes at the front of hold. Those bytes are
// already cleared; re-running validPrefix over them would decode a lone
// continuation byte as RuneError and wrongly reject valid input. So validPrefix is
// only ever applied to hold[validated:], which always starts on a rune boundary.
type utf8Reader struct {
	src       io.Reader
	hold      []byte
	validated int
	srcEOF    bool
	failed    bool
}

func (u *utf8Reader) Read(p []byte) (int, error) {
	for {
		// Validate only the bytes not yet validated. hold[:validated] is already
		// confirmed complete valid UTF-8 and must NOT be re-checked (see the type
		// comment): it may begin with the continuation bytes of a rune a previous
		// hand-out split. hold[validated:] always starts on a rune boundary.
		n, invalid, _ := validPrefix(u.hold[u.validated:])
		u.validated += n
		if u.validated > 0 {
			// Hand out whatever fits, verbatim. If the caller's slice is shorter
			// than validated, the remaining validated bytes stay cleared for the
			// next Read -- they are never re-validated.
			k := copy(p, u.hold[:u.validated])
			u.hold = u.hold[k:]
			u.validated -= k
			return k, nil
		}
		if invalid {
			u.failed = true
			return 0, errNotUTF8
		}
		// validated == 0 and not invalid: hold is empty or begins with an
		// incomplete trailing rune. Pull more from the source to complete it.
		if u.srcEOF {
			if len(u.hold) > 0 {
				u.failed = true
				return 0, errNotUTF8
			}
			return 0, io.EOF
		}
		var tmp [8192]byte
		m, err := u.src.Read(tmp[:])
		if m > 0 {
			u.hold = append(u.hold, tmp[:m]...)
		}
		if err == io.EOF {
			u.srcEOF = true
		} else if err != nil {
			return 0, err
		}
	}
}

// validPrefix returns the number of leading bytes of b that form complete, valid
// UTF-8 runes. invalid is true when the byte at that boundary is a genuinely
// invalid encoding; incomplete is true when b ends mid-rune (more bytes may
// complete it).
func validPrefix(b []byte) (n int, invalid, incomplete bool) {
	i := 0
	for i < len(b) {
		if b[i] < utf8.RuneSelf {
			i++
			continue
		}
		if !utf8.FullRune(b[i:]) {
			return i, false, true
		}
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return i, true, false
		}
		i += size
	}
	return i, false, false
}

// newXMLStream builds the reader chain over base and returns a strict XML decoder
// reading from it: base -> countingReader (whole-file limit) -> bufio (for the
// BOM peek) -> BOM strip -> utf8Reader -> decoder. It detects and strips one
// leading UTF-8 BOM (counted towards both limits, since the counter sits below
// it) and refuses a UTF-16/UTF-32 BOM up front. The returned counter and
// utf8Reader let the caller translate a read error into the right message.
func newXMLStream(base io.Reader, wholeLimit int64) (*xml.Decoder, *countingReader, *utf8Reader, int64, error) {
	counter := &countingReader{r: base, limit: wholeLimit}
	br := bufio.NewReader(counter)

	peek, _ := br.Peek(4)
	switch {
	case len(peek) >= 2 && peek[0] == 0xFF && peek[1] == 0xFE,
		len(peek) >= 2 && peek[0] == 0xFE && peek[1] == 0xFF,
		len(peek) >= 4 && peek[0] == 0x00 && peek[1] == 0x00 && peek[2] == 0xFE && peek[3] == 0xFF:
		return nil, nil, nil, 0, fmt.Errorf("the file must be UTF-8, but it looks like UTF-16 or UTF-32")
	}

	var bomLen int64
	if len(peek) >= 3 && peek[0] == utf8BOM[0] && peek[1] == utf8BOM[1] && peek[2] == utf8BOM[2] {
		_, _ = br.Discard(3)
		bomLen = 3
	}

	u := &utf8Reader{src: br}
	dec := xml.NewDecoder(u)
	dec.Strict = true
	dec.CharsetReader = passthroughCharset
	return dec, counter, u, bomLen, nil
}

// validatingReader is an xml.TokenReader that wraps the raw streaming decoder and
// validates every token as it passes -- the ONE place the safety rules run
// (ENH-268). It is the single reader a token decoder reads from to build the
// Report, so validation and report-building share one pass over the file: there
// is no check-then-use gap in which a file that changes between passes could skip
// a check (closes REV-350 CODEX-006 for this path). It walks every token,
// including inside skipped console output, so nesting, UTF-8 and well-formedness
// still apply there (Decision 5 / AC7); detects the root; enforces the prolog
// rules, a single root, no text outside the root, the entity refusal and the
// depth limit; measures the byte range of each complete <system-out>/<system-err>
// element below the root; and refuses as soon as the bytes outside skipped
// elements pass the results limit (Decisions 3, 4, 6). The whole-file limit is
// enforced beneath it by the counting reader.
type validatingReader struct {
	dec          *xml.Decoder
	counter      *countingReader
	u            *utf8Reader
	bomLen       int64
	resultsLimit int64
	wholeLimit   int64

	root           string
	depth          int
	firstToken     bool
	sawDoctype     bool
	skipStartDepth int // -1 == not inside a skipped element
	skipStartOff   int64
	skippedBytes   int64
	failed         error // sticky: the first validation/read error
}

// fail records err as the sticky failure and returns it, so every later Token
// call reports the same error and the token decoder stops.
func (v *validatingReader) fail(err error) (xml.Token, error) {
	v.failed = err
	return nil, err
}

// Token implements xml.TokenReader.
func (v *validatingReader) Token() (xml.Token, error) {
	if v.failed != nil {
		return nil, v.failed
	}
	off := v.dec.InputOffset() // start offset of the token about to be read
	tok, terr := v.dec.Token()
	if terr == io.EOF {
		return nil, io.EOF
	}
	if terr != nil {
		return v.fail(translateReadError(terr, v.counter, v.u, v.wholeLimit))
	}
	wasFirst := v.firstToken
	v.firstToken = false

	switch t := tok.(type) {
	case xml.StartElement:
		if v.depth == 0 {
			if v.root != "" {
				return v.fail(fmt.Errorf("the file is not well-formed XML: it has more than one root element"))
			}
			v.root = t.Name.Local
		} else if v.skipStartDepth == -1 && (t.Name.Local == "system-out" || t.Name.Local == "system-err") {
			// A real element named exactly system-out/system-err, in any namespace,
			// anywhere below the root (Decision 4). The outermost one opens the skip
			// region; a nested console element is covered by it, so the guard keeps
			// us from double-counting.
			v.skipStartDepth = v.depth
			v.skipStartOff = off
		}
		v.depth++
		if v.depth > MaxNestingDepth {
			return v.fail(fmt.Errorf("the file nests elements deeper than the limit of %d", MaxNestingDepth))
		}
	case xml.EndElement:
		v.depth--
		if v.skipStartDepth != -1 && v.depth == v.skipStartDepth {
			v.skippedBytes += v.dec.InputOffset() - v.skipStartOff
			v.skipStartDepth = -1
		}
	case xml.CharData:
		if v.depth == 0 && len(bytes.TrimSpace([]byte(t))) > 0 {
			return v.fail(fmt.Errorf("the file is not well-formed XML: it has character data outside the root element"))
		}
	case xml.ProcInst:
		// The XML declaration (<?xml ...?>) may only be the very first token.
		if strings.EqualFold(t.Target, "xml") {
			if !wasFirst {
				return v.fail(fmt.Errorf("the file is not well-formed XML: the XML declaration must come first"))
			}
			if enc := encodingFromInst(t.Inst); enc != "" && !utf8AllowedEncoding(enc) {
				return v.fail(fmt.Errorf("the file must be UTF-8, but it declares encoding %q", enc))
			}
		}
	case xml.Directive:
		dir := bytes.TrimSpace([]byte(t))
		// Refuse an entity declaration outright (ENH-241 Decision 4).
		if bytes.Contains(bytes.ToUpper(dir), []byte("ENTITY")) {
			return v.fail(fmt.Errorf("the file declares XML entities, which an import does not read"))
		}
		if v.root != "" {
			return v.fail(fmt.Errorf("the file is not well-formed XML: a directive appears after the root element"))
		}
		up := bytes.ToUpper(dir)
		if !(bytes.HasPrefix(up, []byte("DOCTYPE")) && len(dir) > len("DOCTYPE") && isXMLSpace(dir[len("DOCTYPE")])) {
			return v.fail(fmt.Errorf("the file is not well-formed XML: it has an XML directive that is not a supported document-type declaration"))
		}
		if v.sawDoctype {
			return v.fail(fmt.Errorf("the file is not well-formed XML: it has more than one document-type declaration"))
		}
		v.sawDoctype = true
	}

	// Refuse as soon as the bytes outside skipped elements pass the results limit
	// (Decision 6). Only check when NOT inside a skipped element: mid-skip the
	// decoder offset has advanced into console output whose bytes are not yet in
	// skippedBytes, so the kept count is only exact at a skip boundary or outside
	// one. bomLen + InputOffset is the whole-file bytes consumed (the BOM and the
	// declaration count -- Decision 3); minus skippedBytes is the kept count.
	if v.skipStartDepth == -1 && v.bomLen+v.dec.InputOffset()-v.skippedBytes > v.resultsLimit {
		return v.fail(resultsLimitMessage(v.resultsLimit))
	}
	return tok, nil
}

// streamParse validates and builds the Report in a single streaming pass. It
// reads the base reader exactly once (no seek, no second pass): a token decoder
// over the validating reader both drives the validation and unmarshals the
// binding types. <system-out>/<system-err> are ignored by the binding (unknown
// elements are skipped by encoding/xml and by xmlTestsuite.UnmarshalXML), and
// because every skipped token still flows through the validating reader its bytes
// are measured and its content is validated, yet none of it reaches the Report
// (AC11). After the root is decoded the remaining tokens are drained to EOF, so a
// second root, trailing text and the limit checks still run before the Report is
// returned.
func streamParse(base io.Reader, resultsLimit, wholeLimit int64) (*Report, error) {
	dec, counter, u, bomLen, err := newXMLStream(base, wholeLimit)
	if err != nil {
		return nil, err
	}
	vr := &validatingReader{
		dec: dec, counter: counter, u: u, bomLen: bomLen,
		resultsLimit: resultsLimit, wholeLimit: wholeLimit,
		firstToken: true, skipStartDepth: -1,
	}
	td := xml.NewTokenDecoder(vr)

	var report *Report
	for report == nil {
		tok, terr := td.Token()
		if terr == io.EOF {
			return nil, ErrNoJUnitRoot
		}
		if terr != nil {
			return nil, finalErr(terr, vr)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue // prolog token, already validated by vr
		}
		switch se.Name.Local {
		case "testsuites":
			var ts xmlTestsuites
			if derr := td.DecodeElement(&ts, &se); derr != nil {
				return nil, finalErr(derr, vr)
			}
			report = &Report{Suites: convertSuites(ts.Suites)}
		case "testsuite":
			var s xmlTestsuite
			if derr := td.DecodeElement(&s, &se); derr != nil {
				return nil, finalErr(derr, vr)
			}
			report = &Report{Suites: []Suite{convertSuite(&s)}}
		default:
			return nil, ErrNoJUnitRoot
		}
	}

	// Drain the rest so a second root, trailing text and the limit checks run.
	for {
		_, terr := td.Token()
		if terr == io.EOF {
			break
		}
		if terr != nil {
			return nil, finalErr(terr, vr)
		}
	}
	return report, nil
}

// finalErr resolves an error surfaced by the token decoder to the user-facing
// message. A validation failure recorded by the validating reader wins; failing
// that, a whole-file or UTF-8 trip on the chain; otherwise it is a token-decoder
// syntax error the raw decoder did not surface first.
func finalErr(err error, vr *validatingReader) error {
	switch {
	case vr.failed != nil:
		return vr.failed
	case vr.counter != nil && vr.counter.exceeded:
		return wholeFileMessage(vr.wholeLimit)
	case vr.u != nil && vr.u.failed:
		return fmt.Errorf("the file must be UTF-8")
	default:
		return fmt.Errorf("the file is not well-formed XML: %w", err)
	}
}

// translateReadError turns a decoder error into the right user-facing message. It
// reads the sticky flags on the chain's readers first, because the xml decoder may
// transform a reader error into its own syntax error rather than propagate the
// sentinel; errors.Is is a belt-and-braces fallback.
func translateReadError(err error, counter *countingReader, u *utf8Reader, wholeLimit int64) error {
	switch {
	case counter != nil && counter.exceeded:
		return wholeFileMessage(wholeLimit)
	case u != nil && u.failed:
		return fmt.Errorf("the file must be UTF-8")
	case errors.Is(err, errWholeFileTooBig):
		return wholeFileMessage(wholeLimit)
	case errors.Is(err, errNotUTF8):
		return fmt.Errorf("the file must be UTF-8")
	default:
		return fmt.Errorf("the file is not well-formed XML: %w", err)
	}
}

// encodingFromInst returns the encoding named in an XML declaration's instruction
// bytes (the part after "xml" in <?xml ... ?>), or "" when none is named. The
// regexp is applied only to the declaration token, never the whole file, so an
// encoding="..." string inside a comment or CDATA is never mistaken for it
// (CLAUDE-001 / CODEX-005).
func encodingFromInst(inst []byte) string {
	m := xmlEncodingRE.FindSubmatch(inst)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// utf8AllowedEncoding reports whether a declared encoding is one the reader treats
// as UTF-8 compatible.
func utf8AllowedEncoding(enc string) bool {
	lower := strings.ToLower(strings.TrimSpace(enc))
	return lower == "utf-8" || lower == "utf8" || lower == "us-ascii" || lower == "ascii"
}

// resultsLimitMessage is the refusal when the file's bytes outside <system-out>
// and <system-err> exceed the results limit (ENH-268 Decision 6). It names the
// limit and that console output is ignored; the caller (import) names the file.
func resultsLimitMessage(limit int64) error {
	return fmt.Errorf("the file is larger than the %d-byte import limit once <system-out> and <system-err> are ignored", limit)
}

// wholeFileMessage is the refusal when the whole file exceeds the whole-file
// limit (ENH-268 Decision 6). It is deliberately different wording from
// resultsLimitMessage so a reader can tell which limit was hit.
func wholeFileMessage(limit int64) error {
	return fmt.Errorf("the file is larger than the %d-byte limit on the whole file", limit)
}
