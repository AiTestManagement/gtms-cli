package adapter

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/prompt"
	"github.com/aitestmanagement/gtms-cli/internal/scaffold"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for the adapter variable contract (BUG-144). They bind the three code sets
// (promptVars, tier1Vars, gtmsEnv) and the three guide tables in reference/adapter-guide.md
// to the single declaration in varcontract.go. See that file's header.

// fullContext returns an AdapterContext with every contract-relevant field set to a
// distinct sentinel, so a name set or a value can be compared exactly. RunDir == ProjectRoot
// keeps adapterFacingPath a no-op (no absolutization), so the carrier values stay literal.
func fullContext() *AdapterContext {
	return &AdapterContext{
		TaskID:             "task-11111111",
		Command:            "create",
		Reference:          "REF",
		TestCase:           "TC",
		TestCaseContent:    "CONTENT",
		OutputDir:          "OUTDIR",
		OutputSubdir:       "SUB/",
		ArtefactFile:       "art.txt",
		TestCaseFile:       "tc.md",
		PromptTemplate:     "PT",
		Branch:             "BR",
		Repo:               "REPO",
		ProjectRoot:        "ROOT",
		WorkDir:            "WD",
		ResultFile:         "RF",
		AssembledPrompt:    "PROMPT",
		PromptFile:         "PF",
		Focus:              "FOCUS",
		Context:            "CTX",
		ContextFile:        "CTXF",
		Guides:             "GUIDES",
		Environment:        "ENV",
		RunName:            "RUN",
		TestCaseIDs:        "IDS",
		TestCaseName:       "NAME",
		TestCaseHash:       "HASH",
		TCTitle:            "TITLE",
		TCRequirement:      "REQ",
		TCPriority:         "PRIO",
		TestType:           "TYPE",
		TemplateFile:       "TMPL",
		OutputFile:         "OUTFILE",
		ResultTemplate:     "RT",
		ResultValue:        "RV",
		ResultTestCase:     "RTC",
		ResultTestCaseHash: "RTCH",
		ResultFramework:    "RFW",
		RunDir:             "ROOT",
	}
}

