package reader

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/evidence"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/target"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// ENH-256: gtms compare.
//
// compare lines up two SETS of results -- each set is one run and one framework --
// by test case and says which pairs are the same, which differ, and which exist on
// only one side. It reuses the ENH-243 by-run reader (LoadRunResults / RunRead) so
// every result comes from the committed execution records under gtms/execution/,
// exactly as gtms status --run reads them (Owner Decision 3). Nothing under
// .gtms/results/ or the manual result file is read, so the output is identical on a
// fresh clone and after gtms reset (AC8). The comparison itself is here, in the
// core reader package, not in internal/cli/ (Solution Direction); the command layer
// only renders and reports refusals.
//
// A result is "comparable" when gtms status --run would show it: the test case
// exists now, and the framework is manual or one the test case is wired to now
// (Owner Decision 6). A result for a deleted test case, or for a framework no longer
// wired, never enters the comparison and so can neither make a run ambiguous nor be
// chosen (AC3, AC12).

// CompareValue is the per-test-case verdict of a comparison.
type CompareValue string

const (
	CompareSame      CompareValue = "same"
	CompareDiffer    CompareValue = "differ"
	CompareOnlyInA   CompareValue = "only_in_a"
	CompareOnlyInB   CompareValue = "only_in_b"
	CompareInNeither CompareValue = "in_neither"
)

// CompareSide names one side of a comparison: its run and the framework GTMS used.
type CompareSide struct {
	Run       string
	Framework string
}

// CompareCounts holds the counts Owner Decision 7 defines. Compared is the sum of
// Same, Differ, OnlyInA and OnlyInB. InNeither is always computed but surfaced by
// the renderer only with --all (AC14).
type CompareCounts struct {
	Compared  int
	Same      int
	Differ    int
	OnlyInA   int
	OnlyInB   int
	InNeither int
}

// ComparePair is one test case in the comparison. ResultA/ResultB are the result
// values ("" when that side has no result); Title and Slug describe the test case
// as gtms status lists it (Slug for the human table, Title for JSON).
//
// ENH-265: EvidenceA/EvidenceB locate each side's manual-result copy so the
// command layer can read the evidence for a pair it shows (Decision 8/9). They
// are nil when the side has no result; non-nil with an empty CopyRel for an
// automated side (evidence is null); non-nil with a CopyRel for a manual side.
type ComparePair struct {
	TestCaseID string
	Title      string
	Slug       string
	ResultA    string
	ResultB    string
	Compare    CompareValue
	EvidenceA  *EvidenceSource
	EvidenceB  *EvidenceSource

	// ENH-279: what ran each side and who, worked out with the one shared rule
	// (classifyRun) from the committed execution record only (Decisions 3, 12, 14).
	// A side's four fields are set only when that side has a result. RunKind is ""
	// when the kind is not known (an adapter outside the four, under framework
	// manual); RunLabel is the bracket label word(s) for the text line ("manual",
	// "agent", "<fw>", "<fw>, imported"); LastRunAdapter is the recording adapter
	// (non-empty whenever the side has a result, since a record always has one);
	// ExecutedBy is the recorded name, blank when none was recorded or when the
	// kind is not known.
	RunKindA        string
	RunLabelA       string
	LastRunAdapterA string
	ExecutedByA     string
	RunKindB        string
	RunLabelB       string
	LastRunAdapterB string
	ExecutedByB     string
}

// EvidenceSource names the manual-result copy of one side of a pair and what the
// execution record says it must agree with, so the command layer can read it with
// evidence.ReadEvidence only for a pair it shows (ENH-265 Decision 9). A nil
// EvidenceSource, or one with an empty CopyRel, has no copy to read (its evidence
// is null).
type EvidenceSource struct {
	CopyRel    string
	TestCaseID string
	RawResult  string
	Run        string
}

// Read reads this side's manual-result copy as evidence, or returns nil when
// there is no copy to read (an automated side, or a side with no result). It
// never mutates a file.
func (s *EvidenceSource) Read(projectRoot string) *evidence.Evidence {
	if s == nil || s.CopyRel == "" {
		return nil
	}
	copyAbs := filepath.Join(projectRoot, filepath.FromSlash(s.CopyRel))
	return evidence.ReadEvidence(copyAbs, s.CopyRel, evidence.Want{
		TestCaseID: s.TestCaseID,
		RawResult:  s.RawResult,
		Run:        s.Run,
	})
}

