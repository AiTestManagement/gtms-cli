package cli

// ENH-286: `gtms show <tc-id>`. These tests run a real binary (gtmsProcBinary) so
// that stdout and stderr are the bytes the program writes, and the refusals are
// compared with `gtms status` byte for byte.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

const enh286DefaultBody = "\n## Test Objective\n\nx\n"

// enh286Spec is "a spec for T" of the canonical specs: the standard frontmatter,
// extra frontmatter lines, then body. LF line endings.
func enh286Spec(id, extra, body string) string {
	return strings.NewReplacer("%ID%", id, "%EXTRA%", extra).Replace(enh286Front) + body
}

// enh286Project makes a project on the current layout with no git and no
// warnings. files maps paths under gtms/test/cases/ to content.
func enh286Project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms.config"),
		[]byte("project:\n  name: p\n  repo: org/p\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "test", "cases"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "gtms", ".gtms-root"), []byte(""), 0o644))
	for rel, content := range files {
		enh286Write(t, root, rel, content)
	}
	return root
}

func enh286Write(t *testing.T, root, rel, content string) string {
	t.Helper()
	p := filepath.Join(root, "gtms", "test", "cases", filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	return p
}

type enh286Result struct {
	out, err []byte
	code     int
}

func enh286Run(t *testing.T, dir string, args ...string) enh286Result {
	t.Helper()
	cmd := exec.Command(gtmsProcBinary(t), args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		require.True(t, errors.As(err, &ee), "running gtms %v: %v", args, err)
		code = ee.ExitCode()
	}
	return enh286Result{out: out.Bytes(), err: errb.Bytes(), code: code}
}

func enh286RequireRefused(t *testing.T, r enh286Result, what string) {
	t.Helper()
	assert.NotEqual(t, 0, r.code, "%s must be refused", what)
	assert.Empty(t, r.out, "%s: stdout of a refusal must be empty", what)
	assert.NotContains(t, string(r.err), "unknown command", what)
}

// enh286Link makes link point at target: a junction for a folder on Windows, a
// symbolic link otherwise. It reports false when the system cannot make it.
func enh286Link(t *testing.T, link, target string, dir bool) bool {
	t.Helper()
	if runtime.GOOS == "windows" && dir {
		out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Logf("cannot make a junction: %v %s", err, out)
			return false
		}
		t.Cleanup(func() { _ = exec.Command("cmd.exe", "/d", "/c", "rmdir", link).Run() })
		return true
	}
	if err := os.Symlink(target, link); err != nil {
		t.Logf("cannot make a symbolic link: %v", err)
		return false
	}
	return true
}

var enh286FourForms = [][]string{nil, {"--raw"}, {"--path"}, {"--json"}}

func enh286Args(id string, flags []string) []string {
	return append([]string{"show", id}, flags...)
}

// tc-29c3f9af / AC1: the file, byte for byte, for five kinds of ordinary file.
func TestENH286Show_PrintsTheFileAsItIs(t *testing.T) {
	skipIfShort(t)
	files := map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", enh286DefaultBody),
		"demo/tc-22222222-case.md": strings.ReplaceAll(enh286Spec("tc-22222222", "", enh286DefaultBody), "\n", "\r\n"),
		"demo/tc-33333333-case.md": "\xef\xbb\xbf" + enh286Spec("tc-33333333", "", enh286DefaultBody),
		"demo/tc-44444444-case.md": enh286Spec("tc-44444444", "", enh286DefaultBody+"caf\xc3\xa9 \xc4\x81 \xe6\x97\xa5\n"),
		"demo/tc-55555555-case.md": enh286Spec("tc-55555555", "", "\n## Test Objective\n\nno line feed"),
	}
	root := enh286Project(t, files)
	for rel, content := range files {
		id := strings.TrimSuffix(filepath.Base(rel), "-case.md")
		r := enh286Run(t, root, "show", id)
		require.Equal(t, 0, r.code, "%s: %s", id, r.err)
		assert.Equal(t, content, string(r.out), id)
		assert.Empty(t, r.err, id)
		assert.NotContains(t, string(r.out)+string(r.err), "Next:", id)
	}
	for _, form := range []string{"demo/tc-11111111", "TC-11111111", "tc-11111111.md"} {
		r := enh286Run(t, root, "show", form)
		require.Equal(t, 0, r.code, "%s: %s", form, r.err)
		assert.Equal(t, files["demo/tc-11111111-case.md"], string(r.out), form)
		assert.Empty(t, r.err, form)
	}
}

