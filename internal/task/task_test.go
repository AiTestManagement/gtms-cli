package task

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateAndRead(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-abc1234",
		Type:    "create",
		Target:  "JIRA-456",
		Adapter: "local-claude",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
		Branch:  "feature/create-JIRA-456",
	}

	path, err := Create(root, tf, "Task body content\n")
	require.NoError(t, err)
	assert.FileExists(t, path)
	assert.Contains(t, path, filepath.Join("gtms/tasks", "pending"))
	assert.Contains(t, path, "task-abc1234-create-JIRA-456.md")

	// Read it back
	readTF, err := Read(path)
	require.NoError(t, err)
	assert.Equal(t, "task-abc1234", readTF.ID)
	assert.Equal(t, "create", readTF.Type)
	assert.Equal(t, "JIRA-456", readTF.Target)
	assert.Equal(t, "local-claude", readTF.Adapter)
	assert.Equal(t, "pending", readTF.Status)
	assert.Equal(t, "2025-02-14T10:00:00Z", readTF.Created)
	assert.Equal(t, "feature/create-JIRA-456", readTF.Branch)
}

func TestCreate_DefaultStatus(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:     "task-def5678",
		Type:   "automate",
		Target: "tc-001",
	}

	path, err := Create(root, tf, "")
	require.NoError(t, err)
	assert.Contains(t, path, filepath.Join("gtms/tasks", "pending"))
	assert.Equal(t, "pending", tf.Status)
	assert.NotEmpty(t, tf.Created) // should have been set
}

func TestCreate_MissingFields(t *testing.T) {
	root := t.TempDir()

	_, err := Create(root, &TaskFile{Type: "create", Target: "X"}, "")
	assert.Error(t, err, "missing ID should error")

	_, err = Create(root, &TaskFile{ID: "task-123", Target: "X"}, "")
	assert.Error(t, err, "missing type should error")

	_, err = Create(root, &TaskFile{ID: "task-123", Type: "create"}, "")
	assert.Error(t, err, "missing target should error")
}

func TestCreate_RejectsInvalidStatus(t *testing.T) {
	root := t.TempDir()

	tests := []struct {
		name   string
		status string
	}{
		{name: "rejects failed", status: "failed"},
		{name: "rejects unknown", status: "banana"},
		{name: "rejects arbitrary", status: "closed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tf := &TaskFile{
				ID:     "task-val0001",
				Type:   "execute",
				Target: "tc-001",
				Status: tt.status,
			}
			_, err := Create(root, tf, "")
			assert.Error(t, err)
			assert.Contains(t, err.Error(), "invalid status")
		})
	}
}

func TestCreate_AcceptsErrorStatus(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-err0001",
		Type:    "execute",
		Target:  "tc-002",
		Adapter: "test",
		Status:  "error",
		Created: "2025-02-14T10:00:00Z",
	}

	path, err := Create(root, tf, "")
	require.NoError(t, err)
	assert.Contains(t, path, filepath.Join("gtms/tasks", "error"))
}

func TestMove(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-mov1234",
		Type:    "create",
		Target:  "JIRA-789",
		Adapter: "test-adapter",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
		Branch:  "feature/create-JIRA-789",
	}

	path, err := Create(root, tf, "Move test body\n")
	require.NoError(t, err)
	assert.FileExists(t, path)

	// Move to complete
	err = Move(root, tf, "complete")
	require.NoError(t, err)
	assert.Equal(t, "complete", tf.Status)

	// Old file should be gone
	assert.NoFileExists(t, path)

	// New file should exist
	newPath := filepath.Join(root, "gtms/tasks", "complete", "task-mov1234-create-JIRA-789.md")
	assert.FileExists(t, newPath)

	// Read moved file and verify status updated in frontmatter
	readTF, err := Read(newPath)
	require.NoError(t, err)
	assert.Equal(t, "complete", readTF.Status)
	assert.Equal(t, "task-mov1234", readTF.ID)
}

func TestMove_InvalidStatus(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:     "task-inv1234",
		Type:   "create",
		Target: "X",
		Status: "pending",
	}

	err := Move(root, tf, "invalid-status")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid status")
}

func TestMove_RejectsFailedStatus(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:     "task-mrf001",
		Type:   "create",
		Target: "X",
		Status: "pending",
	}

	err := Move(root, tf, "failed")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid status: failed")
}

