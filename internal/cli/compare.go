package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aitestmanagement/gtms-cli/internal/evidence"
	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// newCompareCmd creates the `gtms compare` command (ENH-256). It is a thin wrapper:
// it parses flags, calls reader.BuildComparison (which owns the comparison), and
// renders the table or JSON. Every refusal from the core is printed on stderr with
// nothing on stdout, and a difference is never an error (exit 0 whenever the
// comparison is made).
func newCompareCmd() *cobra.Command {
	var jsonOut bool
	var all bool
	var frameworkA string
	var frameworkB string
	var noRunA bool
	var noRunB bool

	cmd := &cobra.Command{
		Use:   "compare <run-a> <run-b> [test-case-id | folder]",
		Short: "Compare two sets of results (two runs, or two frameworks under one run)",
		Long: `Compare two sets of results and say which test cases are the same and which differ.

A set is one run and one framework. The two sets can share the framework (two runs)
or share the run (two frameworks under one run):

  gtms compare nightly-a nightly-b                         -- two runs, one framework
  gtms compare pr-616 pr-616 --framework-a manual --framework-b bats

A side's framework can be left off when that run has results in one framework only;
GTMS then uses that framework. When a run has results in more than one framework and
the flag is not given, the command is refused and lists them.

--no-run-a and --no-run-b make a side the results recorded with no run name. The
results with no run name are not a run: they are every result recorded without a
name, whenever that was. A side given its no-run flag takes no run name, so that run
name is left out of the arguments:

  gtms compare batch-1 --no-run-a            -- side A is the unnamed results, B is batch-1
  gtms compare --no-run-a --no-run-b --framework-a manual --framework-b bats

With one no-run flag the command takes one run name (for the other side); with both it
takes none. The header shows '(no run)' for the unnamed side and 'gtms compare --json'
gives its run as null. --no-run-a and --no-run-b read the same committed execution
records as 'gtms status --no-run'.

An optional folder or test case ID limits the comparison. A folder means that folder
and every folder below it. With no target the whole project is compared.

The results are read from the committed execution records under gtms/execution/,
exactly as 'gtms status --run' reads them, so compare works on a fresh clone and
after 'gtms reset'. It compares result values only (pass, fail, skipped, error):
for each test case the pair is 'same', 'differ', 'only in A' or 'only in B'. --all
also lists the matching test cases and those with no result on either side
('in neither'). The exit code is 0 whenever the comparison is made, even when
results differ.

compare adds no meaning: it does not say hit, missed, correct or wrong, and treats
neither side as before or after. It shows no summaries or triage. For a single test
case it also prints each side's recorded steps and notes (the manual evidence kept
for that result) under the row, and 'gtms compare --json' carries that evidence on
every pair; a folder or whole-project table shows result values only. It writes
nothing.

Under a pair that differs -- and, with --all, under a pair that is the same -- compare
prints one line saying what ran each side and who: the kind of run (manual, agent, the
framework's name, or the framework's name with 'imported') and the recorded name when
there is one. In the header 'manual' is the stored name of the prime path, which holds
the results a person and an agent recorded; in the line under a pair, 'manual' means a
person ran that side. --all lists the pairs that are the same too, so the same result
run by two different things -- two models, a person and an agent -- is seen side by
side, on screen and in --json. The name on the line is the one on the committed
record; in --json the same name is 'executed_by_a' / 'executed_by_b', while
'evidence_a' / 'evidence_b' keep the name typed into the result file, which can
differ.`,
		// ENH-276: a side given its no-run flag takes no run name, so the number of
		// positional run names falls from two to one or none. The count is checked here,
		// before RunE, so no execution record is read (AC22). With neither flag the check
		// is today's RangeArgs(2, 3), keeping its exact message.
		Args: compareArgs(&noRunA, &noRunB),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := GetProjectRoot()
			// ENH-275 Decision 10 / BUG-266: refuse `agent` on either side, naming the flag(s)
			// given; both sides agent gives ONE refusal naming both (Decisions 1-3). compare
			// never writes, so this only sets the exit. The shared pre-run check makes the same
			// refusal first; this is defense in depth. ENH-276 AC23a keeps the refusal with or
			// without a no-run flag.
			if err := refuseReservedFrameworkFlags(
				reservedFrameworkFlag{name: "framework-a", value: frameworkA},
				reservedFrameworkFlag{name: "framework-b", value: frameworkB},
			); err != nil {
				return err
			}
			// ENH-276 Decision 6: map the positionals to the sides by the no-run flags. A
			// side with its flag takes no run name; the remaining positionals are the named
			// run(s) and then the optional target, in order.
			runA, runB, targetArg := mapCompareArgs(args, noRunA, noRunB)
			comp, err := reader.BuildComparison(root, reader.CompareOptions{
				RunA:       runA,
				RunB:       runB,
				FrameworkA: frameworkA,
				FrameworkB: frameworkB,
				Target:     targetArg,
				All:        all,
				NoRunA:     noRunA,
				NoRunB:     noRunB,
			})
			if err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			if jsonOut {
				// ENH-265: the JSON carries every emitted pair's evidence, so each
				// shown pair's copies are read (Decision 8/9).
				broken, werr := writeCompareJSON(os.Stdout, root, comp)
				if werr != nil {
					return werr
				}
				if len(broken) > 0 {
					reportBrokenCompareEvidence(broken)
					return output.AsDisplayed(fmt.Errorf("evidence could not be read: %s", strings.Join(broken, ", ")))
				}
				return nil
			}
			// ENH-265: on screen, evidence is shown only under a single-test-case
			// target's row; a folder or whole-project table reads no copy.
			broken := renderCompare(os.Stdout, root, comp)
			if len(broken) > 0 {
				reportBrokenCompareEvidence(broken)
				return output.AsDisplayed(fmt.Errorf("evidence could not be read: %s", strings.Join(broken, ", ")))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&frameworkA, "framework-a", "", "Framework for side A (worked out when the run has results in one framework only)")
	cmd.Flags().StringVar(&frameworkB, "framework-b", "", "Framework for side B (worked out when the run has results in one framework only)")
	cmd.Flags().BoolVar(&all, "all", false, "Also list the matching test cases and those with no result on either side")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&noRunA, "no-run-a", false, "Side A is the results recorded with no run name (its run name is left out of the arguments). The results with no run name are not a run: they are every result recorded without a name")
	cmd.Flags().BoolVar(&noRunB, "no-run-b", false, "Side B is the results recorded with no run name (its run name is left out of the arguments)")

	return cmd
}

