package yamldecode

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// crashBytes is the BUG-270 shape: a mapping with a list key beside a merge key. A typed
// decode of it panics in yaml.v3 v3.0.1 ("hash of unhashable type []interface {}").
var crashBytes = []byte("[a]: 1\n<<: {x: 1}\n")

// bannedTokens must never appear in a surfaced message (BUG-270 AC1/AC6).
var bannedTokens = []string{"panic", "goroutine", "runtime error", "unhashable", "fatal error", "stack overflow"}

func assertPanicError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a caught-panic error, got nil (the shape did not panic -- fix the fixture)")
	}
	if !IsPanic(err) {
		t.Fatalf("IsPanic = false for %q; a caught panic must be distinguishable", err.Error())
	}
	if err.Error() != "the YAML could not be decoded" {
		t.Fatalf("panic message = %q, want the fixed plain text", err.Error())
	}
	for _, bad := range bannedTokens {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("panic message %q carries banned token %q", err.Error(), bad)
		}
	}
}

func TestUnmarshal_PanicBecomesError(t *testing.T) {
	var m map[string]interface{}
	assertPanicError(t, Unmarshal(crashBytes, &m))
	if m != nil {
		t.Fatalf("on a caught panic the pointee must be zeroed, got %v", m)
	}
}

func TestDecodeNode_PanicBecomesError(t *testing.T) {
	var node yaml.Node
	if err := Unmarshal(crashBytes, &node); err != nil {
		t.Fatalf("decoding into a raw node must not panic or error: %v", err)
	}
	var m map[string]interface{}
	assertPanicError(t, DecodeNode(&node, &m))
	if m != nil {
		t.Fatalf("on a caught panic the pointee must be zeroed, got %v", m)
	}
}

func TestDecoder_PanicBecomesError(t *testing.T) {
	var m map[string]interface{}
	assertPanicError(t, NewDecoder(bytes.NewReader(crashBytes)).Decode(&m))
}

func TestUnmarshal_OrdinaryErrorPassesThroughUnchanged(t *testing.T) {
	bad := []byte("key: [unclosed\n")
	var m map[string]interface{}
	got := Unmarshal(bad, &m)
	if got == nil {
		t.Fatal("expected an ordinary YAML error")
	}
	if IsPanic(got) {
		t.Fatalf("an ordinary YAML error must not report as a panic: %q", got.Error())
	}
	var want map[string]interface{}
	wantErr := yaml.Unmarshal(bad, &want)
	if got.Error() != wantErr.Error() {
		t.Fatalf("error wording changed: got %q, want %q (library error must pass through unchanged)", got.Error(), wantErr.Error())
	}
}

func TestUnmarshal_EmptyDocumentNoErrorNoValue(t *testing.T) {
	for _, in := range []string{"", "   \n", "# comment only\n", "null\n", "~\n", "---\n"} {
		var m map[string]interface{}
		if err := Unmarshal([]byte(in), &m); err != nil {
			t.Fatalf("empty document %q: unexpected error %v", in, err)
		}
		if m != nil {
			t.Fatalf("empty document %q: expected nil value, got %v", in, m)
		}
	}
}

func TestDecoder_EOFPassesThroughUnwrapped(t *testing.T) {
	dec := NewDecoder(bytes.NewReader([]byte("a: 1\n")))
	var first map[string]interface{}
	if err := dec.Decode(&first); err != nil {
		t.Fatalf("first document: %v", err)
	}
	var extra interface{}
	err := dec.Decode(&extra)
	if err != io.EOF { //nolint:errorlint // the contract is the untouched io.EOF sentinel
		t.Fatalf("second Decode = %v, want the untouched io.EOF sentinel", err)
	}
	if !errors.Is(err, io.EOF) {
		t.Fatalf("errors.Is(io.EOF) must hold")
	}
}