func TestMove_SameStatus(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-same123",
		Type:    "create",
		Target:  "X",
		Adapter: "test",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
	}

	_, err := Create(root, tf, "")
	require.NoError(t, err)

	// Move to same status should be a no-op
	err = Move(root, tf, "pending")
	require.NoError(t, err)
}

func TestList(t *testing.T) {
	root := t.TempDir()

	// Create tasks in different statuses
	tf1 := &TaskFile{
		ID: "task-list001", Type: "create", Target: "JIRA-1",
		Adapter: "test", Status: "pending", Created: "2025-02-14T10:00:00Z",
	}
	tf2 := &TaskFile{
		ID: "task-list002", Type: "create", Target: "JIRA-2",
		Adapter: "test", Status: "pending", Created: "2025-02-14T10:00:00Z",
	}
	_, err := Create(root, tf1, "")
	require.NoError(t, err)
	_, err = Create(root, tf2, "")
	require.NoError(t, err)

	// Create a task in complete status
	tf3Complete := &TaskFile{
		ID: "task-list003", Type: "automate", Target: "tc-001",
		Adapter: "test", Status: "complete", Created: "2025-02-14T10:00:00Z",
	}
	_, err = Create(root, tf3Complete, "")
	require.NoError(t, err)

	// List pending only
	pending, err := List(root, "pending")
	require.NoError(t, err)
	assert.Len(t, pending, 2)

	// List complete only
	complete, err := List(root, "complete")
	require.NoError(t, err)
	assert.Len(t, complete, 1)
	assert.Equal(t, "tc-001", complete[0].Target)

	// List all
	all, err := List(root)
	require.NoError(t, err)
	assert.Len(t, all, 3)
}

func TestList_EmptyDir(t *testing.T) {
	root := t.TempDir()

	tasks, err := List(root, "pending")
	require.NoError(t, err)
	assert.Empty(t, tasks)
}

func TestFindByTarget(t *testing.T) {
	root := t.TempDir()

	tf1 := &TaskFile{
		ID: "task-find001", Type: "create", Target: "JIRA-100",
		Adapter: "test", Status: "pending", Created: "2025-02-14T10:00:00Z",
	}
	tf2 := &TaskFile{
		ID: "task-find002", Type: "automate", Target: "tc-050",
		Adapter: "test", Status: "in-progress", Created: "2025-02-14T10:00:00Z",
	}

	_, err := Create(root, tf1, "")
	require.NoError(t, err)

	// Create in-progress directory manually for tf2
	tf2.Status = "in-progress"
	_, err = Create(root, tf2, "")
	require.NoError(t, err)

	// Find create task for JIRA-100
	found, err := FindByTarget(root, "create", "JIRA-100")
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, "task-find001", found.ID)

	// Find automate task for tc-050
	found, err = FindByTarget(root, "automate", "tc-050")
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, "task-find002", found.ID)

	// Not found
	found, err = FindByTarget(root, "create", "NONEXISTENT")
	require.NoError(t, err)
	assert.Nil(t, found, "should return nil when not found")
}

func TestFindByTarget_CustomStatuses(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID: "task-cust001", Type: "create", Target: "JIRA-200",
		Adapter: "test", Status: "complete", Created: "2025-02-14T10:00:00Z",
	}

	_, err := Create(root, tf, "")
	require.NoError(t, err)

	// Should not find in default statuses (pending, in-progress)
	found, err := FindByTarget(root, "create", "JIRA-200")
	require.NoError(t, err)
	assert.Nil(t, found)

	// Should find in complete
	found, err = FindByTarget(root, "create", "JIRA-200", "complete")
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, "task-cust001", found.ID)
}

func TestCreateWithOptionalFields(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:        "task-opt1234",
		Type:      "automate",
		Target:    "tc-001",
		Adapter:   "test",
		Status:    "pending",
		Created:   "2025-02-14T10:00:00Z",
		Branch:    "feature/automate-tc-001",
		Reference: "JIRA-100",
		Framework: "playwright",
	}

	path, err := Create(root, tf, "")
	require.NoError(t, err)

	readTF, err := Read(path)
	require.NoError(t, err)
	assert.Equal(t, "JIRA-100", readTF.Reference)
	assert.Equal(t, "playwright", readTF.Framework)
}

