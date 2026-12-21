package importjunit

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/git"
	"github.com/aitestmanagement/gtms-cli/internal/importzone"
	"github.com/aitestmanagement/gtms-cli/internal/junitxml"
	"github.com/aitestmanagement/gtms-cli/internal/resulttime"
	"github.com/aitestmanagement/gtms-cli/internal/runlabel"
	"github.com/aitestmanagement/gtms-cli/internal/target"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/aitestmanagement/gtms-cli/internal/wiring"
)

// Options are the inputs to one import, mapped from the CLI flags and argument.
type Options struct {
	File       string // the JUnit XML file (relative to CWD or absolute)
	Framework  string // --framework (required)
	Run        string // --run (required)
	Target     string // the positional target; "" means the whole project
	ExecutedAt string // --executed-at raw value; "" when unset
}

// Skipped records one target test case the import recorded nothing for, with the
// reason (for the summary).
type Skipped struct {
	TCID   string
	Reason string
}

// Summary is what the import recorded, for the CLI to print (Decision 14 / AC28).
type Summary struct {
	Framework     string
	Run           string
	Recorded      map[string]int // outcome (pass/fail/error/skip) -> count
	TotalRecorded int
	NothingFor    []Skipped
	NoID          int    // tests in the file that carried no test case ID
	DatedAtImport int    // recorded results with no separate time ran
	ZoneName      string // the import.timezone zone, when it was applied
	ZoneReadCount int    // recorded results whose time came from a zone-less timestamp (BUG-248 Decision 11)
}

// reasonNotInFile / reasonNotLinked are the two summary reasons (Decision 10).
const reasonNotInFile = "not in the file"

func reasonNotLinked(fw string) string { return "not linked under " + fw }

// recordToWrite is one result the import has decided to record.
type recordToWrite struct {
	tcID          string
	outcome       string
	summary       string
	timeRan       string // normalised "Z" value, or "" for dated-at-import
	datedAtImport bool
	fromZoneless  bool // the time ran came from a zone-less timestamp read in the configured zone
}

