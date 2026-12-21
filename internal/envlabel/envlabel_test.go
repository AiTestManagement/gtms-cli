package envlabel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// writeTemp writes content to a temp file and returns its path.
func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "tc-11111111--manual.result.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("writing temp: %v", err)
	}
	return p
}

func TestClassifyEnvNode(t *testing.T) {
	cases := []struct {
		name            string
		yaml            string // a one-key doc: environment: <...>
		wantValue       string
		wantHas, wantFa bool
	}{
		{"absent", "other: x\n", "", false, false},
		{"null", "environment: null\n", "", false, false},
		{"tilde", "environment: ~\n", "", false, false},
		{"bare", "environment:\n", "", false, false},
		{"empty-quoted", "environment: \"\"\n", "", false, false},
		{"text", "environment: staging\n", "staging", true, false},
		{"quoted-number", "environment: \"5\"\n", "5", true, false},
		{"spaces", "environment: \"qa: eu west #2\"\n", "qa: eu west #2", true, false},
		{"number", "environment: 5\n", "", false, true},
		{"bool", "environment: true\n", "", false, true},
		{"list", "environment: [a, b]\n", "", false, true},
		{"map", "environment: {a: b}\n", "", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var doc yaml.Node
			if err := yaml.Unmarshal([]byte(c.yaml), &doc); err != nil {
				t.Fatalf("parse: %v", err)
			}
			v, has, fault := ClassifyEnvNode(topLevelEnvValue(&doc))
			if v != c.wantValue || has != c.wantHas || fault != c.wantFa {
				t.Fatalf("got (%q,%v,%v) want (%q,%v,%v)", v, has, fault, c.wantValue, c.wantHas, c.wantFa)
			}
		})
	}
}

func TestClassifyFileEnv(t *testing.T) {
	// Text value.
	p := writeTemp(t, "framework: manual\nenvironment: staging\nresult: pass\n")
	v, has, err := ClassifyFileEnv(p)
	if err != nil || !has || v != "staging" {
		t.Fatalf("text: got (%q,%v,%v)", v, has, err)
	}

	// None.
	p = writeTemp(t, "framework: manual\nresult: pass\n")
	v, has, err = ClassifyFileEnv(p)
	if err != nil || has || v != "" {
		t.Fatalf("none: got (%q,%v,%v)", v, has, err)
	}

	// Non-text => FileEnvError naming the file.
	p = writeTemp(t, "framework: manual\nenvironment: [a, b]\n")
	_, _, err = ClassifyFileEnv(p)
	if !IsFileEnvError(err) {
		t.Fatalf("list: want FileEnvError, got %v", err)
	}
	if !strings.Contains(err.Error(), p) || !strings.Contains(err.Error(), "environment") {
		t.Fatalf("message must name the file and environment: %v", err)
	}

	// Missing file => not a FileEnvError (fall through).
	_, _, err = ClassifyFileEnv(filepath.Join(t.TempDir(), "nope.yaml"))
	if err == nil || IsFileEnvError(err) {
		t.Fatalf("missing: want non-FileEnvError error, got %v", err)
	}
}

func TestReconcileExecuteEnv(t *testing.T) {
	cases := []struct {
		name          string
		flag          string
		flagSet       bool
		fileEnv       string
		fileHas       bool
		wantEff       string
		wantMismatch  bool
	}{
		{"file-value-no-flag", "", false, "staging", true, "staging", false},
		{"file-value-flag-same", "staging", true, "staging", true, "staging", false},
		{"file-value-flag-diff", "prod", true, "staging", true, "", true},
		{"file-none-flag", "qa", true, "", false, "qa", false},
		{"neither", "", false, "", false, "", false},
		{"empty-flag-counts-as-none", "", true, "staging", true, "staging", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eff, mm := ReconcileExecuteEnv(c.flag, c.flagSet, c.fileEnv, c.fileHas)
			if eff != c.wantEff || (mm != nil) != c.wantMismatch {
				t.Fatalf("got (%q, mismatch=%v) want (%q, %v)", eff, mm != nil, c.wantEff, c.wantMismatch)
			}
			if mm != nil {
				if mm.FileEnv != c.fileEnv || mm.FlagEnv != c.flag {
					t.Fatalf("mismatch carries wrong values: %+v", mm)
				}
			}
		})
	}
}

// contract is a minimal manual result file with a contract block.
const contractWithRun = "# GTMS contract (do not edit)\n" +
	"test_case_id: tc-11111111\n" +
	"test_case_hash: 0123456789abcdef\n" +
	"framework: manual\n" +
	"run: \"r1\"\n" +
	"\n" +
	"result:\n" +
	"notes: |\n" +
	"  some notes\n"

const contractNoRun = "# GTMS contract (do not edit)\n" +
	"test_case_id: tc-11111111\n" +
	"test_case_hash: 0123456789abcdef\n" +
	"framework: manual\n" +
	"\n" +
	"result:\n"

func lines(s string) []string { return strings.Split(s, "\n") }

