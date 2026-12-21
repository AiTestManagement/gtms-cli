package testcase

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	rq "github.com/stretchr/testify/require"
)

const enh286Front = "---\n" +
	"gtms_schema: \"test-case/v2\"\n" +
	"type: Test Case Spec\n" +
	"test_type: Functional\n" +
	"test_case_id: %ID%\n" +
	"title: \"case\"\n" +
	"requirement: \"R\"\n" +
	"priority: Medium\n" +
	"created: 2026-12-08\n" +
	"%EXTRA%" +
	"---\n"

func enh286Spec(id, extra, body string) string {
	return strings.NewReplacer("%ID%", id, "%EXTRA%", extra).Replace(enh286Front) + body
}

func enh286Project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(root, "gtms", "test", "cases", filepath.FromSlash(rel))
		rq.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		rq.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	rq.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "test", "cases"), 0o755))
	return root
}

func enh286Owner(t *testing.T, root, id string) *Owner {
	t.Helper()
	snap, err := NewSnapshot(root)
	rq.NoError(t, err)
	owner, err := snap.RequireOwner(id)
	rq.NoError(t, err)
	return owner
}

// TestENH286_BodyComesFromTheOneParse checks Decision 15's body on the decode that
// the snapshot already runs: exactly the bytes after the closing line.
func TestENH286_BodyComesFromTheOneParse(t *testing.T) {
	lf := enh286Spec("tc-11111111", "", "\n## Test Objective\n\nx\n")
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	cases := map[string]struct{ file, body string }{
		"lf":             {lf, "\n## Test Objective\n\nx\n"},
		"crlf":           {crlf, "\r\n## Test Objective\r\n\r\nx\r\n"},
		"no body":        {enh286Spec("tc-11111111", "", ""), ""},
		"closing at eof": {strings.TrimSuffix(enh286Spec("tc-11111111", "", ""), "\n"), ""},
		"bom":            {"\xef\xbb\xbf" + lf, "\n## Test Objective\n\nx\n"},
		"no final lf":    {enh286Spec("tc-11111111", "", "\nlast"), "\nlast"},
		"bom in body":    {enh286Spec("tc-11111111", "", "a\xef\xbb\xbfb\n"), "a\xef\xbb\xbfb\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := decodeCandidate([]byte(c.file))
			rq.Nil(t, doc.result.Failure)
			assert.Equal(t, c.body, string(doc.body))
		})
	}
}

func TestENH286_ReadOwnedSpecFields(t *testing.T) {
	full := strings.ReplaceAll(enh286Spec("tc-11111111",
		"updated: 2026-12-09\nstatus: Draft\ntags: [smoke, login]\nowner: sam\nmeta:\n  source: jira\n",
		"\n## Test Objective\n\nx\n"), "\n", "\r\n")
	empty := enh286Spec("tc-33333333", "updated: null\nstatus: \"\"\ntags: []\n", "\nx\n")
	bare := enh286Spec("tc-22222222", "", "")
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": full,
		"demo/tc-22222222-case.md": bare,
		"demo/tc-33333333-case.md": empty,
	})

	spec, err := ReadOwnedSpec(root, enh286Owner(t, root, "tc-11111111"))
	rq.NoError(t, err)
	assert.Equal(t, full, string(spec.Content))
	assert.Equal(t, "\r\n## Test Objective\r\n\r\nx\r\n", string(spec.Body))
	assert.Equal(t, SpecFields{
		GTMSSchema: "test-case/v2", Type: "Test Case Spec", TestType: "Functional",
		TestCaseID: "tc-11111111", Title: "case", Requirement: "R", Priority: "Medium",
		Created: "2026-12-08", Updated: "2026-12-09", Status: "Draft",
		Tags: []string{"smoke", "login"},
	}, spec.Fields)

	spec, err = ReadOwnedSpec(root, enh286Owner(t, root, "tc-22222222"))
	rq.NoError(t, err)
	assert.Equal(t, "", string(spec.Body))
	assert.NotNil(t, spec.Body)

	spec, err = ReadOwnedSpec(root, enh286Owner(t, root, "tc-33333333"))
	rq.NoError(t, err)
	assert.Equal(t, "", spec.Fields.Updated)
	assert.Equal(t, "", spec.Fields.Status)
	assert.Nil(t, spec.Fields.Tags)
}

// TestENH286_ReadOwnedSpecRechecksIdentity: a file rewritten to declare another id
// between the lookup and the read is not printed.
func TestENH286_ReadOwnedSpecRechecksIdentity(t *testing.T) {
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", "\nREAL\n"),
	})
	owner := enh286Owner(t, root, "tc-11111111")
	p := filepath.Join(root, "gtms", "test", "cases", "demo", "tc-11111111-case.md")
	rq.NoError(t, os.WriteFile(p, []byte(enh286Spec("tc-99999999", "", "\nOTHER\n")), 0o644))

	spec, err := ReadOwnedSpec(root, owner)
	rq.Error(t, err)
	assert.Nil(t, spec)
	assert.Contains(t, err.Error(), "changed while it was being read")
	assert.NotContains(t, err.Error(), "tc-11111111-case.md", "the path is never named")

	// A file that no longer parses is refused too.
	rq.NoError(t, os.WriteFile(p, []byte("not a spec\n"), 0o644))
	_, err = ReadOwnedSpec(root, owner)
	rq.Error(t, err)

	// A file that is gone is refused, without its path.
	rq.NoError(t, os.Remove(p))
	_, err = ReadOwnedSpec(root, owner)
	rq.Error(t, err)
	assert.NotContains(t, err.Error(), "tc-11111111-case.md")
}

// TestENH286_ReadOwnedSpecRechecksBounds: a spec replaced by a link out of the test
// cases folder after the lookup is not printed.
func TestENH286_ReadOwnedSpecRechecksBounds(t *testing.T) {
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", "\nREAL\n"),
	})
	owner := enh286Owner(t, root, "tc-11111111")
	outside := filepath.Join(t.TempDir(), "secret.md")
	rq.NoError(t, os.WriteFile(outside, []byte(enh286Spec("tc-11111111", "", "\nOUTSIDE-CONTENT\n")), 0o644))
	p := filepath.Join(root, "gtms", "test", "cases", "demo", "tc-11111111-case.md")
	rq.NoError(t, os.Remove(p))
	if err := os.Symlink(outside, p); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	spec, err := ReadOwnedSpec(root, owner)
	rq.Error(t, err)
	assert.Nil(t, spec)
}

// TestENH286_ReadOwnedSpecIsNotACandidateRead: show's own read does not touch the
// snapshot's one-read-per-candidate counter, and the snapshot keeps no body.
func TestENH286_ReadOwnedSpecIsNotACandidateRead(t *testing.T) {
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", "\nBODY-TEXT\n"),
	})
	snap, err := NewSnapshot(root)
	rq.NoError(t, err)
	for _, c := range snap.candidates {
		assert.NotContains(t, c.Frontmatter, "BODY-TEXT", "the snapshot keeps the frontmatter only")
	}
	owner, err := snap.RequireOwner("tc-11111111")
	rq.NoError(t, err)
	before := atomic.LoadInt64(&candidateReads)
	_, err = ReadOwnedSpec(root, owner)
	rq.NoError(t, err)
	assert.Equal(t, before, atomic.LoadInt64(&candidateReads))

	_, err = ReadOwnedSpec(root, nil)
	assert.Error(t, err)
}
