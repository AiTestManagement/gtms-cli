package scaffold

// BUG-215 AC6: run the contract-writing part of each of the nine scaffolded scripts under
// a real POSIX sh, with a path value containing each hostile character/sequence, and
// confirm the emitted handoff parses as YAML and the `artefact` value read back equals the
// value given exactly. This is the Go-level proof that the safe serialisation round-trips;
// backslash and double quote (which cannot appear in a Windows folder name, so the BATS
// acceptance tests cannot reach them) are covered here.
//
// The test is faithful to the shipped code: it extracts the actual yaml_escape helper
// definition and the actual `artefact:` emission line from each script const, then runs
// them in a minimal unquoted heredoc exactly as the script does. It needs `sh`, so it
// shells out (skipIfShort) and skips cleanly where no `sh` is on PATH.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

var (
	bug215HelperRe   = regexp.MustCompile(`(?ms)^yaml_escape\(\) \{.*?^\}`)
	bug215ArtefactRe = regexp.MustCompile(`(?m)^artefact: "\$\(yaml_escape "\$([A-Z_]+)"\)"$`)
)

// bug215HostileValues enumerates every character/sequence BUG-215 AC6 requires. Each is a
// plausible project-relative path fragment exercising one hazard.
func bug215HostileValues() map[string]string {
	return map[string]string{
		"space-hash":        "qa #1/test/cases/f/tc-abc-one.md",
		"single-quote":      "qa's #1/test/cases/f/tc-abc-one.md",
		"double-quote":      `qa "x"/test/cases/f/tc-abc-one.md`,
		"backslash":         `qa\win\path/tc-abc-one.md`,
		"colon-space":       "qa: notes/test/cases/f/tc-abc-one.md",
		"leading-ampersand": "&anchor/tc-abc-one.md",
		"leading-asterisk":  "*glob/tc-abc-one.md",
		"leading-bang":      "!tag/tc-abc-one.md",
		"leading-bracket":   "[seq]/tc-abc-one.md",
		"leading-brace":     "{map}/tc-abc-one.md",
		"leading-dash":      "-dash/tc-abc-one.md",
	}
}

func TestBUG215_ArtefactRoundTripUnderSh(t *testing.T) {
	skipIfShort(t)
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available on PATH; AC6 round-trip is validated on the POSIX CI runner")
	}

	for name, body := range scaffoldedScriptsWithArtefact() {
		helper := bug215HelperRe.FindString(body)
		require.NotEmpty(t, helper, "%s: could not extract yaml_escape helper", name)
		artefactMatch := bug215ArtefactRe.FindStringSubmatch(body)
		require.Len(t, artefactMatch, 2, "%s: could not extract artefact emission line", name)
		artefactLine := artefactMatch[0]
		varName := artefactMatch[1]

		// Reproduce exactly how the script emits the line: define the helper, then
		// write the artefact line through an UNQUOTED heredoc so $(yaml_escape ...)
		// and $VAR expand. The script is run as `sh <file>` (how GTMS's Tier 2
		// invoker runs an adapter), NOT `sh -c`, so Windows command-line arg quoting
		// cannot mangle the backslashes in the awk helper. The value is passed via
		// the environment to avoid any test-side quoting of the hostile string.
		script := "#!/bin/sh\n" + helper + "\ncat <<GTMS215EOF\n" + artefactLine + "\nGTMS215EOF\n"
		scriptPath := filepath.Join(t.TempDir(), "emit-"+name)
		require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0o755))

		for valName, value := range bug215HostileValues() {
			cmd := exec.Command(shPath, scriptPath)
			cmd.Env = append(cmd.Environ(), varName+"="+value)
			out, runErr := cmd.CombinedOutput()
			require.NoError(t, runErr, "%s/%s: sh failed: %s", name, valName, string(out))

			var parsed struct {
				Artefact string `yaml:"artefact"`
			}
			require.NoError(t, yaml.Unmarshal(out, &parsed),
				"%s/%s: emitted handoff did not parse as YAML:\n%s", name, valName, string(out))
			require.Equal(t, value, parsed.Artefact,
				"%s/%s: artefact round-trip mismatch; emitted:\n%s", name, valName, string(out))
		}
	}
}
