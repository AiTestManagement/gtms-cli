package adapter

import "github.com/aitestmanagement/gtms-cli/internal/testcase"

// AdapterContext holds all context information passed to an adapter invocation.
// For Tier 1: fields are substituted as {variable} in command templates.
// For Tier 2: fields are exported as GTMS_ environment variables.
type AdapterContext struct {
	// Owner carries the resolved spec owner through context population so the
	// manual-prime and manual-execute helpers read and hash the owning spec they
	// were GIVEN, rather than re-deriving it from TestCase (ADR-024 s5).
	Owner              *testcase.Owner
	ValidatedOwner     ValidatedTestCaseOwner
	TaskID             string
	Command            string
	Reference          string
	TestCase           string
	TestCaseContent    string // Full content of the test case file (automate command; empty if file not found)
	OutputDir          string
	OutputSubdir       string // Subfolder path under gtms/test/cases/ with trailing /, empty for root level
	ArtefactFile       string
	TestCaseFile       string // Path to the test case markdown file (automate and execute commands)
	PromptTemplate     string
	Branch             string
	Repo               string
	ProjectRoot        string
	WorkDir            string
	ResultFile         string
	AssembledPrompt    string
	PromptFile         string // Path to assembled prompt temp file (.gtms/tmp/{task-id}-prompt.md)
	Focus              string
	Context            string
	ContextFile        string
	Guides             string
	Environment        string // target environment from --env flag
	RunName            string // ENH-240: effective run label from --run (execute, prime); passed to adapters as {run} / GTMS_RUN
	TestCaseIDs        string // Comma-separated list of pre-generated tc-{8hex} IDs (create command only)
	TestCaseName       string // Optional name for create command (second positional arg)
	TestCaseHash       string // Pre-computed hash of the test case file content (ENH-132: manual prime)
	TCTitle            string // TC frontmatter title snapshot at prime time (ENH-142)
	TCRequirement      string // TC frontmatter requirement snapshot at prime time (ENH-142)
	TCPriority         string // TC frontmatter priority snapshot at prime time (ENH-142)
	TestType           string // TC frontmatter test_type snapshot at prime time (ENH-142)
	TemplateFile       string // ENH-161: role-specific template path. For create, the testcase template (gtms/test/templates/{manual,agent}-testcase.template.md). For prime, the result template (gtms/manual/templates/{manual,agent}-result.template.yaml). Resolved per the resolved adapter name via ResolveTemplatePath. Originally introduced for the manual prime stage in ENH-132; ENH-161 extended it to create and added role-specific routing.
	OutputFile         string // Path for the single stamped output file (ENH-132: manual prime)
	ResultTemplate     string // Path to the filled manual result file (ENH-133: manual execute)
	ResultValue        string // Parsed result value from manual result file (ENH-133: pass/fail/skip)
	ResultTestCase     string // Parsed testcase from manual result file (ENH-133)
	ResultTestCaseHash string // Parsed test_case_hash from manual result file (ENH-133)
	Framework          string // Resolved framework for the current command (ENH-151: used by BuiltinAutomate)
	ResultFramework    string // Parsed framework from manual result file (ENH-133)
	ManualExecuteError error  // Deferred validation error from Go-side parsing (ENH-133)
	// ManualResultBytes is the raw manual result file exactly as GTMS read and
	// validated it, BEFORE the adapter ran (ENH-265 Decision 4). It carries any
	// reassign-run edit GTMS already made to the run: line (AC7) and none of the
	// adapter's own later edits (drift fields, a script's result: rewrite). It is
	// written as the byte-identical copy beside the execution record on a
	// successful manual result; nil on every non-manual path.
	ManualResultBytes []byte
	Force             bool // AdapterContext carrier for force flag (not exported to adapters)
	// OutputDirConfigured is true when output-dir was explicitly set in the adapter
	// config (BUG-125). It lets the Tier-0 BuiltinAutomate action prefer the configured
	// ctx.OutputDir over the framework-native default (FrameworkSupport.OutputDir). A
	// plain ctx.OutputDir != "" check cannot signal this: invoker always populates
	// ctx.OutputDir for automate (config value, else the SpecsDir default). Internal
	// carrier, not exported to adapters.
	OutputDirConfigured bool
	// RunDir is the working directory the adapter (Tier 1/2) process runs in (ENH-168).
	// = the WorkDir base, joined with the configured working-dir when set. Both tiers set
	// cmd.Dir from this, replacing the previous Tier-1 ac.WorkDir / Tier-2 ac.ProjectRoot
	// divergence. Equals ProjectRoot when working-dir is unset (no regression). Internal
	// carrier, not exported to adapters; do NOT overload WorkDir / {work_dir} / GTMS_WORK_DIR.
	RunDir string
	// PlannedArtefact is the absolute path a Tier 0 automate run WILL write. It is
	// planned from the RESOLVED OWNER at the invocation boundary
	// (planTier0AutomateArtefact, checked and reserved by enforceArtefactOwnership)
	// and then carried here AS THAT SAME VALUE, read off the reservation
	// (ArtefactReservation.PlannedPath) rather than planned again, so the adapter
	// writes exactly where the boundary checked instead of re-deciding the name
	// from the source filename.
	//
	// Empty on every non-automate path. On a Tier 0 automate path it is MANDATORY:
	// BuiltinAutomate returns an error rather than recomputing it. There is
	// deliberately no fallback -- a fallback made the carrier redundant, so
	// deleting the whole carrier mechanism left the suite green and the invariant
	// unpinned. TestPlannedArtefactCarrier_IsMandatoryForTier0 fails if the
	// fallback is reintroduced. Internal carrier, not exported to adapters.
	PlannedArtefact string
	// Claims is the OPERATION-SCOPED artefact ownership state (see
	// artefact_claim.go). It is threaded from CommandFlags so the adapter's own
	// last-gate ownership check reads the same set the invocation boundary
	// reserved against, instead of re-reading every wiring record -- which for a
	// bulk run is the O(test cases x wiring records) shape. Nil only when a
	// caller builds the context by hand; BuiltinAutomate then builds a set for
	// its single invocation. Internal carrier, not exported to adapters.
	Claims *ArtefactClaimSet
}

