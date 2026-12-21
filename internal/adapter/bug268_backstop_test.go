package adapter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
)

// BUG-268 AC1b: the second check, inside InvokeWithRoot, refuses each AC1 file (a merge that
// leads back to itself, a merge of the wrong kind, a key that is a list, and a key that is a
// list beside a merge) when called directly -- not only when the command's own check runs
// first. The refusal is the could-not-read message (Decision 6): it names the file, says the
// steps or the evidence could not be read, carries a non-empty reason, holds no panic text,
// never says "copy", and leaves nothing written (Decision 2). None crashes.
func TestBUG268_BackstopRefusesUnreadableFiles(t *testing.T) {
	skipIfShort(t)

	cases := map[string]string{
		// case 1: a merge key that leads back to itself (stack overflow on the old build).
		"self-cycle": "steps:\n  - &a\n    step: 1\n    name: check\n    status: pass\n    <<: *a\n",
		// case 1 with no name: the message must still not report a missing field (Decision 6).
		"self-cycle-noname": "steps:\n  - &a\n    step: 1\n    status: pass\n    <<: *a\n",
		// case 2a: a merge whose value is not a mapping.
		"bad-merge": "steps:\n  - step: 1\n    name: check\n    status: pass\n    <<: 123\n",
		// case 2b: a step key that is a list.
		"list-key": "steps:\n  - step: 1\n    name: check\n    status: pass\n    [a]: 1\n",
		// case 4: a key that is a list beside a real merge (yaml.v3 panics; recover catches it).
		"list-key-and-merge": "steps:\n  - step: 1\n    status: pass\n    [a]: 1\n    <<: {name: good}\n",
	}

	i := 0
	for name, tail := range cases {
		name, tail := name, tail
		i++
		tc := fmt.Sprintf("tc-268b%04d", i)
		t.Run(name, func(t *testing.T) {
			root := setupTestProject(t)

			specDir := filepath.Join(root, "gtms", "test", "cases", "smoke")
			require.NoError(t, os.MkdirAll(specDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(specDir, tc+"-one.md"),
				[]byte("---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: One\nrequirement: REQ-1\npriority: Medium\n---\n\n## Test Objective\nProbe.\n"), 0o644))

			recordsDir := filepath.Join(root, "gtms", "manual", "records")
			require.NoError(t, os.MkdirAll(recordsDir, 0o755))
			resultPath := filepath.Join(recordsDir, tc+"--manual.result.yaml")
			body := "test_case_id: " + tc + "\n" +
				"test_case_hash: 0123456789abcdef\n" +
				"framework: manual\n" +
				"result: pass\n" +
				"run: \"r1\"\n" + tail
			require.NoError(t, os.WriteFile(resultPath, []byte(body), 0o644))
			before, err := os.ReadFile(resultPath)
			require.NoError(t, err)

			owner, err := testcase.ResolveOwner(root, tc)
			require.NoError(t, err)

			cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}
			resolved := &ResolvedAdapter{
				Command: "execute",
				Name:    "manual-execute",
				Config:  &config.AdapterConfig{},
				Tier:    0,
				Mode:    "sync",
			}

			flags := CommandFlags{Owner: owner, Framework: "manual", Run: "r1"}
			res, invErr := InvokeWithRoot(context.Background(), root, cfg, resolved, tc, flags)

			require.Error(t, invErr, "a file the decoder cannot read must be refused")
			require.Nil(t, res)

			msg := invErr.Error()
			assert.Contains(t, msg, "gtms/manual/records/"+tc+"--manual.result.yaml:")
			assert.Contains(t, msg, "could not be read")
			if !strings.Contains(msg, "steps") && !strings.Contains(msg, "evidence") {
				t.Fatalf("message must name steps or evidence: %q", msg)
			}
			assert.NotContains(t, msg, "is missing", "an unreadable file must not report a missing field")
			assert.NotContains(t, msg, "copy")
			for _, bad := range []string{"panic", "goroutine", "stack overflow", "runtime error", "unhashable"} {
				assert.NotContains(t, msg, bad, "the message must hold no panic text")
			}

			after, err := os.ReadFile(resultPath)
			require.NoError(t, err)
			assert.Equal(t, before, after, "a refused file must keep its bytes")
			assertNoFileMentions(t, filepath.Join(root, "gtms", "tasks"), tc)
			assertNoFileMentions(t, filepath.Join(root, "gtms", "execution"), tc)
		})
	}
}