func TestTaskFileNaming(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-abc1234",
		Type:    "execute",
		Target:  "tc-007",
		Adapter: "test",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
	}

	path, err := Create(root, tf, "")
	require.NoError(t, err)

	filename := filepath.Base(path)
	assert.Equal(t, "task-abc1234-execute-tc-007.md", filename)

	// Verify directory structure
	relPath, err := filepath.Rel(root, path)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("gtms/tasks", "pending", "task-abc1234-execute-tc-007.md"), relPath)
}

func TestFilename_SanitizesTarget(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		expected string
	}{
		{
			name:     "normal ID",
			target:   "JIRA-456",
			expected: "task-abc1234-create-JIRA-456.md",
		},
		{
			name:     "file path with .md extension",
			target:   "reference/gtms-implementation.md",
			expected: "task-abc1234-create-reference-gtms-implementation.md",
		},
		{
			name:     "bare .md extension",
			target:   "some-doc.md",
			expected: "task-abc1234-create-some-doc.md",
		},
		{
			name:     "nested path preserves components",
			target:   "path/to/something",
			expected: "task-abc1234-create-path-to-something.md",
		},
		{
			name:     "backslash path preserves components",
			target:   "path\\to\\file.md",
			expected: "task-abc1234-create-path-to-file.md",
		},
		{
			name:     "nested folder for create (ENH-049)",
			target:   "payments/checkout",
			expected: "task-abc1234-create-payments-checkout.md",
		},
		{
			name:     "test case ID unchanged",
			target:   "tc-007",
			expected: "task-abc1234-create-tc-007.md",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tf := &TaskFile{
				ID:     "task-abc1234",
				Type:   "create",
				Target: tt.target,
			}
			assert.Equal(t, tt.expected, tf.Filename())
		})
	}
}

func TestCreateAndMove_WithPathTarget(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-path123",
		Type:    "create",
		Target:  "reference/gtms-implementation.md",
		Adapter: "test",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
		Branch:  "feature/create-test",
	}

	path, err := Create(root, tf, "")
	require.NoError(t, err)

	// Filename should not have double .md, and should preserve directory components
	filename := filepath.Base(path)
	assert.Equal(t, "task-path123-create-reference-gtms-implementation.md", filename)
	assert.NotContains(t, filename, ".md.md")

	// Move should work correctly
	err = Move(root, tf, "complete")
	require.NoError(t, err)

	newPath := filepath.Join(root, "gtms/tasks", "complete", "task-path123-create-reference-gtms-implementation.md")
	assert.FileExists(t, newPath)
}

func TestMove_PreservesBody(t *testing.T) {
	root := t.TempDir()

	tf := &TaskFile{
		ID:      "task-body123",
		Type:    "create",
		Target:  "JIRA-999",
		Adapter: "test",
		Status:  "pending",
		Created: "2025-02-14T10:00:00Z",
	}

	body := "# Task Body\n\nThis is the task description.\n"
	_, err := Create(root, tf, body)
	require.NoError(t, err)

	err = Move(root, tf, "complete")
	require.NoError(t, err)

	newPath := filepath.Join(root, "gtms/tasks", "complete", "task-body123-create-JIRA-999.md")
	content, err := os.ReadFile(newPath)
	require.NoError(t, err)
	assert.Contains(t, string(content), "# Task Body")
	assert.Contains(t, string(content), "This is the task description.")
}

// --- BUG-249 Decision 3: LatestCompletePrimeRun ---