// tc-1c4bf669 / AC2: cat and type are show.
func TestENH286Show_AliasesMatch(t *testing.T) {
	skipIfShort(t)
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", enh286DefaultBody+"esc \x1b[31m\n"),
	})
	for _, flags := range enh286FourForms {
		want := enh286Run(t, root, enh286Args("tc-11111111", flags)...)
		require.Equal(t, 0, want.code, "%v: %s", flags, want.err)
		for _, alias := range []string{"cat", "type"} {
			got := enh286Run(t, root, append([]string{alias, "tc-11111111"}, flags...)...)
			assert.Equal(t, want, got, "%s %v", alias, flags)
		}
	}
	plain := enh286Run(t, root, "show", "tc-11111111")
	assert.Contains(t, string(plain.err), "--raw", "the spec holds an escape character")

	want := enh286Run(t, root, "show", "tc-99999999")
	enh286RequireRefused(t, want, "show tc-99999999")
	for _, alias := range []string{"cat", "type"} {
		assert.Equal(t, want, enh286Run(t, root, alias, "tc-99999999"), alias)
	}
}

// tc-d723ba5f / AC3, AC3a: seven replacements, one warning.
func TestENH286Show_ReplacesAndWarnsOnce(t *testing.T) {
	skipIfShort(t)
	lines := []string{
		"esc \x1b[31mred",
		"bell \x07",
		"del \x7f",
		"c1 \xc2\x85",
		"cr \rover",
		"bad \xff",
		"bidi \xe2\x80\xaetxt",
		"tab \tkept",
		"text \xc3\x89\xc4\x81",
		"join a\xe2\x80\x8db",
	}
	body := "\n" + strings.Join(lines, "\n") + "\n"
	file := strings.ReplaceAll(enh286Spec("tc-11111111", "", body), "\n", "\r\n")
	plain := strings.ReplaceAll(enh286Spec("tc-22222222", "", enh286DefaultBody), "\n", "\r\n")
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": file,
		"demo/tc-22222222-case.md": plain,
	})

	r := enh286Run(t, root, "show", "tc-11111111")
	require.Equal(t, 0, r.code, string(r.err))
	for _, b := range []string{"\x1b", "\x07", "\x7f", "\xff", "\xc2\x85", "\xe2\x80\xae"} {
		assert.NotContains(t, string(r.out), b)
	}
	wantLines := []string{
		"esc ?[31mred", "bell ?", "del ?", "c1 ?", "cr ?over", "bad ?", "bidi ?txt",
		"tab \tkept", "text \xc3\x89\xc4\x81", "join a\xe2\x80\x8db",
	}
	wantBody := "\r\n" + strings.Join(wantLines, "\r\n") + "\r\n"
	wantOut := strings.ReplaceAll(enh286Spec("tc-11111111", "", ""), "\n", "\r\n") + wantBody
	assert.Equal(t, wantOut, string(r.out))
	assert.Equal(t, bytes.Count([]byte(file), []byte("\n")), bytes.Count(r.out, []byte("\n")))

	errLines := strings.Split(strings.TrimSuffix(string(r.err), "\n"), "\n")
	assert.Len(t, errLines, 1, "one warning however many were replaced")
	assert.Contains(t, string(r.err), "--raw")
	assert.NotContains(t, string(r.out), "--raw")

	r = enh286Run(t, root, "show", "tc-22222222")
	require.Equal(t, 0, r.code)
	assert.Equal(t, plain, string(r.out))
	assert.Empty(t, r.err)
}

// tc-5c22dcc7 / AC4: --raw is the file.
func TestENH286Show_RawPrintsExactBytes(t *testing.T) {
	skipIfShort(t)
	file := enh286Spec("tc-11111111", "", "\nesc \x1b[31m\nbad \xff\nlast")
	root := enh286Project(t, map[string]string{"demo/tc-11111111-case.md": file})

	r := enh286Run(t, root, "show", "tc-11111111", "--raw")
	require.Equal(t, 0, r.code)
	assert.Equal(t, []byte(file), r.out)
	assert.Empty(t, r.err)

	r = enh286Run(t, root, "show", "tc-11111111")
	require.Equal(t, 0, r.code)
	require.Equal(t, len(file), len(r.out))
	diff := 0
	for i := range r.out {
		if r.out[i] != file[i] {
			diff++
			assert.Equal(t, byte('?'), r.out[i])
		}
	}
	assert.Equal(t, 2, diff)
	assert.Contains(t, string(r.err), "--raw")
}