func keysOf(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// gtmsNamesOf extracts the GTMS_ names from a slice of "NAME=value" env entries.
func gtmsNamesOf(env []string) []string {
	var names []string
	for _, e := range env {
		if !strings.HasPrefix(e, "GTMS_") {
			continue
		}
		if i := strings.IndexByte(e, '='); i >= 0 {
			names = append(names, e[:i])
		}
	}
	sort.Strings(names)
	return names
}

// --- AC2: each code set equals the declaration for its surface ---

func TestVarContract_PromptSurfaceMatchesDeclaration(t *testing.T) {
	got := keysOf(promptVars(fullContext(), "FW", "FLAGFOCUS"))
	assert.Equal(t, contractPromptNames(), got,
		"promptVars keys must equal the prompt names the contract declares (BUG-144 AC2)")
}

func TestVarContract_Tier1SurfaceMatchesDeclaration(t *testing.T) {
	got := keysOf(tier1Vars(fullContext()))
	assert.Equal(t, contractTier1Names(), got,
		"tier1Vars keys must equal the Tier 1 names the contract declares (BUG-144 AC2)")
}

func TestVarContract_Tier2SurfaceMatchesDeclaration(t *testing.T) {
	// Force=true so GTMS_FORCE is present and the full 36-name set is exercised.
	ac := fullContext()
	ac.Force = true
	got := gtmsNamesOf(gtmsEnv(ac))
	assert.Equal(t, contractTier2Names(), got,
		"gtmsEnv GTMS_ names must equal the Tier 2 names the contract declares (BUG-144 AC2)")
}

// --- AC9: the 16-placeholder guarantee the old source-shape test kept ---

func TestVarContract_PromptHasExactly16Placeholders(t *testing.T) {
	assert.Len(t, contractPromptNames(), 16,
		"the prompt surface has exactly 16 placeholders (BUG-144 AC9, replacing TestSourceShape_PromptVarsCompleteness)")
	assert.Len(t, keysOf(promptVars(fullContext(), "FW", "FC")), 16)
}

// --- AC3: a made-up variable marked for one surface is expected only there ---

func TestVarContract_MadeUpVariableIsolatedToItsSurface(t *testing.T) {
	base := adapterVariableContract

	withPrompt := append(append([]adapterVar{}, base...),
		adapterVar{Prompt: "made_up_only", Size: sizeShort, PopulatedFor: []string{"create"}})
	assert.Contains(t, promptNamesOf(withPrompt), "made_up_only", "made-up prompt var should appear on the prompt surface")
	assert.NotContains(t, tier1NamesOf(withPrompt), "made_up_only", "made-up prompt var must not appear on Tier 1")
	assert.NotContains(t, tier2NamesOf(withPrompt), "made_up_only", "made-up prompt var must not appear on Tier 2")

	withTier1 := append(append([]adapterVar{}, base...),
		adapterVar{Tier1: "made_up_only", Size: sizeShort, PopulatedFor: []string{"create"}})
	assert.Contains(t, tier1NamesOf(withTier1), "made_up_only")
	assert.NotContains(t, promptNamesOf(withTier1), "made_up_only")
	assert.NotContains(t, tier2NamesOf(withTier1), "made_up_only")

	withTier2 := append(append([]adapterVar{}, base...),
		adapterVar{Tier2: "GTMS_MADE_UP_ONLY", Size: sizeShort, PopulatedFor: []string{"create"}})
	assert.Contains(t, tier2NamesOf(withTier2), "GTMS_MADE_UP_ONLY")
	assert.NotContains(t, promptNamesOf(withTier2), "GTMS_MADE_UP_ONLY")
	assert.NotContains(t, tier1NamesOf(withTier2), "GTMS_MADE_UP_ONLY")
}

// --- AC7: the three code sets are DIFFERENT by design; no parity is asserted ---

func TestVarContract_SurfacesDifferByDesign(t *testing.T) {
	prompt := contractPromptNames()
	tier1 := contractTier1Names()
	tier2 := contractTier2Names()

	assert.NotEqual(t, tier1, prompt, "Tier 1 and prompt sets are meant to differ")
	// framework is prompt-only; prompt (the variable) and task_id are command-only.
	assert.Contains(t, prompt, "framework")
	assert.NotContains(t, tier1, "framework")
	assert.Contains(t, tier1, "prompt")
	assert.NotContains(t, prompt, "prompt")
	assert.Contains(t, tier1, "task_id")
	assert.NotContains(t, prompt, "task_id")
	// Tier 2 has names with no Tier 1 / prompt twin.
	assert.Contains(t, tier2, "GTMS_COMMAND")
	assert.NotContains(t, tier1, "command")
}

// --- AC8: characterisation -- exact names AND values for one fixed context ---

func TestVarContract_Tier1ValuesUnchanged(t *testing.T) {
	want := map[string]string{
		"prompt":           "PROMPT",
		"prompt_file":      "PF",
		"artefact_file":    "art.txt",
		"testcase_file":    "tc.md",
		"output_dir":       "OUTDIR",
		"output_subdir":    "SUB/",
		"reference":        "REF",
		"testcase":         "TC",
		"testcase_content": "CONTENT",
		"branch":           "BR",
		"prompt_template":  "PT",
		"repo":             "REPO",
		"task_id":          "task-11111111",
		"result_file":      "RF",
		"project_root":     "ROOT",
		"work_dir":         "WD",
		"focus":            "FOCUS",
		"context":          "CTX",
		"context_file":     "CTXF",
		"guides":           "GUIDES",
		"environment":      "ENV",
		"run":              "RUN",
		"tc_ids":           "IDS",
		"tc_name":          "NAME",
	}
	assert.Equal(t, want, tier1Vars(fullContext()))
}

func TestVarContract_PromptValuesUnchanged(t *testing.T) {
	// framework and focus come from the flags, not the AdapterContext. ac.Focus is
	// "FOCUS"; the prompt focus is the flag value "FLAGFOCUS" -- the preserved behaviour.
	want := map[string]string{
		"reference":        "REF",
		"testcase":         "TC",
		"testcase_content": "CONTENT",
		"output_dir":       "OUTDIR",
		"output_subdir":    "SUB/",
		"artefact_file":    "art.txt",
		"testcase_file":    "tc.md",
		"branch":           "BR",
		"framework":        "FW",
		"focus":            "FLAGFOCUS",
		"context":          "CTX",
		"context_file":     "CTXF",
		"guides":           "GUIDES",
		"environment":      "ENV",
		"tc_ids":           "IDS",
		"tc_name":          "NAME",
	}
	assert.Equal(t, want, promptVars(fullContext(), "FW", "FLAGFOCUS"))
}

func TestVarContract_Tier2ValuesUnchanged(t *testing.T) {
	want := map[string]string{
		"GTMS_TASK_ID":              "task-11111111",
		"GTMS_COMMAND":              "create",
		"GTMS_REFERENCE":            "REF",
		"GTMS_TESTCASE":             "TC",
		"GTMS_TESTCASE_CONTENT":     "CONTENT",
		"GTMS_OUTPUT_DIR":           "OUTDIR",
		"GTMS_OUTPUT_SUBDIR":        "SUB/",
		"GTMS_ARTEFACT_FILE":        "art.txt",
		"GTMS_TESTCASE_FILE":        "tc.md",
		"GTMS_PROMPT_TEMPLATE":      "PT",
		"GTMS_BRANCH":               "BR",
		"GTMS_REPO":                 "REPO",
		"GTMS_PROJECT_ROOT":         "ROOT",
		"GTMS_WORK_DIR":             "WD",
		"GTMS_RESULT_FILE":          "RF",
		"GTMS_FOCUS":                "FOCUS",
		"GTMS_CONTEXT":              "CTX",
		"GTMS_CONTEXT_FILE":         "CTXF",
		"GTMS_GUIDES":               "GUIDES",
		"GTMS_PROMPT_FILE":          "PF",
		"GTMS_ENVIRONMENT":          "ENV",
		"GTMS_RUN":                  "RUN",
		"GTMS_TC_IDS":               "IDS",
		"GTMS_TC_NAME":              "NAME",
		"GTMS_TESTCASE_HASH":        "HASH",
		"GTMS_TC_TITLE":             "TITLE",
		"GTMS_TC_REQUIREMENT":       "REQ",
		"GTMS_TC_PRIORITY":          "PRIO",
		"GTMS_TEST_TYPE":            "TYPE",
		"GTMS_TEMPLATE_FILE":        "TMPL",
		"GTMS_OUTPUT_FILE":          "OUTFILE",
		"GTMS_RESULT_TEMPLATE":      "RT",
		"GTMS_RESULT_VALUE":         "RV",
		"GTMS_RESULT_TESTCASE":      "RTC",
		"GTMS_RESULT_TESTCASE_HASH": "RTCH",
		"GTMS_RESULT_FRAMEWORK":     "RFW",
	}
	ac := fullContext() // Force=false
	got := map[string]string{}
	for _, e := range gtmsEnv(ac) {
		i := strings.IndexByte(e, '=')
		got[e[:i]] = e[i+1:]
	}
	assert.Equal(t, want, got, "Tier 2 names and values unchanged with --force absent")
	assert.NotContains(t, got, "GTMS_FORCE", "GTMS_FORCE must be absent without --force")
}

func TestVarContract_GtmsForceConditional(t *testing.T) {
	off := gtmsNamesOf(gtmsEnv(fullContext()))
	assert.NotContains(t, off, "GTMS_FORCE", "GTMS_FORCE absent when Force is false")

	ac := fullContext()
	ac.Force = true
	onEnv := gtmsEnv(ac)
	assert.Contains(t, gtmsNamesOf(onEnv), "GTMS_FORCE", "GTMS_FORCE present when Force is true")
	assert.Contains(t, onEnv, "GTMS_FORCE=true", "GTMS_FORCE value is literally true")

	// The declaration marks GTMS_FORCE conditional; nothing else is.
	spec, ok := findByTier2("GTMS_FORCE")
	require.True(t, ok)
	assert.Equal(t, presenceForceFlag, spec.Presence)
	for _, v := range adapterVariableContract {
		if v.Tier2 != "GTMS_FORCE" {
			assert.Equal(t, presenceAlways, v.Presence, "%q must be presenceAlways", v.Tier2)
		}
	}
}

// --- AC4 / AC5: the three guide tables match the declaration ---

func guidePath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")
	dir := filepath.Dir(thisFile)
	// internal/adapter/ -> repo root -> reference/adapter-guide.md
	return filepath.Join(dir, "..", "..", "reference", "adapter-guide.md")
}

