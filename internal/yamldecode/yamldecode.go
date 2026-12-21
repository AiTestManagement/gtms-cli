// Package yamldecode is the single guarded gateway for every YAML decode in shipped
// GTMS code (BUG-270 Decision 2). yaml.v3 v3.0.1 panics -- it does not error -- on a
// typed decode of a mapping that holds a merge key (<<) beside a key that is a list or a
// map. BUG-268 guarded only the result file and its kept copy, in five hand-copied
// recover blocks. This package holds the one guarded form of each of the three ways GTMS
// decodes YAML, and every decode in internal/ and cmd/ goes through it; a source-reading
// test (guard_test.go) fails if any file outside this package decodes YAML directly.
//
// The guard turns a caught panic into an ordinary error (*PanicError) whose text is the
// fixed plain string "the YAML could not be decoded" -- never the panic value, a Go type
// name or a stack (BUG-270 Decision 4 / AC6). An ordinary decoder error is passed through
// unchanged, and io.EOF is returned unwrapped, so a caller that counts documents by
// comparing with io.EOF (internal/reader/runview.go) keeps working and a caller that
// pins the library's own wording (internal/evidence, AC8) stays byte-for-byte. Strict
// field checking is preserved through the decoder's KnownFields, and a type's own
// UnmarshalYAML still runs.
//
// The library is NOT replaced (BUG-270 Decision 5): a newer fork does not panic here but
// puts the panic's own words into its error, which BUG-268 Decision 6 forbids.
package yamldecode

import (
	"errors"
	"io"
	"reflect"

	"gopkg.in/yaml.v3"
)

// PanicError is a decoder panic caught by one of the guarded forms. A caller that must
// tell a caught panic from an ordinary decoder error -- the reader's older-wording
// helper (internal/evidence.legacyRefusalReasonSafe, BUG-268 Decision 7) is the one that
// does -- checks with IsPanic. Its message carries none of the panic value, a Go type
// name or a stack.
type PanicError struct{}

func (*PanicError) Error() string { return "the YAML could not be decoded" }

// IsPanic reports whether err is, or wraps, a caught decoder panic from this package.
func IsPanic(err error) bool {
	var p *PanicError
	return errors.As(err, &p)
}

// Unmarshal is yaml.Unmarshal with a recover guard. It returns the decoder's own error
// unchanged and a *PanicError on a caught panic. On a caught panic -- whether this call's
// own recover fires, or a nested custom UnmarshalYAML caught the panic in DecodeNode and
// handed the *PanicError back (yaml.v3 returns a type's UnmarshalYAML error unchanged, so
// IsPanic still sees it here) -- the pointee is reset to its zero value, so no half-filled
// value is handed back (BUG-270 Decision 2). On an ordinary error v is left exactly as
// yaml.Unmarshal left it.
func Unmarshal(data []byte, v interface{}) (err error) {
	defer func() {
		if r := recover(); r != nil {
			zeroPointee(v)
			err = &PanicError{}
		}
	}()
	err = yaml.Unmarshal(data, v)
	if IsPanic(err) {
		zeroPointee(v)
	}
	return err
}

// DecodeNode is (*yaml.Node).Decode with a recover guard. Same error contract as
// Unmarshal, including the nested-panic reset.
func DecodeNode(n *yaml.Node, v interface{}) (err error) {
	defer func() {
		if r := recover(); r != nil {
			zeroPointee(v)
			err = &PanicError{}
		}
	}()
	err = n.Decode(v)
	if IsPanic(err) {
		zeroPointee(v)
	}
	return err
}

// Decoder wraps *yaml.Decoder so a decoder panic cannot escape. It keeps the document
// count (several Decode calls read several documents) and the io.EOF end-of-stream
// signal, which Decode returns unchanged. KnownFields toggles strict field checking
// exactly as the library's does.
type Decoder struct {
	dec *yaml.Decoder
}

// NewDecoder returns a guarded decoder reading from r, mirroring yaml.NewDecoder.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{dec: yaml.NewDecoder(r)}
}

// KnownFields enables or disables strict unknown-field rejection, exactly as
// (*yaml.Decoder).KnownFields does.
func (d *Decoder) KnownFields(enable bool) {
	d.dec.KnownFields(enable)
}

// Decode reads the next document with a recover guard. It returns io.EOF unchanged at
// end of stream, the decoder's own error unchanged, and a *PanicError on a caught panic
// (pointee reset to zero in that case).
func (d *Decoder) Decode(v interface{}) (err error) {
	defer func() {
		if r := recover(); r != nil {
			zeroPointee(v)
			err = &PanicError{}
		}
	}()
	err = d.dec.Decode(v)
	if IsPanic(err) {
		zeroPointee(v)
	}
	return err
}

// zeroPointee resets the value a non-nil pointer points at to its zero value, so a
// caught panic hands back no half-filled value. A nil or non-pointer v is left alone.
func zeroPointee(v interface{}) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return
	}
	el := rv.Elem()
	if el.CanSet() {
		el.Set(reflect.Zero(el.Type()))
	}
}