// tc-39f264b6 / AC5: --path.
func TestENH286Show_PathPrintsTheResolvedPath(t *testing.T) {
	skipIfShort(t)
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md":     enh286Spec("tc-11111111", "", enh286DefaultBody),
		"my specs/tc-22222222-case.md": enh286Spec("tc-22222222", "", enh286DefaultBody),
	})
	spec1 := filepath.Join(root, "gtms", "test", "cases", "demo", "tc-11111111-case.md")

	r := enh286Run(t, root, "show", "tc-11111111", "--path")
	require.Equal(t, 0, r.code, string(r.err))
	assert.Empty(t, r.err)
	require.True(t, bytes.HasSuffix(r.out, []byte("\n")))
	p := strings.TrimSuffix(string(r.out), "\n")
	assert.NotContains(t, p, "\n")
	assert.NotContains(t, p, "\r")
	assert.True(t, filepath.IsAbs(p), p)
	assert.Equal(t, "tc-11111111-case.md", filepath.Base(p))
	if runtime.GOOS == "windows" {
		assert.NotContains(t, p, "/", "native separators on Windows")
	}
	// Read from another directory.
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	want, _ := os.ReadFile(spec1)
	assert.Equal(t, want, got)

	r = enh286Run(t, root, "show", "tc-22222222", "--path")
	require.Equal(t, 0, r.code)
	p2 := strings.TrimSuffix(string(r.out), "\n")
	assert.Contains(t, p2, "my specs")
	got, err = os.ReadFile(p2)
	require.NoError(t, err)
	assert.Contains(t, string(got), "test_case_id: tc-22222222")

	// A link with a spec-shaped name to a file that is not: the resolved target.
	target := enh286Write(t, root, "demo/target.txt", enh286Spec("tc-44444444", "", enh286DefaultBody))
	if enh286Link(t, filepath.Join(filepath.Dir(target), "tc-44444444-alias.md"), target, false) {
		r = enh286Run(t, root, "show", "tc-44444444", "--path")
		require.Equal(t, 0, r.code, string(r.err))
		real, err := filepath.EvalSymlinks(target)
		require.NoError(t, err)
		assert.Equal(t, real+"\n", string(r.out))
	}

	if runtime.GOOS == "windows" {
		t.Log("folder names with a line feed, U+202E or 0xFF are not made on Windows; those steps run on Linux")
		return
	}
	enh286Write(t, root, "bad\nname/tc-33333333-case.md", enh286Spec("tc-33333333", "", enh286DefaultBody))
	enh286Write(t, root, "a‮b/tc-55555555-case.md", enh286Spec("tc-55555555", "", enh286DefaultBody))
	enh286Write(t, root, "x\xffy/tc-66666666-case.md", enh286Spec("tc-66666666", "", enh286DefaultBody))

	require.Equal(t, 0, enh286Run(t, root, "status", "tc-33333333").code)
	r = enh286Run(t, root, "show", "tc-33333333")
	require.Equal(t, 0, r.code)
	assert.Contains(t, string(r.out), "test_case_id: tc-33333333")

	r = enh286Run(t, root, "show", "tc-33333333", "--path")
	enh286RequireRefused(t, r, "--path with a line feed")
	assert.Contains(t, string(r.err), "--json")
	for _, s := range []string{"bad\nname", "bad?name", "tc-33333333-case.md"} {
		assert.NotContains(t, string(r.out)+string(r.err), s)
	}

	r = enh286Run(t, root, "show", "tc-55555555", "--path")
	enh286RequireRefused(t, r, "--path with U+202E")
	assert.Contains(t, string(r.err), "--json")
	r = enh286Run(t, root, "show", "tc-55555555", "--json")
	require.Equal(t, 0, r.code, string(r.err))
	assert.NotContains(t, string(r.out), "\xe2\x80\xae")
	var m map[string]any
	require.NoError(t, json.Unmarshal(r.out, &m))
	assert.Equal(t, "gtms/test/cases/a‮b/tc-55555555-case.md", m["path"])

	for _, flag := range []string{"--path", "--json"} {
		r = enh286Run(t, root, "show", "tc-66666666", flag)
		enh286RequireRefused(t, r, "0xFF path with "+flag)
		assert.NotContains(t, string(r.out)+string(r.err), "\xff")
	}
}