// Comparison is the full result of BuildComparison. Pairs is already filtered for
// the All flag: without All it holds only the test cases that are not same and have
// a result on at least one side; with All it holds every in-scope test case.
type Comparison struct {
	A      CompareSide
	B      CompareSide
	Counts CompareCounts
	Pairs  []ComparePair
	All    bool
	// SingleTestCase is true when the target was a single test case ID (ENH-265
	// Decision 8): the row is always printed and the command layer prints each
	// side's evidence under it. A folder or whole-project comparison leaves it
	// false and shows no evidence on screen.
	SingleTestCase bool
}

// CompareOptions is the parsed request. An empty FrameworkA/FrameworkB means "work
// it out from the run"; an empty Target means the whole project.
type CompareOptions struct {
	RunA       string
	RunB       string
	FrameworkA string
	FrameworkB string
	Target     string
	All        bool
	// ENH-276: a side read with its no-run flag selects the results recorded with no
	// run name. Its RunA/RunB is "" and is not validated as a name; it reads the no-run
	// records (LoadRunResults(root, "")) and shows (no run) in the header, null in JSON.
	NoRunA bool
	NoRunB bool
}

// compareLoadRun is the seam through which BuildComparison loads each side's
// committed execution records (ENH-279). Production is LoadRunResults; the
// AC8b read-baseline test replaces it to count that exactly two loads are made,
// one per side, and no more (Decision 14).
var compareLoadRun = LoadRunResults

