package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// BUG-275: with no --framework, a primed test case with an empty result and no link gets the
// record line (Decisions 1, 2); a row with nothing automated comes first, then a linked script
// not run, then a primed, empty row (Decision 3); the automate hint names the first automate
// adapter in alphabetical order (Decision 4); the execute line never names an adapter
// (Decision 5). The lines are pinned byte for byte.

const (
	bug275RecordLine   = "gtms execute <tc-id> --adapter manual-execute  -- record the result"
	bug275ExecuteLine  = "gtms execute <tc-id>   -- run an automated test"
	bug275AutomateLine = "gtms automate <tc-id>  -- automate a test case"
	bug275PrimeLine    = "gtms prime <tc-id> --framework manual  -- stamp a manual result template"
)

// The three kinds of row, as the reader builds them with no --framework.
func bug275Unautomated(id string) reader.PipelineEntry {
	return reader.PipelineEntry{TestCaseID: id, AutomateStatus: "none", ExecuteStatus: "none", LastResult: "none"}
}

func bug275Linked(id string) reader.PipelineEntry {
	return reader.PipelineEntry{TestCaseID: id, Wired: true, AutomateStatus: "complete", ExecuteStatus: "none", LastResult: "none"}
}

func bug275Primed(id string) reader.PipelineEntry {
	return reader.PipelineEntry{TestCaseID: id, ManualReady: true, AutomateStatus: "manual", ExecuteStatus: "none", LastResult: "none"}
}

// bug275Hint runs statusHint with no --framework under the given config and restores the
// loaded config afterwards.
func bug275Hint(t *testing.T, cfg *config.Config, entries ...reader.PipelineEntry) string {
	t.Helper()
	saved := appConfig
	t.Cleanup(func() { appConfig = saved })
	appConfig = cfg
	return statusHint(entries, "", false)
}

// bug275BatsShape is the shape of the bats preset: every command has a default, so no
// --adapter is added anywhere.
func bug275BatsShape() *config.Config {
	return &config.Config{
		Defaults: map[string]string{"prime": "manual-prime", "automate": "agent-automate", "execute": "bats-runner"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"agent-automate": bug254Adapter("bats")},
			"prime":    {"manual-prime": bug254Adapter(""), "agent-prime": bug254Adapter("")},
			"execute": {
				"bats-runner":    bug254Adapter("bats"),
				"manual-execute": bug254Adapter(""),
				"agent-execute":  bug254Adapter(""),
			},
		},
	}
}

// --- Each kind of row alone ---

func TestBUG275_StatusHint_EachKindAlone(t *testing.T) {
	cfg := bug275BatsShape()
	assert.Equal(t, bug275AutomateLine, bug275Hint(t, cfg, bug275Unautomated("tc-a")))
	assert.Equal(t, bug275ExecuteLine, bug275Hint(t, cfg, bug275Linked("tc-b")))
	assert.Equal(t, bug275RecordLine, bug275Hint(t, cfg, bug275Primed("tc-c")))
}

// The record line is the line --framework manual gives for the same row (Decision 1).
func TestBUG275_StatusHint_RecordLineIsTheManualFilterLine(t *testing.T) {
	cfg := bug275BatsShape()
	primed := bug275Primed("tc-c")
	primed.SelectedFramework = "manual"
	assert.Equal(t, bug275RecordLine, bug275Hint(t, cfg, primed))
	assert.Equal(t, bug275RecordLine, statusHint([]reader.PipelineEntry{primed}, "manual", false))
}

// --- A primed row alone, under each shipped preset (AC1 shape) ---

func TestBUG275_StatusHint_PrimedRowUnderShippedPresets(t *testing.T) {
	for _, preset := range []string{"bats", "playwright", "manual"} {
		t.Run(preset, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "scaffold", "presets", preset+".yaml"))
			require.NoError(t, err)
			cfg, err := config.LoadFromBytes(data)
			require.NoError(t, err)
			assert.Equal(t, bug275RecordLine, bug275Hint(t, cfg, bug275Primed("tc-c")))
		})
	}
}

// --- Order (Decision 3, AC5) ---