// tc-e08d992d / AC6: four keys, the known fields, the body exact.
func TestENH286Show_JSONShape(t *testing.T) {
	skipIfShort(t)
	full := strings.ReplaceAll(enh286Spec("tc-11111111",
		"updated: 2026-12-09\nstatus: Draft\ntags: [smoke, login]\nowner: sam\nmeta:\n  source: jira\n",
		enh286DefaultBody), "\n", "\r\n")
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": full,
		"demo/tc-22222222-case.md": enh286Spec("tc-22222222", "", ""),
		"demo/tc-33333333-case.md": enh286Spec("tc-33333333", "updated: null\nstatus: \"\"\ntags: []\n", enh286DefaultBody),
	})

	r := enh286Run(t, root, "show", "tc-11111111", "--json")
	require.Equal(t, 0, r.code, string(r.err))
	assert.Empty(t, r.err)
	dec := json.NewDecoder(bytes.NewReader(r.out))
	var m map[string]any
	require.NoError(t, dec.Decode(&m))
	assert.False(t, dec.More(), "one JSON document and nothing else")
	assert.Len(t, m, 4)
	assert.Equal(t, "tc-11111111", m["test_case_id"])
	assert.Equal(t, "gtms/test/cases/demo/tc-11111111-case.md", m["path"])
	fm := m["frontmatter"].(map[string]any)
	assert.Equal(t, map[string]any{
		"gtms_schema": "test-case/v2", "type": "Test Case Spec", "test_type": "Functional",
		"test_case_id": "tc-11111111", "title": "case", "requirement": "R", "priority": "Medium",
		"created": "2026-12-08", "updated": "2026-12-09", "status": "Draft",
		"tags": []any{"smoke", "login"},
	}, fm)
	assert.Equal(t, "\r\n## Test Objective\r\n\r\nx\r\n", m["body"])

	for _, id := range []string{"tc-22222222", "tc-33333333"} {
		r = enh286Run(t, root, "show", id, "--json")
		require.Equal(t, 0, r.code, string(r.err))
		var mm map[string]any
		require.NoError(t, json.Unmarshal(r.out, &mm))
		f := mm["frontmatter"].(map[string]any)
		for _, k := range []string{"updated", "status", "tags"} {
			assert.NotContains(t, f, k, "%s %s", id, k)
		}
		if id == "tc-22222222" {
			assert.Equal(t, "", mm["body"])
		}
	}
}

// tc-3205c172 / AC6c, AC6d: safe for a terminal, nothing lost.
func TestENH286Show_JSONSafeAndLossless(t *testing.T) {
	skipIfShort(t)
	body := "\nesc \x1b[31m\ndel \x7f\nc1 \xc2\x85\nbidi \xe2\x80\xaetxt\ntext \xc3\x89\n"
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": strings.Replace(enh286Spec("tc-11111111", "", body), `title: "case"`, `title: "a‮b"`, 1),
		"demo/tc-22222222-case.md": enh286Spec("tc-22222222", "", "\nbad \xff\n"),
	})

	r := enh286Run(t, root, "show", "tc-11111111", "--json")
	require.Equal(t, 0, r.code, string(r.err))
	assert.Empty(t, r.err)
	for i, c := range r.out {
		if c < 0x20 && c != '\n' && c != '\r' {
			t.Fatalf("byte 0x%02x at %d", c, i)
		}
	}
	assert.NotContains(t, string(r.out), "\x7f")
	assert.NotContains(t, string(r.out), "\xc2\x85")
	assert.NotContains(t, string(r.out), "\xe2\x80\xae")
	assert.NotContains(t, string(r.out), "?")
	var m map[string]any
	require.NoError(t, json.Unmarshal(r.out, &m))
	assert.Equal(t, body, m["body"])
	assert.Equal(t, "a‮b", m["frontmatter"].(map[string]any)["title"])

	r = enh286Run(t, root, "show", "tc-22222222", "--json")
	enh286RequireRefused(t, r, "--json on a body that is not valid UTF-8")
	assert.Contains(t, string(r.err), "not valid UTF-8")

	r = enh286Run(t, root, "show", "tc-22222222")
	require.Equal(t, 0, r.code)
	assert.Contains(t, string(r.out), "bad ?\n")
	assert.Contains(t, string(r.err), "--raw")
	r = enh286Run(t, root, "show", "tc-22222222", "--raw")
	require.Equal(t, 0, r.code)
	assert.Equal(t, enh286Spec("tc-22222222", "", "\nbad \xff\n"), string(r.out))
}

