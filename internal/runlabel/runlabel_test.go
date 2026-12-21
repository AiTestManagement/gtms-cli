package runlabel

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- ENH-240 AC2: the name rule (Owner Decision 2) ---

func TestValidateName_AcceptedAndRefused(t *testing.T) {
	sixtyFour := ""
	for i := 0; i < 64; i++ {
		sixtyFour += "a"
	}
	accepted := []string{"a", "pr-481", "2026-11-29", "ci.12345", "v0.4.2-rc1", "under_score", sixtyFour}
	for _, n := range accepted {
		assert.NoError(t, ValidateName(n), "%q should be accepted", n)
		assert.True(t, IsValidName(n), "%q should be valid", n)
	}

	sixtyFive := sixtyFour + "a"
	refused := []string{"", "PR-481", ".hidden", "-lead", "my run", "a/b", sixtyFive}
	for _, n := range refused {
		assert.Error(t, ValidateName(n), "%q should be refused", n)
		assert.False(t, IsValidName(n), "%q should be invalid", n)
	}
}

func TestValidateName_ErrorStatesRuleAndFlag(t *testing.T) {
	err := ValidateName("PR-481")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--run")
	assert.Contains(t, err.Error(), "lower-case")
	assert.Contains(t, err.Error(), "64")
}

// --- ENH-240 AC6 (second table) / AC12a: classifying the file's run value ---

func writeResult(t *testing.T, dir, runLine string) string {
	t.Helper()
	body := "test_case_id: tc-11111111\ntest_case_hash: 0123456789abcdef\nframework: manual\nresult: pass\n"
	if runLine != "" {
		body += runLine + "\n"
	}
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	return p
}

func TestClassifyFileRun_NoName(t *testing.T) {
	for _, line := range []string{"", "run:", `run: ""`, "run: null", "run: ~"} {
		dir := t.TempDir()
		p := writeResult(t, dir, line)
		name, has, err := ClassifyFileRun(p)
		require.NoError(t, err, "line %q", line)
		assert.False(t, has, "line %q should be no-name", line)
		assert.Empty(t, name)
	}
}

func TestClassifyFileRun_ValidText(t *testing.T) {
	cases := map[string]string{
		"run: pr-481":       "pr-481",
		`run: "123"`:        "123",
		`run: "true"`:       "true",
		`run: "null"`:       "null",
		`run: "2026-11-29"`: "2026-11-29",
	}
	for line, want := range cases {
		dir := t.TempDir()
		p := writeResult(t, dir, line)
		name, has, err := ClassifyFileRun(p)
		require.NoError(t, err, "line %q", line)
		assert.True(t, has, "line %q should have a name", line)
		assert.Equal(t, want, name, "line %q", line)
	}
}

func TestClassifyFileRun_RefusedNotText(t *testing.T) {
	for _, line := range []string{"run: 123", "run: true", "run: 2026-11-29"} {
		dir := t.TempDir()
		p := writeResult(t, dir, line)
		_, has, err := ClassifyFileRun(p)
		require.Error(t, err, "line %q should refuse", line)
		assert.False(t, has)
		var fre *FileRunError
		require.ErrorAs(t, err, &fre)
		assert.Equal(t, "not-text", fre.Kind, "line %q", line)
		assert.Contains(t, err.Error(), "quotes")
		assert.Contains(t, err.Error(), p)
	}
}

func TestClassifyFileRun_RefusedByRule(t *testing.T) {
	for _, line := range []string{"run: BAD", `run: "my run"`, "run: [a, b]", "run: {a: b}"} {
		dir := t.TempDir()
		p := writeResult(t, dir, line)
		_, has, err := ClassifyFileRun(p)
		require.Error(t, err, "line %q should refuse", line)
		assert.False(t, has)
		var fre *FileRunError
		require.ErrorAs(t, err, &fre)
		assert.Equal(t, "rule", fre.Kind, "line %q", line)
		assert.Contains(t, err.Error(), p)
	}
}

// ENH-240 #6 (CODEX-006 / CLAUDE-004): more than one top-level run key is refused.
func TestClassifyFileRun_DuplicateKeysRefused(t *testing.T) {
	dir := t.TempDir()
	body := "test_case_id: tc-11111111\nrun: a\nresult: pass\nrun: b\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	_, has, err := ClassifyFileRun(p)
	require.Error(t, err)
	assert.False(t, has)
	var fre *FileRunError
	require.ErrorAs(t, err, &fre)
	assert.Equal(t, "duplicate", fre.Kind)
	assert.True(t, IsFileRunError(err))
}

