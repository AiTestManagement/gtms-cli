package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/adapter"
	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// BUG-276: the create "Next:" block offers `gtms automate` on a project whose automate
// default is for a script framework (Decision 1), for every create adapter (Decision 4),
// with the Tip line kept by BUG-252's rule (Decision 5). Every other project gets the block
// it got before, byte for byte.

const (
	bug276Tip       = "Tip: edit gtms/adapters/manual-create-script.sh to customise the test case template"
	bug276TipV020   = "Tip: edit gtms/adapters/create-skeleton.sh to customise the test case template"
	bug276ManualLn  = "gtms prime <tc-id> --framework manual   -- stamp a manual result template"
	bug276AgentLn   = "gtms prime <tc-id> --adapter agent-prime --run <name>  -- stamp an agent result template"
	bug276StatusLn  = "gtms status <folder>           -- see your test cases in the pipeline"
	bug276AutoLn    = "gtms automate <tc-id>          -- automate a test case"
	bug276AutoBlock = bug276StatusLn + "\nor\n" + bug276AutoLn
)

var bug276CreateAdapters = []string{
	"manual-create", "manual-create-script", "agent-create", "agent-create-script", "team-create",
}

// withCreateHintConfig makes cfg the loaded configuration for the test and puts the old one
// back afterwards.
func withCreateHintConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	saved := appConfig
	t.Cleanup(func() { appConfig = saved })
	appConfig = cfg
}

// bug276Config builds a configuration shaped like the bats preset's: a create default, a
// prime default of manual-prime, and the automate settings the row gives.
func bug276Config(automateDefault string, automate map[string]*config.AdapterConfig) *config.Config {
	cfg := &config.Config{
		Guidance: true,
		Adapters: map[string]map[string]*config.AdapterConfig{
			"create": {"manual-create": {Mode: "sync"}},
			"prime":  {"manual-prime": {Mode: "sync", Framework: "manual"}},
		},
		Defaults: map[string]string{
			"create": "manual-create",
			"prime":  "manual-prime",
		},
	}
	if automate != nil {
		cfg.Adapters["automate"] = automate
	}
	if automateDefault != "" {
		cfg.Defaults["automate"] = automateDefault
	}
	return cfg
}

// bug276Today is the block each create adapter got before BUG-276 (BUG-252's split).
func bug276Today(adapter, tip string) string {
	if isAgentCreate(adapter) {
		return bug276StatusLn + "\nor\n" + bug276AgentLn
	}
	if tip != "" {
		return bug276StatusLn + "\nor\n" + bug276ManualLn + "\n" + tip
	}
	return bug276StatusLn + "\nor\n" + bug276ManualLn
}

// bug276Automate is the block each create adapter gets on a script project.
func bug276Automate(adapter, tip string) string {
	if !isAgentCreate(adapter) && tip != "" {
		return bug276AutoBlock + "\n" + tip
	}
	return bug276AutoBlock
}