// tc-f296b725 / AC6a, AC6b.
func TestENH286Show_FlagsAndOneID(t *testing.T) {
	skipIfShort(t)
	spec := enh286Spec("tc-11111111", "", enh286DefaultBody)
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": spec,
		"demo/tc-22222222-case.md": enh286Spec("tc-22222222", "", enh286DefaultBody),
	})
	for _, flags := range [][]string{{"--raw", "--path"}, {"--raw", "--json"}, {"--path", "--json"}, {"--raw", "--path", "--json"}} {
		enh286RequireRefused(t, enh286Run(t, root, enh286Args("tc-11111111", flags)...), strings.Join(flags, " "))
	}

	r := enh286Run(t, root, "show", "demo")
	enh286RequireRefused(t, r, "a folder")
	assert.Contains(t, string(r.err), "one test case ID")

	enh286RequireRefused(t, enh286Run(t, root, "show", "tc-11111111", "tc-22222222"), "two IDs")
	enh286RequireRefused(t, enh286Run(t, root, "show"), "no ID")

	r = enh286Run(t, root, "show", "demo/tc-11111111")
	require.Equal(t, 0, r.code)
	assert.Equal(t, spec, string(r.out))

	show := enh286Run(t, root, "show", "nowhere/tc-11111111")
	status := enh286Run(t, root, "status", "nowhere/tc-11111111")
	enh286RequireRefused(t, show, "wrong folder")
	assert.NotEqual(t, 0, status.code)
	assert.Equal(t, string(status.err), string(show.err))

	require.NoError(t, os.MkdirAll(filepath.Join(root, "gtms", "test", "cases", "tc-11111111"), 0o755))
	r = enh286Run(t, root, "show", "tc-11111111")
	enh286RequireRefused(t, r, "a folder named like an ID")
	assert.Contains(t, string(r.err), "one test case ID")
	r = enh286Run(t, root, "show", "demo/tc-11111111")
	require.Equal(t, 0, r.code)
	assert.Equal(t, spec, string(r.out))
}

// tc-4f5cd247 / AC7: refusals in status's words, in every form.
func TestENH286Show_RefusalsMatchStatus(t *testing.T) {
	skipIfShort(t)
	renamed := enh286Spec("tc-33333333", "", "\nRENAMED\n")
	root := enh286Project(t, map[string]string{
		"demo/tc-22222222-a.md":         enh286Spec("tc-22222222", "", enh286DefaultBody),
		"other/tc-22222222-b.md":        enh286Spec("tc-22222222", "", enh286DefaultBody),
		"other/renamed-file.md":         renamed,
		"other/tc-44444444-broken.md":   enh286Spec("tc-44444444", "bad: [unclosed\n", enh286DefaultBody),
		"other/tc-55555555-badbytes.md": strings.Replace(enh286Spec("tc-55555555", "", enh286DefaultBody), `title: "case"`, "title: \"ca\xffse\"", 1),
	})
	for _, c := range []struct{ id, want string }{
		{"tc-99999999", "test case 'tc-99999999' not found"},
		{"tc-22222222", "is ambiguous"},
		{"tc-44444444", ""},
		{"tc-55555555", ""},
	} {
		status := enh286Run(t, root, "status", c.id)
		require.NotEqual(t, 0, status.code, "status %s", c.id)
		assert.Contains(t, string(status.err), c.want)
		if c.id == "tc-22222222" {
			assert.Contains(t, string(status.err), "tc-22222222-a.md")
			assert.Contains(t, string(status.err), "tc-22222222-b.md")
		}
		for _, flags := range enh286FourForms {
			show := enh286Run(t, root, enh286Args(c.id, flags)...)
			enh286RequireRefused(t, show, c.id+" "+strings.Join(flags, " "))
			assert.Equal(t, string(status.err), string(show.err), "%s %v", c.id, flags)
		}
	}

	for _, flags := range enh286FourForms {
		r := enh286Run(t, root, enh286Args("tc-33333333", flags)...)
		require.Equal(t, 0, r.code, "%v %s", flags, r.err)
		switch {
		case len(flags) == 0 || flags[0] == "--raw":
			assert.Equal(t, renamed, string(r.out))
		case flags[0] == "--path":
			assert.True(t, strings.HasSuffix(string(r.out), "renamed-file.md\n"), string(r.out))
		default:
			var m map[string]any
			require.NoError(t, json.Unmarshal(r.out, &m))
			assert.Equal(t, "gtms/test/cases/other/renamed-file.md", m["path"])
			assert.Equal(t, "\nRENAMED\n", m["body"])
		}
	}
}