type guideRow struct {
	name         string
	size         string          // "Short" or "Unbounded"
	populatedFor map[string]bool // canonical command set
}

// parseGuideTable returns the rows of the markdown table that begins after the given
// heading and ends at the next heading. Each table row has the layout
// | `name` | description | Size | Populated for |. name strips surrounding backticks and
// any {} braces; size strips ** markers; populatedFor applies the BUG-144 parse rule.
func parseGuideTable(t *testing.T, guide, heading string) []guideRow {
	t.Helper()
	lines := strings.Split(guide, "\n")
	start := -1
	for i, ln := range lines {
		if strings.TrimSpace(ln) == heading {
			start = i
			break
		}
	}
	require.NotEqual(t, -1, start, "heading %q not found in guide", heading)

	var rows []guideRow
	for i := start + 1; i < len(lines); i++ {
		ln := strings.TrimSpace(lines[i])
		if strings.HasPrefix(ln, "#") { // next heading ends the section
			break
		}
		if !strings.HasPrefix(ln, "| `") { // only backticked-first-cell data rows
			continue
		}
		cells := strings.Split(ln, "|")
		// cells = ["", " `name` ", " desc ", " Size ", " Populated for ", ""]
		if len(cells) < 5 {
			continue
		}
		name := firstBacktick(cells[1])
		name = strings.TrimPrefix(name, "{")
		name = strings.TrimSuffix(name, "}")
		size := normaliseSize(cells[len(cells)-3])
		pf := parsePopulatedFor(cells[len(cells)-2])
		rows = append(rows, guideRow{name: name, size: size, populatedFor: pf})
	}
	require.NotEmpty(t, rows, "no rows parsed under %q", heading)
	return rows
}

