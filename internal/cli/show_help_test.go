package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestENH286_ShowHelpText is show's own help test (the hand-kept allUserCommands
// list in help_text_test.go is left as it is).
func TestENH286_ShowHelpText(t *testing.T) {
	cmd := newShowCmd()
	assert.Equal(t, "show <test-case-id>", cmd.Use)
	assert.ElementsMatch(t, []string{"cat", "type"}, cmd.Aliases)
	assert.Empty(t, cmd.Commands(), "show has no subcommands")
	for _, s := range []string{cmd.Use, cmd.Short, cmd.Long} {
		for i := 0; i < len(s); i++ {
			require.LessOrEqual(t, s[i], byte(0x7f), "help text must be ASCII")
		}
	}
	for _, name := range []string{"raw", "path", "json"} {
		f := cmd.Flags().Lookup(name)
		require.NotNil(t, f, name)
		assert.Contains(t, cmd.Long, "--"+name)
	}
	for _, name := range []string{"dry-run", "verbose"} {
		assert.Nil(t, cmd.Flags().Lookup(name), "show must not define its own --%s", name)
	}
	assert.Nil(t, cmd.Flags().ShorthandLookup("v"))
	assert.Contains(t, cmd.Long, "'gtms cat'")
	assert.Contains(t, cmd.Long, "'gtms type'")
	assert.NotContains(t, cmd.Long, "IF YOU ARE AN AI CODING ASSISTANT")
	assert.False(t, strings.HasPrefix(cmd.Long, " "))

	var registered bool
	for _, sub := range rootCmd.Commands() {
		if sub.Name() == "show" {
			registered = true
		}
	}
	assert.True(t, registered, "show is registered on the root command")
}