// writePrimeTask writes a prime task file by hand into gtms/tasks/<statusDir>/ so created
// times and task IDs are exact (a prime made by the command cannot be given a time).
func writePrimeTask(t *testing.T, root, statusDir, id, target, created, run string) {
	t.Helper()
	dir := filepath.Join(root, "gtms", "tasks", statusDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	status := "complete"
	if statusDir == "error" {
		status = "error"
	}
	fm := "---\n" +
		"id: " + id + "\n" +
		"type: prime\n" +
		"target: " + target + "\n" +
		"adapter: agent-prime\n" +
		"status: " + status + "\n" +
		"created: \"" + created + "\"\n" +
		"branch: main\n" +
		"framework: manual\n"
	if run != "" {
		fm += "run: \"" + run + "\"\n" // quoted, as GTMS writes it (yaml.Marshal of a string)
	}
	fm += "---\n"
	p := filepath.Join(dir, id+"-prime-"+target+".md")
	require.NoError(t, os.WriteFile(p, []byte(fm), 0o644))
}

func TestLatestCompletePrimeRun(t *testing.T) {
	t.Run("latest completed by created time", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "complete", "task-aaaa0001", "tc-0000000a", "2026-12-01T10:00:00Z", "w")
		writePrimeTask(t, root, "complete", "task-aaaa0002", "tc-0000000a", "2026-12-01T11:00:00Z", "x")
		run, known := LatestCompletePrimeRun(root, "tc-0000000a")
		assert.True(t, known)
		assert.Equal(t, "x", run)
	})

	t.Run("latest completed had no run -> not known", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "complete", "task-aaaa0003", "tc-0000000b", "2026-12-01T10:00:00Z", "x")
		writePrimeTask(t, root, "complete", "task-aaaa0004", "tc-0000000b", "2026-12-01T11:00:00Z", "")
		run, known := LatestCompletePrimeRun(root, "tc-0000000b")
		assert.False(t, known)
		assert.Equal(t, "", run)
	})

	t.Run("failed later prime erases nothing", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "complete", "task-aaaa0005", "tc-0000000c", "2026-12-01T10:00:00Z", "x")
		writePrimeTask(t, root, "error", "task-aaaa0006", "tc-0000000c", "2026-12-01T11:00:00Z", "")
		run, known := LatestCompletePrimeRun(root, "tc-0000000c")
		assert.True(t, known)
		assert.Equal(t, "x", run)
	})

	t.Run("only prime failed -> not known", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "error", "task-aaaa0007", "tc-0000000d", "2026-12-01T10:00:00Z", "x")
		run, known := LatestCompletePrimeRun(root, "tc-0000000d")
		assert.False(t, known)
		assert.Equal(t, "", run)
	})

	t.Run("tie on created time -> greatest task ID", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "complete", "task-aaaa0008", "tc-0000000e", "2026-12-01T10:00:00Z", "w")
		writePrimeTask(t, root, "complete", "task-ffff0009", "tc-0000000e", "2026-12-01T10:00:00Z", "x")
		run, known := LatestCompletePrimeRun(root, "tc-0000000e")
		assert.True(t, known)
		assert.Equal(t, "x", run, "ffff0009 > aaaa0008")
	})

	t.Run("unreadable task file is silently skipped", func(t *testing.T) {
		root := t.TempDir()
		writePrimeTask(t, root, "complete", "task-aaaa000a", "tc-0000000f", "2026-12-01T10:00:00Z", "x")
		// A prime task file whose front matter is not valid YAML.
		bad := filepath.Join(root, "gtms", "tasks", "complete", "task-ffff000b-prime-tc-0000000f.md")
		require.NoError(t, os.WriteFile(bad, []byte("---\nnot: [valid\n---\n"), 0o644))
		run, known := LatestCompletePrimeRun(root, "tc-0000000f")
		assert.True(t, known)
		assert.Equal(t, "x", run, "the unreadable file is left out, the readable one decides")

		// With only the unreadable file left, it is no reason for a refusal.
		require.NoError(t, os.Remove(filepath.Join(root, "gtms", "tasks", "complete", "task-aaaa000a-prime-tc-0000000f.md")))
		run, known = LatestCompletePrimeRun(root, "tc-0000000f")
		assert.False(t, known)
		assert.Equal(t, "", run)
	})

	t.Run("no complete dir -> not known", func(t *testing.T) {
		root := t.TempDir()
		run, known := LatestCompletePrimeRun(root, "tc-11111111")
		assert.False(t, known)
		assert.Equal(t, "", run)
	})
}

// writeRawPrimeTask writes a prime task file verbatim into gtms/tasks/complete/, so a test
// can control the exact YAML (BUG-249 CODEX-002 left-out forms).
func writeRawPrimeTask(t *testing.T, root, filename, content string) {
	t.Helper()
	dir := filepath.Join(root, "gtms", "tasks", "complete")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, filename), []byte(content), 0o644))
}

