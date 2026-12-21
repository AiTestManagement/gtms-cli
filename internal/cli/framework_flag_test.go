package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFrameworkFlagRegistered verifies that the --framework flag is registered
// on all three visibility commands: status, gaps, and map.
func TestFrameworkFlagRegistered(t *testing.T) {
	statusCmd := newStatusCmd()
	gapsCmd := newGapsCmd()
	mapCmd := newMapCmd()

	cmds := map[string]func(string) bool{
		"status": func(name string) bool { return statusCmd.Flags().Lookup(name) != nil },
		"gaps":   func(name string) bool { return gapsCmd.Flags().Lookup(name) != nil },
		"map":    func(name string) bool { return mapCmd.Flags().Lookup(name) != nil },
	}

	for name, hasFlag := range cmds {
		t.Run(name+" has --framework flag", func(t *testing.T) {
			assert.True(t, hasFlag("framework"), "%s command should have --framework flag", name)
		})
	}

	// Verify default value is empty string
	t.Run("status --framework default is empty", func(t *testing.T) {
		f := statusCmd.Flags().Lookup("framework")
		require.NotNil(t, f)
		assert.Equal(t, "", f.DefValue)
	})

	t.Run("gaps --framework default is empty", func(t *testing.T) {
		f := gapsCmd.Flags().Lookup("framework")
		require.NotNil(t, f)
		assert.Equal(t, "", f.DefValue)
	})

	t.Run("map --framework default is empty", func(t *testing.T) {
		f := mapCmd.Flags().Lookup("framework")
		require.NotNil(t, f)
		assert.Equal(t, "", f.DefValue)
	})

	// BUG-238: the --framework help is no longer identical across the three
	// commands. status and map select the framework shown per test case and
	// their JSON still lists every framework (so the usage names
	// selected_framework); gaps has no frameworks[] list, so its flag only
	// limits the report and must not mention selected_framework.
	t.Run("help text differs: status==map, gaps selects differently", func(t *testing.T) {
		statusUsage := statusCmd.Flags().Lookup("framework").Usage
		gapsUsage := gapsCmd.Flags().Lookup("framework").Usage
		mapUsage := mapCmd.Flags().Lookup("framework").Usage

		assert.Equal(t, statusUsage, mapUsage, "status and map should have same --framework usage")
		assert.NotEqual(t, statusUsage, gapsUsage, "gaps --framework usage should differ from status (gaps has no frameworks[] list)")

		assert.Contains(t, statusUsage, "selected_framework",
			"status --framework usage should name selected_framework (--json lists every framework)")
		assert.NotContains(t, gapsUsage, "selected_framework",
			"gaps --framework usage must not name selected_framework (no frameworks[] list)")
		assert.Contains(t, gapsUsage, "Limit the report",
			"gaps --framework usage should say it limits the report to one framework")

		// ENH-275: status/map --framework now selects by who ran the test. The help names
		// the two filter words and says which results each selects (ENH-170 meaning of
		// manual: a person's or of unknown origin).
		assert.Contains(t, statusUsage, "agent",
			"status --framework usage should name the agent filter word")
		assert.Contains(t, statusUsage, "manual",
			"status --framework usage should name the manual filter word")
	})
}