// Run performs the import. It returns a Summary on success (exit 0, whatever the
// results), or an error on any failure (exit non-zero). Every failure before the
// write phase leaves the task/handoff/execution record locations untouched.
func Run(ctx context.Context, cfg *config.Config, projectRoot string, opts Options) (Summary, error) {
	// commandStart is the reference instant for the future-time allowance (the
	// ENH-254 rule). The recorded time (the handoff's completed and the execution
	// record's timestamps) is taken separately, once, after every check passes and
	// just before the first write (Decision 3a, CODEX-005).
	commandStart := time.Now().UTC()
	fileBase := sanitizeControl(filepath.Base(opts.File))
	safeFile := sanitizeControl(opts.File)

	// PHASE A: validate command + config.
	if opts.Framework == "" {
		return Summary{}, errors.New("a --framework is required: name the framework these results are recorded under")
	}
	if !config.ValidateFramework(opts.Framework) {
		return Summary{}, fmt.Errorf("invalid framework %q: a framework must contain only lowercase letters, digits, and hyphens", opts.Framework)
	}
	// ENH-275 Decision 10: `agent` is reserved. An agent's results are recorded under the
	// framework manual, so import refuses the word before reading the file or writing any
	// record (PHASE B onward).
	if config.IsReservedFrameworkName(opts.Framework) {
		return Summary{}, errors.New("an agent's results are recorded under the framework 'manual', not 'agent'; use --framework manual")
	}
	if opts.Run == "" {
		return Summary{}, errors.New("a --run is required: name the run these results are recorded under")
	}
	if err := runlabel.ValidateName(opts.Run); err != nil {
		return Summary{}, err
	}
	namedProp, hasNamed, err := cfg.ResolveImportIDProperty(opts.Framework)
	if err != nil {
		return Summary{}, err
	}
	// Resolve import.timezone on EVERY import, whether or not this import needs it
	// (Decision 5 / AC13): a typing mistake in the setting must not sit unseen. A
	// present setting is validated for shape here and loaded from the zone data built
	// into the binary (Decision 9); an unknown or wrongly-cased name fails here and
	// names the value. An absent setting is not an error by itself (Decision 2 covers
	// when it is needed). Only gtms import calls this, so other commands are
	// unaffected (AC14).
	tzName, tzPresent, tzErr := cfg.ResolveImportTimezone()
	if tzErr != nil {
		return Summary{}, tzErr
	}
	var tzLoc *time.Location
	if tzPresent {
		loc, lerr := importzone.Load(tzName)
		if lerr != nil {
			return Summary{}, fmt.Errorf("gtms.config: import.timezone %q is not a known time zone; name an exact IANA zone such as Europe/London, or UTC", tzName)
		}
		tzLoc = loc
	}
	executedAtNorm := ""
	if opts.ExecutedAt != "" {
		norm, perr := resulttime.ParseSupplied(opts.ExecutedAt)
		if perr != nil {
			return Summary{}, perr
		}
		pt, _ := time.Parse(time.RFC3339, norm)
		if !resulttime.WithinAllowance(pt, commandStart) {
			return Summary{}, fmt.Errorf("the --executed-at time %q is more than 5 minutes in the future", opts.ExecutedAt)
		}
		executedAtNorm = norm
	}

	// PHASE B: read the file and check it (write nothing on any failure). The
	// reader's error is control-char sanitized before it reaches the message: a
	// missing/unreadable path could otherwise carry a raw path with control
	// characters into the terminal (CODEX-004). The file is named once, safely.
	report, perr := junitxml.ParseFile(opts.File, junitxml.MaxFileSizeBytes)
	if perr != nil {
		return Summary{}, fmt.Errorf("cannot import %s: %s", safeFile, sanitizeControl(perr.Error()))
	}

	located := walk(report)
	idToCases := map[string][]junitxml.Case{}
	idToSuiteTS := map[string][]suiteTimestamp{}
	noID := 0
	for _, lc := range located {
		ids := extractCaseIDs(lc.c, namedProp, hasNamed)
		if len(ids) >= 2 {
			return Summary{}, fmt.Errorf("the test %q carries more than one test case ID (%v); an import cannot tell which test case it means", sanitizeControl(lc.c.Name), ids)
		}
		if len(ids) == 0 {
			noID++
			continue
		}
		tc := ids[0]
		idToCases[tc] = append(idToCases[tc], lc.c)
		idToSuiteTS[tc] = append(idToSuiteTS[tc], lc.suiteTS)
	}
	if len(idToCases) == 0 {
		return Summary{}, fmt.Errorf("no test in %s carries a test case ID; check the import.id-property setting for framework %q and that the tests carry a tc-XXXXXXXX id", safeFile, opts.Framework)
	}

	// PHASE C: resolve the target's test cases and their ownership (ADR-024).
	owners, oerr := resolveTargetOwners(projectRoot, opts.Target)
	if oerr != nil {
		return Summary{}, oerr
	}

	// PHASE C/D: per target test case -- link check, then file match.
	var toRecord []recordToWrite
	var nothingFor []Skipped
	for _, owner := range owners {
		tc := owner.ID()
		sel, serr := wiring.SelectForExecute(projectRoot, tc, opts.Framework)
		if serr != nil {
			return Summary{}, fmt.Errorf("cannot read the link record for %s: %w", tc, serr)
		}
		switch sel.Outcome {
		case wiring.ExecuteError:
			return Summary{}, fmt.Errorf("the link record %s for %s under framework %q cannot be read or is malformed; fix or re-link it before importing", linkRecordName(projectRoot, tc, opts.Framework), tc, opts.Framework)
		case wiring.ExecuteFound:
			if verr := wiring.VerifySelection(projectRoot, sel.Selection); verr != nil {
				if errors.Is(verr, wiring.ErrIdentityMismatch) {
					return Summary{}, fmt.Errorf("the link record for %s under framework %q names a different test case; fix or re-link it before importing", tc, opts.Framework)
				}
				return Summary{}, fmt.Errorf("the link record for %s is invalid: %w", tc, verr)
			}
		case wiring.ExecuteSkip:
			nothingFor = append(nothingFor, Skipped{TCID: tc, Reason: reasonNotLinked(opts.Framework)})
			continue
		default:
			nothingFor = append(nothingFor, Skipped{TCID: tc, Reason: sel.Reason})
			continue
		}

		cases, ok := idToCases[tc]
		if !ok {
			nothingFor = append(nothingFor, Skipped{TCID: tc, Reason: reasonNotInFile})
			continue
		}
		outcome := mergeOutcome(cases)
		summary := buildSummary(cases, outcome, fileBase)
		// Decision 7: only a result to be recorded can cause a zone refusal. This
		// loop is that scope, and it runs before PHASE E, so returning here leaves
		// nothing written.
		timeRan, dated, fromZoneless, tzResolveErr := resolveTimeRan(executedAtNorm, idToSuiteTS[tc], tzLoc, tzName, tzPresent)
		if tzResolveErr != nil {
			return Summary{}, tzResolveErr
		}
		toRecord = append(toRecord, recordToWrite{tcID: tc, outcome: outcome, summary: summary, timeRan: timeRan, datedAtImport: dated, fromZoneless: fromZoneless})
	}

	// PHASE D: an import that would record nothing fails (Decision 10 / AC17).
	if len(toRecord) == 0 {
		return Summary{}, fmt.Errorf("no result was recorded from %s. %s", safeFile, describeNothing(nothingFor))
	}
	// A chosen time ran more than 5 minutes in the future fails the import
	// (Decision 6/11 / AC25), before anything is written.
	for _, r := range toRecord {
		if r.timeRan == "" {
			continue
		}
		pt, tperr := time.Parse(time.RFC3339, r.timeRan)
		if tperr == nil && !resulttime.WithinAllowance(pt, commandStart) {
			return Summary{}, fmt.Errorf("the time a test ran (%s, for %s) is more than 5 minutes in the future; nothing was imported", r.timeRan, r.tcID)
		}
	}

	// PHASE E: write results one test case at a time, ascending tc id.
	sort.Slice(toRecord, func(i, j int) bool { return toRecord[i].tcID < toRecord[j].tcID })
	summary := Summary{
		Framework:  opts.Framework,
		Run:        opts.Run,
		Recorded:   map[string]int{},
		NothingFor: nothingFor,
		NoID:       noID,
		ZoneName:   tzName, // used only when ZoneReadCount > 0
	}
	branch, _ := git.CurrentBranch(ctx, projectRoot) // best effort; the task's branch field

	// Capture the one recorded time now -- after every check has passed and just
	// before the first write -- so all of this import's records share it and none
	// carries a time stamped before the checks completed (Decision 3a, CODEX-005).
	recordedTime := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	for i, r := range toRecord {
		if werr := writeOne(projectRoot, opts, r, recordedTime, branch); werr != nil {
			return summary, formatWriteFailure(safeFile, r.tcID, i, werr)
		}
		summary.Recorded[r.outcome]++
		summary.TotalRecorded++
		if r.datedAtImport {
			summary.DatedAtImport++
		}
		if r.fromZoneless {
			summary.ZoneReadCount++
		}
	}

	return summary, nil
}