// ENH-240 #7 (CLAUDE-001): a malformed YAML document is NOT a FileRunError, so the CLI
// falls through to the adapter rather than treating it as a run refusal.
func TestClassifyFileRun_MalformedIsNotFileRunError(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte("test_case_id: tc-1\n  bad: : :\n:\n- x\n"), 0o644))
	_, _, err := ClassifyFileRun(p)
	require.Error(t, err)
	assert.False(t, IsFileRunError(err), "a parse error must not be classified as a run refusal")
}

// ENH-240 #6: WriteRunLine refuses a run key whose value is not a plain single-line
// scalar (a block scalar), rather than risk producing a file that no longer parses.
func TestWriteRunLine_RefusesNonPlainRunKey(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte("test_case_id: tc-1\nrun: |\n  multi\n  line\n"), 0o644))
	err := WriteRunLine(p, "b")
	require.Error(t, err)
	var fre *FileRunError
	require.ErrorAs(t, err, &fre)
	assert.Equal(t, "not-plain", fre.Kind)
}

// ENH-240 #6: WriteRunLine refuses a file with duplicate top-level run keys.
func TestWriteRunLine_RefusesDuplicateRunKeys(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte("run: a\nresult: pass\nrun: b\n"), 0o644))
	err := WriteRunLine(p, "c")
	require.Error(t, err)
	var fre *FileRunError
	require.ErrorAs(t, err, &fre)
	assert.Equal(t, "duplicate", fre.Kind)
}

// ENH-240 #1 (CODEX-001): WriteRunLine refuses a symlinked result file rather than
// following it. Skipped where the platform cannot create a symlink without privilege.
func TestWriteRunLine_RefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.yaml")
	require.NoError(t, os.WriteFile(target, []byte("result: pass\n"), 0o644))
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create symlink on this platform: %v", err)
	}
	err := WriteRunLine(link, "a")
	require.Error(t, err)
	var fre *FileRunError
	require.ErrorAs(t, err, &fre)
	assert.Equal(t, "unsafe-leaf", fre.Kind)
	// The real file is untouched (no run line written through the link).
	got, _ := os.ReadFile(target)
	assert.Equal(t, "result: pass\n", string(got))
}

// ENH-240 #1 cycle 2 (CODEX-001): ClassifyFileRun Lstat-refuses a symlinked result file
// BEFORE reading it.
func TestClassifyFileRun_RefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.yaml")
	require.NoError(t, os.WriteFile(target, []byte("run: a\nresult: pass\n"), 0o644))
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create symlink on this platform: %v", err)
	}
	_, _, err := ClassifyFileRun(link)
	require.Error(t, err)
	var fre *FileRunError
	require.ErrorAs(t, err, &fre)
	assert.Equal(t, "unsafe-leaf", fre.Kind)
}

// ENH-240 #4 cycle 2 (CODEX-004): a multi-line quoted run scalar is refused by the
// reparse-and-verify guard, not silently corrupted.
func TestWriteRunLine_RefusesMultiLineQuotedValue(t *testing.T) {
	for _, body := range []string{
		"test_case_id: tc-1\nrun: \"a\n  b\"\nresult: pass\n", // multi-line double-quoted
		"test_case_id: tc-1\nrun: 'a\n  b'\nresult: pass\n",   // multi-line single-quoted
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, "r.yaml")
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
		before, _ := os.ReadFile(p)
		err := WriteRunLine(p, "c")
		require.Error(t, err, "multi-line quoted run value must be refused; body=%q", body)
		var fre *FileRunError
		require.ErrorAs(t, err, &fre)
		assert.Equal(t, "not-plain", fre.Kind)
		after, _ := os.ReadFile(p)
		assert.Equal(t, string(before), string(after), "the file must be untouched on refusal")
	}
}

// --- ENH-240 AC6 (first table): reconcile ---

