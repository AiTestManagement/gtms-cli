package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/reader"
)

// BUG-254: with no --framework, the hint for a listed test case with nothing automated follows
// the framework of the adapter that defaults.automate names (Decision 1). The two lines are
// pinned byte for byte (Decision 2).

const (
	bug254AutomateLine = "gtms automate <tc-id>  -- automate a test case"
	bug254PrimeLine    = "gtms prime <tc-id> --framework manual  -- stamp a manual result template"
)

// bug254Hint runs statusHint with no --framework over one row with nothing automated, under
// the given config, and restores the loaded config afterwards.
func bug254Hint(t *testing.T, cfg *config.Config) string {
	t.Helper()
	saved := appConfig
	t.Cleanup(func() { appConfig = saved })
	appConfig = cfg
	entries := []reader.PipelineEntry{{TestCaseID: "tc-b1b1b1b1", AutomateStatus: "none"}}
	return statusHint(entries, "", false)
}

func bug254Adapter(framework string) *config.AdapterConfig {
	return &config.AdapterConfig{Mode: "sync", Framework: framework}
}

// --- AC7: the older shapes keep their hint ---

func TestBUG254_StatusHint_AC7_AutomateDefaultManualPrime(t *testing.T) {
	cfg := &config.Config{
		Defaults: map[string]string{"automate": "manual-prime"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"manual-prime": bug254Adapter("")},
		},
	}
	assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC7_NoAutomateDefaultOnlyAutomateAdapterManualPrime(t *testing.T) {
	cfg := &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"manual-prime": bug254Adapter("")},
		},
	}
	assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC7_NoAutomateDefaultPrimeDefaultManualPrime(t *testing.T) {
	cfg := &config.Config{
		Defaults: map[string]string{"prime": "manual-prime", "execute": "bats-runner"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"prime":   {"manual-prime": bug254Adapter("")},
			"execute": {"bats-runner": bug254Adapter("bats")},
		},
	}
	assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC7_NoAutomateDefaultOnlyPrimeAdapterManualPrime(t *testing.T) {
	cfg := &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{
			"prime": {"manual-prime": bug254Adapter("")},
		},
	}
	assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC7_NoDefaultsTwoAutomateAdaptersOneManualPrime(t *testing.T) {
	cfg := &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"manual-prime": bug254Adapter(""), "bats-runner": bug254Adapter("bats")},
		},
	}
	// The name after --adapter is the first in alphabetical order (BUG-275 Decision 4).
	assert.Equal(t, "gtms automate --adapter bats-runner <tc-id>  -- automate a test case",
		bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC7_NoDefaultsTwoAutomateAdaptersNeitherManualPrime(t *testing.T) {
	cfg := &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"local-claude": bug254Adapter(""), "bats-runner": bug254Adapter("bats")},
		},
	}
	assert.Equal(t, "gtms automate --adapter bats-runner <tc-id>  -- automate a test case",
		bug254Hint(t, cfg))
}

// --- AC8: the new shapes ---

func TestBUG254_StatusHint_AC8_BatsPresetShape(t *testing.T) {
	cfg := &config.Config{
		Defaults: map[string]string{"prime": "manual-prime", "automate": "agent-automate"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"agent-automate": bug254Adapter("bats")},
		},
	}
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC8_BuiltInAutomateDefaultFrameworkManual(t *testing.T) {
	for _, name := range []string{"agent-automate", "manual-automate"} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{
				Defaults: map[string]string{"automate": name},
				Adapters: map[string]map[string]*config.AdapterConfig{
					"automate": {name: bug254Adapter("manual")},
				},
			}
			assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
		})
	}
}

func TestBUG254_StatusHint_AC8_OwnAutomateAdapterFrameworkManual(t *testing.T) {
	cfg := &config.Config{
		Defaults: map[string]string{"automate": "my-automate"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"my-automate": {Mode: "sync", Script: "gtms/adapters/my.sh", Framework: "manual"}},
		},
	}
	assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC8_DefaultAutomateAdapterNoFramework(t *testing.T) {
	// defaults.prime: manual-prime is set too, so this fails on the code before BUG-254.
	cfg := &config.Config{
		Defaults: map[string]string{"prime": "manual-prime", "automate": "agent-automate"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"automate": {"agent-automate": bug254Adapter("")},
		},
	}
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, cfg))
}

func TestBUG254_StatusHint_AC8_DefaultAutomateAdapterNoEntry(t *testing.T) {
	// defaults.prime: manual-prime is set too, so this fails on the code before BUG-254.
	cfg := &config.Config{
		Defaults: map[string]string{"prime": "manual-prime", "automate": "agent-automate"},
		Adapters: map[string]map[string]*config.AdapterConfig{
			"prime": {"manual-prime-script": {Mode: "sync", Script: "gtms/adapters/p.sh", Framework: "manual"}},
		},
	}
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, cfg))
}

// --- Decision 4: a manual project keeps the manual prime line whatever its prime default ---

func TestBUG254_StatusHint_Decision4_ManualProjectAnyPrimeDefault(t *testing.T) {
	for _, prime := range []string{"manual-prime", "agent-prime", "manual-prime-script", ""} {
		t.Run("prime="+prime, func(t *testing.T) {
			defaults := map[string]string{"automate": "manual-automate"}
			if prime != "" {
				defaults["prime"] = prime
			}
			cfg := &config.Config{
				Defaults: defaults,
				Adapters: map[string]map[string]*config.AdapterConfig{
					"automate": {"manual-automate": bug254Adapter("manual")},
					"prime": {
						"manual-prime-script": {Mode: "sync", Script: "gtms/adapters/p.sh", Framework: "manual"},
						"agent-prime-script":  {Mode: "sync", Script: "gtms/adapters/a.sh", Framework: "manual"},
					},
				},
			}
			assert.Equal(t, bug254PrimeLine, bug254Hint(t, cfg))
		})
	}
}

// --- Nil guards: no panic, the automate line ---

func TestBUG254_StatusHint_NilConfigAndNilMaps(t *testing.T) {
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, nil))
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, &config.Config{}))
	assert.Equal(t, bug254AutomateLine, bug254Hint(t, &config.Config{
		Adapters: map[string]map[string]*config.AdapterConfig{"automate": {}},
	}))
}

// --- The shipped presets, read from the preset files themselves ---

func TestBUG254_StatusHint_ShippedPresetDefaults(t *testing.T) {
	cases := map[string]string{
		"bats":       bug254AutomateLine,
		"playwright": bug254AutomateLine,
		"manual":     bug254PrimeLine,
	}
	for preset, want := range cases {
		t.Run(preset, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "scaffold", "presets", preset+".yaml"))
			require.NoError(t, err)
			cfg, err := config.LoadFromBytes(data)
			require.NoError(t, err)
			assert.Equal(t, want, bug254Hint(t, cfg))
		})
	}
}
