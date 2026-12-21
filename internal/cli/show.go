package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/aitestmanagement/gtms-cli/internal/output"
	"github.com/aitestmanagement/gtms-cli/internal/specview"
	targetpkg "github.com/aitestmanagement/gtms-cli/internal/target"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
	"github.com/spf13/cobra"
)

// showReplacedWarning is the one stderr line printed when plain `gtms show`
// replaced anything (ENH-286 Decision 11).
const showReplacedWarning = "Some characters in this spec are shown as '?' (control or direction characters, or bytes that are not valid UTF-8). Use --raw for the exact bytes."

func newShowCmd() *cobra.Command {
	var raw, pathOnly, jsonOut bool

	cmd := &cobra.Command{
		Use:     "show <test-case-id>",
		Aliases: []string{"cat", "type"},
		Short:   "Print the spec file of one test case",
		Long: `Print the spec file of one test case: frontmatter and body, as the file holds them.
The test case is found by its ID, the way gtms status finds it, wherever its file is
under the test cases folder and whatever the file is called. 'gtms cat' and
'gtms type' are the same command.

  gtms show tc-a1b2c3d4          -- print the spec
  gtms show login/tc-a1b2c3d4    -- the same, naming its folder
  gtms show tc-a1b2c3d4 --raw    -- the exact bytes of the file
  gtms show tc-a1b2c3d4 --path   -- the full path of the file, on one line
  gtms show tc-a1b2c3d4 --json   -- the ID, path, frontmatter and body as JSON

Without a flag, a character that could change what a terminal shows is printed as
'?': a control character other than a tab or a line ending, a carriage return with
no line feed after it, a byte that is not valid UTF-8, and the characters that
change the direction of text. When that happens, one line on stderr says so. Every
other character, any language included, is printed as it is.

--raw prints the file exactly; send it to a file or another program rather than to
the screen. --path prints the absolute path in the form the operating system uses,
with links resolved; a path that holds a control or direction character is refused.
--json prints one object with the keys test_case_id, path (from the project root,
with forward slashes), frontmatter (the known fields that have a value) and body;
it escapes control and direction characters and refuses a spec that is not valid
UTF-8. The three flags cannot be combined.

The command takes one test case ID, not a folder. It changes no file. In Windows
PowerShell 5.1, redirecting the output to a file re-encodes it, as it does for any
program; use Git Bash or cmd when the exact bytes of --raw matter.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := GetProjectRoot()

			set := 0
			for _, on := range []bool{raw, pathOnly, jsonOut} {
				if on {
					set++
				}
			}
			if set > 1 {
				msg := "--raw, --path and --json cannot be used together."
				output.Errorf(msg, "Use one of them, or none.")
				return output.AsDisplayed(errors.New(msg))
			}

			// The single-test-case path of `gtms status <tc-id>`, with its refusals in
			// its words (Decision 20).
			res, err := targetpkg.Classify(root, args[0])
			if err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			if res.Kind != targetpkg.KindTCID {
				msg := fmt.Sprintf("'%s' is a folder: gtms show takes one test case ID.", sanitizeForError(args[0]))
				output.Errorf(msg, "Use format like tc-a1b2c3d4, or <folder>/tc-a1b2c3d4.")
				return output.AsDisplayed(errors.New(msg))
			}
			snap, serr := testcase.NewSnapshot(root)
			if serr != nil {
				return serr
			}
			if err := requireScopedSpecIn(snap, root, res); err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			owner, oerr := snap.RequireOwner(res.TCID)
			if oerr != nil {
				if errors.Is(oerr, testcase.ErrOwnerNotFound) {
					return fmt.Errorf("test case '%s' not found", res.TCID)
				}
				var oe *testcase.OwnershipError
				if errors.As(oerr, &oe) {
					output.Errorf(oe.Error(), "")
					return output.AsDisplayed(oerr)
				}
				return oerr
			}

			// The bytes printed are the bytes of the file the lookup proved.
			spec, rerr := testcase.ReadOwnedSpec(root, owner)
			if rerr != nil {
				output.Errorf(rerr.Error(), "")
				return output.AsDisplayed(rerr)
			}

			var out []byte
			replaced := false
			switch {
			case raw:
				out = spec.Content
			case pathOnly:
				out, err = specview.PathLine(owner.SpecAbs())
			case jsonOut:
				out, err = specview.EncodeJSON(specview.Document{
					TestCaseID: owner.ID(),
					Path:       owner.SpecRel(),
					Fields:     spec.Fields,
					Body:       spec.Body,
				})
			default:
				out, replaced = specview.Sanitize(spec.Content)
			}
			if err != nil {
				var refusal *specview.Refusal
				if errors.As(err, &refusal) {
					output.Errorf(refusal.Message, refusal.Hint)
					return output.AsDisplayed(err)
				}
				return err
			}
			if _, werr := os.Stdout.Write(out); werr != nil {
				return werr
			}
			if replaced {
				output.FprintWarning(os.Stderr, showReplacedWarning)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&raw, "raw", false, "Print the exact bytes of the spec file, control characters included")
	cmd.Flags().BoolVar(&pathOnly, "path", false, "Print only the full path of the spec file, on one line")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Print the test case ID, path, frontmatter and body as one JSON object")

	return cmd
}