// compareArgs is the ENH-276 argument-count validator. A side given its no-run flag
// takes no run name, so the command needs two run names with neither flag, one with one
// flag and none with both, each with an optional folder or test case ID. The check runs
// before RunE, so a wrong count is refused before any execution record is read (AC22).
// With neither flag it is exactly today's RangeArgs(2, 3), so the message is unchanged.
func compareArgs(noRunA, noRunB *bool) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		needed := 2
		if *noRunA {
			needed--
		}
		if *noRunB {
			needed--
		}
		if needed == 2 {
			return cobra.RangeArgs(2, 3)(cmd, args)
		}
		if len(args) < needed || len(args) > needed+1 {
			if needed == 1 {
				return fmt.Errorf("a no-run flag replaces one side's run name, so the command takes 1 run name and an optional folder or test case ID; received %d", len(args))
			}
			return fmt.Errorf("--no-run-a and --no-run-b replace both run names, so the command takes 0 run names and an optional folder or test case ID; received %d", len(args))
		}
		return nil
	}
}

// mapCompareArgs assigns the positionals to side A's run, side B's run and the optional
// target, by the no-run flags (ENH-276 Decision 6). A side with its flag takes no run
// name (""); the other positionals are the named run(s) in A-then-B order, then the
// target. compareArgs has already checked the count, so the indexing is safe.
func mapCompareArgs(args []string, noRunA, noRunB bool) (runA, runB, targetArg string) {
	rest := args
	if !noRunA {
		runA = rest[0]
		rest = rest[1:]
	}
	if !noRunB {
		runB = rest[0]
		rest = rest[1:]
	}
	if len(rest) > 0 {
		targetArg = rest[0]
	}
	return runA, runB, targetArg
}

