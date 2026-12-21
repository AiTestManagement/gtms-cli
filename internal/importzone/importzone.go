// Package importzone loads an IANA time zone for `gtms import` using ONLY the zone
// data built into the binary (BUG-248 Decision 9). It never consults the ZONEINFO
// environment variable or the machine's own zone files, so one JUnit file with one
// `import.timezone` setting converts a zone-less suite timestamp to the same UTC
// instant on every machine, and Windows needs nothing installed.
//
// Go's standard loader (time.LoadLocation) consults ZONEINFO and the system zone
// files BEFORE any built-in copy, and importing time/tzdata only appends the
// embedded data as a last resort. Neither gives Decision 9. So this package embeds
// its own copy of the IANA database (zoneinfo.zip, the same artefact Go ships in
// $GOROOT/lib/time) and reads the named zone's TZif bytes directly, handing them to
// time.LoadLocationFromTZData -- which takes raw bytes and so touches no file and no
// environment variable.
package importzone

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// zoneZip is the IANA database baked into the binary at compile time. It is a copy
// of $GOROOT/lib/time/zoneinfo.zip, pinned binary in .gitattributes so a Windows
// checkout cannot mangle it. go:embed snapshots the file into gtms.exe when it is
// built, so updating the zone rules means rebuilding with a refreshed copy.
//
//go:embed zoneinfo.zip
var zoneZip []byte

// ErrUnknownZone is returned when name is not an exact entry in the embedded data.
// The letter case must match (the IANA names are case-sensitive), so "europe/london"
// and "Local" are unknown, as is any name that is not a real zone.
var ErrUnknownZone = errors.New("unknown time zone")

var (
	readerOnce sync.Once
	reader     *zip.Reader
	readerErr  error
)

// zipReader returns the embedded archive's reader, opened once and reused.
func zipReader() (*zip.Reader, error) {
	readerOnce.Do(func() {
		reader, readerErr = zip.NewReader(bytes.NewReader(zoneZip), int64(len(zoneZip)))
	})
	return reader, readerErr
}

// Load returns the IANA zone named, using only the embedded data. "UTC" is answered
// directly as time.UTC (deterministic, no daylight saving). Any other name is looked
// up as an exact-case entry in the embedded archive; a name that is not present
// returns ErrUnknownZone.
func Load(name string) (*time.Location, error) {
	if name == "UTC" {
		return time.UTC, nil
	}
	data, err := rawTZData(name)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocationFromTZData(name, data)
	if err != nil {
		return nil, fmt.Errorf("time zone %q: %w", name, err)
	}
	return loc, nil
}

// rawTZData returns the TZif bytes of the named zone from the embedded archive, or
// ErrUnknownZone when there is no exact-case entry for it. It is the single point
// that reads the built-in data, so tests can use it to build a deliberately
// mislabelled zone and prove that Load ignores the machine's own zone data.
func rawTZData(name string) ([]byte, error) {
	zr, err := zipReader()
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, oerr := f.Open()
		if oerr != nil {
			return nil, oerr
		}
		defer rc.Close()
		data, rerr := io.ReadAll(rc)
		if rerr != nil {
			return nil, rerr
		}
		return data, nil
	}
	return nil, ErrUnknownZone
}
