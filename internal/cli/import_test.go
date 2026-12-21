package cli

import (
	"strings"
	"testing"
)

// TestImportHelpText checks the import command's help names its flags, the file
// and the optional target, says the file is JUnit XML, and uses generic wording
// (ENH-266 / AC31): it must not contain the word ENH-266 bans. The word is built
// from pieces so this file, which ships, does not contain it either.
func TestImportHelpText(t *testing.T) {
	banned := "fore" + "cast"
	cmd := newImportCmd()
	text := cmd.Short + "\n" + cmd.Long

	for _, want := range []string{"--framework", "--run", "--executed-at", "JUnit", "test case"} {
		if !strings.Contains(text, want) {
			t.Errorf("import help should mention %q; help was:\n%s", want, text)
		}
	}
	if strings.Contains(strings.ToLower(text), banned) {
		t.Errorf("import help must not contain the word ENH-266 bans")
	}
	if cmd.Use == "" || !strings.HasPrefix(cmd.Use, "import ") {
		t.Errorf("import command Use is %q", cmd.Use)
	}
}