// compareSideRunText renders a side's run for the header: "run <name>" for a named
// side, "(no run)" for a side read with its no-run flag (ENH-276 Decision 8). A named
// run is always non-empty (validated), so the empty run marks the unnamed side.
func compareSideRunText(run string) string {
	if run == "" {
		return "(no run)"
	}
	return "run " + run
}

// compareWord maps a reader compare value to the human word shown on screen.
func compareWord(v reader.CompareValue) string {
	switch v {
	case reader.CompareSame:
		return "same"
	case reader.CompareDiffer:
		return "differ"
	case reader.CompareOnlyInA:
		return "only in A"
	case reader.CompareOnlyInB:
		return "only in B"
	case reader.CompareInNeither:
		return "in neither"
	default:
		return string(v)
	}
}

// renderCompare prints the human comparison: the sides line, the counts line, then a
// table with one row per listed test case. A side with no result shows the "not set"
// mark (em-dash), the same mark gtms status prints.
//
// ENH-265 Decision 8: when the target was a single test case, each side's evidence
// is printed under the row (and a side with none says "no evidence"); a folder or
// whole-project table is unchanged and reads no copy. It returns the copy paths
// whose evidence could not be read, so the command exits non-zero (AC18).
func renderCompare(w io.Writer, projectRoot string, comp *reader.Comparison) []string {
	fmt.Fprintf(w, "A: %s, %s     B: %s, %s\n\n",
		comp.A.Framework, compareSideRunText(comp.A.Run), comp.B.Framework, compareSideRunText(comp.B.Run))

	counts := fmt.Sprintf("%d compared   %d same   %d differ   %d only in A   %d only in B",
		comp.Counts.Compared, comp.Counts.Same, comp.Counts.Differ, comp.Counts.OnlyInA, comp.Counts.OnlyInB)
	if comp.All {
		counts += fmt.Sprintf("   %d in neither", comp.Counts.InNeither)
	}
	fmt.Fprintln(w, counts)

	if len(comp.Pairs) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	tbl := output.NewTable("TEST CASE", "A", "B", "COMPARE")
	// Each pair's four cells are kept so the per-pair physical-line span can be
	// counted from the same strings the table rendered (CODEX-001 cycle 2).
	pairCells := make([][]string, len(comp.Pairs))
	for i, p := range comp.Pairs {
		pairCells[i] = []string{
			formatTestCaseColumn(p.TestCaseID, p.Slug),
			compareResultCell(p.ResultA),
			compareResultCell(p.ResultB),
			compareWord(p.Compare),
		}
		tbl.AddRow(pairCells[i]...)
	}
	// ENH-279: render the table, then print the "what ran each side" line directly
	// under each pair's row, before anything else about that pair (Decision 3). The
	// table bytes are left exactly as before -- the exact rendered lines are printed
	// verbatim, with the side line inserted after each pair's LAST row line -- so the
	// output with the side lines removed equals today's output (AC8).
	//
	// CODEX-001 (REV-383): the table is split BY PAIR, not by line. output.Table
	// left-justifies each cell and never wraps (internal/output/output.go printRow),
	// so the only source of extra physical lines in a row is a newline inside one of
	// that row's own cells -- a slug built from a crafted spec title or file name,
	// which Linux and git permit. A pair with n newlines across its cells therefore
	// occupies n+1 physical lines, and its side line goes after the last of them.
	// Every pair keeps its line, no existing byte changes, and no row is dropped.
	tableLines := strings.Split(tbl.String(), "\n")
	spans := make([]int, len(comp.Pairs))
	body := 0
	for i := range pairCells {
		n := 0
		for _, c := range pairCells[i] {
			n += strings.Count(c, "\n")
		}
		spans[i] = 1 + n
		body += spans[i]
	}
	// The rendered table is a header, a separator, the body lines, and the single
	// trailing empty element strings.Split leaves after the final newline. If the
	// count does not match, the renderer did something this mapping does not model
	// (for example wrapping); rather than guess and risk dropping a row, render the
	// table plainly with no side line. With the current renderer this branch is
	// unreachable (printRow does not wrap), so it never suppresses a real side line.
	if len(tableLines) == 2+body+1 {
		fmt.Fprintln(w, tableLines[0]) // header
		fmt.Fprintln(w, tableLines[1]) // separator
		idx := 2
		for i, p := range comp.Pairs {
			for j := 0; j < spans[i]; j++ {
				fmt.Fprintln(w, tableLines[idx+j])
			}
			idx += spans[i]
			if line := compareSideLine(p, comp.All); line != "" {
				fmt.Fprintln(w, line)
			}
		}
	} else {
		tbl.Render(w)
	}

	if !comp.SingleTestCase {
		return nil // folder / whole-project table shows no evidence and reads no copy
	}
	var broken []string
	for _, p := range comp.Pairs {
		evA := p.EvidenceA.Read(projectRoot)
		evB := p.EvidenceB.Read(projectRoot)
		fmt.Fprintln(w)
		renderCompareSideEvidence(w, "A", evA)
		renderCompareSideEvidence(w, "B", evB)
		if evA.Broken() {
			broken = append(broken, evA.Path)
		}
		if evB.Broken() {
			broken = append(broken, evB.Path)
		}
	}
	return broken
}

