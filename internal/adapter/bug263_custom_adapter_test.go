package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitestmanagement/gtms-cli/internal/config"
	"github.com/aitestmanagement/gtms-cli/internal/testcase"
)

// BUG-263 AC8 / Decision 6 / REV-411 CODEX-001: a project's OWN adapter under the
// manual framework (a name that isMode3ExecuteAdapterName does not recognise, but
// IsManualFramework does via config framework: manual) refuses a faulty result
// file BEFORE anything is written, through the InvokeWithRoot backstop.
//
// How a custom manual adapter is reached (verified on the built binary): manual
// is a wiring-free framework, so `gtms link --framework manual` is refused ("The
// manual framework is wiring-free") and no manual wiring record can exist. On a
// freshly primed test case the CLI therefore CANNOT reach Invoke for a custom
// manual adapter: `gtms execute <tc> --adapter house-manual` stops at "No wiring
// record found for '<tc>' (framework: manual)" before any write, and a folder run
// skips it with "no manual wiring (override adapter: house-manual)" before
// invoking. So there is NO CLI-reachable state in which a custom adapter performs
// a wiring bootstrap or drift-acceptance write; the only way to reach Invoke is a
// direct call like this test, where the backstop refuses before the task id, the
// task file, the result contract and the adapter run. The existing "no wiring"
// CLI behaviour for a custom adapter is left unchanged.
func TestBUG263_CustomManualAdapterRefusesBeforeAnyWrite(t *testing.T) {
	skipIfShort(t)
	root := setupTestProject(t)

	const tc = "tc-263c0801"
	specDir := filepath.Join(root, "gtms", "test", "cases", "smoke")
	require.NoError(t, os.MkdirAll(specDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(specDir, tc+"-one.md"),
		[]byte("---\ngtms_schema: \"test-case/v2\"\ntype: Test Case Spec\ntest_type: Functional\ntest_case_id: "+tc+"\ntitle: One\nrequirement: REQ-1\npriority: Medium\n---\n\n## Test Objective\nProbe.\n"), 0o644))

	recordsDir := filepath.Join(root, "gtms", "manual", "records")
	require.NoError(t, os.MkdirAll(recordsDir, 0o755))
	resultPath := filepath.Join(recordsDir, tc+"--manual.result.yaml")
	// Valid contract fields (so the file is eligible, Decision 8) + a step with no
	// name (shape 8).
	body := "test_case_id: " + tc + "\n" +
		"test_case_hash: 0123456789abcdef\n" +
		"framework: manual\n" +
		"result: pass\n" +
		"run: \"r1\"\n" +
		"steps:\n" +
		"  - step: 1\n" +
		"    status: pass\n"
	require.NoError(t, os.WriteFile(resultPath, []byte(body), 0o644))
	before, err := os.ReadFile(resultPath)
	require.NoError(t, err)

	owner, err := testcase.ResolveOwner(root, tc)
	require.NoError(t, err)

	cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}
	// A custom adapter: not one of the four reserved names, but framework: manual.
	resolved := &ResolvedAdapter{
		Command: "execute",
		Name:    "house-manual",
		Config:  &config.AdapterConfig{Mode: "sync", Script: "house.sh", Framework: "manual"},
		Tier:    2,
		Mode:    "sync",
	}
	require.False(t, IsMode3ExecuteAdapterName(resolved.Name), "the test adapter must NOT be a reserved name")
	require.True(t, IsManualFramework(resolved), "a framework: manual adapter must be recognised as manual")

	flags := CommandFlags{Owner: owner, Framework: "manual", Run: "r1"}
	res, invErr := InvokeWithRoot(context.Background(), root, cfg, resolved, tc, flags)

	// Refused: non-nil error, no result returned.
	require.Error(t, invErr)
	require.Nil(t, res)

	msg := invErr.Error()
	assert.Contains(t, msg, "gtms/manual/records/"+tc+"--manual.result.yaml: step 1: name")
	assert.Contains(t, msg, "Each step needs step, name and status")
	assert.NotContains(t, msg, "copy")
	assert.NotContains(t, msg, "\\", "the path in the message must use forward slashes")

	// Nothing written: the result file is byte-identical, and no task or execution
	// record for this test case exists.
	after, err := os.ReadFile(resultPath)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a refused file must keep its bytes")

	assertNoFileMentions(t, filepath.Join(root, "gtms", "tasks"), tc)
	assertNoFileMentions(t, filepath.Join(root, "gtms", "execution"), tc)
}

// BUG-263 REV-411 CODEX-002 / FINDING D: the InvokeWithRoot backstop also fires
// for a RESERVED manual adapter (IsManualFramework is true for the four reserved
// names), so it is a SECOND judge pass at Invoke time -- after the CLI check, and
// immediately before populateManualExecuteFields reads the file to keep the copy.
// Nothing mutates the file between that read and the keep (any --reassign-run
// rewrite happened earlier, in the CLI), so the judged bytes are the kept bytes.
// This closes the TOCTOU window CODEX-002 raised without threading bytes through
// the context. Here: a faulty file reaches InvokeWithRoot for manual-execute and
// is refused before any state is created.
func TestBUG263_BackstopRejudgesReservedAdapter(t *testing.T) {
	skipIfShort(t)
	root := setupTestProject(t)

	const tc = "tc-263d0802"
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
		"run: \"r1\"\n" +
		"steps:\n" +
		"  - step: 1\n" +
		"    status: pass\n" // no name
	require.NoError(t, os.WriteFile(resultPath, []byte(body), 0o644))
	before, err := os.ReadFile(resultPath)
	require.NoError(t, err)

	owner, err := testcase.ResolveOwner(root, tc)
	require.NoError(t, err)

	cfg := &config.Config{Project: config.ProjectConfig{Name: "Test", Repo: "org/test"}}
	resolved := &ResolvedAdapter{
		Command: "execute",
		Name:    "manual-execute", // reserved, Tier 0 built-in
		Config:  &config.AdapterConfig{},
		Tier:    0,
		Mode:    "sync",
	}
	require.True(t, IsManualFramework(resolved), "manual-execute must be recognised as manual")

	flags := CommandFlags{Owner: owner, Framework: "manual", Run: "r1"}
	res, invErr := InvokeWithRoot(context.Background(), root, cfg, resolved, tc, flags)
	require.Error(t, invErr)
	require.Nil(t, res)
	assert.Contains(t, invErr.Error(), "step 1: name")
	assert.NotContains(t, invErr.Error(), "copy")

	after, err := os.ReadFile(resultPath)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a refused file must keep its bytes")
	assertNoFileMentions(t, filepath.Join(root, "gtms", "tasks"), tc)
	assertNoFileMentions(t, filepath.Join(root, "gtms", "execution"), tc)
}

// assertNoFileMentions fails if any file under dir has the substring in its name.
func assertNoFileMentions(t *testing.T, dir, substr string) {
	t.Helper()
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if strings.Contains(filepath.Base(p), substr) {
			t.Fatalf("a refusal must leave nothing behind, but found %s", p)
		}
		return nil
	})
}
