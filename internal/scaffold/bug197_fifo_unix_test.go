//go:build unix

package scaffold

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// REV-322 CODEX-002: batsClassifierIsCurrent used to os.ReadFile the classifier
// leaf before any leaf-type check, so a FIFO at the classifier path made
// gtms init --force block in open() forever on Linux. The fix Lstats the
// unresolved leaf and never opens a non-regular object; the apply path already
// does the same. A goroutine cannot be cancelled out of a blocked open(), so the
// install under test runs in a child process (this test binary re-executed) under
// a deadline, mirroring the BUG-208 FIFO harness.

const (
	bug197FIFODirEnv = "GTMS_BUG197_FIFO_DIR"
	bug197FIFOMarker = "BUG197_FIFO_RESULT:"
)

type bug197FIFOChildResult struct {
	Err string `json:"err"`
}

// TestBUG197_FIFOChild is the child half of the harness. It does nothing unless
// the parent test sets bug197FIFODirEnv.
func TestBUG197_FIFOChild(t *testing.T) {
	dir := os.Getenv(bug197FIFODirEnv)
	if dir == "" {
		t.Skip("helper process for TestBUG197_FIFOClassifierDoesNotHang")
	}
	r := &Result{}
	err := installPresetAssets(dir, PresetBats, true, r)
	res := bug197FIFOChildResult{}
	if err != nil {
		res.Err = err.Error()
	}
	b, mErr := json.Marshal(res)
	if mErr != nil {
		t.Fatalf("marshal child result: %v", mErr)
	}
	fmt.Println(bug197FIFOMarker + string(b))
}

func runBUG197FIFOChild(t *testing.T, dir string, deadline time.Duration) (output string, timedOut bool, runErr error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBUG197_FIFOChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), bug197FIFODirEnv+"="+dir)
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr = cmd.Run()
	return out.String(), errors.Is(ctx.Err(), context.DeadlineExceeded), runErr
}

// TestBUG197_FIFOClassifierDoesNotHang: a FIFO at the classifier path must not
// block the bats install, and the runner must not be upgraded (the classifier was
// refused, so it is not current). The corrected runner is offered as a companion.
func TestBUG197_FIFOClassifierDoesNotHang(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	libDir := filepath.Join(dir, "gtms", "adapters", "lib")
	require.NoError(t, os.MkdirAll(libDir, 0o755))
	fifo := filepath.Join(libDir, "bats-tap.sh")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("FIFO unsupported on this filesystem: %v", err)
	}
	defer os.Remove(fifo)
	runnerPath := filepath.Join(dir, "gtms", "adapters", "bats-runner.sh")
	frozenRunner := priorVersionFile("bats-runner-pre-bug197.sh")
	require.NoError(t, os.WriteFile(runnerPath, []byte(frozenRunner), 0o755))

	output, timedOut, runErr := runBUG197FIFOChild(t, dir, 15*time.Second)
	require.False(t, timedOut,
		"the bats install blocked on a FIFO classifier (CODEX-002 regression): child killed at 15s\n%s", output)
	require.NoError(t, runErr, "child process failed:\n%s", output)

	var res bug197FIFOChildResult
	found := false
	for _, line := range strings.Split(output, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), bug197FIFOMarker); ok {
			require.NoError(t, json.Unmarshal([]byte(rest), &res))
			found = true
		}
	}
	require.True(t, found, "child printed no result line:\n%s", output)
	assert.Empty(t, res.Err, "a FIFO classifier is refused, not an error")

	// The FIFO is still a FIFO (refused, never opened or overwritten).
	fi, lerr := os.Lstat(fifo)
	require.NoError(t, lerr)
	assert.NotZero(t, fi.Mode()&os.ModeNamedPipe, "the classifier FIFO must be left untouched")

	// The runner was NOT upgraded (classifier not current), and the corrected
	// runner is offered as a companion.
	b, rerr := os.ReadFile(runnerPath)
	require.NoError(t, rerr)
	assert.Equal(t, frozenRunner, string(b), "the runner must not upgrade beside a refused classifier")
	comp, cerr := os.ReadFile(runnerPath + ".gtms-new")
	require.NoError(t, cerr)
	assert.Equal(t, batsRunnerScript, string(comp), "the corrected runner is offered as a companion")
}
