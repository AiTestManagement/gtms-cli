package junitxml

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

// This file holds the BUG-250 tests: the streaming UTF-8 reader must hand the
// caller exactly the bytes it was given whatever the slice length (so a multibyte
// character split while handing out is not then rejected as invalid), while still
// refusing genuinely invalid UTF-8. The bytes of every non-ASCII character are
// written as byte literals -- the repo text stays ASCII.
//
// The three characters, each a different UTF-8 width:
//
//	char2 = U+00E9  (c3 a9)        -- 2 bytes
//	char3 = U+2550  (e2 95 90)     -- 3 bytes, the box-drawing char from the report
//	char4 = U+1F600 (f0 9f 98 80)  -- 4 bytes
var (
	char2 = []byte{0xC3, 0xA9}
	char3 = []byte{0xE2, 0x95, 0x90}
	char4 = []byte{0xF0, 0x9F, 0x98, 0x80}
)

// cappedReader returns at most capN bytes of data per Read, then io.EOF. It models
// a source that splits its reads at a fixed size, independent of the slice the
// caller (the utf8Reader's 8192-byte tmp) offers.
type cappedReader struct {
	data []byte
	i    int
	capN int
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.i >= len(c.data) {
		return 0, io.EOF
	}
	end := c.i + c.capN
	if end > len(c.data) {
		end = len(c.data)
	}
	n := copy(p, c.data[c.i:end])
	c.i += n
	return n, nil
}

// readAllWithSlice reads u to EOF using a caller buffer of exactly sliceLen bytes,
// returning every byte handed out, in order.
func readAllWithSlice(t *testing.T, u *utf8Reader, sliceLen int) []byte {
	t.Helper()
	var out []byte
	buf := make([]byte, sliceLen)
	for {
		n, err := u.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("Read returned %v", err)
		}
	}
}

// TestUTF8Reader_HandsOutExactBytes_AllSlicesAndSplits covers BUG-250 AC3: the
// reader gives out exactly the bytes it was given, in order, for caller slices of
// 1, 2, 3, 7 and 4096 bytes and however the source splits its reads -- no byte
// dropped, changed or added, no error. The input carries 2-, 3- and 4-byte
// characters at many offsets (ASCII padding of varying length before each group),
// so the fixed-size caller and source reads sweep their cut points across every
// character.
func TestUTF8Reader_HandsOutExactBytes_AllSlicesAndSplits(t *testing.T) {
	var input []byte
	for i := 0; i < 60; i++ {
		input = append(input, bytes.Repeat([]byte("x"), i%7)...)
		input = append(input, char2...)
		input = append(input, char3...)
		input = append(input, char4...)
	}

	sizes := []int{1, 2, 3, 7, 4096}
	for _, sliceLen := range sizes {
		for _, srcCap := range sizes {
			t.Run(fmt.Sprintf("slice=%d/srcCap=%d", sliceLen, srcCap), func(t *testing.T) {
				u := &utf8Reader{src: &cappedReader{data: input, capN: srcCap}}
				got := readAllWithSlice(t, u, sliceLen)
				if !bytes.Equal(got, input) {
					t.Fatalf("output != input\n got %x\nwant %x", got, input)
				}
			})
		}
	}
}

// junitWithConsole builds a valid single-<testsuite> file whose <system-out>
// payload is exactly payload, with no bytes of its own added inside the payload.
func junitWithConsole(payload []byte) []byte {
	head := []byte(`<testsuite name="s"><testcase name="t"><system-out>`)
	tail := []byte(`</system-out></testcase></testsuite>`)
	out := make([]byte, 0, len(head)+len(payload)+len(tail))
	out = append(out, head...)
	out = append(out, payload...)
	out = append(out, tail...)
	return out
}

// buildCharAtOffset builds a valid JUnit file in which char begins at byte offset
// off of the file (bom counted when present). The character sits inside the
// <system-out> element, surrounded by ASCII. Padding is computed from the file as
// built, never a fixed shift.
func buildCharAtOffset(t *testing.T, char []byte, off int, withBOM bool) []byte {
	t.Helper()
	head := []byte(`<testsuite name="s"><testcase name="t"><system-out>`)
	var prefix []byte
	if withBOM {
		prefix = append(prefix, 0xEF, 0xBB, 0xBF)
	}
	prefix = append(prefix, head...)
	if off < len(prefix) {
		t.Fatalf("offset %d is before the end of the head (%d bytes)", off, len(prefix))
	}
	payloadPad := off - len(prefix) // ASCII 'x' before the character
	payload := make([]byte, 0, payloadPad+len(char)+3000)
	payload = append(payload, bytes.Repeat([]byte("x"), payloadPad)...)
	payload = append(payload, char...)
	payload = append(payload, bytes.Repeat([]byte("x"), 3000)...)

	tail := []byte(`</system-out></testcase></testsuite>`)
	var file []byte
	if withBOM {
		file = append(file, 0xEF, 0xBB, 0xBF)
	}
	file = append(file, head...)
	file = append(file, payload...)
	file = append(file, tail...)

	// Prove the character sits exactly at off.
	if !bytes.Equal(file[off:off+len(char)], char) {
		t.Fatalf("character is not at offset %d: file[%d:%d]=%x want %x",
			off, off, off+len(char), file[off:off+len(char)], char)
	}
	return file
}

// bug250Offsets are the offsets AC1 names: around both reader boundaries (8192 and
// 16384) and around 4096 and 12288, where the report saw nothing go wrong.
var bug250Offsets = func() []int {
	var o []int
	for p := 8185; p <= 8195; p++ {
		o = append(o, p)
	}
	for p := 16377; p <= 16387; p++ {
		o = append(o, p)
	}
	for p := 4094; p <= 4098; p++ {
		o = append(o, p)
	}
	for p := 12286; p <= 12290; p++ {
		o = append(o, p)
	}
	return o
}()