// TestBuildCreateHint_AC5Grid_BUG276 runs every create adapter against every row of AC5,
// with and without a Tip offered, and checks the block byte for byte.
func TestBuildCreateHint_AC5Grid_BUG276(t *testing.T) {
	rows := []struct {
		name     string
		cfg      *config.Config
		automate bool
	}{
		{"other-framework", bug276Config("agent-automate", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync", Framework: "bats"}}), true},
		{"playwright-framework", bug276Config("agent-automate", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync", Framework: "playwright"}}), true},
		{"no-framework", bug276Config("agent-automate", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync"}}), true},
		{"default-with-no-entry", bug276Config("agent-automate", nil), true},
		{"default-with-no-entry-other-adapters", bug276Config("agent-automate", map[string]*config.AdapterConfig{
			"aa-auto": {Mode: "sync", Framework: "manual"}}), true},
		{"framework-manual", bug276Config("agent-automate", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync", Framework: "manual"}}), false},
		{"default-manual-prime", bug276Config("manual-prime", map[string]*config.AdapterConfig{
			"manual-prime": {Mode: "sync", Framework: "bats", Command: "true"}}), false},
		{"no-default-one-adapter", bug276Config("", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync", Framework: "bats"}}), false},
		{"no-default-several-adapters", bug276Config("", map[string]*config.AdapterConfig{
			"agent-automate": {Mode: "sync", Framework: "bats"},
			"aa-auto":        {Mode: "sync", Framework: "bats"}}), false},
		{"no-default-no-prime-default", func() *config.Config {
			c := bug276Config("", map[string]*config.AdapterConfig{
				"agent-automate": {Mode: "sync", Framework: "bats"}})
			delete(c.Defaults, "prime")
			return c
		}(), false},
		{"no-configuration", nil, false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			withCreateHintConfig(t, row.cfg)
			assert.Equal(t, row.automate, createHintNamesAutomate())
			for _, a := range bug276CreateAdapters {
				for _, tip := range []string{"", bug276Tip} {
					got := buildCreateHint(a, tip)
					want := bug276Today(a, tip)
					if row.automate {
						want = bug276Automate(a, tip)
						assert.NotContains(t, got, "gtms prime", "adapter %s", a)
						assert.NotContains(t, got, "agent-prime", "adapter %s", a)
					} else {
						assert.NotContains(t, got, "gtms automate", "adapter %s", a)
					}
					assert.Equal(t, want, got, "adapter %s, tip %q", a, tip)
				}
			}
		})
	}
}

// TestBuildCreateHint_NoConfigByteExact_BUG276: with no configuration, and with one that has
// no defaults.automate, the person's block is the built-in create block byte for byte.
func TestBuildCreateHint_NoConfigByteExact_BUG276(t *testing.T) {
	builtIn := strings.TrimRight(config.DefaultGuidance()["create"], "\n")
	withCreateHintConfig(t, nil)
	assert.Equal(t, builtIn, buildCreateHint("manual-create", ""))

	withCreateHintConfig(t, bug276Config("", nil))
	assert.Equal(t, builtIn, buildCreateHint("manual-create", ""))

	cfg := bug276Config("", nil)
	cfg.Defaults = nil
	withCreateHintConfig(t, cfg)
	assert.Equal(t, builtIn, buildCreateHint("manual-create", ""))
}

// TestCreateAutomateLine_Shape_BUG276: Decision 3 spacing, ASCII, no word "preset", no real
// test case ID.
func TestCreateAutomateLine_Shape_BUG276(t *testing.T) {
	assert.Equal(t, "gtms automate <tc-id>"+strings.Repeat(" ", 10)+"-- automate a test case", createAutomateLine)
	assert.Equal(t, strings.Index(createStatusLine, "--"), strings.Index(createAutomateLine, "--"),
		"the two `--` columns should line up")

	withCreateHintConfig(t, bug276Config("agent-automate", nil))
	idPattern := regexp.MustCompile(`tc-[0-9a-f]{8}`)
	for _, a := range bug276CreateAdapters {
		h := buildCreateHint(a, bug276Tip)
		for i, b := range []byte(h) {
			require.Less(t, b, byte(128), "non-ASCII byte %d in hint %q", i, h)
		}
		assert.NotContains(t, strings.ToLower(h), "preset")
		assert.False(t, idPattern.MatchString(h), "hint holds a test case ID: %q", h)
	}
}

// TestCreateNextBody_ScriptProject_BUG276 covers AC6 and AC7 at the function level: shipped
// texts get the automate block with their own Tip; a missing, empty or create-less file gets
// no Tip; an edited block and `create: ""` return as before.
func TestCreateNextBody_ScriptProject_BUG276(t *testing.T) {
	withCreateHintConfig(t, bug276Config("agent-automate", map[string]*config.AdapterConfig{
		"agent-automate": {Mode: "sync", Framework: "bats"}}))

	v020 := "create: |\n" +
		"  gtms status <folder>           -- see your test cases in the pipeline\n" +
		"  or\n" +
		"  gtms prime <tc-id> --framework manual   -- record a manual test result\n" +
		"  " + bug276TipV020 + "\n"
	v041 := "create: |\n" +
		"  gtms status <folder>           -- see your test cases in the pipeline\n" +
		"  or\n" +
		"  gtms prime <tc-id> --framework manual   -- record a manual test result\n" +
		"  " + bug276Tip + "\n"

	t.Run("v020-text", func(t *testing.T) {
		dir := writeGuidance(t, v020)
		assert.Equal(t, bug276AutoBlock+"\n"+bug276TipV020, createNextBody(dir, "manual-create"))
		assert.Equal(t, bug276AutoBlock, createNextBody(dir, "agent-create"))
	})
	t.Run("v041-text", func(t *testing.T) {
		dir := writeGuidance(t, v041)
		for _, a := range []string{"manual-create", "manual-create-script", "team-create"} {
			assert.Equal(t, bug276AutoBlock+"\n"+bug276Tip, createNextBody(dir, a))
		}
		assert.Equal(t, bug276AutoBlock, createNextBody(dir, "agent-create-script"))
	})
	t.Run("no-file", func(t *testing.T) {
		dir := t.TempDir()
		for _, a := range bug276CreateAdapters {
			assert.Equal(t, bug276AutoBlock, createNextBody(dir, a))
		}
		_, err := os.Stat(filepath.Join(dir, ".gtms", "guidance.yaml"))
		assert.True(t, os.IsNotExist(err), "the create must not write the guidance file")
	})
	t.Run("empty-file", func(t *testing.T) {
		dir := writeGuidance(t, "")
		assert.Equal(t, bug276AutoBlock, createNextBody(dir, "manual-create"))
	})
	t.Run("no-create-key", func(t *testing.T) {
		dir := writeGuidance(t, "init: |\n  hello\nprime: |\n  hi\n")
		assert.Equal(t, bug276AutoBlock, createNextBody(dir, "manual-create"))
	})
	t.Run("edited-block-verbatim", func(t *testing.T) {
		dir := writeGuidance(t, "create: |\n  OUR TEAM: add the case to the board\n")
		assert.Equal(t, "OUR TEAM: add the case to the board\n", createNextBody(dir, "manual-create"))
		assert.Equal(t, "OUR TEAM: add the case to the board\n", createNextBody(dir, "agent-create"))
	})
	t.Run("empty-create-key", func(t *testing.T) {
		dir := writeGuidance(t, "create: \"\"\n")
		assert.Equal(t, "", createNextBody(dir, "manual-create"))
	})
}

// TestCreateNextBody_RenamedFolder_BUG276 is AC6's renamed GTMS folder, carried in Go: the
// renamed folder is made the active one, so its Tip is recognised as shipped text and the
// block is worked out (not printed as written) with that Tip.
func TestCreateNextBody_RenamedFolder_BUG276(t *testing.T) {
	savedParent := layout.ParentDir()
	t.Cleanup(func() { layout.InitFromParent(savedParent) })
	layout.InitFromParent("testing")
	require.Equal(t, "testing", layout.ParentDir())

	withCreateHintConfig(t, bug276Config("agent-automate", map[string]*config.AdapterConfig{
		"agent-automate": {Mode: "sync", Framework: "bats"}}))

	renamedTip := "Tip: edit testing/adapters/manual-create-script.sh to customise the test case template"
	dir := writeGuidance(t, "create: |\n"+
		"  gtms status <folder>           -- see your test cases in the pipeline\n"+
		"  or\n"+
		"  gtms prime <tc-id> --framework manual   -- stamp a manual result template\n"+
		"  "+renamedTip+"\n")
	assert.Equal(t, bug276AutoBlock+"\n"+renamedTip, createNextBody(dir, "manual-create"))
	assert.Equal(t, bug276AutoBlock, createNextBody(dir, "agent-create"))
}

// TestFormatCreateOutput_SeveralTestCasesOneBlock_BUG276 is AC8's create that makes several
// test cases, carried in Go: the formatter is given several created files and prints one
// automate block.
func TestFormatCreateOutput_SeveralTestCasesOneBlock_BUG276(t *testing.T) {
	root := t.TempDir()
	tcDir := filepath.Join(root, "gtms/test/cases", "suite")
	require.NoError(t, os.MkdirAll(tcDir, 0o755))
	var paths []string
	for _, id := range []string{"tc-0000aa01", "tc-0000aa02", "tc-0000aa03"} {
		fname := writeTCFixture(t, tcDir, id, "Case "+id)
		paths = append(paths, filepath.Join("gtms/test/cases", "suite", fname))
	}

	savedRoot := projectRoot
	t.Cleanup(func() { projectRoot = savedRoot })
	projectRoot = root
	withCreateHintConfig(t, bug276Config("agent-automate", map[string]*config.AdapterConfig{
		"agent-automate": {Mode: "sync", Framework: "bats"}}))

	res := &adapter.InvokeResult{
		TaskID:        "task-bug27601",
		Status:        "complete",
		Target:        "suite",
		Filename:      "task-bug27601-create-suite.md",
		Adapter:       "manual-create",
		Mode:          "sync",
		ArtifactCount: 3,
		ArtifactPaths: paths,
	}

	var stdout string
	stderr := captureStderr(t, func() {
		stdout = captureStdout(t, func() { formatCreateOutput(res, root) })
	})
	assert.Equal(t, 1, strings.Count(stderr, "Next:"), "stderr: %q", stderr)
	assert.Equal(t, 1, strings.Count(stderr, "gtms automate <tc-id>"), "stderr: %q", stderr)
	assert.NotContains(t, stderr, "gtms prime")
	assert.NotContains(t, stdout, "Next:")
}