// located is a test case together with the classified timestamp of the nearest
// enclosing suite that has a usable one (BUG-248 Decision 6).
type located struct {
	c       junitxml.Case
	suiteTS suiteTimestamp
}

// walk flattens the report's test cases in document order (CODEX-003 / Decision
// 9: the first test in the file decides a merged result), computing for each test
// the nearest enclosing suite timestamp that is a time -- with a zone or without
// (Decision 6) -- innermost wins. It iterates each suite's children in order, so a
// test inside a nested suite that appears before a later direct test keeps its
// earlier position. A suite with no timestamp, an empty one, one that is only
// spaces, or one that is not a time is passed over for the next suite outward.
func walk(report *junitxml.Report) []located {
	var out []located
	var rec func(s junitxml.Suite, chain []suiteTimestamp)
	rec = func(s junitxml.Suite, chain []suiteTimestamp) {
		newChain := chain
		if ts := classifySuiteTimestamp(s.Timestamp); ts.kind != tsNone {
			cp := make([]suiteTimestamp, len(chain)+1)
			copy(cp, chain)
			cp[len(chain)] = ts
			newChain = cp
		}
		var nearest suiteTimestamp // tsNone when the chain is empty
		if len(newChain) > 0 {
			nearest = newChain[len(newChain)-1]
		}
		for _, ch := range s.Children {
			switch {
			case ch.Case != nil:
				out = append(out, located{c: *ch.Case, suiteTS: nearest})
			case ch.Suite != nil:
				rec(*ch.Suite, newChain)
			}
		}
	}
	for _, s := range report.Suites {
		rec(s, nil)
	}
	return out
}