// compareSideLine builds the ENH-279 line printed under a pair's row: for each
// side, the kind of run (the ENH-170 label word) and, when there is one, the
// recorded name. It is printed under a pair that differs, and under a pair that is
// the same when --all lists it; never under a pair only in one side or in neither
// (Decision 4). "" means no line. The name is made safe for a terminal and kept on
// one line (AC9), exactly as the status "Run by:" line is; the kind and name come
// from the committed record the reader already loaded (Decision 3/14).
func compareSideLine(p reader.ComparePair, all bool) string {
	show := p.Compare == reader.CompareDiffer || (p.Compare == reader.CompareSame && all)
	if !show {
		return ""
	}
	a := compareSidePart(p.RunLabelA, p.ExecutedByA)
	b := compareSidePart(p.RunLabelB, p.ExecutedByB)
	return fmt.Sprintf("    A: %s     B: %s", a, b)
}

// compareSidePart renders one side of the line: the label alone, or the label and
// the scrubbed name. The name is already blank for a side of unknown kind
// (cleared in the reader), so such a side shows the label alone (Decision 3).
func compareSidePart(label, name string) string {
	if name == "" {
		return label
	}
	return label + ", " + sanitizeEvidence(name)
}

// renderCompareSideEvidence prints one side's evidence under a single-test-case
// row. A side with no evidence (no result, or an automated side) says "no
// evidence"; a broken copy prints a short line and is reported on stderr; a
// readable copy prints its steps, the defects, the skip reason and the path.
// Who ran it is shown on the line under the row (compareSideLine), not here
// (ENH-279 Decision 11).
func renderCompareSideEvidence(w io.Writer, label string, ev *evidence.Evidence) {
	fmt.Fprintf(w, "  Side %s:\n", label)
	if ev == nil || ev.IsNull() {
		fmt.Fprintln(w, "    No evidence.")
		return
	}
	if ev.Broken() {
		fmt.Fprintln(w, "    (its evidence could not be read; see the error on stderr)")
		return
	}
	// CODEX-001 (REV-348): scrub control characters from each evidence field before
	// printing (shared helpers in status.go). The path is GTMS-generated. JSON is
	// unaffected.
	for _, s := range ev.Steps {
		fmt.Fprintf(w, "    Step %s: %s [%s]\n", sanitizeEvidence(s.Step), sanitizeEvidence(s.Name), sanitizeEvidence(s.Status))
		if s.Notes != "" {
			for _, l := range sanitizeEvidenceLines(s.Notes) {
				fmt.Fprintf(w, "      %s\n", l)
			}
		}
		if len(s.Defect) > 0 {
			fmt.Fprintf(w, "      Defects: %s\n", sanitizeEvidenceList(s.Defect))
		}
	}
	// ENH-279 Decision 11: the evidence block no longer prints the "Executed by:"
	// line (the name typed into the kept copy). The one name on screen is the
	// recorded one, on the line under the row (compareSideLine). --json still carries
	// the copy's own executed_by inside evidence_a / evidence_b (unchanged).
	if len(ev.Defect) > 0 {
		fmt.Fprintf(w, "    Defects: %s\n", sanitizeEvidenceList(ev.Defect))
	}
	if ev.SkipReason != "" {
		lines := sanitizeEvidenceLines(ev.SkipReason)
		fmt.Fprintf(w, "    Skip reason: %s\n", lines[0])
		for _, l := range lines[1:] {
			fmt.Fprintf(w, "      %s\n", l)
		}
	}
	fmt.Fprintf(w, "    Evidence: %s\n", ev.Path)
}

