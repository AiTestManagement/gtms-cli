// Package importjunit records the results in a JUnit XML file as finished-execute
// result records, for `gtms import` (ENH-241). It owns all of the import's
// business logic: finding the test case ID in each test, mapping the file's
// outcomes to GTMS results, building the one-line summary, resolving the time a
// test ran, and writing the three records transactionally. The CLI layer
// (internal/cli/import.go) only parses flags, calls Run, and formats the summary.
//
// An import is NOT an execution (ADR-026): it runs no adapter, test file or
// runner. It writes exactly what a finished `gtms execute` writes, under adapter
// "import-junit", so every reader sees an ordinary result.
package importjunit

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/junitxml"
	"github.com/aitestmanagement/gtms-cli/internal/result"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
)

// AdapterName is the adapter recorded on every imported result (ENH-241
// Decision 3). It is a label, not a registered adapter -- the import runs nothing.
const AdapterName = "import-junit"

// idPattern matches a bare test case ID ignoring letter case. The whole-match
// boundary rule (Decision 5) is applied separately in findIDs.
var idPattern = regexp.MustCompile(`(?i)tc-[0-9a-f]{8}`)

// isASCIIAlnum reports whether b is an ASCII letter or digit (the boundary
// characters that disqualify a surrounding match, Decision 5).
func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// findIDs returns the distinct lower-cased test case IDs embedded in s, matched
// as whole tokens (Decision 5): the character immediately before and after a
// match, where present, must not be an ASCII letter or digit. So an ID inside a
// longer alphanumeric run is not a match, but one bounded by punctuation is.
func findIDs(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, loc := range idPattern.FindAllStringIndex(s, -1) {
		start, end := loc[0], loc[1]
		if start > 0 && isASCIIAlnum(s[start-1]) {
			continue
		}
		if end < len(s) && isASCIIAlnum(s[end]) {
			continue
		}
		id := strings.ToLower(s[start:end])
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// extractCaseIDs returns the distinct IDs for one test, following the Decision 5
// ladder: when a property is named for the framework, look only in that property
// (matched exactly), falling back to the test's name if it holds none; when no
// property is named, look across every property, then the name. Suite properties
// never count (they are not on the Case). The returned slice is the set found at
// the first stage that yields any; >=2 distinct IDs means the test is ambiguous.
func extractCaseIDs(c junitxml.Case, namedProp string, hasNamed bool) []string {
	if hasNamed {
		var ids []string
		seen := map[string]bool{}
		for _, p := range c.Properties {
			if p.Name != namedProp {
				continue
			}
			for _, id := range findIDs(p.Value) {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		if len(ids) > 0 {
			return ids
		}
		return findIDs(c.Name)
	}

	var ids []string
	seen := map[string]bool{}
	for _, p := range c.Properties {
		for _, id := range findIDs(p.Value) {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		return ids
	}
	return findIDs(c.Name)
}

// caseOutcome maps one <testcase> to a GTMS result, taking the first that applies
// of failure, error, skipped; otherwise pass (Decision 7).
func caseOutcome(c junitxml.Case) string {
	switch {
	case c.Failure != nil:
		return "fail"
	case c.Error != nil:
		return "error"
	case c.Skipped != nil:
		return "skip"
	default:
		return "pass"
	}
}

// mergeOutcome folds several tests carrying one ID into one result: fail if any
// failed; otherwise error if any was an error; otherwise skip only if all were
// skipped; otherwise pass (Decision 8).
func mergeOutcome(cases []junitxml.Case) string {
	var anyFail, anyError, anySkip, anyPass bool
	for _, c := range cases {
		switch caseOutcome(c) {
		case "fail":
			anyFail = true
		case "error":
			anyError = true
		case "skip":
			anySkip = true
		default:
			anyPass = true
		}
	}
	switch {
	case anyFail:
		return "fail"
	case anyError:
		return "error"
	case anySkip && !anyPass:
		return "skip"
	default:
		return "pass"
	}
}

// firstNonBlankLine returns the first line of s that is not blank, trimmed of
// surrounding spaces. Lines end at LF or CRLF (XML normalises CRLF to LF in
// element text; a stray trailing CR is stripped here too). Returns "" when every
// line is blank.
func firstNonBlankLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSuffix(ln, "\r")
		if t := strings.TrimSpace(ln); t != "" {
			return t
		}
	}
	return ""
}

// buildSummary builds the one-line summary for a result (Decision 9). For a fail,
// error or skip it is the first non-blank line of the deciding test's message
// attribute, else of that element's text; with several tests, the deciding test
// is the first in file order whose own outcome is the merged outcome. When no
// line is found, and for a pass, it is the file's base name. The result is made
// safe (control characters replaced) and capped exactly as an execute caps a
// summary.
func buildSummary(cases []junitxml.Case, outcome, fileBase string) string {
	var marker *junitxml.Marker
	switch outcome {
	case "fail":
		for i := range cases {
			if cases[i].Failure != nil {
				marker = cases[i].Failure
				break
			}
		}
	case "error":
		for i := range cases {
			if cases[i].Error != nil {
				marker = cases[i].Error
				break
			}
		}
	case "skip":
		for i := range cases {
			if cases[i].Skipped != nil {
				marker = cases[i].Skipped
				break
			}
		}
	}

	line := ""
	if marker != nil {
		line = firstNonBlankLine(marker.Message)
		if line == "" {
			line = firstNonBlankLine(marker.Text)
		}
	}
	if line == "" {
		line = fileBase
	}
	return result.CapSummary(strings.TrimSpace(sanitizeControl(line)))
}

// sanitizeControl replaces every control character -- C0 (0x00-0x1F), DEL (0x7F)
// and C1 (0x80-0x9F) -- with a single space, so a JUnit file (or its name) cannot
// put a tab, carriage return, escape sequence or other control character into a
// stored record or into the terminal (Decision 3a, AC3g). Surrounding text is
// kept. The replacement character is the PRP's choice.
func sanitizeControl(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// tsKind classifies a suite timestamp (BUG-248 Decision 3, Decision 6).
type tsKind int

const (
	// tsNone: no timestamp, empty/whitespace only, or not a time. Passed over so
	// the next suite outward is looked at.
	tsNone tsKind = iota
	// tsZoned: a full RFC3339 time with a zone. Used as the instant it names.
	tsZoned
	// tsZoneless: YYYY-MM-DDTHH:MM:SS (optionally with a fraction, which is dropped)
	// and nothing after it. Read in the configured zone (import.timezone); needs the
	// setting.
	tsZoneless
)

// suiteTimestamp is a suite timestamp classified for one contributing test: the
// nearest enclosing suite whose timestamp is a time (Decision 6).
type suiteTimestamp struct {
	kind tsKind
	norm string     // tsZoned: whole-second UTC "Z" form
	raw  string     // tsZoneless: the timestamp as written, for messages
	y    int        // tsZoneless: wall-clock components, fraction already dropped
	mo   time.Month // tsZoneless
	d    int        // tsZoneless
	h    int        // tsZoneless
	mi   int        // tsZoneless
	s    int        // tsZoneless
}

// zonelessRE matches a local time with no zone (Decision 3): a date and time to the
// second, an optional fractional second, and nothing after it. A space in place of
// the T is not accepted.
var zonelessRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?$`)

// classifySuiteTimestamp sorts a raw suite timestamp into the three kinds
// (Decision 3, Decision 6). A timestamp with a zone is tried first (ParseSupplied
// rejects a no-zone value). A value matching the no-zone shape whose date/time is a
// real calendar time is tsZoneless; one that is not (e.g. month 13) is tsNone.
// Everything else -- a bare date, a space instead of the T, free text -- is tsNone.
func classifySuiteTimestamp(raw string) suiteTimestamp {
	t := strings.TrimSpace(raw)
	if t == "" {
		return suiteTimestamp{kind: tsNone}
	}
	if norm, err := resulttime.ParseSupplied(t); err == nil {
		return suiteTimestamp{kind: tsZoned, norm: norm}
	}
	if zonelessRE.MatchString(t) {
		secondPrec := t
		if i := strings.IndexByte(t, '.'); i >= 0 {
			secondPrec = t[:i]
		}
		parsed, err := time.Parse("2006-01-02T15:04:05", secondPrec)
		if err != nil {
			return suiteTimestamp{kind: tsNone}
		}
		return suiteTimestamp{
			kind: tsZoneless,
			raw:  t,
			y:    parsed.Year(),
			mo:   parsed.Month(),
			d:    parsed.Day(),
			h:    parsed.Hour(),
			mi:   parsed.Minute(),
			s:    parsed.Second(),
		}
	}
	return suiteTimestamp{kind: tsNone}
}

// countInstants returns how many UTC instants map to the given wall-clock time in
// loc: 0 when it does not exist (the clocks go forward over it), 1 when it is
// unique, 2 when it happens twice (the clocks go back over it). It is independent of
// the instant time.Date would silently pick (Decision 8): for each distinct UTC
// offset in effect near the wall clock, it forms the candidate instant and keeps
// those that render back to the same wall clock in loc.
func countInstants(y int, mo time.Month, d, h, mi, s int, loc *time.Location) int {
	wall := fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d", y, int(mo), d, h, mi, s)
	base := time.Date(y, mo, d, h, mi, s, 0, time.UTC)
	seen := map[int]bool{}
	count := 0
	for _, p := range []time.Time{base.Add(-24 * time.Hour), base, base.Add(24 * time.Hour)} {
		_, off := p.In(loc).Zone()
		if seen[off] {
			continue
		}
		seen[off] = true
		cand := base.Add(-time.Duration(off) * time.Second)
		if cand.In(loc).Format("2006-01-02T15:04:05") == wall {
			count++
		}
	}
	return count
}

// resolveTimeRan resolves the stored time-ran value for one result and whether it
// came from a timestamp with no zone (BUG-248 Decisions 2, 6, 7, 8, 10, 11):
//   - --executed-at when given (already a whole-second UTC "Z"); no suite timestamp
//     is read, so none can cause a refusal.
//   - otherwise the latest of the result's tests' nearest-suite timestamps: a zoned
//     one as its instant; a zone-less one read in loc (the import.timezone zone).
//   - otherwise "" (dated at the import).
//
// A zone-less timestamp with no setting is refused (err), as is one that loc makes
// impossible or double. The refusal fires on the first zone-less contributor in
// document order, whether or not it is the latest (Decision 7). zoneName is used in
// the messages. fromZoneless is true when the chosen latest came from a zone-less
// timestamp read in the configured zone.
func resolveTimeRan(executedAtNorm string, tss []suiteTimestamp, loc *time.Location, zoneName string, haveSetting bool) (value string, datedAtImport bool, fromZoneless bool, err error) {
	if executedAtNorm != "" {
		return executedAtNorm, false, false, nil
	}
	var latest time.Time
	var have, latestFromZoneless bool
	for _, ts := range tss {
		var cand time.Time
		var candFromZoneless bool
		switch ts.kind {
		case tsNone:
			continue
		case tsZoned:
			t, perr := time.Parse(time.RFC3339, ts.norm)
			if perr != nil {
				continue
			}
			cand = t
		case tsZoneless:
			if !haveSetting {
				return "", false, false, fmt.Errorf("the suite timestamp %s has no time zone; pass --executed-at, or set import.timezone in gtms.config", ts.raw)
			}
			switch countInstants(ts.y, ts.mo, ts.d, ts.h, ts.mi, ts.s, loc) {
			case 0:
				return "", false, false, fmt.Errorf("the suite timestamp %s does not exist in %s (the clocks go forward over that hour); pass --executed-at with an offset", ts.raw, zoneName)
			case 2:
				return "", false, false, fmt.Errorf("the suite timestamp %s happens twice in %s (the clocks go back over that hour); pass --executed-at with an offset", ts.raw, zoneName)
			}
			cand = time.Date(ts.y, ts.mo, ts.d, ts.h, ts.mi, ts.s, 0, loc)
			candFromZoneless = true
		}
		if !have || cand.After(latest) {
			latest = cand
			latestFromZoneless = candFromZoneless
			have = true
		}
	}
	if !have {
		return "", true, false, nil
	}
	return latest.UTC().Format(time.RFC3339), false, latestFromZoneless, nil
}