// resolveTargetOwners returns the owned test cases in the target scope, running
// the ADR-024 ownership checks: a test case with two spec owners (ambiguous) or
// whose ownership cannot be proved fails here. A file-system link inside the
// target whose spec resolves outside the cases tree is SKIPPED by the shared
// snapshot (as `gtms execute` skips it), so that spec is never recorded; whether
// such a link should instead FAIL the import (AC3h / Decision 3d) is pending the
// owner's decision (see the ENH-241 record and REV-350 CODEX-002). An empty
// target is the whole project.
func resolveTargetOwners(projectRoot, targetArg string) ([]*testcase.Owner, error) {
	if targetArg == "" {
		return folderOwners(projectRoot, "")
	}
	res, err := target.Classify(projectRoot, targetArg)
	if err != nil {
		return nil, err
	}
	switch res.Kind {
	case target.KindTCID:
		// res.Target (the folder-qualified value), not res.TCID (the bare id), so a
		// folder qualifier is applied: ResolveOwner -> RequireOwnerUnderFolder proves
		// the owner project-wide (ambiguity / unprovable) AND that it is reachable
		// under the named folder, matching the ADR-024 scope check gtms execute makes
		// on a single-test-case target (CLAUDE-001).
		owner, oerr := testcase.ResolveOwner(projectRoot, res.Target)
		if oerr != nil {
			return nil, oerr
		}
		return []*testcase.Owner{owner}, nil
	default: // KindFolder
		return folderOwners(projectRoot, res.Target)
	}
}

// folderOwners resolves the owners under a cases-relative folder ("" = whole
// project). Identity resolution lives in the testcase package (ADR-024), so this
// just delegates; a non-existent folder becomes a "does not exist" message.
func folderOwners(projectRoot, folder string) ([]*testcase.Owner, error) {
	owners, err := testcase.ResolveFolderOwners(projectRoot, folder, true)
	if err != nil {
		if errors.Is(err, testcase.ErrFolderNotFound) {
			return nil, fmt.Errorf("the target %q does not exist: %w", folder, err)
		}
		return nil, err
	}
	return owners, nil
}

// linkRecordName is the project-relative, slash-separated path of the link
// record of tc under framework, so a message about a broken link record names
// the file (ENH-241 AC3h, tc-e2f8d6cc). It falls back to the file name alone
// when the path cannot be built or made relative.
func linkRecordName(projectRoot, tc, framework string) string {
	p, err := wiring.Path(projectRoot, tc, framework)
	if err != nil {
		return tc + "--" + framework + wiring.FileSuffix
	}
	if rel, rerr := filepath.Rel(projectRoot, p); rerr == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(p)
}

// describeNothing renders the per-test-case reasons for an import that recorded
// nothing (Decision 10 / AC17).
func describeNothing(nothingFor []Skipped) string {
	if len(nothingFor) == 0 {
		return "No test case in the target has a result in the file."
	}
	s := "For the target's test cases: "
	for i, n := range nothingFor {
		if i > 0 {
			s += "; "
		}
		s += n.TCID + ": " + n.Reason
	}
	s += "."
	return s
}