// InvocationResult holds the output from an adapter invocation.
type InvocationResult struct {
	ExitCode   int
	Stdout     string // non-file summary content (before first delimiter, after closing tag, or all if no delimiters)
	Stderr     string
	SavedFiles []string // file paths written during streaming (nil if no delimiters found)

	// Started reports whether the adapter process (or asynchronous dispatch) was
	// actually launched (ENH-222 Owner Decision 2026-10-27 #4). It is set true once
	// the launch has demonstrably succeeded -- for Tier 1/2 that is immediately
	// after cmd.Start() returns nil (process.go), including on a post-launch error
	// such as a stream-parse or wait failure. It is NEVER inferred from task
	// creation, a result contract, or error text. A pre-launch failure (prompt
	// assembly, invalid timeout, cmd.Start error) leaves it false. The CLI reads it
	// through adapter.Started so the default-mode acceptance notice can tell
	// "accepted and ran" (Draft D) from "accepted but could not start" (Draft E).
	Started bool

	// ResultOverride lets Tier 0 built-in adapters communicate the test
	// outcome (pass/fail/skip/error) back to handleSyncResult, which would
	// otherwise hardcode `pass` for any exit-0 invocation. ENH-160 surfaced
	// this gap: with `--adapter manual-execute` now routing through Tier 0
	// `BuiltinExecute` (the rename moved the colliding script slot to
	// `manual-execute-script`), the user-authored manual result value
	// from the manual result file must flow through to the pipeline
	// instead of collapsing to `pass`.
	//
	// Tier 1 / Tier 2 adapters communicate their outcome by writing the
	// contract directly (so this field stays empty for them and exit-code
	// fallback continues to apply). Empty value preserves the legacy
	// "exit 0 => pass" default.
	ResultOverride string

	// ArtefactOverride lets Tier 0 built-in adapters communicate an
	// artefact path directly to handleSyncResult, without going through
	// SavedFiles (which also triggers the streaming-summary path and
	// would replace the friendly built-in summary). ENH-160 needs this
	// for Tier 0 BuiltinExecute on the manual path: the filled manual
	// result file is the artefact and must flow through to the handoff
	// contract's artefact field for reader traceability. Pre-ENH-160
	// the Tier 2 manual-execute.sh wrote that field directly; post-
	// rename, the built-in must supply it.
	//
	// Tier 1 / Tier 2 adapters leave this empty -- they write the
	// contract directly or rely on SavedFiles / output-dir scanning.
	ArtefactOverride string
}

// CommandFlags holds the parsed command-line flags for action commands.
type CommandFlags struct {
	// Owner is the resolved physical owner of the target test case, proved ONCE by
	// the command's orchestration (ADR-024 s5). The adapter layer uses it as the
	// source of the spec path and hash; it does not resolve the bare id itself.
	// Nil means the command established there is no owner -- adapter source
	// selection then yields "", exactly as the old resolver did on a miss.
	Owner *testcase.Owner
	// Claims is the operation-scoped artefact ownership state, built ONCE before
	// a bulk operation mutates anything and passed to every invocation it makes
	// (see NewArtefactClaimSet). Leave nil for a single-item invocation: the
	// boundary then builds a set for that one invocation, through the same
	// abstraction. It is deliberately not a process-global cache -- a bulk run
	// writes wiring as it goes, so the set is UPDATED per item rather than frozen.
	Claims       *ArtefactClaimSet
	Adapter      string
	Framework    string // automate only: test framework (e.g. "playwright")
	ArtefactFile string // execute only: path to automation artefact file
	Focus        string // create only: focus area within source document
	ContextFile  string // create + automate: path to context file
	Context      string // create + automate: content of context file (read at CLI level)
	Environment  string // automate + execute only: target environment (e.g. staging, production)
	Run          string // ENH-240: execute + prime only: effective run label (from --run, or taken from the primed result file)
	ExecutedAt   string // ENH-254: execute only: the --executed-at flag value, already validated and normalised to whole-second UTC "Z" (empty when not given)
	ReassignRun  bool   // ENH-240: execute only: with --run, move a primed result to the new run by rewriting its run: line
	ExecutedBy   string // ENH-125: pre-resolved identity for executed_by field (already through the precedence chain)
	Folder       string // create only: the positional folder arg for create
	Reference    string // create only: the --reference flag value
	Name         string // create only: optional name for the test case (second positional arg)
	// ResolvedOutputDir is the authoritative absolute output directory the create
	// admission boundary (testcase.ResolveCreateTarget) already checked for
	// containment (BUG-214 Owner Decision 7). When set, buildAdapterContext uses it
	// verbatim for the create command's ctx.OutputDir instead of recomputing the
	// target from the raw folder arg or config output-dir, so the path the adapter
	// writes IS the path that was collision-checked. Empty on every non-create path
	// and from direct test callers; the invoker then falls back to the historical
	// config-or-folder computation. create only.
	ResolvedOutputDir string
	ArtefactHash      string // execute only: SHA-256 hash of the artefact file at invocation time
	Force             bool   // automate: reprocess and overwrite existing output files
}