func firstBacktick(cell string) string {
	s := strings.TrimSpace(cell)
	s = strings.TrimPrefix(s, "`")
	if i := strings.IndexByte(s, '`'); i >= 0 {
		return s[:i]
	}
	return s
}

func normaliseSize(cell string) string {
	s := strings.TrimSpace(cell)
	s = strings.ReplaceAll(s, "*", "")
	return strings.TrimSpace(s)
}

// parsePopulatedFor reduces a "Populated for" cell to a canonical command set: the command
// tokens before the first "(", with "All" expanding to every command. Parenthesised text
// is a condition, not a command, and is ignored (BUG-144 parse rule).
func parsePopulatedFor(cell string) map[string]bool {
	head := cell
	if i := strings.IndexByte(head, '('); i >= 0 {
		head = head[:i]
	}
	head = strings.ToLower(head)
	set := map[string]bool{}
	if strings.Contains(head, "all") {
		for _, c := range allCommands {
			set[c] = true
		}
		return set
	}
	for _, c := range allCommands {
		if strings.Contains(head, c) {
			set[c] = true
		}
	}
	return set
}

func assertTableMatchesDeclaration(t *testing.T, rows []guideRow, declNames []string, lookup func(string) (adapterVar, bool), surface string) {
	t.Helper()
	var names []string
	for _, r := range rows {
		names = append(names, r.name)
		spec, ok := lookup(r.name)
		require.Truef(t, ok, "%s guide row %q is not in the declaration", surface, r.name)
		assert.Equalf(t, spec.Size.String(), r.size, "%s %q size mismatch: guide=%q decl=%q", surface, r.name, r.size, spec.Size.String())
		assert.Equalf(t, spec.populatedForSet(), r.populatedFor, "%s %q Populated-for mismatch", surface, r.name)
	}
	sort.Strings(names)
	assert.Equalf(t, declNames, names, "%s guide table name set differs from the declaration", surface)
}

func TestVarContract_GuideTablesMatchDeclaration(t *testing.T) {
	data, err := os.ReadFile(guidePath(t))
	require.NoError(t, err, "adapter-guide.md must be readable next to the source (AC5 -- no skip)")
	guide := string(data)

	tier1 := parseGuideTable(t, guide, "#### Tier 1 command-template variables")
	assertTableMatchesDeclaration(t, tier1, contractTier1Names(), findByTier1, "Tier1")

	prompt := parseGuideTable(t, guide, "#### Prompt-template placeholders")
	assertTableMatchesDeclaration(t, prompt, contractPromptNames(), findByPrompt, "Prompt")

	tier2 := parseGuideTable(t, guide, "### Environment Variable Reference")
	assertTableMatchesDeclaration(t, tier2, contractTier2Names(), findByTier2, "Tier2")
}

// AC8: the guide's GTMS_FORCE exception sentence agrees with the declaration.
func TestVarContract_GuideStatesGtmsForceException(t *testing.T) {
	data, err := os.ReadFile(guidePath(t))
	require.NoError(t, err)
	guide := string(data)
	assert.Contains(t, guide, "`GTMS_FORCE` is exported only when `--force`",
		"the guide must state the GTMS_FORCE exception, matching presenceForceFlag in the declaration")
}

// --- AC6: shipped files use only declared variables ---

var scriptGtmsPattern = regexp.MustCompile(`\$\{?(GTMS_[A-Z0-9_]+)`)
var tier1PlaceholderPattern = regexp.MustCompile(`\{([a-z_][a-z0-9_]*)\}`)

// gtmsRefsInScript returns the GTMS_ names a shell script reads as variables: every GTMS_
// name directly after $ or ${. A GTMS_-like word used another way (e.g. the
// GTMS_PW_CLASSIFY heredoc delimiter in the playwright runner) is NOT a reference.
func gtmsRefsInScript(content string) []string {
	var out []string
	for _, m := range scriptGtmsPattern.FindAllStringSubmatch(content, -1) {
		out = append(out, m[1])
	}
	return out
}