// reportBrokenCompareEvidence names the broken copies on stderr (ENH-265
// Decision 9), one per line, so the pair and its results still print on stdout.
func reportBrokenCompareEvidence(paths []string) {
	for _, p := range paths {
		output.Errorf(fmt.Sprintf("the evidence for a compared result could not be read: %s", p), "")
	}
}

// compareSideRunJSON returns the --json value for a side's run: a pointer to the name
// for a named side, or nil (JSON null) for a side read with its no-run flag (ENH-276
// Decision 8). The empty run marks the unnamed side; a named run is never empty.
func compareSideRunJSON(run string) *string {
	if run == "" {
		return nil
	}
	return &run
}

// compareResultCell renders a side's result value, or the em-dash "not set" mark
// when that side has no result.
func compareResultCell(result string) string {
	if result == "" {
		return "—"
	}
	return result
}

// compareJSON is the --json presentation shape (ENH-256 Decision 8 / AC15). Result
// values are *string so a side with no result encodes as JSON null, never "". The
// in_neither count is present only with --all.
type compareJSON struct {
	A      compareSideJSON   `json:"a"`
	B      compareSideJSON   `json:"b"`
	Counts compareCountsJSON `json:"counts"`
	Pairs  []comparePairJSON `json:"pairs"`
}

// compareSideJSON is one side in --json. ENH-276 Decision 8/13: Run is *string so a
// side read with its no-run flag encodes as JSON null (never "" and never a label),
// while a named side encodes its name. The key is always present (it names the side).
type compareSideJSON struct {
	Run       *string `json:"run"`
	Framework string  `json:"framework"`
}

type compareCountsJSON struct {
	Compared  int  `json:"compared"`
	Same      int  `json:"same"`
	Differ    int  `json:"differ"`
	OnlyInA   int  `json:"only_in_a"`
	OnlyInB   int  `json:"only_in_b"`
	InNeither *int `json:"in_neither,omitempty"`
}

