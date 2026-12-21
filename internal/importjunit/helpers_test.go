package importjunit

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/importzone"
	"github.com/aitestmanagement/gtms-cli/internal/junitxml"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
)

func TestFindIDs_WholeMatchAndCase(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"tc-a1b2c3d4", []string{"tc-a1b2c3d4"}},
		{"TC-A1B2C3D4", []string{"tc-a1b2c3d4"}},            // any case, used lower
		{"@tc-a1b2c3d4", []string{"tc-a1b2c3d4"}},           // punctuation before
		{"smoke,tc-a1b2c3d4;", []string{"tc-a1b2c3d4"}},     // inside a tag list
		{"tc-a1b2c3d4ef", nil},                              // letter/digit directly after
		{"xtc-a1b2c3d4", nil},                               // letter directly before
		{"tc-a1b2c3g4", nil},                                // not all hex
		{"tc-a1b2c3d4 tc-a1b2c3d4", []string{"tc-a1b2c3d4"}}, // same id twice -> one
		{"a tc-11111111 and tc-22222222", []string{"tc-11111111", "tc-22222222"}},
	}
	for _, c := range cases {
		got := findIDs(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("findIDs(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func propCase(name string, props map[string]string) junitxml.Case {
	c := junitxml.Case{Name: name}
	for k, v := range props {
		c.Properties = append(c.Properties, junitxml.Property{Name: k, Value: v})
	}
	return c
}

func TestExtractCaseIDs_NamedProperty(t *testing.T) {
	c := propCase("some test", map[string]string{"tags": "smoke,tc-a1b2c3d4", "case": "tc-99999999"})
	// With a named property "tags", only that property is read.
	got := extractCaseIDs(c, "tags", true)
	if !reflect.DeepEqual(got, []string{"tc-a1b2c3d4"}) {
		t.Errorf("named-property extract = %v", got)
	}
}

func TestExtractCaseIDs_NamedAbsentFallsToName(t *testing.T) {
	c := propCase("tc-a1b2c3d4 runs", map[string]string{"tags": "no-id-here"})
	got := extractCaseIDs(c, "tags", true)
	if !reflect.DeepEqual(got, []string{"tc-a1b2c3d4"}) {
		t.Errorf("fallback-to-name extract = %v (named property had no id)", got)
	}
}

func TestExtractCaseIDs_AnyPropertyThenName(t *testing.T) {
	c := propCase("plain", map[string]string{"whatever": "x tc-a1b2c3d4 y"})
	got := extractCaseIDs(c, "", false)
	if !reflect.DeepEqual(got, []string{"tc-a1b2c3d4"}) {
		t.Errorf("any-property extract = %v", got)
	}
	named := propCase("named tc-55555555", map[string]string{})
	got = extractCaseIDs(named, "", false)
	if !reflect.DeepEqual(got, []string{"tc-55555555"}) {
		t.Errorf("name fallback extract = %v", got)
	}
}

func TestExtractCaseIDs_TwoDistinctIsAmbiguous(t *testing.T) {
	// No named property: all properties are searched; two different IDs ->
	// ambiguous (caller fails the import).
	c := propCase("t", map[string]string{"a": "tc-11111111", "b": "tc-22222222"})
	got := extractCaseIDs(c, "", false)
	if len(got) < 2 {
		t.Errorf("want >=2 ids for an ambiguous test, got %v", got)
	}
}

func TestMergeOutcome(t *testing.T) {
	mk := func(outcomes ...string) []junitxml.Case {
		var cs []junitxml.Case
		for _, o := range outcomes {
			c := junitxml.Case{}
			switch o {
			case "fail":
				c.Failure = &junitxml.Marker{}
			case "error":
				c.Error = &junitxml.Marker{}
			case "skip":
				c.Skipped = &junitxml.Marker{}
			}
			cs = append(cs, c)
		}
		return cs
	}
	tests := []struct {
		in   []string
		want string
	}{
		{[]string{"pass"}, "pass"},
		{[]string{"pass", "error", "fail"}, "fail"},
		{[]string{"pass", "skip", "error"}, "error"},
		{[]string{"skip", "skip"}, "skip"},
		{[]string{"pass", "skip", "pass"}, "pass"}, // a skip beside a pass is not a skip
	}
	for _, tt := range tests {
		if got := mergeOutcome(mk(tt.in...)); got != tt.want {
			t.Errorf("mergeOutcome(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCaseOutcomePrecedence(t *testing.T) {
	c := junitxml.Case{Skipped: &junitxml.Marker{}, Error: &junitxml.Marker{}, Failure: &junitxml.Marker{}}
	if got := caseOutcome(c); got != "fail" {
		t.Errorf("failure should win: %q", got)
	}
	c = junitxml.Case{Skipped: &junitxml.Marker{}, Error: &junitxml.Marker{}}
	if got := caseOutcome(c); got != "error" {
		t.Errorf("error should beat skipped: %q", got)
	}
}

func TestBuildSummary(t *testing.T) {
	// message attribute, first non-blank line, trimmed.
	fail := junitxml.Case{Failure: &junitxml.Marker{Message: "  first line\nsecond line  "}}
	if got := buildSummary([]junitxml.Case{fail}, "fail", "results.xml"); got != "first line" {
		t.Errorf("message-attr summary = %q", got)
	}
	// empty attribute -> element text, blank first line skipped.
	textFail := junitxml.Case{Failure: &junitxml.Marker{Message: "   ", Text: "\n   text line one\ntext line two"}}
	if got := buildSummary([]junitxml.Case{textFail}, "fail", "results.xml"); got != "text line one" {
		t.Errorf("element-text summary = %q", got)
	}
	// several tests -> the first in file order that decided the result.
	multi := []junitxml.Case{
		{},                                               // a pass
		{Failure: &junitxml.Marker{Message: "second test"}},
		{Failure: &junitxml.Marker{Message: "third test"}},
	}
	if got := buildSummary(multi, "fail", "results.xml"); got != "second test" {
		t.Errorf("multi summary = %q", got)
	}
	// no line, and for a pass -> the file base name.
	if got := buildSummary([]junitxml.Case{{Skipped: &junitxml.Marker{}}}, "skip", "results.xml"); got != "results.xml" {
		t.Errorf("no-line summary = %q", got)
	}
	if got := buildSummary([]junitxml.Case{{}}, "pass", "results.xml"); got != "results.xml" {
		t.Errorf("pass summary = %q", got)
	}
}

func TestSanitizeControl(t *testing.T) {
	in := "before\tmiddle\r\nafter\x1b[31mred\x1b[0m"
	got := sanitizeControl(in)
	if strings.ContainsAny(got, "\t\r\n\x1b") {
		t.Errorf("control chars survived: %q", got)
	}
	if !strings.Contains(got, "before") || !strings.Contains(got, "middle") || !strings.Contains(got, "after") {
		t.Errorf("surrounding text lost: %q", got)
	}
}

// ztNone and zt build suiteTimestamp values via the classifier, so the tests use
// the same classification path the import uses.
func zt(raw string) suiteTimestamp { return classifySuiteTimestamp(raw) }

func TestResolveTimeRan(t *testing.T) {
	// flag wins; no suite timestamp is read.
	v, dated, fromZL, err := resolveTimeRan("2026-11-25T12:00:00Z", []suiteTimestamp{zt("2026-11-20T08:00:00")}, nil, "", false)
	if err != nil || v != "2026-11-25T12:00:00Z" || dated || fromZL {
		t.Errorf("flag should win with no refusal: v=%q dated=%v fromZL=%v err=%v", v, dated, fromZL, err)
	}
	// latest zoned suite timestamp among several.
	v, dated, fromZL, err = resolveTimeRan("", []suiteTimestamp{zt("2026-11-20T08:00:00Z"), zt("2026-11-22T10:00:00Z")}, nil, "", false)
	if err != nil || v != "2026-11-22T10:00:00Z" || dated || fromZL {
		t.Errorf("latest zoned suite time = %q dated=%v fromZL=%v err=%v", v, dated, fromZL, err)
	}
	// nothing usable -> dated at import.
	v, dated, fromZL, err = resolveTimeRan("", []suiteTimestamp{zt(""), zt("last tuesday")}, nil, "", false)
	if err != nil || v != "" || !dated || fromZL {
		t.Errorf("no time should be dated-at-import: v=%q dated=%v fromZL=%v err=%v", v, dated, fromZL, err)
	}
}

func TestResolveTimeRan_ZonelessWithUTC(t *testing.T) {
	utc, err := importzone.Load("UTC")
	if err != nil {
		t.Fatalf("load UTC: %v", err)
	}
	// A zone-less timestamp read in UTC, and chosen as the latest over a zoned one.
	v, dated, fromZL, rerr := resolveTimeRan("", []suiteTimestamp{zt("2026-11-22T10:00:00Z"), zt("2026-11-23T11:00:00")}, utc, "UTC", true)
	if rerr != nil || v != "2026-11-23T11:00:00Z" || dated || !fromZL {
		t.Errorf("zone-less latest read in UTC: v=%q dated=%v fromZL=%v err=%v", v, dated, fromZL, rerr)
	}
}

func TestResolveTimeRan_ZonelessWithoutSettingRefused(t *testing.T) {
	// A zone-less contributor with no setting is refused, naming the timestamp, even
	// when it is not the latest (Decision 7).
	_, _, _, err := resolveTimeRan("", []suiteTimestamp{zt("2026-12-01T09:00:00"), zt("2026-12-05T09:00:00Z")}, nil, "", false)
	if err == nil {
		t.Fatal("zone-less with no setting should be refused")
	}
	if !strings.Contains(err.Error(), "2026-12-01T09:00:00") || !strings.Contains(err.Error(), "import.timezone") {
		t.Errorf("message should name the zone-less timestamp and import.timezone: %v", err)
	}
}

func TestResolveTimeRan_GapAndFold(t *testing.T) {
	lon, err := importzone.Load("Europe/London")
	if err != nil {
		t.Fatalf("load London: %v", err)
	}
	// Gap: 2026-03-29T01:30:00 does not exist.
	_, _, _, gerr := resolveTimeRan("", []suiteTimestamp{zt("2026-03-29T01:30:00")}, lon, "Europe/London", true)
	if gerr == nil || !strings.Contains(gerr.Error(), "does not exist") || !strings.Contains(gerr.Error(), "Europe/London") {
		t.Errorf("gap should be refused naming the zone: %v", gerr)
	}
	// Fold: 2026-10-25T01:30:00 happens twice.
	_, _, _, ferr := resolveTimeRan("", []suiteTimestamp{zt("2026-10-25T01:30:00")}, lon, "Europe/London", true)
	if ferr == nil || !strings.Contains(ferr.Error(), "happens twice") || !strings.Contains(ferr.Error(), "Europe/London") {
		t.Errorf("fold should be refused naming the zone: %v", ferr)
	}
	if gerr.Error() == ferr.Error() {
		t.Errorf("gap and fold messages must differ")
	}
	// Edges either side of each change read correctly (tc-07ef73fe step 5).
	for _, c := range []struct{ in, want string }{
		{"2026-03-29T00:59:59", "2026-03-29T00:59:59Z"},
		{"2026-03-29T02:00:00", "2026-03-29T01:00:00Z"},
		{"2026-10-25T00:59:59", "2026-10-24T23:59:59Z"},
		{"2026-10-25T02:00:00", "2026-10-25T02:00:00Z"},
	} {
		v, _, fromZL, verr := resolveTimeRan("", []suiteTimestamp{zt(c.in)}, lon, "Europe/London", true)
		if verr != nil || v != c.want || !fromZL {
			t.Errorf("edge %s => %q (want %q, fromZL=%v) err=%v", c.in, v, c.want, fromZL, verr)
		}
	}
}

func TestResolveTimeRan_ZonelessExactFutureEdge(t *testing.T) {
	// AC16: a zone-less timestamp read in the configured zone is checked against the
	// 5-minute allowance like any other chosen time. A fixed reference makes the
	// exact edge deterministic. The future check lives in Run; here we assert the
	// converted instant and the boundary rule it is measured against.
	utc, err := importzone.Load("UTC")
	if err != nil {
		t.Fatalf("load UTC: %v", err)
	}
	v, _, fromZL, rerr := resolveTimeRan("", []suiteTimestamp{zt("2026-06-01T12:05:00")}, utc, "UTC", true)
	if rerr != nil || !fromZL {
		t.Fatalf("convert: v=%q fromZL=%v err=%v", v, fromZL, rerr)
	}
	inst, perr := time.Parse(time.RFC3339, v)
	if perr != nil {
		t.Fatalf("parse %q: %v", v, perr)
	}
	refExact := inst.Add(-resulttime.Allowance) // instant is exactly 5 minutes ahead of ref
	refTooEarly := refExact.Add(-time.Second)   // now instant is 5m+1s ahead
	if !resulttime.WithinAllowance(inst, refExact) {
		t.Errorf("exactly 5 minutes ahead should be accepted")
	}
	if resulttime.WithinAllowance(inst, refTooEarly) {
		t.Errorf("more than 5 minutes ahead should be refused")
	}
}

func TestWalk_PreservesDocumentOrderAcrossNesting(t *testing.T) {
	// The same id appears first inside a nested suite, then later as a direct test
	// case. Decision 9 says the FIRST test in the file decides the merged summary,
	// so the nested test's message must win (CODEX-003). Before the fix, walk
	// emitted direct cases before recursing, so "second" wrongly won.
	data := []byte(`<testsuites><testsuite name="s">
  <testsuite name="inner"><testcase name="a"><properties><property name="gtms" value="tc-11111111"/></properties><failure message="first"/></testcase></testsuite>
  <testcase name="b"><properties><property name="gtms" value="tc-11111111"/></properties><failure message="second"/></testcase>
</testsuite></testsuites>`)
	rep, err := junitxml.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	loc := walk(rep)
	if len(loc) != 2 {
		t.Fatalf("want 2 located cases in file order, got %d", len(loc))
	}
	cases := []junitxml.Case{loc[0].c, loc[1].c}
	sum := buildSummary(cases, mergeOutcome(cases), "results.xml")
	if sum != "first" {
		t.Errorf("summary should come from the first test in file order (the nested one), got %q", sum)
	}
}

func TestClassifySuiteTimestamp(t *testing.T) {
	// Decision 3: the parsing forms. Zoned normalises to UTC Z; zone-less keeps its
	// wall-clock components (fraction dropped); everything else is passed over.
	cases := []struct {
		in       string
		wantKind tsKind
		wantNorm string // tsZoned only
	}{
		{"2026-11-20T08:00:00+01:00", tsZoned, "2026-11-20T07:00:00Z"},
		{"2026-11-20T08:00:00Z", tsZoned, "2026-11-20T08:00:00Z"},
		{"2026-12-02T17:47:58", tsZoneless, ""},
		{"2026-12-02T17:47:58.750", tsZoneless, ""}, // fraction accepted, dropped
		{"", tsNone, ""},
		{"   ", tsNone, ""},
		{"last tuesday", tsNone, ""},
		{"2026-12-02", tsNone, ""},          // bare date
		{"2026-12-02 17:47:58", tsNone, ""}, // space instead of T
		{"2026-13-45T99:00:00", tsNone, ""}, // right shape, impossible date
	}
	for _, c := range cases {
		got := classifySuiteTimestamp(c.in)
		if got.kind != c.wantKind {
			t.Errorf("classify(%q) kind = %v, want %v", c.in, got.kind, c.wantKind)
			continue
		}
		if c.wantKind == tsZoned && got.norm != c.wantNorm {
			t.Errorf("classify(%q) norm = %q, want %q", c.in, got.norm, c.wantNorm)
		}
		if c.in == "2026-12-02T17:47:58.750" && got.kind == tsZoneless {
			if got.s != 58 || got.h != 17 || got.mi != 47 {
				t.Errorf("fraction case components wrong: %+v", got)
			}
		}
	}
}