// TestLatestCompletePrimeRun_LeavesOutInvalid (BUG-249 CODEX-002): a structurally invalid
// completed prime task must be silently left out, exactly like an unreadable one, so it can
// never outrank genuine prime history. Each case pairs a VALID earlier prime under "x" with
// an invalid NEWER task that would win if it were accepted; the result must still be "x".
func TestLatestCompletePrimeRun_LeavesOutInvalid(t *testing.T) {
	// A newer (2026-12-02) task whose only fault is the given run line / created / id.
	mk := func(id, created, runLine string) string {
		s := "---\nid: " + id + "\ntype: prime\ntarget: tc-0000000a\nadapter: agent-prime\n" +
			"status: complete\ncreated: " + created + "\nbranch: main\nframework: manual\n"
		if runLine != "" {
			s += runLine + "\n"
		}
		return s + "---\n"
	}
	newTime := `"2026-12-02T10:00:00Z"`
	cases := []struct{ name, content string }{
		{"run-not-text-int", mk("task-bbbb0002", newTime, "run: 123")},
		{"run-not-text-bool", mk("task-bbbb0003", newTime, "run: true")},
		{"run-not-text-date", mk("task-bbbb0004", newTime, "run: 2026-12-02")},
		{"run-invalid-name-space", mk("task-bbbb0005", newTime, `run: "Bad Name"`)},
		{"run-invalid-name-upper", mk("task-bbbb0006", newTime, `run: "SONNET"`)},
		{"run-invalid-char-at", mk("task-bbbb0007", newTime, `run: "a@b"`)},
		{"run-control-char", mk("task-bbbb0008", newTime, "run: \"a\\x01b\"")},
		{"created-unparseable", mk("task-bbbb0009", "zzzz", "run: later")},
		{"id-non-canonical", mk("not-a-task-id", newTime, "run: later")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			writePrimeTask(t, root, "complete", "task-aaaa0001", "tc-0000000a", "2026-12-01T10:00:00Z", "x")
			writeRawPrimeTask(t, root, "task-invalid-prime-tc-0000000a.md", c.content)
			run, known := LatestCompletePrimeRun(root, "tc-0000000a")
			assert.True(t, known, "the valid earlier prime still decides")
			assert.Equal(t, "x", run, "the invalid newer task is left out, so x wins")
		})
	}

	// A quoted number IS a valid run name (ENH-240), so a prime under run: "123" is kept.
	t.Run("run-quoted-number-is-valid", func(t *testing.T) {
		root := t.TempDir()
		writeRawPrimeTask(t, root, "task-cccc0001-prime-tc-0000000a.md",
			mk("task-cccc0001", newTime, `run: "123"`))
		run, known := LatestCompletePrimeRun(root, "tc-0000000a")
		assert.True(t, known)
		assert.Equal(t, "123", run)
	})
}

// TestCompletedPrimeRuns_ReadsDirOnce (BUG-249 CLAUDE-003): the folder path's single call
// lists gtms/tasks/complete/ once for the whole folder, where the old per-test-case lookup
// listed it once per test case. Counted through the primeScanReadDir seam, as BUG-253
// counted reads through its index seams.
func TestCompletedPrimeRuns_ReadsDirOnce(t *testing.T) {
	root := t.TempDir()
	writePrimeTask(t, root, "complete", "task-aaaa0001", "tc-0000000a", "2026-12-01T10:00:00Z", "w")
	writePrimeTask(t, root, "complete", "task-aaaa0002", "tc-0000000a", "2026-12-01T11:00:00Z", "x")
	writePrimeTask(t, root, "complete", "task-aaaa0003", "tc-0000000b", "2026-12-01T10:00:00Z", "y")
	writePrimeTask(t, root, "complete", "task-aaaa0004", "tc-0000000c", "2026-12-01T10:00:00Z", "z")

	var listCalls int
	orig := primeScanReadDir
	primeScanReadDir = func(dir string) ([]os.DirEntry, error) { listCalls++; return orig(dir) }
	defer func() { primeScanReadDir = orig }()

	m := CompletedPrimeRuns(root)
	assert.Equal(t, 1, listCalls, "the folder scan lists gtms/tasks/complete once")
	assert.Equal(t, "x", m["tc-0000000a"], "latest completed prime for each target")
	assert.Equal(t, "y", m["tc-0000000b"])
	assert.Equal(t, "z", m["tc-0000000c"])

	// Contrast: the per-test-case lookup the folder NO LONGER uses lists once per call.
	listCalls = 0
	for _, tc := range []string{"tc-0000000a", "tc-0000000b", "tc-0000000c"} {
		LatestCompletePrimeRun(root, tc)
	}
	assert.Equal(t, 3, listCalls, "per-test-case lookup lists once per call (what the folder avoids)")
}