// BuildComparison performs the whole comparison or returns the first refusal. Every
// refusal is returned as an error before any pairs are built, so the command layer
// prints nothing on stdout. The ordering of the checks is deliberate: run names,
// then the records (a broken record stops the command, AC7), then an unknown run,
// then each side's framework worked out from the WHOLE project (before the target,
// AC3), then the same-set check (AC4), then the target scope (AC13).
func BuildComparison(projectRoot string, opts CompareOptions) (*Comparison, error) {
	// 1. Run names (AC6): the same rule as gtms status --run (ENH-240). A side read
	// with its no-run flag (ENH-276) takes no run name, so its name is not validated.
	if !opts.NoRunA {
		if err := validateCompareRun(opts.RunA); err != nil {
			return nil, err
		}
	}
	if !opts.NoRunB {
		if err := validateCompareRun(opts.RunB); err != nil {
			return nil, err
		}
	}

	// 2. Current test cases and wiring. These read specs and wiring, never
	// gtms/execution/, so they can run before the execution records are loaded.
	snap, err := testcase.NewSnapshot(projectRoot)
	if err != nil {
		return nil, err
	}
	allSpecs, diags, err := resolveScopedSpecs(snap, projectRoot, nil)
	if err != nil {
		return nil, err
	}
	currentIDs := make(map[string]bool, len(allSpecs))
	for _, tc := range allSpecs {
		currentIDs[tc.ID] = true
	}
	wiringByTC, err := wiringScan(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("scanning wiring records: %w", err)
	}

	// 3. Explicit framework-name SYNTAX is validated before the target identity
	// check, so AC3a's order holds: an invalid framework name is refused ahead of a
	// targeted-identity error. (Presence/determination happens at step 6.)
	if err := validateFrameworkSyntax(opts.FrameworkA); err != nil {
		return nil, err
	}
	if err := validateFrameworkSyntax(opts.FrameworkB); err != nil {
		return nil, err
	}

	// 4. Classify the target. A test-case-ID target resolves its identity now, before
	// any execution record is read: an ambiguous or missing id reports as
	// `gtms status --run <tc-id>` would (REV-339/340) and tells an argument mistake
	// apart from a record problem (ENH-276 tc-07ec6a16). target.Classify and
	// resolveTCIDScope read specs only, never gtms/execution/.
	var res target.Result
	targeted := opts.Target != ""
	if targeted {
		res, err = target.Classify(projectRoot, opts.Target)
		if err != nil {
			return nil, err
		}
	}
	isTCID := targeted && res.Kind == target.KindTCID
	var scoped []testCaseFrontmatter
	if isTCID {
		scoped, err = resolveTCIDScope(snap, projectRoot, res)
		if err != nil {
			return nil, err
		}
	}

	// 4a. A folder target's EXISTENCE is checked now, before the records are read, so
	// a missing folder beats an unreadable execution record (ENH-276 tc-07ec6a16
	// step 5). The error is HELD, not returned, so a whole-project framework ambiguity
	// still wins (TestENH256_FrameworkErrorPrecedesFolderTarget / Owner Decision 2/3):
	// it is surfaced only after framework determination (step 9). A non-existence
	// ResolveFolder error (a real read fault) is returned at once. testcase.ResolveFolder
	// reads the folder tree, never gtms/execution/.
	var folderErr error
	if targeted && !isTCID {
		if _, ferr := testcase.ResolveFolder(projectRoot, res.Target); ferr != nil {
			if errors.Is(ferr, testcase.ErrFolderNotFound) {
				folderErr = fmt.Errorf("folder '%s' does not exist.", res.Target)
			} else {
				return nil, ferr
			}
		}
	}

	// 5. Load each side from the committed execution records. LoadRunResults stops
	// with a *RunRecordError (naming the file) on the first unreadable record (AC7),
	// and Found() reports whether any record carries the run name, or no run name for
	// a no-run side (AC6 / ENH-276 AC23). A held missing-folder error beats a broken
	// record (ENH-276 tc-07ec6a16 step 5).
	rrA, err := compareLoadRun(projectRoot, opts.RunA)
	if err != nil {
		if folderErr != nil {
			return nil, folderErr
		}
		return nil, err
	}
	rrB, err := compareLoadRun(projectRoot, opts.RunB)
	if err != nil {
		if folderErr != nil {
			return nil, folderErr
		}
		return nil, err
	}
	if !rrA.Found() {
		return nil, noResultForSide(opts.RunA, opts.NoRunA)
	}
	if !rrB.Found() {
		return nil, noResultForSide(opts.RunB, opts.NoRunB)
	}

	// 6. Whole-project comparable results for each run (before the target scope).
	compA := comparableResults(rrA, wiringByTC, currentIDs)
	compB := comparableResults(rrB, wiringByTC, currentIDs)

	// 7. Work out (or validate) each side's framework from the whole project.
	fwA, err := resolveSideFramework("A", "a", opts.RunA, opts.FrameworkA, compA, opts.NoRunA)
	if err != nil {
		return nil, err
	}
	fwB, err := resolveSideFramework("B", "b", opts.RunB, opts.FrameworkB, compB, opts.NoRunB)
	if err != nil {
		return nil, err
	}

	// 8. The same run and framework on both sides is refused (AC4 / ENH-276 Decision
	// 14), after both frameworks are known so the forms with and without flags behave
	// alike. Both sides read with no run name is the ENH-276 wording.
	if opts.RunA == opts.RunB && fwA == fwB {
		if opts.NoRunA && opts.NoRunB {
			return nil, fmt.Errorf("both sides are the results with no run name and the same framework (framework %q); there is nothing to compare.", fwA)
		}
		return nil, fmt.Errorf("both sides are the same run and framework (run %q, framework %q); there is nothing to compare.", opts.RunA, fwA)
	}

	// 9. Surface the held missing-folder error now (after framework determination, so
	// a whole-project ambiguity won above), then resolve the folder/whole-project scope
	// for the join, AFTER framework determination (Owner Decision 2). A test-case-ID
	// target was already resolved at step 4.
	if folderErr != nil {
		return nil, folderErr
	}
	if !isTCID {
		scoped, err = resolveFolderOrProjectScope(snap, projectRoot, targeted, res, allSpecs, &diags)
		if err != nil {
			return nil, err
		}
		if diags.Affected() {
			return nil, incompleteReadErr(diags)
		}
	}

	// 11. Join by test case ID.
	sort.Slice(scoped, func(i, j int) bool { return scoped[i].ID < scoped[j].ID })
	comp := &Comparison{
		A:              CompareSide{Run: opts.RunA, Framework: fwA},
		B:              CompareSide{Run: opts.RunB, Framework: fwB},
		All:            opts.All,
		SingleTestCase: isTCID,
	}
	for _, tc := range scoped {
		ra, okA := compA[tc.ID][fwA]
		rb, okB := compB[tc.ID][fwB]
		var raVal, rbVal string
		if okA {
			raVal = ra.Result
		}
		if okB {
			rbVal = rb.Result
		}
		verdict := classifyPair(raVal, okA, rbVal, okB)
		switch verdict {
		case CompareSame:
			comp.Counts.Same++
		case CompareDiffer:
			comp.Counts.Differ++
		case CompareOnlyInA:
			comp.Counts.OnlyInA++
		case CompareOnlyInB:
			comp.Counts.OnlyInB++
		case CompareInNeither:
			comp.Counts.InNeither++
		}
		// ENH-265 Decision 8: a single-test-case target always prints its row, for
		// every verdict, with and without --all. A folder or whole-project target
		// keeps the ENH-256 rule (matching and in-neither pairs hidden without
		// --all). The counts above are unchanged either way.
		include := isTCID || opts.All || verdict == CompareDiffer || verdict == CompareOnlyInA || verdict == CompareOnlyInB
		if include {
			pair := ComparePair{
				TestCaseID: tc.ID,
				Title:      tc.Title,
				Slug:       deriveSlug(tc),
				Compare:    verdict,
			}
			if okA {
				pair.ResultA = ra.Result
				pair.EvidenceA = &EvidenceSource{CopyRel: ra.CopyRel, TestCaseID: tc.ID, RawResult: ra.RawResult, Run: ra.Run}
				// ENH-279: the one kind rule (classifyRun), Decision 12. An unknown kind
				// ("") carries no name, as gtms status --run suppresses it (Decision 3/5).
				kindA, labelA := classifyRun(ra.Adapter, fwA)
				nameA := ra.ExecutedBy
				if kindA == "" {
					nameA = ""
				}
				pair.RunKindA = kindA
				pair.RunLabelA = labelA
				pair.LastRunAdapterA = ra.Adapter
				pair.ExecutedByA = nameA
			}
			if okB {
				pair.ResultB = rb.Result
				pair.EvidenceB = &EvidenceSource{CopyRel: rb.CopyRel, TestCaseID: tc.ID, RawResult: rb.RawResult, Run: rb.Run}
				kindB, labelB := classifyRun(rb.Adapter, fwB)
				nameB := rb.ExecutedBy
				if kindB == "" {
					nameB = ""
				}
				pair.RunKindB = kindB
				pair.RunLabelB = labelB
				pair.LastRunAdapterB = rb.Adapter
				pair.ExecutedByB = nameB
			}
			comp.Pairs = append(comp.Pairs, pair)
		}
	}
	comp.Counts.Compared = comp.Counts.Same + comp.Counts.Differ + comp.Counts.OnlyInA + comp.Counts.OnlyInB
	return comp, nil
}