// tier1PlaceholdersIn returns the {placeholder} names in a command template, excluding
// ${shell} braces (a match preceded by '$' is shell syntax, not a Tier 1 placeholder).
func tier1PlaceholdersIn(s string) []string {
	var out []string
	for _, m := range tier1PlaceholderPattern.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && s[m[0]-1] == '$' {
			continue
		}
		out = append(out, s[m[2]:m[3]])
	}
	return out
}

func declaredTier2() map[string]bool {
	m := map[string]bool{}
	for _, n := range contractTier2Names() {
		m[n] = true
	}
	return m
}

func declaredTier1() map[string]bool {
	m := map[string]bool{}
	for _, n := range contractTier1Names() {
		m[n] = true
	}
	return m
}

func TestVarContract_ShippedScriptsUseOnlyDeclaredVars(t *testing.T) {
	declared := declaredTier2()
	for _, preset := range []string{"manual", "bats", "playwright"} {
		preset := preset
		t.Run(preset, func(t *testing.T) {
			root := t.TempDir()
			_, err := scaffold.Init(scaffold.Options{ProjectRoot: root, Name: "p", Repo: "o/r", Preset: preset})
			require.NoError(t, err, "scaffold.Init(%s)", preset)

			adaptersDir := filepath.Join(root, "gtms", "adapters")
			found := 0
			refs := 0
			err = filepath.Walk(adaptersDir, func(path string, info os.FileInfo, werr error) error {
				if werr != nil || info.IsDir() {
					return werr
				}
				found++
				data, rerr := os.ReadFile(path)
				require.NoError(t, rerr)
				for _, name := range gtmsRefsInScript(string(data)) {
					refs++
					assert.Truef(t, declared[name], "shipped script %s reads %s, which the declaration does not contain", path, name)
				}
				return nil
			})
			require.NoError(t, err)
			assert.Positive(t, found, "at least one script under gtms/adapters/")
			assert.Positive(t, refs, "scripts should read some GTMS_ variables")
		})
	}
}

// Positive control for the script check: a made-up GTMS_ variable is rejected.
func TestVarContract_ScriptCheckRejectsUnknownGtmsVar(t *testing.T) {
	declared := declaredTier2()
	refs := gtmsRefsInScript(`#!/bin/sh
echo "$GTMS_TASK_ID" > "${GTMS_RESULT_FILE}"
cat <<'GTMS_PW_CLASSIFY'
marker, not a variable
GTMS_PW_CLASSIFY
echo "$GTMS_NOT_REAL"`)
	assert.Contains(t, refs, "GTMS_TASK_ID")
	assert.Contains(t, refs, "GTMS_RESULT_FILE")
	assert.Contains(t, refs, "GTMS_NOT_REAL")
	assert.NotContains(t, refs, "GTMS_PW_CLASSIFY", "heredoc delimiter is not a variable reference")
	assert.False(t, declared["GTMS_NOT_REAL"], "the made-up variable must not be declared")
}

// AC6 presets: real preset command/prompt-template placeholders are declared (today there
// are none), and the same check rejects deliberately-wrong copies.
func presetsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "scaffold", "presets")
}

