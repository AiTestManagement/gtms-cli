package adapter

import "sort"

// Adapter variable contract -- single source of truth (BUG-144).
//
// "Which variables does an adapter receive?" used to be answered independently in six
// places: three code sets (promptVars in invoker.go, tier1Vars in tier1.go, the GTMS_*
// exports in tier2.go) and three tables in reference/adapter-guide.md. Nothing bound them,
// so an accidental difference could not be told from a designed one and the contract
// drifted repeatedly (BUG-136, BUG-076, DOC-002, ENH-121).
//
// adapterVariableContract below is now the one declaration. The three code sets and the
// three guide tables are CHECKED against it by varcontract_test.go. The three code sets
// are still built in their own files (the intended differences between them are real --
// {prompt} is incoherent in a prompt template, framework is unused in a Tier 1 command),
// but a variable missing from one of them, added to the wrong surface, or drifting in the
// guide now fails a test.
//
// To add a variable: add one row here with the surface names it appears on, its size
// class, the commands that populate it, and its presence; then add it to the code sets and
// guide tables it belongs on. The tests name exactly which surface or table is out of sync.

// varSize is a variable's size class, mirroring the guide's "Short" / "Unbounded" column.
type varSize int

const (
	sizeShort     varSize = iota // IDs, paths, flags -- typically under 200 chars
	sizeUnbounded                // file content; can grow to thousands of lines
)

func (s varSize) String() string {
	if s == sizeUnbounded {
		return "Unbounded"
	}
	return "Short"
}

// varPresence records when a variable is present on the Tier 2 surface.
type varPresence int

const (
	presenceAlways    varPresence = iota // exported/substituted always (empty when not meaningful)
	presenceForceFlag                    // GTMS_FORCE: exported only when --force was passed
)

// adapterVar is one logical variable in the adapter variable contract. A surface field is
// "" when the variable does not appear on that surface.
type adapterVar struct {
	Prompt       string      // prompt-template placeholder name, or ""
	Tier1        string      // Tier 1 {placeholder} name, or ""
	Tier2        string      // Tier 2 GTMS_* env name, or ""
	Size         varSize     // Short or Unbounded; same on every surface it appears on
	PopulatedFor []string    // canonical command set; subset of allCommands
	Presence     varPresence // presenceAlways, or presenceForceFlag for GTMS_FORCE
}

// allCommands is the universe of commands an adapter can run under. The guide's "All" in a
// "Populated for" cell expands to exactly this set.
var allCommands = []string{"create", "automate", "execute", "prime"}