func TestBUG275_StatusHint_PairsInBothOrders(t *testing.T) {
	cfg := bug275BatsShape()
	cases := []struct {
		name string
		a, b reader.PipelineEntry
		want string
	}{
		{"unautomated+linked", bug275Unautomated("tc-a"), bug275Linked("tc-b"), bug275AutomateLine},
		{"unautomated+primed", bug275Unautomated("tc-a"), bug275Primed("tc-c"), bug275AutomateLine},
		{"linked+primed", bug275Linked("tc-b"), bug275Primed("tc-c"), bug275ExecuteLine},
	}
	for _, c := range cases {
		t.Run(c.name+"/forward", func(t *testing.T) {
			assert.Equal(t, c.want, bug275Hint(t, cfg, c.a, c.b))
		})
		t.Run(c.name+"/reverse", func(t *testing.T) {
			assert.Equal(t, c.want, bug275Hint(t, cfg, c.b, c.a))
		})
	}
}

func TestBUG275_StatusHint_AllSixOrdersOfThreeKinds(t *testing.T) {
	u, l, p := bug275Unautomated("tc-a"), bug275Linked("tc-b"), bug275Primed("tc-c")
	orders := [][]reader.PipelineEntry{
		{u, l, p}, {u, p, l}, {l, u, p}, {l, p, u}, {p, u, l}, {p, l, u},
	}
	for i, order := range orders {
		t.Run(fmt.Sprintf("order%d", i), func(t *testing.T) {
			assert.Equal(t, bug275AutomateLine, bug275Hint(t, bug275BatsShape(), order...))
		})
	}
}

// On a manual project the row with nothing automated gives the manual prime line, and still
// comes before a primed, empty row (AC5, last sentence).
func TestBUG275_StatusHint_ManualProjectUnautomatedBeforePrimed(t *testing.T) {
	cfg := &config.Config{
		Defaults: map[string]string{"automate": "manual-automate", "prime": "manual-prime"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"manual-automate": bug254Adapter("manual")},
			"prime":    {"manual-prime": bug254Adapter("")},
		},
	}
	assert.Equal(t, bug275PrimeLine, bug275Hint(t, cfg, bug275Unautomated("tc-a"), bug275Primed("tc-c")))
	assert.Equal(t, bug275PrimeLine, bug275Hint(t, cfg, bug275Primed("tc-c"), bug275Unautomated("tc-a")))
}

// --- The rows Decision 2 leaves out (AC4, AC7) ---

func TestBUG275_StatusHint_PrimedRowWithAResultOrARunGetsNoHint(t *testing.T) {
	for _, st := range []string{"pending", "in-progress", "error", "complete", "skipped"} {
		t.Run(st, func(t *testing.T) {
			row := bug275Primed("tc-c")
			row.ExecuteStatus = st
			if st == "complete" {
				row.LastResult = "pass"
			}
			if st == "pending" || st == "in-progress" {
				row.HasActivePrimePathExecute = true
			}
			assert.Equal(t, "", bug275Hint(t, bug275BatsShape(), row))
		})
	}
}

func TestBUG275_StatusHint_TwoStatesAloneKeepTheExecuteLine(t *testing.T) {
	cfg := bug275BatsShape()

	// Only the two states set, nothing says a file was stamped.
	twoStates := reader.PipelineEntry{TestCaseID: "tc-d", AutomateStatus: "manual", ExecuteStatus: "none"}
	assert.Equal(t, bug275ExecuteLine, bug275Hint(t, cfg, twoStates))

	// A link record for the manual framework with no stamped file.
	manualLink := reader.PipelineEntry{
		TestCaseID: "tc-e", Wired: true, SelectedFramework: "manual", Framework: "manual",
		AutomateStatus: "manual", ExecuteStatus: "none", LastResult: "none",
	}
	assert.Equal(t, bug275ExecuteLine, bug275Hint(t, cfg, manualLink))

	// A manual-framework link that has also been primed: still linked, so not the record line.
	manualLinkPrimed := manualLink
	manualLinkPrimed.ManualReady = true
	assert.Equal(t, bug275ExecuteLine, bug275Hint(t, cfg, manualLinkPrimed))
}

// A test case both primed and linked to a script keeps the hint of the script (Decision 2,
// AC6).
func TestBUG275_StatusHint_PrimedAndLinkedKeepsScriptHint(t *testing.T) {
	row := bug275Linked("tc-f")
	row.ManualReady = true
	assert.Equal(t, bug275ExecuteLine, bug275Hint(t, bug275BatsShape(), row))
}

// --- AC8: the automate hint with no automate default (Decision 4) ---