func TestVarContract_PresetCommandsUseOnlyDeclaredVars(t *testing.T) {
	declaredCmd := declaredTier1()
	declaredPrompt := declaredPromptSet()
	entries, err := os.ReadDir(presetsDir(t))
	require.NoError(t, err)
	checked := 0
	commandRefs := 0
	promptTemplateRefs := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(presetsDir(t), e.Name()))
		require.NoError(t, rerr)
		checked++
		text := string(data)

		// AC6 part 1: {placeholder} names in any adapter command: value must be declared.
		// Real presets carry no command: value today, so this finds nothing; the control
		// test TestVarContract_PresetCheckRejectsUnknownPlaceholder proves the path.
		for _, cmd := range commandValuesFromPreset(text) {
			commandRefs++
			for _, ph := range tier1PlaceholdersIn(cmd) {
				assert.Truef(t, declaredCmd[ph], "preset %s command uses {%s}, not in the declaration", e.Name(), ph)
			}
		}

		// AC6 part 2: {placeholder} names in any prompt-template file a preset refers to
		// must be declared on the PROMPT surface. Resolve each referenced template against
		// the init'd project. Real presets refer to no prompt template today (asserted via
		// promptTemplateRefs == 0 below), so there is nothing to resolve; the control test
		// TestVarContract_PresetPromptTemplateCheckRejectsUnknownPlaceholder proves the path.
		refs := promptTemplateRefsFromPreset(text)
		assert.Emptyf(t, refs, "no shipped preset refers to a prompt template today; %s introduced %v -- wire it through the check below", e.Name(), refs)
		if len(refs) == 0 {
			continue
		}
		root := t.TempDir()
		_, ierr := scaffold.Init(scaffold.Options{ProjectRoot: root, Name: "p", Repo: "o/r", Preset: strings.TrimSuffix(e.Name(), ".yaml")})
		require.NoError(t, ierr)
		resolve := func(rel string) (string, bool) {
			b, rErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if rErr != nil {
				return "", false
			}
			return string(b), true
		}
		names, resolved := presetPromptPlaceholders(text, resolve)
		promptTemplateRefs += resolved
		for _, ph := range names {
			assert.Truef(t, declaredPrompt[ph], "preset %s prompt template uses {%s}, not in the declaration", e.Name(), ph)
		}
	}
	assert.Positive(t, checked, "at least one preset parsed")
	// Documented facts about the shipped presets today (BUG-144 AC6).
	assert.Zero(t, commandRefs, "no shipped preset defines an adapter command: value today")
	assert.Zero(t, promptTemplateRefs, "no shipped preset refers to a prompt-template file today")
}

// Positive control for the preset check: an unknown placeholder in an adapter command: is
// rejected, and a legitimate one is accepted.
func TestVarContract_PresetCheckRejectsUnknownPlaceholder(t *testing.T) {
	declared := declaredTier1()
	badPreset := `
adapters:
  create:
    bad:
      mode: sync
      command: "echo {reference} {not_real} > out.txt"
`
	var sawReference, sawNotReal bool
	for _, cmd := range commandValuesFromPreset(badPreset) {
		for _, ph := range tier1PlaceholdersIn(cmd) {
			switch ph {
			case "reference":
				sawReference = true
				assert.True(t, declared[ph], "reference is declared")
			case "not_real":
				sawNotReal = true
				assert.False(t, declared[ph], "not_real must be rejected")
			}
		}
	}
	assert.True(t, sawReference, "the check must see the legitimate placeholder")
	assert.True(t, sawNotReal, "the check must see (and reject) the unknown placeholder")

	// Shell ${VAR} braces in a command value are NOT Tier 1 placeholders.
	assert.Empty(t, tier1PlaceholdersIn(`echo ${HOME} "$GTMS_X"`), "shell braces are not Tier 1 placeholders")
	assert.Equal(t, []string{"reference"}, tier1PlaceholdersIn(`echo {reference} ${HOME}`))
}

// commandValuesFromPreset extracts every adapter `command:` scalar value from a preset's
// YAML text. Deliberately simple line scan: it only needs the right-hand side of a
// `command:` key, which in a preset is always a single-line scalar.
func commandValuesFromPreset(yamlText string) []string {
	return presetScalarValues(yamlText, "command:")
}

// promptTemplateRefsFromPreset extracts every adapter `prompt-template:` scalar value from
// a preset's YAML text (a single-line scalar, like command values).
func promptTemplateRefsFromPreset(yamlText string) []string {
	return presetScalarValues(yamlText, "prompt-template:")
}

func presetScalarValues(yamlText, key string) []string {
	var out []string
	for _, ln := range strings.Split(yamlText, "\n") {
		trimmed := strings.TrimSpace(ln)
		if !strings.HasPrefix(trimmed, key) {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, key))
		val = strings.Trim(val, `"'`)
		if val != "" {
			out = append(out, val)
		}
	}
	return out
}

func declaredPromptSet() map[string]bool {
	m := map[string]bool{}
	for _, n := range contractPromptNames() {
		m[n] = true
	}
	return m
}

// presetPromptPlaceholders returns the {placeholder} names found in every prompt-template
// file a preset refers to, using resolve to read each referenced file, and the number of
// templates it resolved (so a caller can assert whether any shipped preset refers to one).
func presetPromptPlaceholders(presetYAML string, resolve func(string) (string, bool)) (names []string, resolved int) {
	for _, ref := range promptTemplateRefsFromPreset(presetYAML) {
		body, ok := resolve(ref)
		if !ok {
			continue
		}
		resolved++
		names = append(names, tier1PlaceholdersIn(body)...)
	}
	return names, resolved
}

