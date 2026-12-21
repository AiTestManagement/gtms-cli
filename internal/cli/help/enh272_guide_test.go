package help

import (
	"strings"
	"testing"
)

// TestENH272_GuidePrimeBlockVerifiesUnderTheRun pins the worktree review fix (Codex
// CODEX-001): the prime block of the agent guide must verify the recorded
// result under the run, not with plain `gtms status <tc-id>`, which reads the
// local result file and can pass when nothing was recorded under the run.
func TestENH272_GuidePrimeBlockVerifiesUnderTheRun(t *testing.T) {
	guide := strings.ReplaceAll(AgentGuide, "\r\n", "\n")
	start := strings.Index(guide, "gtms prime <tc-id> --adapter agent-prime --run <name>")
	if start < 0 {
		t.Fatal("agent guide must carry the agent-prime command with --run")
	}
	end := strings.Index(guide[start:], "```")
	if end < 0 {
		t.Fatal("agent guide prime block must end with a closing fence")
	}
	block := guide[start : start+end]
	if !strings.Contains(block, "gtms status <tc-id> --run <name>") {
		t.Errorf("prime block must verify with `gtms status <tc-id> --run <name>`; got:\n%s", block)
	}
	for _, line := range strings.Split(block, "\n") {
		if strings.TrimSpace(line) == "gtms status <tc-id>" {
			t.Errorf("prime block must not verify with plain `gtms status <tc-id>`")
		}
	}
}