// bug275AutomateConfig registers the given automate adapters (no framework, so neither is a
// manual one) with no automate default and no prime bucket, so the automate line is reached.
// The map is built by inserting in the order given; YAML loading is checked separately.
func bug275AutomateConfig(defaultName string, names ...string) *config.Config {
	cfg := &config.Config{Adapters: map[string]map[string]*config.AdapterConfig{}}
	if len(names) > 0 {
		cfg.Adapters["automate"] = map[string]*config.AdapterConfig{}
		for _, n := range names {
			cfg.Adapters["automate"][n] = bug254Adapter("")
		}
	}
	if defaultName != "" {
		cfg.Defaults = map[string]string{"automate": defaultName}
	}
	return cfg
}

func TestBUG275_StatusHint_AC8_AutomateNamesFirstAlphabetically(t *testing.T) {
	want := "gtms automate --adapter alpha-automate <tc-id>  -- automate a test case"
	for _, order := range [][]string{
		{"alpha-automate", "zeta-automate", "mid-automate"},
		{"zeta-automate", "mid-automate", "alpha-automate"},
	} {
		// Many runs: Go's map order changes from run to run, the hint must not.
		for i := 0; i < 50; i++ {
			assert.Equal(t, want, bug275Hint(t, bug275AutomateConfig("", order...), bug275Unautomated("tc-a")))
		}
	}
}

func TestBUG275_StatusHint_AC8_AutomateNamesFirstAlphabeticallyFromYAML(t *testing.T) {
	const tmpl = `project:
  name: p
  repo: r
adapters:
  automate:
    %s:
      mode: sync
      command: "echo one"
    %s:
      mode: sync
      command: "echo two"
`
	want := "gtms automate --adapter alpha-automate <tc-id>  -- automate a test case"
	for _, pair := range [][2]string{{"alpha-automate", "zeta-automate"}, {"zeta-automate", "alpha-automate"}} {
		t.Run(pair[0]+"-first", func(t *testing.T) {
			cfg, err := config.LoadFromBytes([]byte(fmt.Sprintf(tmpl, pair[0], pair[1])))
			require.NoError(t, err)
			for i := 0; i < 50; i++ {
				assert.Equal(t, want, bug275Hint(t, cfg, bug275Unautomated("tc-a")))
			}
		})
	}
}

func TestBUG275_StatusHint_AC8_OneNoneAndDefault(t *testing.T) {
	row := bug275Unautomated("tc-a")
	assert.Equal(t, "gtms automate --adapter only-automate <tc-id>  -- automate a test case",
		bug275Hint(t, bug275AutomateConfig("", "only-automate"), row), "one adapter: that one")
	assert.Equal(t, bug275AutomateLine, bug275Hint(t, bug275AutomateConfig(""), row), "none: no --adapter")
	assert.Equal(t, bug275AutomateLine, bug275Hint(t, &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{"automate": {}},
	}, row), "empty bucket: no --adapter")
	assert.Equal(t, bug275AutomateLine,
		bug275Hint(t, bug275AutomateConfig("zeta-automate", "alpha-automate", "zeta-automate"), row),
		"default set: no --adapter")
	assert.Equal(t, bug275AutomateLine, bug275Hint(t, nil, row), "nil config: no --adapter")
}

// --- AC9: the execute line never names an adapter (Decision 5) ---

func TestBUG275_StatusHint_AC9_ExecuteLineNamesNoAdapter(t *testing.T) {
	several := func() *config.Config {
		return &config.Config{Adapters: map[string]map[string]*config.AdapterConfig{
			"execute": {
				"manual-execute-script": bug254Adapter(""),
				"bats-runner":           bug254Adapter("bats"),
				"agent-execute-script":  bug254Adapter(""),
			},
		}}
	}
	cases := map[string]*config.Config{
		"several, no default": several(),
		"one, no default": {Adapters: map[string]map[string]*config.AdapterConfig{
			"execute": {"bats-runner": bug254Adapter("bats")},
		}},
		"none": {},
		"default set": {
			Defaults: map[string]string{"execute": "bats-runner"},
			Adapters: several().Adapters,
		},
		"nil config": nil,
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			for i := 0; i < 50; i++ {
				assert.Equal(t, bug275ExecuteLine, bug275Hint(t, cfg, bug275Linked("tc-b")))
			}
		})
	}
}
