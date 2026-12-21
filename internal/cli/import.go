package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/aitestmanagement/gtms-cli/internal/importjunit"
	"github.com/aitestmanagement/gtms-cli/internal/output"
)

// newImportCmd builds `gtms import`: record results from a JUnit XML file
// (ENH-241). The command is a thin wrapper -- it parses flags, calls
// internal/importjunit, and formats the summary. All logic lives in that package
// and internal/junitxml.
func newImportCmd() *cobra.Command {
	var frameworkFlag, runFlag, executedAtFlag string

	cmd := &cobra.Command{
		Use:   "import <file> [test-case-id | folder]",
		Short: "Record results from a JUnit XML file",
		Long: `Record the results in a JUnit XML file as if they had been executed.

gtms import reads a JUnit XML file and records, for each linked test case in the
target, the result the file holds for it, under the given run and framework. No
test is run: the results come from the file.

  <file>              the JUnit XML file (relative to where you run the command,
                      or absolute; it may be inside or outside the project)
  [test-case-id |     an optional target: a single test case, a folder (which
   folder]            includes the folders below it), or nothing for the whole
                      project

  --framework   (required) the framework these results are recorded under
  --run         (required) the run name these results are recorded under
  --executed-at (optional) the time the tests ran, as a full RFC3339 time with a
                zone; otherwise a suite timestamp is used, else the time of import

A suite timestamp with no time zone (such as 2026-12-02T17:47:58) needs
import.timezone in gtms.config to name the zone it is in; it is then read in that
zone. Without import.timezone (and without --executed-at), an import that would use
such a timestamp is refused before anything is written.

Each recorded result is written as the same kinds of record a finished execute
writes, so gtms status, gaps, map, compare and triage read it as they read an
executed result. It leaves out what the import does not know, such as the git
commit, the environment and who executed the test.

The file must be UTF-8 (a leading UTF-8 byte-order mark is accepted).
Two size limits apply: the file's bytes outside its <system-out> and <system-err>
elements must be within 10 MiB (console output does not count towards this limit,
so a file that is large only because of console output imports as it comes), and
the whole file must be within 100 MiB. Console output is left out only for the
size count: if it is not valid UTF-8 or not well-formed XML the import is still
refused.
The test case ID is looked for in the property named for the framework under
import.id-property in gtms.config, then in the test's name. With no property
named, it is looked for in every property of the test, then in its name.
The exit code is 0 whenever the file is imported, whatever the results in it.`,
		Args: func(cmd *cobra.Command, args []string) error {
			// A missing file argument gets a message that says so (tc-e0b17b32),
			// not cobra's generic "accepts between 1 and 2 arg(s)".
			if len(args) == 0 {
				err := errors.New("a JUnit XML file is required: gtms import <file> --framework <name> --run <name> [test-case-id | folder]")
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}
			return cobra.RangeArgs(1, 2)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			cfg := GetConfig()
			root := GetProjectRoot()

			if err := requireGitRepo(ctx, root, notARepoHintDefault); err != nil {
				return err
			}
			if err := validateAutomateFolderStructure(root); err != nil {
				return err
			}

			targetArg := ""
			if len(args) == 2 {
				targetArg = args[1]
			}

			summary, err := importjunit.Run(ctx, cfg, root, importjunit.Options{
				File:       args[0],
				Framework:  frameworkFlag,
				Run:        runFlag,
				Target:     targetArg,
				ExecutedAt: executedAtFlag,
			})
			if err != nil {
				output.Errorf(err.Error(), "")
				return output.AsDisplayed(err)
			}

			printImportSummary(cmd.OutOrStdout(), summary)
			return nil
		},
	}

	cmd.Flags().StringVar(&frameworkFlag, "framework", "", "Framework these results are recorded under (required)")
	cmd.Flags().StringVar(&runFlag, "run", "", "Run name these results are recorded under (required; lower-case letters, digits, dot, hyphen, underscore; 1-64 chars)")
	cmd.Flags().StringVar(&executedAtFlag, "executed-at", "", "Record this as the time the tests ran (a full RFC3339 time with a zone, e.g. 2026-11-26T17:07:00Z); otherwise a suite timestamp is used, else the time of the import. A suite timestamp with no zone needs import.timezone in gtms.config, or the import is refused. Stored in UTC; a time more than 5 minutes ahead is refused.")

	return cmd
}

// printImportSummary writes the import summary (Decision 14 / AC28): the counts
// of results recorded by result, the test cases recorded nothing for and why,
// the count of tests with no id, and the count dated at the import. It names the
// run and framework.
func printImportSummary(w io.Writer, s importjunit.Summary) {
	fmt.Fprintf(w, "Recorded %d result(s) under run %q, framework %q: %d passed, %d failed, %d errored, %d skipped.\n",
		s.TotalRecorded, s.Run, s.Framework,
		s.Recorded["pass"], s.Recorded["fail"], s.Recorded["error"], s.Recorded["skip"])

	if len(s.NothingFor) > 0 {
		fmt.Fprintln(w, "Recorded nothing for:")
		for _, n := range s.NothingFor {
			fmt.Fprintf(w, "  %s: %s\n", n.TCID, n.Reason)
		}
	}

	fmt.Fprintf(w, "Tests with no test case ID: %d\n", s.NoID)
	fmt.Fprintf(w, "Results dated at the import: %d\n", s.DatedAtImport)
	// BUG-248 Decision 11: name the zone and count only when a zone-less suite
	// timestamp was read in the configured zone; otherwise print nothing.
	if s.ZoneReadCount > 0 {
		fmt.Fprintf(w, "Suite timestamps with no zone read as %s: %d\n", s.ZoneName, s.ZoneReadCount)
	}
}
