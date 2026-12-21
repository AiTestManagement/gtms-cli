package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// ENH-276: a side given its no-run flag takes no run name, so the number of
// positional run names falls from two to one or none. compareArgs enforces the count
// before RunE (so no record is read), keeping today's RangeArgs(2, 3) message with
// neither flag. mapCompareArgs then assigns the positionals to the sides.

func TestENH276_CompareArgsCount(t *testing.T) {
	cmd := &cobra.Command{Use: "compare"}
	cases := []struct {
		name       string
		noA, noB   bool
		argc       int
		wantErr    bool
		wantSubstr string // required substring of the error, when wantErr
	}{
		// neither flag: today's RangeArgs(2, 3).
		{"neither-1", false, false, 1, true, "accepts between 2 and 3 arg(s), received 1"},
		{"neither-2", false, false, 2, false, ""},
		{"neither-3", false, false, 3, false, ""},
		{"neither-4", false, false, 4, true, "accepts between 2 and 3 arg(s), received 4"},
		// one flag: one run name + optional target (1 or 2 args).
		{"oneA-0", true, false, 0, true, "1 run name"},
		{"oneA-1", true, false, 1, false, ""},
		{"oneA-2", true, false, 2, false, ""},
		{"oneA-3", true, false, 3, true, "1 run name"},
		{"oneB-3", false, true, 3, true, "1 run name"},
		// both flags: no run name + optional target (0 or 1 args).
		{"both-0", true, true, 0, false, ""},
		{"both-1", true, true, 1, false, ""},
		{"both-2", true, true, 2, true, "0 run names"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			noA, noB := tc.noA, tc.noB
			args := make([]string, tc.argc)
			err := compareArgs(&noA, &noB)(cmd, args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got nil")
				}
				if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSubstr)
				}
				// A count refusal must never read a record.
				if strings.Contains(err.Error(), "cannot read execution record") {
					t.Fatalf("count refusal must not mention reading a record: %q", err.Error())
				}
				// The with-flag messages must name the count and the word "run".
				if (tc.noA || tc.noB) && !strings.Contains(err.Error(), "run") {
					t.Fatalf("with-flag count refusal must contain %q: %q", "run", err.Error())
				}
			} else if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		})
	}
}

func TestENH276_MapCompareArgs(t *testing.T) {
	cases := []struct {
		name            string
		args            []string
		noA, noB        bool
		wantA, wantB, wantTarget string
	}{
		{"neither-two", []string{"n1", "n2"}, false, false, "n1", "n2", ""},
		{"neither-two-target", []string{"n1", "n2", "checkout"}, false, false, "n1", "n2", "checkout"},
		{"noA-one", []string{"n1"}, true, false, "", "n1", ""},
		{"noA-one-target", []string{"n1", "checkout"}, true, false, "", "n1", "checkout"},
		{"noB-one-target", []string{"n1", "checkout"}, false, true, "n1", "", "checkout"},
		{"both-target", []string{"checkout"}, true, true, "", "", "checkout"},
		{"both-none", []string{}, true, true, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, b, target := mapCompareArgs(tc.args, tc.noA, tc.noB)
			if a != tc.wantA || b != tc.wantB || target != tc.wantTarget {
				t.Fatalf("mapCompareArgs(%v,%v,%v) = (%q,%q,%q), want (%q,%q,%q)",
					tc.args, tc.noA, tc.noB, a, b, target, tc.wantA, tc.wantB, tc.wantTarget)
			}
		})
	}
}

// compareSideRunText / compareSideRunJSON render an unnamed side as "(no run)" / JSON
// null, and a named side as "run <name>" / the name (ENH-276 Decision 8/13).
func TestENH276_CompareSideRunRendering(t *testing.T) {
	if got := compareSideRunText(""); got != "(no run)" {
		t.Fatalf("compareSideRunText(\"\") = %q, want %q", got, "(no run)")
	}
	if got := compareSideRunText("n1"); got != "run n1" {
		t.Fatalf("compareSideRunText(\"n1\") = %q, want %q", got, "run n1")
	}
	if got := compareSideRunJSON(""); got != nil {
		t.Fatalf("compareSideRunJSON(\"\") = %v, want nil", got)
	}
	if got := compareSideRunJSON("n1"); got == nil || *got != "n1" {
		t.Fatalf("compareSideRunJSON(\"n1\") = %v, want ptr to n1", got)
	}
}
