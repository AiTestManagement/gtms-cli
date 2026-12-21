package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enh286OldLayoutProject writes a project on the old folder layout: test cases
// under gtms/cases/, and the create prompt under gtms/cases/prompts/ named by
// gtms.config.
func enh286OldLayoutProject(t *testing.T, spec string) string {
	t.Helper()
	root := t.TempDir()
	cfg := "project:\n  name: legacy\n  repo: org/legacy\n" +
		"adapters:\n  create:\n    local:\n      mode: sync\n      command: \"echo create\"\n" +
		"      prompt-template: gtms/cases/prompts/create-standard.md\n" +
		"defaults:\n  create: local\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms.config"), []byte(cfg), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "cases", "demo"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "cases", "prompts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", ".gtms-root"), []byte(""), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", "cases", "demo", "tc-11111111-case.md"), []byte(spec), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", "cases", "prompts", "create-standard.md"),
		[]byte("Write a test case for {reference}.\n"), 0o644))
	return root
}

// TestENH286Show_OldLayoutDoesWhatStatusDoes is the old-layout half of AC9
// (Decision 14): two copies of one old-layout project, old prompts included, end in
// the same state after `gtms show <tc-id>` on one and `gtms status <tc-id>` on the
// other.
func TestENH286Show_OldLayoutDoesWhatStatusDoes(t *testing.T) {
	skipIfShort(t)
	spec := enh286Spec("tc-11111111", "", enh286DefaultBody)
	a := enh286OldLayoutProject(t, spec)
	b := enh286OldLayoutProject(t, spec)
	require.Equal(t, enh286FileList(t, a), enh286FileList(t, b), "the two copies start the same")
	before := enh286FileList(t, a)

	show := enh286Run(t, a, "show", "tc-11111111")
	status := enh286Run(t, b, "status", "tc-11111111")
	assert.Equal(t, status.code, show.code, "show: %s\nstatus: %s", show.err, status.err)
	assert.Equal(t, enh286FileList(t, b), enh286FileList(t, a), "same end state")
	assert.NotEqual(t, before, enh286FileList(t, a), "the old layout was moved, as status moves it")
	if show.code == 0 {
		assert.Equal(t, spec, string(show.out))
	}
}