// TestParseFile_MultibyteAtBoundaries covers BUG-250 AC1 (no BOM) and AC2 (BOM): a
// 2-, 3- and 4-byte character at each named offset imports through ParseFile. The
// character crosses a reader boundary at some offsets and not at others; all must
// import.
func TestParseFile_MultibyteAtBoundaries(t *testing.T) {
	widths := []struct {
		name string
		char []byte
	}{
		{"2byte", char2},
		{"3byte", char3},
		{"4byte", char4},
	}
	for _, bom := range []bool{false, true} {
		for _, w := range widths {
			for _, off := range bug250Offsets {
				name := fmt.Sprintf("bom=%v/%s/off=%d", bom, w.name, off)
				t.Run(name, func(t *testing.T) {
					dir := t.TempDir()
					file := buildCharAtOffset(t, w.char, off, bom)
					p := writeFile(t, dir, "f.xml", file)
					if _, err := ParseFile(p, MaxFileSizeBytes); err != nil {
						t.Fatalf("valid UTF-8 character at offset %d should import: %v", off, err)
					}
				})
			}
		}
	}
}

// TestUTF8Reader_TrailingIncompleteAtEOFRefused covers the "lead byte with too few
// continuation bytes at the end" case of AC4 at the reader level: a file that ends
// mid-rune (a lead byte with no continuation bytes before EOF) is refused as not
// UTF-8, not silently accepted.
func TestUTF8Reader_TrailingIncompleteAtEOFRefused(t *testing.T) {
	// 'x' then a lone 3-byte lead with nothing after it.
	data := []byte{'x', 0xE2}
	u := &utf8Reader{src: &cappedReader{data: data, capN: 4096}}
	if _, err := io.ReadAll(u); err == nil {
		t.Fatalf("a trailing incomplete multibyte sequence at EOF should be refused")
	}
	if !u.failed {
		t.Fatalf("utf8Reader.failed should be sticky after a trailing-incomplete refusal")
	}
}

// TestParseFile_InvalidUTF8StillRefused covers BUG-250 AC4: invalid UTF-8 is still
// refused with "the file must be UTF-8", nothing written, wherever it falls --
// at a reader boundary, away from one, and inside <system-out>. The invalid forms
// are: a byte that can never appear in UTF-8 (0xFF); a lone continuation byte
// (0x95); a lead byte with too few continuation bytes (0xE2 followed by ASCII);
// and an overlong form (0xC0 0x80).
func TestParseFile_InvalidUTF8StillRefused(t *testing.T) {
	forms := []struct {
		name  string
		bytes []byte
	}{
		{"0xFF", []byte{0xFF}},
		{"lone-continuation", []byte{0x95}},
		{"lead-too-few-continuations", []byte{0xE2, 'y'}},
		{"overlong", []byte{0xC0, 0x80}},
	}
	// Place each at the reader boundary (file byte 8192) and away from it (byte 100).
	// buildInvalidAt puts ASCII padding, then the invalid bytes, then more ASCII,
	// all inside <system-out>.
	buildInvalidAt := func(bad []byte, off int) []byte {
		head := []byte(`<testsuite name="s"><testcase name="t"><system-out>`)
		if off < len(head) {
			off = len(head)
		}
		payload := make([]byte, 0)
		payload = append(payload, bytes.Repeat([]byte("x"), off-len(head))...)
		payload = append(payload, bad...)
		payload = append(payload, bytes.Repeat([]byte("x"), 200)...)
		return junitWithConsole(payload)
	}
	for _, f := range forms {
		for _, off := range []int{100, 8192} {
			t.Run(fmt.Sprintf("%s/off=%d", f.name, off), func(t *testing.T) {
				dir := t.TempDir()
				p := writeFile(t, dir, "bad.xml", buildInvalidAt(f.bytes, off))
				_, err := ParseFile(p, MaxFileSizeBytes)
				if err == nil {
					t.Fatalf("invalid UTF-8 (%s) at offset %d should be refused", f.name, off)
				}
				if !strings.Contains(err.Error(), "the file must be UTF-8") {
					t.Fatalf("want the UTF-8 message, got %q", err.Error())
				}
			})
		}
	}

	// Invalid characters that lie ACROSS the boundary (peer review L1): the lead
	// byte sits before file byte 8192 and the bad byte after it, so a later change
	// to the hand-out cannot make an invalid character at a cut look valid.
	across := []struct {
		name string
		off  int
		bad  []byte
	}{
		// 0xE2 at 8191, then 'y' at 8192 where a continuation byte is needed.
		{"3-byte-lead-then-ascii", 8191, []byte{0xE2, 'y'}},
		// 4-byte lead at 8190, a good second byte at 8191, a bad third at 8192.
		{"4-byte-lead-bad-third", 8190, []byte{0xF0, 0x9F, 'y'}},
	}
	for _, c := range across {
		t.Run("across/"+c.name, func(t *testing.T) {
			content := buildInvalidAt(c.bad, c.off)
			if c.off+len(c.bad) <= 8192 || c.off >= 8192 {
				t.Fatalf("fixture does not straddle byte 8192: off=%d len=%d", c.off, len(c.bad))
			}
			p := writeFile(t, t.TempDir(), "bad.xml", content)
			_, err := ParseFile(p, MaxFileSizeBytes)
			if err == nil || !strings.Contains(err.Error(), "the file must be UTF-8") {
				t.Fatalf("invalid character across byte 8192 (%s) should be refused with the UTF-8 message, got %v", c.name, err)
			}
		})
	}
}
