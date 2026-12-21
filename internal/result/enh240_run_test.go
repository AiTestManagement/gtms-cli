package result

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ENH-240: the run field round-trips as quoted text for names that would otherwise
// parse as a number, a yes/no value or a date (AC3), and result.DeleteField removes a
// key via the map-merge Update path (AC12b handoff key removal).

func writeContract(t *testing.T, dir string, rc *ResultContract) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".gtms", "results"), 0o755))
	p, err := Create(dir, rc)
	require.NoError(t, err)
	return p
}

func TestRun_QuotedAsTextForAmbiguousNames(t *testing.T) {
	for _, name := range []string{"123", "true", "2026-11-29", "null"} {
		dir := t.TempDir()
		p := writeContract(t, dir, &ResultContract{
			Task: "task-11111111", Command: "execute", Target: "tc-11111111",
			Adapter: "a", Mode: "sync", Created: "2026-11-29T00:00:00Z",
			Status: "complete", Result: "pass", Run: RunLabel(name),
		})
		data, _ := os.ReadFile(p)
		assert.Contains(t, string(data), "run: \""+name+"\"", "name %q must be written quoted so it reads back as text", name)

		rc, err := Read(p)
		require.NoError(t, err)
		assert.Equal(t, name, string(rc.Run), "name %q must read back as that exact text", name)
	}
}

func TestRun_OmittedWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	p := writeContract(t, dir, &ResultContract{
		Task: "task-11111111", Command: "execute", Target: "tc-11111111",
		Adapter: "a", Mode: "sync", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass",
	})
	data, _ := os.ReadFile(p)
	assert.NotContains(t, string(data), "run:", "an empty run is omitted (omitempty)")
}

func TestUpdate_DeleteFieldRemovesKey(t *testing.T) {
	dir := t.TempDir()
	p := writeContract(t, dir, &ResultContract{
		Task: "task-11111111", Command: "execute", Target: "tc-11111111",
		Adapter: "a", Mode: "sync", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass", Run: RunLabel("evil"),
	})
	require.Contains(t, readString(t, p), "run:")

	// DeleteField removes the key; a plain "" would leave `run: ""` behind.
	require.NoError(t, Update(p, map[string]interface{}{"run": DeleteField}))

	out := readString(t, p)
	assert.NotContains(t, out, "run:", "DeleteField must remove the run key entirely, not blank it")
	rc, err := Read(p)
	require.NoError(t, err)
	assert.Empty(t, rc.Run)
}

func TestUpdate_RunOverwrite(t *testing.T) {
	dir := t.TempDir()
	p := writeContract(t, dir, &ResultContract{
		Task: "task-11111111", Command: "execute", Target: "tc-11111111",
		Adapter: "a", Mode: "sync", Created: "2026-11-29T00:00:00Z",
		Status: "complete", Result: "pass", Run: RunLabel("evil"),
	})
	require.NoError(t, Update(p, map[string]interface{}{"run": "good"}))
	rc, err := Read(p)
	require.NoError(t, err)
	assert.Equal(t, "good", string(rc.Run))
}

// ENH-240 AC12a (handoff half / Decision 9): reading a handoff whose run key GTMS did
// not write never fails, and shows a run name only for valid run-name TEXT. A number,
// yes-no, date, rule-breaking text, a list, a mapping and null all read as no run name.
func TestRun_TolerantReadOfForeignHandoff(t *testing.T) {
	base := "task: task-11111111\ncommand: execute\ntarget: tc-11111111\nadapter: a\nmode: sync\ncreated: \"2026-11-29T00:00:00Z\"\nstatus: complete\nresult: pass\n"
	cases := map[string]string{
		`run: pr-481`:       "pr-481", // valid text -> shown
		`run: "123"`:        "123",    // quoted text that passes the rule -> shown
		`run: 123`:          "",       // unquoted number -> no name
		`run: true`:         "",       // yes/no -> no name
		`run: 2026-11-29`:   "",       // date -> no name
		`run: BAD`:          "",       // rule-breaking text -> no name
		`run: null`:         "",       // null -> no name
		"run: [a, b]":       "",       // list -> no name, must not fail
		"run: {a: b}":       "",       // mapping -> no name, must not fail
	}
	for line, want := range cases {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".gtms", "results"), 0o755))
		p := filepath.Join(dir, ".gtms", "results", "task-11111111.handoff.yaml")
		require.NoError(t, os.WriteFile(p, []byte(base+line+"\n"), 0o644))

		rc, err := Read(p)
		require.NoError(t, err, "reading a handoff with %q must never fail", line)
		assert.Equal(t, want, string(rc.Run), "line %q", line)
	}
}

func readString(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	require.NoError(t, err)
	return strings.TrimRight(string(data), "\n")
}