// validateCompareRun refuses a run name that breaks the ENH-240 rule, with a message
// that shows the name and states the rule (AC6). It mirrors runlabel.ValidateName but
// does not mention the --run flag (compare takes the runs as positional arguments).
func validateCompareRun(name string) error {
	if runlabel.IsValidName(name) {
		return nil
	}
	if name == "" {
		return fmt.Errorf("a run name is required: %s", runlabel.RuleText)
	}
	return fmt.Errorf("invalid run name %q: %s", name, runlabel.RuleText)
}

// comparableResults returns, for one run, the result value for every comparable
// (test case, framework) pair across the whole project: for each current test case,
// each framework it is wired to now plus manual, the run's chosen result if the run
// has one. The value is the display value gtms status --run shows (skip already
// mapped to skipped). It reads only the run overlay (committed execution records),
// the current wiring and the current test cases -- never .gtms/results or the manual
// result file -- so the comparison is identical on a fresh clone and after a reset.
func comparableResults(rr *RunRead, wiringByTC map[string][]*wiring.WiringRecord, currentIDs map[string]bool) map[string]map[string]*compHit {
	out := make(map[string]map[string]*compHit)
	for id := range currentIDs {
		frameworks := map[string]bool{"manual": true}
		for _, w := range wiringByTC[id] {
			if w.Framework != "" {
				frameworks[w.Framework] = true
			}
		}
		for fw := range frameworks {
			hit, ok := rr.overlay[overlayKey(id, fw)]
			if !ok || !hit.RunView {
				continue
			}
			if out[id] == nil {
				out[id] = make(map[string]*compHit)
			}
			out[id][fw] = &compHit{
				Result:     hit.Result,
				RawResult:  hit.RawResult,
				Run:        hit.Run,
				CopyRel:    hit.EvidenceCopyRel, // "" for an automated side (ENH-265)
				Adapter:    hit.Adapter,         // ENH-279
				ExecutedBy: hit.ExecutedBy,      // ENH-279
			}
		}
	}
	return out
}