func TestDecoder_KnownFieldsStillStrict(t *testing.T) {
	type small struct {
		A int `yaml:"a"`
	}
	dec := NewDecoder(bytes.NewReader([]byte("a: 1\nunknown: 2\n")))
	dec.KnownFields(true)
	var s small
	err := dec.Decode(&s)
	if err == nil {
		t.Fatal("strict decode must reject an unknown field")
	}
	if IsPanic(err) {
		t.Fatalf("a strict-field rejection is not a panic: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("strict error should name the unknown field: %q", err.Error())
	}
}

// crashInner is a field type whose own UnmarshalYAML decodes the node through DecodeNode,
// which returns a *PanicError for the crash shape. It lets a test drive a NESTED caught
// panic: yaml.v3 calls this UnmarshalYAML while decoding the outer value.
type crashInner struct{ seen bool }

func (c *crashInner) UnmarshalYAML(n *yaml.Node) error {
	c.seen = true
	var m map[string]interface{}
	return DecodeNode(n, &m) // *PanicError on the crash shape
}

type crashOuter struct {
	A string     `yaml:"a"`
	B crashInner `yaml:"b"`
}

// TestNestedCaughtPanic_ZeroesOuterAndConfirmsYamlV3 proves Decision 2 for the nested case:
// a custom UnmarshalYAML fills part of the outer value and then hands a *PanicError up from
// DecodeNode. The outer value must be zero after Unmarshal, DecodeNode and Decoder.Decode.
// It also CONFIRMS (not by assumption) that yaml.v3 returns a type's UnmarshalYAML error
// unchanged, so IsPanic sees the *PanicError at the outer call.
func TestNestedCaughtPanic_ZeroesOuterAndConfirmsYamlV3(t *testing.T) {
	// b holds the crash shape; a is filled first so a leak would be visible.
	doc := []byte("a: hello\nb:\n  [x]: 1\n  <<: {y: 1}\n")

	// Confirmation: a bare yaml.Unmarshal into an outer whose inner UnmarshalYAML returns a
	// *PanicError must hand that exact error back (errors.As finds it). If yaml.v3 wrapped or
	// swallowed it, this fails and the message reports what it did instead.
	var probe crashOuter
	rawErr := yaml.Unmarshal(doc, &probe)
	if !probe.B.seen {
		t.Fatal("precondition: the inner UnmarshalYAML was never called")
	}
	if !IsPanic(rawErr) {
		t.Fatalf("yaml.v3 did NOT hand the inner UnmarshalYAML error back unchanged: IsPanic=false, err=%#v (%v). "+
			"Decision 2's nested-reset relies on yaml.v3 returning the error unchanged.", rawErr, rawErr)
	}
	t.Log("confirmed: yaml.v3 returns a type's UnmarshalYAML error unchanged (the *PanicError reaches the outer call)")

	wantZero := crashOuter{}

	var viaUnmarshal crashOuter
	if err := Unmarshal(doc, &viaUnmarshal); !IsPanic(err) {
		t.Fatalf("Unmarshal: expected a caught-panic error, got %v", err)
	}
	viaUnmarshal.B.seen = false // the call-tracking flag is not part of "the value"; ignore it
	if viaUnmarshal != wantZero {
		t.Fatalf("Unmarshal: outer not zeroed after a nested caught panic: %+v", viaUnmarshal)
	}

	var node yaml.Node
	if err := Unmarshal(doc, &node); err != nil {
		t.Fatalf("building the node must not fail: %v", err)
	}
	var viaNode crashOuter
	if err := DecodeNode(&node, &viaNode); !IsPanic(err) {
		t.Fatalf("DecodeNode: expected a caught-panic error, got %v", err)
	}
	viaNode.B.seen = false
	if viaNode != wantZero {
		t.Fatalf("DecodeNode: outer not zeroed after a nested caught panic: %+v", viaNode)
	}

	var viaDecoder crashOuter
	if err := NewDecoder(bytes.NewReader(doc)).Decode(&viaDecoder); !IsPanic(err) {
		t.Fatalf("Decoder.Decode: expected a caught-panic error, got %v", err)
	}
	viaDecoder.B.seen = false
	if viaDecoder != wantZero {
		t.Fatalf("Decoder.Decode: outer not zeroed after a nested caught panic: %+v", viaDecoder)
	}
}

// TestBUG270_AC9_AnchorContainsItself pins that the guarded decode still surfaces the
// yaml.v3 self-referential-anchor error unchanged (not swallowed, not a caught panic). The
// cycle only fires when the aliased node is traversed, so this decodes into a generic map.
func TestBUG270_AC9_AnchorContainsItself(t *testing.T) {
	data := []byte("a: &x\n  b: *x\n")
	var m map[string]interface{}
	err := Unmarshal(data, &m)
	if err == nil {
		t.Fatal("a self-referential anchor must still be an error")
	}
	if IsPanic(err) {
		t.Fatalf("a self-referential anchor is a library error, not a caught panic: %q", err)
	}
	if !strings.Contains(err.Error(), "contains itself") {
		t.Fatalf("message changed from today's library wording: %q", err.Error())
	}
}

func TestIsPanic_IgnoresNilAndOrdinary(t *testing.T) {
	if IsPanic(nil) {
		t.Fatal("IsPanic(nil) must be false")
	}
	if IsPanic(errors.New("plain")) {
		t.Fatal("IsPanic of a plain error must be false")
	}
}