// Positive control for the preset prompt-template check (BUG-144 AC6): a prompt-template a
// preset refers to whose body holds an unknown placeholder is rejected, and a legitimate
// one is accepted. No shipped preset refers to a prompt template today, so this control is
// what proves the resolve-and-check path works. The referenced file is written to disk and
// read back through the resolver, mirroring "a prompt-template file a preset refers to".
func TestVarContract_PresetPromptTemplateCheckRejectsUnknownPlaceholder(t *testing.T) {
	declaredPrompt := declaredPromptSet()

	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "prompts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "prompts", "ctrl.md"), []byte("hello {reference} and {not_real}\n"), 0o644))

	badPreset := `
adapters:
  create:
    bad:
      mode: sync
      prompt-template: prompts/ctrl.md
      command: "echo hi > out.txt"
`
	resolve := func(rel string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", false
		}
		return string(b), true
	}

	names, resolved := presetPromptPlaceholders(badPreset, resolve)
	require.Equal(t, 1, resolved, "the referenced prompt template must be resolved")

	var sawReference, sawNotReal bool
	for _, ph := range names {
		switch ph {
		case "reference":
			sawReference = true
			assert.True(t, declaredPrompt[ph], "reference is a declared prompt placeholder")
		case "not_real":
			sawNotReal = true
			assert.False(t, declaredPrompt[ph], "not_real must be rejected")
		}
	}
	assert.True(t, sawReference, "the check must see the legitimate placeholder")
	assert.True(t, sawNotReal, "the check must see (and reject) the unknown placeholder")

	// A missing referenced file resolves to nothing, not a false pass or a panic.
	_, missing := presetPromptPlaceholders("prompt-template: prompts/does-not-exist.md\n", resolve)
	assert.Zero(t, missing, "an unresolved reference is not counted")
}

// --- BUG-144 cycle 2: PopulatedFor must be tied to runtime, not to the docs ---
//
// The reviewers found that PopulatedFor was copied from the guide tables and checked only
// against them, never against what the code fills in. This characterisation builds the
// AdapterContext through the REAL builder (buildAdapterContext) plus the same preamble
// InvokeWithRoot runs (readGuides, the automate-only test-case-content read, prompt
// assembly, and ac.Force = flags.Force), for each command's realistic adapter variant(s),
// over one fixed fixture. It records which declared variables come out non-empty for each
// command (UNION over that command's variants) and asserts the declaration equals that.
//
// "Realistic variant(s)" per command (the shipped presets' adapters):
//   create   -> built-in create
//   automate -> framework bats (a real automation framework; manual automate is a no-op hint)
//   prime    -> manual-prime (every shipped prime adapter is framework: manual)
//   execute  -> manual-execute UNION wired bats execute (both ship in the bats preset)
//
// Framework-variant conditions (e.g. output_subdir on execute is the non-manual path only;
// result_* and the manual-prime fields are the manual path only) are NOT encoded in the
// declaration (it carries only the command set plus the GTMS_FORCE presence flag); they are
// stated in the guide's condition text. See REV-311.

type charVariant struct {
	command   string
	adapter   string
	framework string // resolved.Config.Framework
	flags     CommandFlags
}

func buildCharContext(t *testing.T, root string, cfg *config.Config, owner *testcase.Owner, vo ValidatedTestCaseOwner, v charVariant, target string) *AdapterContext {
	t.Helper()
	resolved := &ResolvedAdapter{
		Command: v.command,
		Name:    v.adapter,
		Config: &config.AdapterConfig{
			PromptTemplate: "prompts/p.md",
			GuideDir:       "guides",
			Framework:      v.framework,
		},
	}
	resultPath := filepath.Join(root, ".gtms", "results", "task-char0001.handoff.yaml")
	ac := buildAdapterContext(root, "task-char0001", resolved, target, v.flags, "main", cfg, root, resultPath, "", vo)

	// Mirror the InvokeWithRoot preamble (invoker.go ~431-475) with the SAME real
	// functions, so the characterisation reflects runtime, not a hand-filled struct.
	ac.Force = v.flags.Force
	guides, err := readGuides(root, resolved.Config.GuideDir)
	require.NoError(t, err)
	ac.Guides = guides
	if v.command == "automate" {
		if src := ownerSource(v.flags.Owner); src != "" {
			if data, rerr := os.ReadFile(filepath.Join(root, src)); rerr == nil {
				ac.TestCaseContent = string(data)
			}
		}
	}
	if resolved.Config.PromptTemplate != "" {
		assembled, aerr := prompt.Assemble(filepath.Join(root, resolved.Config.PromptTemplate), promptVars(ac, v.flags.Framework, v.flags.Focus))
		require.NoError(t, aerr)
		ac.AssembledPrompt = assembled
		ac.PromptFile = filepath.Join(root, ".gtms", "tmp", "task-char0001-prompt.md")
	}
	return ac
}