type comparePairJSON struct {
	TestCaseID string  `json:"test_case_id"`
	Title      string  `json:"title"`
	ResultA    *string `json:"result_a"`
	ResultB    *string `json:"result_b"`
	Compare    string  `json:"compare"`
	// ENH-279 Decision 5: up to three keys per side that has a result -- the
	// recording adapter, the run kind and the recorded name, with the side added.
	// Each is omitempty, so a key is present with a value or absent, never empty or
	// null (AC6): a side with no result has none of its three; a side of unknown
	// kind keeps last_run_adapter and drops run_kind and executed_by; a side with no
	// recorded name drops executed_by. The names match gtms status --json
	// (ENH-170 Decision 12). The values come from the ComparePair the reader built.
	LastRunAdapterA string `json:"last_run_adapter_a,omitempty"`
	RunKindA        string `json:"run_kind_a,omitempty"`
	ExecutedByA     string `json:"executed_by_a,omitempty"`
	LastRunAdapterB string `json:"last_run_adapter_b,omitempty"`
	RunKindB        string `json:"run_kind_b,omitempty"`
	ExecutedByB     string `json:"executed_by_b,omitempty"`
	// ENH-265 Decision 8: every pair carries each side's evidence, an object or
	// JSON null (no omitempty so the key is always present). A side with no result,
	// an automated side, or a side with no copy is null; a readable copy is the full
	// object; a broken copy is {path, error}. ENH-279 Decision 11 leaves these
	// unchanged: the copy's own executed_by is still carried here.
	EvidenceA *evidence.Evidence `json:"evidence_a"`
	EvidenceB *evidence.Evidence `json:"evidence_b"`
}

// writeCompareJSON encodes the comparison as one JSON object. The output carries
// result values, what is needed to read them (run, framework, title) and, since
// ENH-265, each side's evidence on every pair (Decision 8). It reads each emitted
// pair's manual-result copies (Decision 9) and returns the paths of any that could
// not be read, so the command exits non-zero (AC18) with valid JSON still on
// stdout.
func writeCompareJSON(w io.Writer, projectRoot string, comp *reader.Comparison) ([]string, error) {
	out := compareJSON{
		A:     compareSideJSON{Run: compareSideRunJSON(comp.A.Run), Framework: comp.A.Framework},
		B:     compareSideJSON{Run: compareSideRunJSON(comp.B.Run), Framework: comp.B.Framework},
		Pairs: make([]comparePairJSON, 0, len(comp.Pairs)),
		Counts: compareCountsJSON{
			Compared: comp.Counts.Compared,
			Same:     comp.Counts.Same,
			Differ:   comp.Counts.Differ,
			OnlyInA:  comp.Counts.OnlyInA,
			OnlyInB:  comp.Counts.OnlyInB,
		},
	}
	if comp.All {
		n := comp.Counts.InNeither
		out.Counts.InNeither = &n
	}
	var broken []string
	for _, p := range comp.Pairs {
		item := comparePairJSON{
			TestCaseID: p.TestCaseID,
			Title:      p.Title,
			Compare:    string(p.Compare),
			// ENH-279: per-side keys straight from the reader (omitempty drops the
			// absent ones). Set only for a side with a result (the reader leaves them
			// blank otherwise), so a missing side contributes no key.
			LastRunAdapterA: p.LastRunAdapterA,
			RunKindA:        p.RunKindA,
			ExecutedByA:     p.ExecutedByA,
			LastRunAdapterB: p.LastRunAdapterB,
			RunKindB:        p.RunKindB,
			ExecutedByB:     p.ExecutedByB,
		}
		if p.ResultA != "" {
			ra := p.ResultA
			item.ResultA = &ra
		}
		if p.ResultB != "" {
			rb := p.ResultB
			item.ResultB = &rb
		}
		item.EvidenceA = p.EvidenceA.Read(projectRoot)
		item.EvidenceB = p.EvidenceB.Read(projectRoot)
		if item.EvidenceA.Broken() {
			broken = append(broken, item.EvidenceA.Path)
		}
		if item.EvidenceB.Broken() {
			broken = append(broken, item.EvidenceB.Path)
		}
		out.Pairs = append(out.Pairs, item)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return broken, nil
}