// compHit is a run's chosen result for one (test case, framework), with what
// ENH-265 needs to read its manual-result copy as evidence.
type compHit struct {
	Result    string // display value shown by gtms status --run (skip -> skipped)
	RawResult string // raw outcome (pass|fail|skip|error)
	Run       string
	CopyRel   string // manual-result copy path, "" for an automated side
	// ENH-279: the recording adapter and the worked-out name of this result, taken
	// from the same overlay hit the by-run reader built (no extra file read). The
	// kind and the line under a compared pair come from these (Decisions 3, 12, 14).
	Adapter    string
	ExecutedBy string
}

// comparableFrameworks returns the sorted distinct frameworks among a run's
// comparable results across the whole project.
func comparableFrameworks(comp map[string]map[string]*compHit) []string {
	seen := make(map[string]bool)
	for _, byFw := range comp {
		for fw := range byFw {
			seen[fw] = true
		}
	}
	out := make([]string, 0, len(seen))
	for fw := range seen {
		out = append(out, fw)
	}
	sort.Strings(out)
	return out
}

// noResultForSide is the refusal for a side whose run carries no readable execution
// record at all (AC6 / ENH-276 Decision 14). A no-run side says "no run name"; a named
// side names the run.
func noResultForSide(run string, noRun bool) error {
	if noRun {
		return fmt.Errorf("no result is recorded with no run name.")
	}
	return fmt.Errorf("no result is recorded under run %q.", run)
}

// resolveSideFramework works out, or validates, one side's framework (Owner Decision
// 2 / AC3 / AC3a). side is the display label ("A"/"B"); flagName is the flag suffix
// ("a"/"b") named in the refusal when a run has several frameworks. noRun (ENH-276
// Decision 14) selects the wording: a no-run side names "no run name" where a named side
// names its run.
func resolveSideFramework(side, flagName, run, flagValue string, comp map[string]map[string]*compHit, noRun bool) (string, error) {
	present := comparableFrameworks(comp)
	if flagValue != "" {
		if !config.ValidateFramework(flagValue) {
			return "", fmt.Errorf("invalid framework name %q: a framework name uses only lower-case letters, digits and hyphens.", flagValue)
		}
		for _, fw := range present {
			if fw == flagValue {
				return flagValue, nil
			}
		}
		if noRun {
			return "", fmt.Errorf("side %s: no result with no run name can be compared under framework %q.", side, flagValue)
		}
		return "", fmt.Errorf("side %s: run %q has no result that can be compared under framework %q.", side, run, flagValue)
	}
	switch len(present) {
	case 0:
		if noRun {
			return "", fmt.Errorf("side %s: no result with no run name can be compared.", side)
		}
		return "", fmt.Errorf("side %s: run %q has no results that can be compared.", side, run)
	case 1:
		return present[0], nil
	default:
		if noRun {
			return "", fmt.Errorf("side %s: the results with no run name are in more than one framework (%s); choose one with --framework-%s.", side, joinFrameworks(present), flagName)
		}
		return "", fmt.Errorf("side %s: run %q has results in more than one framework (%s); choose one with --framework-%s.", side, run, joinFrameworks(present), flagName)
	}
}

// joinFrameworks formats a framework list for a refusal message, e.g. "bats, manual".
func joinFrameworks(fws []string) string {
	out := ""
	for i, fw := range fws {
		if i > 0 {
			out += ", "
		}
		out += fw
	}
	return out
}