func TestReconcileExecuteRun(t *testing.T) {
	// R1: primed a, no flag -> a, no rewrite.
	eff, rw, ref := ReconcileExecuteRun("", false, "a", true, false)
	assert.Equal(t, "a", eff)
	assert.False(t, rw)
	assert.Nil(t, ref)

	// R2: primed a, --run a -> a.
	eff, rw, ref = ReconcileExecuteRun("a", true, "a", true, false)
	assert.Equal(t, "a", eff)
	assert.False(t, rw)
	assert.Nil(t, ref)

	// R3: primed a, --run b, no reassign -> refused.
	eff, rw, ref = ReconcileExecuteRun("b", true, "a", true, false)
	assert.Empty(t, eff)
	assert.False(t, rw)
	require.NotNil(t, ref)
	assert.Equal(t, "a", ref.FileRun)
	assert.Equal(t, "b", ref.FlagRun)

	// R3 with reassign -> b, rewrite.
	eff, rw, ref = ReconcileExecuteRun("b", true, "a", true, true)
	assert.Equal(t, "b", eff)
	assert.True(t, rw)
	assert.Nil(t, ref)

	// R4: unnamed, --run b -> b, no rewrite (file left as is, even with reassign).
	eff, rw, ref = ReconcileExecuteRun("b", true, "", false, true)
	assert.Equal(t, "b", eff)
	assert.False(t, rw)
	assert.Nil(t, ref)

	// R5: unnamed, no flag -> no name.
	eff, rw, ref = ReconcileExecuteRun("", false, "", false, false)
	assert.Empty(t, eff)
	assert.False(t, rw)
	assert.Nil(t, ref)
}

// --- ENH-240 AC5a: byte-careful file edits ---

func TestWriteRunLine_InsertPreservesEveryOtherByte_LF(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\nresult: pass\nsteps:\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "a"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, original+"run: \"a\"\n", string(got), "exactly one LF-terminated run line appended")
	// Removing the run line yields the original.
	name, has, err := ClassifyFileRun(p)
	require.NoError(t, err)
	assert.True(t, has)
	assert.Equal(t, "a", name)
}

func TestWriteRunLine_PreservesCRLF(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\r\nresult: pass\r\nsteps:\r\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "a"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, original+"run: \"a\"\r\n", string(got), "CRLF line endings preserved and used for the new line")
}

func TestWriteRunLine_ReplacesExistingTopLevelRun(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\nrun: \"a\"\nresult: pass\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "b"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "test_case_id: tc-11111111\nrun: \"b\"\nresult: pass\n", string(got), "only the run line changed, in place")
}

func TestWriteRunLine_ReplaceKeepsCRLF(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\r\nrun: \"a\"\r\nresult: pass\r\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "b"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "test_case_id: tc-11111111\r\nrun: \"b\"\r\nresult: pass\r\n", string(got), "CRLF preserved on an in-place replace")
}

// --- BUG-249 Decision 2: the run line goes in the contract block (after framework:) ---

func TestWriteRunLine_InsertsAfterFramework_LF(t *testing.T) {
	dir := t.TempDir()
	original := "# -- GTMS contract (do not edit) ---\ntest_case_id: tc-11111111\ntest_case_hash: 0123456789abcdef\nframework: manual\n\nresult: pass\nsteps:\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "a"))

	want := "# -- GTMS contract (do not edit) ---\ntest_case_id: tc-11111111\ntest_case_hash: 0123456789abcdef\nframework: manual\nrun: \"a\"\n\nresult: pass\nsteps:\n"
	got, _ := os.ReadFile(p)
	assert.Equal(t, want, string(got), "run line inserted directly after framework, every other byte kept")
	// Removing the one run line yields the original.
	name, has, err := ClassifyFileRun(p)
	require.NoError(t, err)
	assert.True(t, has)
	assert.Equal(t, "a", name)
}

func TestWriteRunLine_InsertsAfterFramework_CRLF(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\r\nframework: manual\r\nresult: pass\r\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "a"))

	want := "test_case_id: tc-11111111\r\nframework: manual\r\nrun: \"a\"\r\nresult: pass\r\n"
	got, _ := os.ReadFile(p)
	assert.Equal(t, want, string(got), "CRLF preserved and used for the inserted line")
}

// No framework: anchor -> append at the end, as before (guards the fallback path and the
// existing TestWriteRunLine_InsertPreservesEveryOtherByte_LF fixture shape).
func TestWriteRunLine_NoFrameworkAppendsAtEnd(t *testing.T) {
	dir := t.TempDir()
	original := "test_case_id: tc-11111111\nresult: pass\nsteps:\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "a"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, original+"run: \"a\"\n", string(got), "no framework anchor: appended at the end")
}

// A file that already carries a run line is never moved: the in-place replace branch is
// unchanged by BUG-249 (AC4 / Decision 2).
func TestWriteRunLine_ExistingLineNotMoved(t *testing.T) {
	dir := t.TempDir()
	// run: at the end, after framework and steps -- the older (pre-BUG-249) layout.
	original := "test_case_id: tc-11111111\nframework: manual\nresult: pass\nsteps:\nrun: \"a\"\n"
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte(original), 0o644))

	require.NoError(t, WriteRunLine(p, "b"))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "test_case_id: tc-11111111\nframework: manual\nresult: pass\nsteps:\nrun: \"b\"\n", string(got), "value changed in place; the line is not moved into the contract block")
}