// tc-662d06a6 / AC7a: nothing from outside the test cases folder.
func TestENH286Show_LinksOutOfCasesFolder(t *testing.T) {
	skipIfShort(t)
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	secret := filepath.Join(outside, "secret.md")
	require.NoError(t, os.WriteFile(secret, []byte(enh286Spec("tc-99999999", "", "\nOUTSIDE-CONTENT\n")), 0o644))
	outsideFolder := filepath.Join(base, "outside-folder")
	require.NoError(t, os.MkdirAll(outsideFolder, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outsideFolder, "tc-88888888-case.md"),
		[]byte(enh286Spec("tc-88888888", "", "\nOUTSIDE-FOLDER-CONTENT\n")), 0o644))

	spec1 := enh286Spec("tc-11111111", "", enh286DefaultBody)
	root := enh286Project(t, map[string]string{"demo/tc-11111111-case.md": spec1})
	require.NoError(t, os.MkdirAll(filepath.Join(root, "notes"), 0o755))
	inside := filepath.Join(root, "notes", "inside.md")
	require.NoError(t, os.WriteFile(inside, []byte(enh286Spec("tc-77777777", "", "\nINSIDE-PROJECT-CONTENT\n")), 0o644))
	cases := filepath.Join(root, "gtms", "test", "cases")

	type linkCase struct {
		id, forbidden string
		made          bool
	}
	links := []linkCase{
		{"tc-99999999", "OUTSIDE-CONTENT", enh286Link(t, filepath.Join(cases, "demo", "tc-99999999-link.md"), secret, false)},
		{"tc-88888888", "OUTSIDE-FOLDER-CONTENT", enh286Link(t, filepath.Join(cases, "linked"), outsideFolder, true)},
		{"tc-77777777", "INSIDE-PROJECT-CONTENT", enh286Link(t, filepath.Join(cases, "demo", "tc-77777777-link.md"), inside, false)},
	}
	ran := 0
	for _, lc := range links {
		if !lc.made {
			t.Logf("%s: link not made on this system; case left out", lc.id)
			continue
		}
		ran++
		status := enh286Run(t, root, "status", lc.id)
		require.NotEqual(t, 0, status.code)
		for _, flags := range enh286FourForms {
			show := enh286Run(t, root, enh286Args(lc.id, flags)...)
			enh286RequireRefused(t, show, lc.id)
			assert.Equal(t, string(status.err), string(show.err), "%s %v", lc.id, flags)
			assert.NotContains(t, string(show.out)+string(show.err), lc.forbidden)
			assert.NotContains(t, string(show.err), "secret.md")
		}
	}
	require.Greater(t, ran, 0, "at least the folder junction or link must be made")

	r := enh286Run(t, root, "show", "tc-11111111")
	require.Equal(t, 0, r.code)
	assert.Equal(t, spec1, string(r.out))

	if links[0].made {
		enh286Write(t, root, "demo/tc-99999999-real.md", enh286Spec("tc-99999999", "", "\nREAL-CONTENT\n"))
		for _, flags := range enh286FourForms {
			r := enh286Run(t, root, enh286Args("tc-99999999", flags)...)
			require.Equal(t, 0, r.code, "%v %s", flags, r.err)
			assert.NotContains(t, string(r.out), "OUTSIDE-CONTENT")
			if len(flags) == 1 && flags[0] == "--path" {
				assert.True(t, strings.HasSuffix(string(r.out), "tc-99999999-real.md\n"))
			} else if len(flags) == 1 && flags[0] == "--json" {
				var m map[string]any
				require.NoError(t, json.Unmarshal(r.out, &m))
				assert.Contains(t, m["body"], "REAL-CONTENT")
				assert.Equal(t, "gtms/test/cases/demo/tc-99999999-real.md", m["path"])
			} else {
				assert.Contains(t, string(r.out), "REAL-CONTENT")
			}
		}
	}

	// The second project: the test cases folder itself resolves outside it.
	ext := filepath.Join(base, "ext-cases")
	require.NoError(t, os.MkdirAll(filepath.Join(ext, "demo"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ext, "demo", "tc-66666666-case.md"),
		[]byte(enh286Spec("tc-66666666", "", "\nOUTSIDE-ROOT-CONTENT\n")), 0o644))
	second := enh286Project(t, nil)
	secondCases := filepath.Join(second, "gtms", "test", "cases")
	require.NoError(t, os.Remove(secondCases))
	if !enh286Link(t, secondCases, ext, true) {
		t.Log("second project: link not made on this system; case left out")
		return
	}
	status := enh286Run(t, second, "status", "tc-66666666")
	require.NotEqual(t, 0, status.code)
	for _, flags := range enh286FourForms {
		show := enh286Run(t, second, enh286Args("tc-66666666", flags)...)
		enh286RequireRefused(t, show, "cases root outside")
		assert.Equal(t, string(status.err), string(show.err), "%v", flags)
		assert.NotContains(t, string(show.out)+string(show.err), "OUTSIDE-ROOT-CONTENT")
	}
}