func TestWriteEnvOnPrime_InsertAfterRun(t *testing.T) {
	p := writeTemp(t, contractWithRun)
	if err := WriteEnvOnPrime(p, "staging"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if strings.Count(got, "\nenvironment:") != 1 {
		t.Fatalf("want exactly one environment line, got:\n%s", got)
	}
	// Must read as `environment: "staging"` directly after run: "r1".
	ls := lines(got)
	idx := indexOf(ls, `run: "r1"`)
	if idx < 0 || idx+1 >= len(ls) || ls[idx+1] != `environment: "staging"` {
		t.Fatalf("environment must follow run and be double-quoted; got:\n%s", got)
	}
	// Round-trips as the same text.
	v, has, err := ClassifyFileEnv(p)
	if err != nil || !has || v != "staging" {
		t.Fatalf("round-trip: (%q,%v,%v)", v, has, err)
	}
}

func TestWriteEnvOnPrime_InsertAfterFrameworkWhenNoRun(t *testing.T) {
	p := writeTemp(t, contractNoRun)
	if err := WriteEnvOnPrime(p, "staging"); err != nil {
		t.Fatal(err)
	}
	ls := lines(readFile(t, p))
	idx := indexOf(ls, "framework: manual")
	if idx < 0 || idx+1 >= len(ls) || ls[idx+1] != `environment: "staging"` {
		t.Fatalf("environment must follow framework when there is no run; got:\n%s", strings.Join(ls, "\n"))
	}
}

func TestWriteEnvOnPrime_StripsAdapterKeysAndEmptyWritesNone(t *testing.T) {
	// Two adapter-written environment keys (invalid for a strict reader) plus a trailing one.
	src := contractWithRun + "environment: one\nenvironment: two\n"
	p := writeTemp(t, src)
	if err := WriteEnvOnPrime(p, "staging"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if strings.Count(got, "\nenvironment:") != 1 || strings.Contains(got, "one") || strings.Contains(got, "two") {
		t.Fatalf("want exactly GTMS's one env line, no adapter values; got:\n%s", got)
	}

	// Empty value strips the adapter key and writes none.
	p = writeTemp(t, contractWithRun+"environment: prod\n")
	if err := WriteEnvOnPrime(p, ""); err != nil {
		t.Fatal(err)
	}
	got = readFile(t, p)
	if strings.Contains(got, "environment:") {
		t.Fatalf("empty value must leave no environment line; got:\n%s", got)
	}
}

func TestWriteEnvOnPrime_NoChangeIsByteIdentical(t *testing.T) {
	p := writeTemp(t, contractNoRun)
	before := readFile(t, p)
	// No --env and no adapter env key: nothing to do, file untouched.
	if err := WriteEnvOnPrime(p, ""); err != nil {
		t.Fatal(err)
	}
	if readFile(t, p) != before {
		t.Fatalf("a no-op prime must leave the file byte-identical")
	}
}

func TestWriteEnvOnPrime_PreservesCRLFAndQuotesControlChars(t *testing.T) {
	// CRLF file: the written env line must use CRLF too.
	crlf := strings.ReplaceAll(contractWithRun, "\n", "\r\n")
	p := writeTemp(t, crlf)
	if err := WriteEnvOnPrime(p, "staging"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if !strings.Contains(got, "environment: \"staging\"\r\n") {
		t.Fatalf("CRLF must be preserved on the new line; got:\n%q", got)
	}

	// A value with characters needing escapes round-trips exactly.
	nasty := "a\tb c\\ d"
	p = writeTemp(t, contractWithRun)
	if err := WriteEnvOnPrime(p, nasty); err != nil {
		t.Fatal(err)
	}
	v, has, err := ClassifyFileEnv(p)
	if err != nil || !has || v != nasty {
		t.Fatalf("control-char round-trip: (%q,%v,%v)", v, has, err)
	}
}

func TestWriteEnvOnPrime_RemovesFullValueSpan(t *testing.T) {
	// A prime adapter wrote a BLOCK SCALAR environment and, later, a MULTI-LINE quoted one,
	// both at the end. Each has continuation lines that a header-only strip would orphan
	// (CODEX-003). After the write there must be exactly one environment line (GTMS's) and
	// none of the orphaned continuation content.
	src := contractWithRun +
		"environment: |\n  staging-block\n  second-line\n" +
		"environment: \"multi\n  line\"\n"
	p := writeTemp(t, src)
	if err := WriteEnvOnPrime(p, "prod"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if strings.Count(got, "\nenvironment:") != 1 {
		t.Fatalf("want exactly one environment line; got:\n%s", got)
	}
	for _, orphan := range []string{"staging-block", "second-line", "multi", "  line"} {
		if strings.Contains(got, orphan) {
			t.Fatalf("orphaned continuation %q survived:\n%s", orphan, got)
		}
	}
	v, has, err := ClassifyFileEnv(p)
	if err != nil || !has || v != "prod" {
		t.Fatalf("after full-span removal the file must hold GTMS's value: (%q,%v,%v)", v, has, err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func indexOf(ls []string, s string) int {
	for i, l := range ls {
		if l == s {
			return i
		}
	}
	return -1
}