// --- BUG-249 Decision 3 / 4 / 9: reconcile with the latest completed prime ---

func TestReconcileExecuteRunWithPrime_Table(t *testing.T) {
	// row -> inputs/outputs for the Decision 9 table.
	cases := []struct {
		name        string
		flagRun     string
		flagSet     bool
		fileName    string
		fileHasName bool
		reassign    bool
		primedRun   string
		primedKnown bool
		wantEff      string
		wantRewrite  bool
		wantMismat   bool
		wantLineGone bool   // the mismatch, when present, is a lost-line (case 6) mismatch
		wantLost     string // "" means no lost refusal
	}{
		// Line intact (rows 1-3): the file governs; prime knowledge is ignored.
		{"1 intact no-flag", "", false, "x", true, false, "x", true, "x", false, false, false, ""},
		{"2 intact flag=x", "x", true, "x", true, false, "x", true, "x", false, false, false, ""},
		{"3 intact flag=y refused", "y", true, "x", true, false, "x", true, "", false, true, false, ""},
		{"3 intact flag=y reassign", "y", true, "x", true, true, "x", true, "y", true, false, false, ""},
		// Line gone, known (rows 4,5,6,13,14,16): the prime stands in for the file.
		{"4 gone known no-flag -> lost", "", false, "", false, false, "x", true, "", false, false, false, "x"},
		{"5 gone known flag=x", "x", true, "", false, false, "x", true, "x", false, false, false, ""},
		{"6 gone known flag=y refused", "y", true, "", false, false, "x", true, "", false, true, true, ""},
		{"6 gone known flag=y reassign", "y", true, "", false, true, "x", true, "y", true, false, false, ""},
		// Line gone, not known (rows 7,8,15): as today.
		{"7 gone not-known no-flag", "", false, "", false, false, "", false, "", false, false, false, ""},
		{"8 gone not-known flag=y", "y", true, "", false, false, "", false, "y", false, false, false, ""},
		// No-run prime / hand-written (rows 9-12): not known -> as today.
		{"9 noprime no-flag", "", false, "", false, false, "", false, "", false, false, false, ""},
		{"10 noprime flag=y", "y", true, "", false, false, "", false, "y", false, false, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eff, rw, mm, lost := ReconcileExecuteRunWithPrime(c.flagRun, c.flagSet, c.fileName, c.fileHasName, c.reassign, c.primedRun, c.primedKnown)
			assert.Equal(t, c.wantEff, eff, "effective")
			assert.Equal(t, c.wantRewrite, rw, "needRewrite")
			assert.Equal(t, c.wantMismat, mm != nil, "mismatch presence")
			if mm != nil {
				assert.Equal(t, c.wantLineGone, mm.LineGone, "mismatch LineGone")
			}
			if c.wantLost == "" {
				assert.Nil(t, lost, "no lost refusal")
			} else {
				require.NotNil(t, lost, "lost refusal expected")
				assert.Equal(t, c.wantLost, lost.PrimedRun)
			}
		})
	}
}

// --- ENH-240 Decision 4: prime write/verify ---

func TestVerifyOrWriteRunOnPrime(t *testing.T) {
	// Adapter wrote nothing -> GTMS inserts.
	dir := t.TempDir()
	p := writeResult(t, dir, "")
	require.NoError(t, VerifyOrWriteRunOnPrime(p, "a"))
	name, has, _ := ClassifyFileRun(p)
	assert.True(t, has)
	assert.Equal(t, "a", name)

	// Adapter already wrote the same name -> left untouched.
	dir = t.TempDir()
	p = writeResult(t, dir, `run: "a"`)
	before, _ := os.ReadFile(p)
	require.NoError(t, VerifyOrWriteRunOnPrime(p, "a"))
	after, _ := os.ReadFile(p)
	assert.Equal(t, before, after, "same name: file untouched")

	// Adapter wrote a different name -> prime fails.
	dir = t.TempDir()
	p = writeResult(t, dir, `run: "x"`)
	assert.Error(t, VerifyOrWriteRunOnPrime(p, "a"))

	// Adapter wrote an invalid run -> prime fails.
	dir = t.TempDir()
	p = writeResult(t, dir, "run: 123")
	assert.Error(t, VerifyOrWriteRunOnPrime(p, "a"))
}