// adapterVariableContract is THE declaration. See the file header.
var adapterVariableContract = []adapterVar{
	// --- Shared across prompt + Tier 1 + Tier 2 (15) ---
	{Prompt: "artefact_file", Tier1: "artefact_file", Tier2: "GTMS_ARTEFACT_FILE", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Prompt: "branch", Tier1: "branch", Tier2: "GTMS_BRANCH", Size: sizeShort, PopulatedFor: allCommands},
	{Prompt: "context", Tier1: "context", Tier2: "GTMS_CONTEXT", Size: sizeUnbounded, PopulatedFor: []string{"create", "automate", "prime"}},
	{Prompt: "context_file", Tier1: "context_file", Tier2: "GTMS_CONTEXT_FILE", Size: sizeShort, PopulatedFor: []string{"create", "automate", "prime"}},
	{Prompt: "environment", Tier1: "environment", Tier2: "GTMS_ENVIRONMENT", Size: sizeShort, PopulatedFor: []string{"automate", "execute", "prime"}},
	{Prompt: "focus", Tier1: "focus", Tier2: "GTMS_FOCUS", Size: sizeShort, PopulatedFor: []string{"create"}},
	{Prompt: "guides", Tier1: "guides", Tier2: "GTMS_GUIDES", Size: sizeUnbounded, PopulatedFor: allCommands},
	{Prompt: "output_dir", Tier1: "output_dir", Tier2: "GTMS_OUTPUT_DIR", Size: sizeShort, PopulatedFor: allCommands},
	{Prompt: "output_subdir", Tier1: "output_subdir", Tier2: "GTMS_OUTPUT_SUBDIR", Size: sizeShort, PopulatedFor: []string{"automate", "execute"}},
	{Prompt: "reference", Tier1: "reference", Tier2: "GTMS_REFERENCE", Size: sizeShort, PopulatedFor: []string{"create"}},
	{Prompt: "tc_ids", Tier1: "tc_ids", Tier2: "GTMS_TC_IDS", Size: sizeShort, PopulatedFor: []string{"create"}},
	{Prompt: "tc_name", Tier1: "tc_name", Tier2: "GTMS_TC_NAME", Size: sizeShort, PopulatedFor: []string{"create"}},
	{Prompt: "testcase", Tier1: "testcase", Tier2: "GTMS_TESTCASE", Size: sizeShort, PopulatedFor: []string{"automate", "execute", "prime"}},
	{Prompt: "testcase_content", Tier1: "testcase_content", Tier2: "GTMS_TESTCASE_CONTENT", Size: sizeUnbounded, PopulatedFor: []string{"automate"}},
	{Prompt: "testcase_file", Tier1: "testcase_file", Tier2: "GTMS_TESTCASE_FILE", Size: sizeShort, PopulatedFor: []string{"automate", "execute", "prime"}},

	// --- Tier 1 + Tier 2 only, NOT prompt (7 "command-only" with a Tier 2 twin) ---
	{Tier1: "prompt_file", Tier2: "GTMS_PROMPT_FILE", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "prompt_template", Tier2: "GTMS_PROMPT_TEMPLATE", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "task_id", Tier2: "GTMS_TASK_ID", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "result_file", Tier2: "GTMS_RESULT_FILE", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "work_dir", Tier2: "GTMS_WORK_DIR", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "repo", Tier2: "GTMS_REPO", Size: sizeShort, PopulatedFor: allCommands},
	{Tier1: "project_root", Tier2: "GTMS_PROJECT_ROOT", Size: sizeShort, PopulatedFor: allCommands},
	// ENH-240: the run label. Tier 1 {run} + Tier 2 GTMS_RUN, NOT a prompt placeholder.
	// Populated for execute and prime only (unlike environment, which is automate+execute).
	{Tier1: "run", Tier2: "GTMS_RUN", Size: sizeShort, PopulatedFor: []string{"execute", "prime"}},

	// --- Tier 1 only (1) ---
	{Tier1: "prompt", Size: sizeUnbounded, PopulatedFor: allCommands},

	// --- Prompt only (1) ---
	{Prompt: "framework", Size: sizeShort, PopulatedFor: []string{"automate", "execute", "prime"}},

	// --- Tier 2 only (14) ---
	{Tier2: "GTMS_COMMAND", Size: sizeShort, PopulatedFor: allCommands},
	{Tier2: "GTMS_TEMPLATE_FILE", Size: sizeShort, PopulatedFor: []string{"create", "prime"}},
	{Tier2: "GTMS_OUTPUT_FILE", Size: sizeShort, PopulatedFor: []string{"prime"}},
	{Tier2: "GTMS_TESTCASE_HASH", Size: sizeShort, PopulatedFor: []string{"prime", "execute"}},
	{Tier2: "GTMS_TC_TITLE", Size: sizeShort, PopulatedFor: []string{"prime"}},
	{Tier2: "GTMS_TC_REQUIREMENT", Size: sizeShort, PopulatedFor: []string{"prime"}},
	{Tier2: "GTMS_TC_PRIORITY", Size: sizeShort, PopulatedFor: []string{"prime"}},
	{Tier2: "GTMS_TEST_TYPE", Size: sizeShort, PopulatedFor: []string{"prime"}},
	{Tier2: "GTMS_RESULT_TEMPLATE", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Tier2: "GTMS_RESULT_VALUE", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Tier2: "GTMS_RESULT_TESTCASE", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Tier2: "GTMS_RESULT_TESTCASE_HASH", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Tier2: "GTMS_RESULT_FRAMEWORK", Size: sizeShort, PopulatedFor: []string{"execute"}},
	{Tier2: "GTMS_FORCE", Size: sizeShort, PopulatedFor: []string{"prime", "automate"}, Presence: presenceForceFlag},
}

// promptNamesOf returns the sorted set of prompt-template placeholder names declared by the
// given rows. Takes the slice as a parameter so a test can run it over a modified copy.
func promptNamesOf(vars []adapterVar) []string {
	return surfaceNames(vars, func(v adapterVar) string { return v.Prompt })
}

// tier1NamesOf returns the sorted set of Tier 1 {placeholder} names declared by the rows.
func tier1NamesOf(vars []adapterVar) []string {
	return surfaceNames(vars, func(v adapterVar) string { return v.Tier1 })
}

// tier2NamesOf returns the sorted set of Tier 2 GTMS_* names declared by the rows,
// GTMS_FORCE included (its conditional presence is a separate concern).
func tier2NamesOf(vars []adapterVar) []string {
	return surfaceNames(vars, func(v adapterVar) string { return v.Tier2 })
}

func surfaceNames(vars []adapterVar, pick func(adapterVar) string) []string {
	var names []string
	for _, v := range vars {
		if n := pick(v); n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// Convenience wrappers over the live contract.
func contractPromptNames() []string { return promptNamesOf(adapterVariableContract) }
func contractTier1Names() []string  { return tier1NamesOf(adapterVariableContract) }
func contractTier2Names() []string  { return tier2NamesOf(adapterVariableContract) }

// findByPrompt / findByTier1 / findByTier2 look a row up by its name on that surface.
func findByPrompt(name string) (adapterVar, bool) {
	return findBy(name, func(v adapterVar) string { return v.Prompt })
}
func findByTier1(name string) (adapterVar, bool) {
	return findBy(name, func(v adapterVar) string { return v.Tier1 })
}
func findByTier2(name string) (adapterVar, bool) {
	return findBy(name, func(v adapterVar) string { return v.Tier2 })
}

func findBy(name string, pick func(adapterVar) string) (adapterVar, bool) {
	for _, v := range adapterVariableContract {
		if pick(v) == name {
			return v, true
		}
	}
	return adapterVar{}, false
}

// populatedForSet returns the variable's canonical command set as a set for comparison.
func (v adapterVar) populatedForSet() map[string]bool {
	m := make(map[string]bool, len(v.PopulatedFor))
	for _, c := range v.PopulatedFor {
		m[c] = true
	}
	return m
}