func rowNonEmpty(row adapterVar, ac *AdapterContext, framework, focus string) bool {
	if row.Tier1 != "" && tier1Vars(ac)[row.Tier1] != "" {
		return true
	}
	if row.Prompt != "" && promptVars(ac, framework, focus)[row.Prompt] != "" {
		return true
	}
	if row.Tier2 != "" {
		for _, e := range gtmsEnv(ac) {
			if strings.HasPrefix(e, row.Tier2+"=") && e != row.Tier2+"=" {
				return true
			}
		}
	}
	return false
}

func rowLabel(row adapterVar) string {
	switch {
	case row.Tier2 != "":
		return row.Tier2
	case row.Tier1 != "":
		return row.Tier1
	default:
		return row.Prompt
	}
}

func TestVarContract_PopulatedForMatchesRuntime(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{
		"gtms/test/cases/grp", "gtms/manual/records", "gtms/manual/templates",
		"guides", "prompts", ".gtms/results", ".gtms/tmp", "out",
	} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, d), 0o755))
	}

	// A test case in a SUBFOLDER so deriveOutputSubdir returns a non-empty subdir.
	tc := `---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-char0001
title: Characterisation TC
requirement: REQ-1
priority: Medium
---

## Steps
1. Do something
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms/test/cases/grp/tc-char0001-x.md"), []byte(tc), 0o644))
	// A valid manual result file so manual execute populates the GTMS_RESULT_* fields.
	mr := `test_case_id: tc-char0001
test_case_hash: 0123456789abcdef
framework: manual
result: pass
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms/manual/records/tc-char0001--manual.result.yaml"), []byte(mr), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "guides/g.md"), []byte("# guide\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "prompts/p.md"), []byte("prompt body {reference}\n"), 0o644))

	cfg := &config.Config{Project: config.ProjectConfig{Name: "n", Repo: "org/repo"}}
	owner, err := testcase.ResolveOwner(root, "tc-char0001")
	require.NoError(t, err, "resolving owner")
	vo := ValidatedTestCaseOwner{
		Hash:     "0123456789abcdef",
		Metadata: testcase.Metadata{Title: "Characterisation TC", Requirement: "REQ-1", Priority: "Medium", TestType: "Functional"},
	}

	variants := []charVariant{
		{command: "create", adapter: "built-in-create", framework: "", flags: CommandFlags{
			Reference: "REQ-1", Name: "nm", Focus: "foc", Context: "ctx", ContextFile: "cf.txt",
			ResolvedOutputDir: filepath.Join(root, "out"), Folder: "grp",
		}},
		{command: "automate", adapter: "agent-automate", framework: "bats", flags: CommandFlags{
			Owner: owner, Framework: "bats", Environment: "env", Context: "ctx", ContextFile: "cf.txt", Force: true,
		}},
		{command: "prime", adapter: "manual-prime-script", framework: "manual", flags: CommandFlags{
			Owner: owner, Framework: "manual", Environment: "env", Context: "ctx", ContextFile: "cf.txt", Force: true, Run: "runx",
		}},
		{command: "execute", adapter: "manual-execute-script", framework: "manual", flags: CommandFlags{
			Owner: owner, Framework: "manual", Environment: "env", ArtefactFile: "art.md", Run: "runx",
		}},
		{command: "execute", adapter: "bats-runner", framework: "bats", flags: CommandFlags{
			Owner: owner, Framework: "bats", Environment: "env", ArtefactFile: "art.md", Run: "runx",
		}},
	}

	type bc struct {
		ac        *AdapterContext
		framework string
		focus     string
	}
	built := map[string][]bc{}
	for _, v := range variants {
		target := "tc-char0001"
		if v.command == "create" {
			target = "REQ-1"
		}
		ac := buildCharContext(t, root, cfg, owner, vo, v, target)
		built[v.command] = append(built[v.command], bc{ac: ac, framework: v.flags.Framework, focus: v.flags.Focus})
	}

	commands := []string{"create", "automate", "execute", "prime"}
	for _, row := range adapterVariableContract {
		derived := map[string]bool{}
		for _, cmd := range commands {
			for _, b := range built[cmd] {
				if rowNonEmpty(row, b.ac, b.framework, b.focus) {
					derived[cmd] = true
					break
				}
			}
		}
		assert.Equalf(t, row.populatedForSet(), derived,
			"PopulatedFor for %q does not match what the real path fills in (declaration vs runtime). Fix the declaration/guide, not this test.", rowLabel(row))
	}
}