// enh286FileList is "the file list" of tc-bddc3a75: every file under root, ignored
// files and .gtms/ included, .git/ excluded, with a hash of its content.
func enh286FileList(t *testing.T, root string) []string {
	t.Helper()
	var list []string
	require.NoError(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			list = append(list, rel+"/")
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			list = append(list, rel+" <unreadable>")
			return nil
		}
		sum := sha256.Sum256(data)
		list = append(list, rel+" "+hex.EncodeToString(sum[:]))
		return nil
	}))
	sort.Strings(list)
	return list
}

// tc-bddc3a75 / AC9 (current layout): no file created, changed or deleted.
func TestENH286Show_ChangesNoFile(t *testing.T) {
	skipIfShort(t)
	root := enh286Project(t, map[string]string{
		"demo/tc-11111111-case.md": enh286Spec("tc-11111111", "", enh286DefaultBody+"esc \x1b\n"),
	})
	before := enh286FileList(t, root)
	for _, args := range [][]string{
		{"show", "tc-11111111"}, {"show", "tc-11111111", "--raw"}, {"show", "tc-11111111", "--path"},
		{"show", "tc-11111111", "--json"}, {"cat", "tc-11111111"}, {"type", "tc-11111111"},
	} {
		require.Equal(t, 0, enh286Run(t, root, args...).code, "%v", args)
	}
	assert.Equal(t, before, enh286FileList(t, root))
	for _, args := range [][]string{
		{"show", "tc-99999999"}, {"show", "demo"}, {"show", "tc-11111111", "--raw", "--json"},
	} {
		enh286RequireRefused(t, enh286Run(t, root, args...), strings.Join(args, " "))
	}
	assert.Equal(t, before, enh286FileList(t, root))
}

// tc-bddc3a75 steps 3-5 / AC10: the help.
func TestENH286Show_HelpListsAndDescribes(t *testing.T) {
	skipIfShort(t)
	dir := t.TempDir()
	r := enh286Run(t, dir, "--help")
	require.Equal(t, 0, r.code)
	block := string(r.out)
	if i := strings.Index(block, "Available Commands:"); i >= 0 {
		block = block[i:]
	}
	if j := strings.Index(block, "\n\n"); j >= 0 {
		block = block[:j]
	}
	first := map[string]int{}
	for _, line := range strings.Split(block, "\n")[1:] {
		if f := strings.Fields(line); len(f) > 0 {
			first[f[0]]++
		}
	}
	assert.Equal(t, 1, first["show"])
	assert.Zero(t, first["cat"])
	assert.Zero(t, first["type"])

	show := enh286Run(t, dir, "show", "--help")
	require.Equal(t, 0, show.code)
	for _, s := range []string{"--raw", "--path", "--json", "cat", "type", "Aliases:"} {
		assert.Contains(t, string(show.out), s)
	}
	assert.NotContains(t, string(show.out), "Available Commands:")
	for i, c := range show.out {
		if c > 0x7f {
			t.Fatalf("non-ASCII byte 0x%02x at %d of gtms show --help", c, i)
		}
	}
	for _, alias := range []string{"cat", "type"} {
		got := enh286Run(t, dir, alias, "--help")
		require.Equal(t, 0, got.code)
		assert.Equal(t, string(show.out), string(got.out), alias)
	}
}