// validateFrameworkSyntax refuses an explicit framework flag whose value is not a
// valid framework name (AC3a step 1), showing the value and what a name may
// contain. An empty value (framework to be worked out) is accepted.
func validateFrameworkSyntax(fw string) error {
	if fw != "" && !config.ValidateFramework(fw) {
		return fmt.Errorf("invalid framework name %q: a framework name uses only lower-case letters, digits and hyphens.", fw)
	}
	return nil
}

// resolveTCIDScope resolves a test-case-ID target to its single owning spec,
// exactly as `gtms status --run <tc-id>` does (REV-337 / cycle-1 review).
// RequireOwnerUnderFolder runs the same snap.RequireOwner resolution the status
// single-test-case path uses -- so an ambiguous or undecodable id returns its
// *OwnershipError as it is, not a flat "not found" (CLAUDE-001) -- and then enforces
// the folder qualifier, so a qualified target pointing at the wrong folder is
// refused rather than silently comparing a spec elsewhere (CODEX-001). Only a
// genuine miss becomes the "not found" message. A problem in a spec OUTSIDE the
// target never refuses the comparison: the caller consults no whole-project
// diagnostics on this path.
func resolveTCIDScope(snap *testcase.Snapshot, projectRoot string, res target.Result) ([]testCaseFrontmatter, error) {
	folder, _ := testcase.SplitQualifiedTarget(res.Target)
	owner, oerr := snap.RequireOwnerUnderFolder(projectRoot, folder, res.TCID)
	if oerr != nil {
		if errors.Is(oerr, testcase.ErrOwnerNotFound) {
			if folder != "" {
				return nil, fmt.Errorf("test case '%s' not found in %s/", res.Target, layout.Current().TestCases)
			}
			return nil, fmt.Errorf("test case '%s' not found", res.TCID)
		}
		return nil, oerr
	}
	tc, badField := testCaseFromNormalized(owner.Metadata(), owner.DecodeFailure())
	if badField != "" {
		return nil, fmt.Errorf("reading test case '%s' at %s: field '%s' has the wrong type", res.TCID, owner.SpecRel(), badField)
	}
	tc.SourceFile = owner.SpecAbs()
	return []testCaseFrontmatter{*tc}, nil
}

// resolveFolderOrProjectScope turns a folder target (or no target) into the in-scope
// test cases, AFTER framework determination (AC13). No target is the whole project
// (allSpecs, with the whole-project diagnostics). A folder that does not exist is
// refused naming it (stricter than gtms status); a folder that exists but holds no
// test case is a legitimate empty scope. diags is replaced with the scoped
// diagnostics for a folder target.
func resolveFolderOrProjectScope(snap *testcase.Snapshot, projectRoot string, targeted bool, res target.Result, allSpecs []testCaseFrontmatter, diags *IdentityDiagnostics) ([]testCaseFrontmatter, error) {
	if !targeted {
		return allSpecs, nil
	}
	if _, ferr := testcase.ResolveFolder(projectRoot, res.Target); ferr != nil {
		if errors.Is(ferr, testcase.ErrFolderNotFound) {
			return nil, fmt.Errorf("folder '%s' does not exist.", res.Target)
		}
		return nil, ferr
	}
	scope := &ScopeInfo{
		RelPath:   layout.Current().TestCases + "/" + res.Target + "/",
		Recursive: true,
	}
	specs, sdiags, serr := resolveScopedSpecs(snap, projectRoot, scope)
	if serr != nil {
		return nil, serr
	}
	*diags = sdiags
	return specs, nil
}

// classifyPair is the pairing rule (Owner Decision 4). Both sides with a result:
// same when the values are equal, differ otherwise. One side only: only_in_a /
// only_in_b. Neither: in_neither. "Not run" is the absence of a result, never a value.
func classifyPair(ra string, okA bool, rb string, okB bool) CompareValue {
	switch {
	case okA && okB:
		if ra == rb {
			return CompareSame
		}
		return CompareDiffer
	case okA:
		return CompareOnlyInA
	case okB:
		return CompareOnlyInB
	default:
		return CompareInNeither
	}
}
