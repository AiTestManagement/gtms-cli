package importzone

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// convert reads the wall-clock time (no zone) in loc and returns the UTC instant.
func convert(t *testing.T, loc *time.Location, wall string) string {
	t.Helper()
	w, err := time.Parse("2006-01-02T15:04:05", wall)
	if err != nil {
		t.Fatalf("parse wall %q: %v", wall, err)
	}
	return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, loc).
		UTC().Format(time.RFC3339)
}

func TestLoad_Conversions(t *testing.T) {
	lon, err := Load("Europe/London")
	if err != nil {
		t.Fatalf("load Europe/London: %v", err)
	}
	if got := convert(t, lon, "2026-12-02T17:47:58"); got != "2026-12-02T17:47:58Z" {
		t.Errorf("London winter = %q, want 2026-12-02T17:47:58Z", got)
	}
	if got := convert(t, lon, "2026-07-02T17:47:58"); got != "2026-07-02T16:47:58Z" {
		t.Errorf("London summer = %q, want 2026-07-02T16:47:58Z", got)
	}

	ny, err := Load("America/New_York")
	if err != nil {
		t.Fatalf("load America/New_York: %v", err)
	}
	if got := convert(t, ny, "2026-11-21T09:30:00"); got != "2026-11-21T14:30:00Z" {
		t.Errorf("New York = %q, want 2026-11-21T14:30:00Z", got)
	}

	utc, err := Load("UTC")
	if err != nil {
		t.Fatalf("load UTC: %v", err)
	}
	if utc != time.UTC {
		t.Errorf("UTC should be time.UTC")
	}
}

func TestLoad_UnknownAndWrongCaseAndLocalRejected(t *testing.T) {
	for _, name := range []string{"Europe/Atlantis", "europe/london", "Local"} {
		if _, err := Load(name); !errors.Is(err, ErrUnknownZone) {
			t.Errorf("Load(%q) err = %v, want ErrUnknownZone", name, err)
		}
	}
}

// TestLoad_IgnoresZONEINFO is the AC17 core: the conversion is the same whatever
// ZONEINFO is -- unset, a folder that does not exist, a file that is not zone data,
// and a folder holding zone data for Europe/London that says something different.
// Load reads only the built-in data, so none of these change its result.
func TestLoad_IgnoresZONEINFO(t *testing.T) {
	const wall = "2026-07-02T17:47:58"
	const want = "2026-07-02T16:47:58Z"

	// A directory whose Europe/London is really Asia/Tokyo's data (a conflicting
	// source). Prove the data is genuinely different: loaded directly it is not the
	// real London offset.
	tokyo, err := rawTZData("Asia/Tokyo")
	if err != nil {
		t.Fatalf("rawTZData(Asia/Tokyo): %v", err)
	}
	fakeDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeDir, "Europe"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "Europe", "London"), tokyo, 0o644); err != nil {
		t.Fatalf("write fake London: %v", err)
	}
	if fake, ferr := time.LoadLocationFromTZData("Europe/London", tokyo); ferr == nil {
		if convert(t, fake, wall) == want {
			t.Fatal("the conflicting zone data is not actually different; the test cannot prove invariance")
		}
	}

	junk := filepath.Join(t.TempDir(), "junk.zip")
	if err := os.WriteFile(junk, []byte("not zone data"), 0o644); err != nil {
		t.Fatalf("write junk: %v", err)
	}

	for _, zi := range []struct {
		label string
		set   bool
		value string
	}{
		{"unset", false, ""},
		{"missing folder", true, filepath.Join(t.TempDir(), "no-such-folder")},
		{"junk file", true, junk},
		{"conflicting data", true, fakeDir},
	} {
		t.Run(zi.label, func(t *testing.T) {
			if zi.set {
				t.Setenv("ZONEINFO", zi.value)
			} else {
				t.Setenv("ZONEINFO", "")
				os.Unsetenv("ZONEINFO")
			}
			loc, err := Load("Europe/London")
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := convert(t, loc, wall); got != want {
				t.Errorf("ZONEINFO=%s: conversion = %q, want %q", zi.label, got, want)
			}
		})
	}
}

// TestLoad_IgnoresTZ: the process's own time zone (TZ) must not leak into the
// conversion.
func TestLoad_IgnoresTZ(t *testing.T) {
	const wall = "2026-07-02T17:47:58"
	const want = "2026-07-02T16:47:58Z"
	for _, tz := range []string{"Asia/Tokyo", "UTC", "America/New_York"} {
		t.Run(tz, func(t *testing.T) {
			t.Setenv("TZ", tz)
			loc, err := Load("Europe/London")
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := convert(t, loc, wall); got != want {
				t.Errorf("TZ=%s: conversion = %q, want %q", tz, got, want)
			}
		})
	}
}
