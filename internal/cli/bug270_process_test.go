package cli

// BUG-270 "Go, as a process" tests. yaml.v3 v3.0.1 panics on a typed decode of a mapping
// that holds a merge key beside a list/map key. These tests run the BUILT gtms binary as a
// separate process with a time limit, so a crash fails the test instead of taking the whole
// test run down with it. Each carrier row from the BUG-270 table is exercised in three
// states -- ordinary broken YAML, the two lines, and a good file -- and, per Decision 4, the
// two-lines state must do what the broken-YAML state does (same exit code, same stream
// carrying the output, same residue on disk apart from task IDs/times/hashes); the good
// state is the control. The 11 acceptance specs in unusual-yaml-project-file-is-safe carry
// the tc-* rows; these carry the rows the record assigns to "Go, as a process".

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	bug270TwoLines   = "[a]: 1\n<<: {x: 1}\n"
	bug270BrokenYAML = "key: [unclosed\n"
)

var bannedCrashTokens = []string{"panic", "goroutine", "runtime error", "unhashable", "fatal error", "stack overflow"}

var (
	gtmsProcBinOnce sync.Once
	gtmsProcBinPath string
	gtmsProcBinErr  error
)

func gtmsProcBinary(t *testing.T) string {
	t.Helper()
	gtmsProcBinOnce.Do(func() {
		root, err := procModuleRoot()
		if err != nil {
			gtmsProcBinErr = err
			return
		}
		dir, err := os.MkdirTemp("", "gtms-bug270-bin")
		if err != nil {
			gtmsProcBinErr = err
			return
		}
		name := "gtms-proc"
		if os.PathSeparator == '\\' {
			name += ".exe"
		}
		bin := filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-o", bin, "./cmd/gtms")
		cmd.Dir = root
		if out, berr := cmd.CombinedOutput(); berr != nil {
			gtmsProcBinErr = &buildError{berr, string(out)}
			return
		}
		gtmsProcBinPath = bin
	})
	if gtmsProcBinErr != nil {
		t.Fatalf("building gtms binary: %v", gtmsProcBinErr)
	}
	return gtmsProcBinPath
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

func procModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 8; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", os.ErrNotExist
}

type procResult struct {
	stdout, stderr string
	exit           int
	timedOut       bool
}

func runGTMS(t *testing.T, bin, dir string, args ...string) procResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := procResult{stdout: stdout.String(), stderr: stderr.String()}
	if ctx.Err() == context.DeadlineExceeded {
		res.timedOut = true
		return res
	}
	if err == nil {
		res.exit = 0
	} else if ee, ok := err.(*exec.ExitError); ok {
		res.exit = ee.ExitCode()
	} else {
		t.Fatalf("running gtms %v: %v", args, err)
	}
	return res
}

func (r procResult) assertNoCrash(t *testing.T, label string) {
	t.Helper()
	if r.timedOut {
		t.Fatalf("%s: command did not finish within the time limit (possible hang)", label)
	}
	both := r.stdout + "\n" + r.stderr
	for _, bad := range bannedCrashTokens {
		if strings.Contains(both, bad) {
			t.Fatalf("%s: crash token %q on a stream.\nstdout:\n%s\nstderr:\n%s", label, bad, r.stdout, r.stderr)
		}
	}
	if r.exit != 0 && r.exit != 1 {
		t.Fatalf("%s: exit %d, want 0 or 1 (no crash).\nstdout:\n%s\nstderr:\n%s", label, r.exit, r.stdout, r.stderr)
	}
}

// assertBrokenEquivTwoLines is Decision 4: the two-lines state does what the broken-YAML
// state does -- same exit code and the same stream carrying the output (only the message's
// reason may differ, which is not compared here).
func assertBrokenEquivTwoLines(t *testing.T, label string, broken, twoLines procResult) {
	t.Helper()
	broken.assertNoCrash(t, label+"/broken")
	twoLines.assertNoCrash(t, label+"/two-lines")
	if broken.exit != twoLines.exit {
		t.Fatalf("%s: exit differs broken=%d two-lines=%d (Decision 4: must match)\nbroken stderr:\n%s\ntwo-lines stderr:\n%s",
			label, broken.exit, twoLines.exit, broken.stderr, twoLines.stderr)
	}
	bo, be := strings.TrimSpace(broken.stdout) != "", strings.TrimSpace(broken.stderr) != ""
	to, te := strings.TrimSpace(twoLines.stdout) != "", strings.TrimSpace(twoLines.stderr) != ""
	if bo != to || be != te {
		t.Fatalf("%s: stream shape differs (broken stdout=%v stderr=%v; two-lines stdout=%v stderr=%v)\nbroken:\n%s\n%s\ntwo-lines:\n%s\n%s",
			label, bo, be, to, te, broken.stdout, broken.stderr, twoLines.stdout, twoLines.stderr)
	}
}

// --- fixtures ---------------------------------------------------------------

func gitInitProject(t *testing.T, bin string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", dir},
		{"-C", dir, "config", "user.email", "t@t.co"},
		{"-C", dir, "config", "user.name", "t"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if r := runGTMS(t, bin, dir, "init", "--preset", "manual"); r.exit != 0 {
		t.Fatalf("gtms init failed: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func readFileStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(b)
}

// createOneTestCase makes one manual test case in folder "checkout" and returns its tc id.
func createOneTestCase(t *testing.T, bin, dir string) string {
	t.Helper()
	if r := runGTMS(t, bin, dir, "create", "checkout"); r.exit != 0 {
		t.Fatalf("gtms create: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	spec := findOne(t, filepath.Join(dir, "gtms", "test", "cases"), ".md")
	base := filepath.Base(spec)
	id := base
	if i := strings.Index(base, "-"); i >= 0 {
		if j := strings.Index(base[i+1:], "-"); j >= 0 {
			id = base[:i+1+j]
		}
	}
	if !strings.HasPrefix(id, "tc-") {
		t.Fatalf("could not derive a tc id from spec file %q", base)
	}
	return id
}

func fillManualResultPass(t *testing.T, path, result string) {
	t.Helper()
	data := readFileStr(t, path)
	lines := strings.Split(data, "\n")
	changed := false
	for i, ln := range lines {
		if strings.HasPrefix(strings.TrimSpace(ln), "result:") {
			indent := ln[:len(ln)-len(strings.TrimLeft(ln, " \t"))]
			lines[i] = indent + "result: " + result
			changed = true
			break
		}
	}
	if !changed {
		t.Fatalf("manual result template %s has no result: line to fill", path)
	}
	writeFile(t, path, strings.Join(lines, "\n"))
}

// manualExecuted builds a manual project, creates a tc, primes it under run r1, fills the
// result and executes -- leaving an execution record, a handoff contract and a completed
// prime task on disk. result is pass or fail.
func manualExecuted(t *testing.T, bin, result string) (dir, tc string) {
	t.Helper()
	dir = gitInitProject(t, bin)
	tc = createOneTestCase(t, bin, dir)
	if r := runGTMS(t, bin, dir, "prime", tc, "--framework", "manual", "--run", "r1"); r.exit != 0 {
		t.Fatalf("gtms prime: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	resultFile := findOne(t, filepath.Join(dir, "gtms", "manual", "records"), "--manual.result.yaml")
	fillManualResultPass(t, resultFile, result)
	// A pass exits 0; a recorded fail exits 1 (the failing test), which is still a recorded
	// result -- both are a successful execute for the purpose of producing the files.
	r := runGTMS(t, bin, dir, "execute", tc, "--adapter", "manual-execute")
	if r.exit != 0 && r.exit != 1 {
		t.Fatalf("gtms execute: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "gtms", "execution")); err != nil {
		t.Fatalf("gtms execute did not produce an execution record dir: %v", err)
	}
	return dir, tc
}

func injectIntoFrontmatter(doc, inject string) string {
	lines := strings.Split(doc, "\n")
	count := 0
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "---" {
			count++
			if count == 2 {
				head := append([]string{}, lines[:i]...)
				head = append(head, strings.TrimRight(inject, "\n"))
				head = append(head, lines[i:]...)
				return strings.Join(head, "\n")
			}
		}
	}
	return doc + "\n" + inject
}

func findOne(t *testing.T, dir, want string) string {
	t.Helper()
	var found []string
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if strings.Contains(filepath.Base(path), want) {
			found = append(found, path)
		}
		return nil
	})
	if len(found) == 0 {
		t.Fatalf("no file under %s whose name contains %q", dir, want)
	}
	return found[0]
}

var reNormTaskTime = regexp.MustCompile(`task-[0-9a-f]{8}|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.Z+-]+|[0-9a-f]{16}`)

func normalizeResidue(s string) string { return reNormTaskTime.ReplaceAllString(s, "X") }

// --- gtms.config, a user-edited file (Decision 4 row 1) ---------------------

func TestBUG270_Process_ConfigThreeStates(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(content string) procResult {
		dir := gitInitProject(t, bin)
		cfg := filepath.Join(dir, "gtms.config")
		if content != "" {
			writeFile(t, cfg, readFileStr(t, cfg)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "status")
	}
	broken := run(bug270BrokenYAML)
	twoLines := run(bug270TwoLines)
	good := run("")
	assertBrokenEquivTwoLines(t, "config", broken, twoLines)
	for _, r := range []procResult{broken, twoLines} {
		if r.exit != 1 || strings.TrimSpace(r.stdout) != "" || !strings.Contains(r.stderr, "Failed to parse gtms.config") {
			t.Fatalf("config broken/two-lines: want exit 1, empty stdout, parse-failure stderr; got exit %d\nstdout:%s\nstderr:%s", r.exit, r.stdout, r.stderr)
		}
	}
	good.assertNoCrash(t, "config/good")
	if good.exit != 0 {
		t.Fatalf("config/good: want exit 0, got %d\n%s", good.exit, good.stderr)
	}
}

// --- .gtms/guidance.yaml: read as absent on any of init/create/automate/execute, and the
// init --force --demo refresh backs up the bad bytes and writes the four demo blocks. ---

func TestBUG270_Process_GuidanceThreeStates(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)

	// A project with a tc, so create/automate/execute have something to act on and each
	// reads guidance for its "Next" hint.
	run := func(cmd []string, content string) (procResult, string) {
		dir := gitInitProject(t, bin)
		tc := createOneTestCase(t, bin, dir)
		gp := filepath.Join(dir, ".gtms", "guidance.yaml")
		_ = os.MkdirAll(filepath.Dir(gp), 0o755)
		writeFile(t, gp, content)
		args := make([]string, len(cmd))
		copy(args, cmd)
		for i := range args {
			args[i] = strings.ReplaceAll(args[i], "<tc>", tc)
		}
		r := runGTMS(t, bin, dir, args...)
		// These commands never rewrite the guidance file; it is left exactly as written.
		if got := readFileStr(t, gp); got != content {
			t.Fatalf("a bad guidance file must be left untouched by %v, got %q", args, got)
		}
		return r, gp
	}
	goodGuidance := "prime: \"custom\\n\"\n"
	for _, cmd := range [][]string{
		{"prime", "<tc>", "--framework", "manual", "--run", "r1"},
		{"automate", "<tc>"},
		{"execute", "<tc>", "--adapter", "manual-execute", "--run", "r1"},
	} {
		label := "guidance/" + cmd[0]
		brokenR, _ := run(cmd, bug270BrokenYAML)
		twoR, _ := run(cmd, bug270TwoLines)
		assertBrokenEquivTwoLines(t, label, brokenR, twoR)
		goodR, _ := run(cmd, goodGuidance)
		goodR.assertNoCrash(t, label+"/good")
	}

	// gtms init on a project whose guidance file already holds the two lines: no crash, and
	// the file is read as absent.
	dir := gitInitProject(t, bin)
	gp := filepath.Join(dir, ".gtms", "guidance.yaml")
	_ = os.MkdirAll(filepath.Dir(gp), 0o755)
	writeFile(t, gp, bug270TwoLines)
	runGTMS(t, bin, dir, "create", "checkout").assertNoCrash(t, "guidance/create")

	// init --force --demo refresh: the unreadable guidance file is backed up as-is, and the
	// demo blocks for init/create/automate/execute are written over the built-in text.
	refresh := func(content string) (dir, backup string) {
		dir = gitInitProject(t, bin)
		gp := filepath.Join(dir, ".gtms", "guidance.yaml")
		_ = os.MkdirAll(filepath.Dir(gp), 0o755)
		writeFile(t, gp, content)
		r := runGTMS(t, bin, dir, "init", "--force", "--demo")
		r.assertNoCrash(t, "guidance/refresh")
		if r.exit != 0 {
			t.Fatalf("guidance/refresh: init --force --demo exit %d\n%s", r.exit, r.stderr)
		}
		// find a backup of guidance.yaml (contains "guidance" and "bak" or a timestamp suffix)
		var bk string
		_ = filepath.Walk(filepath.Join(dir, ".gtms"), func(p string, info os.FileInfo, e error) error {
			if e != nil || info.IsDir() {
				return nil
			}
			b := filepath.Base(p)
			if strings.Contains(b, "guidance") && p != gp && (strings.Contains(b, "bak") || strings.Contains(b, "backup") || strings.Contains(b, ".")) && p != gp {
				if readFileStr(t, p) == content {
					bk = p
				}
			}
			return nil
		})
		return dir, bk
	}
	for _, content := range []string{bug270BrokenYAML, bug270TwoLines} {
		d, bk := refresh(content)
		if bk == "" {
			t.Fatalf("guidance/refresh: no backup holding the bad bytes was found for content %q", content)
		}
		newGuidance := readFileStr(t, filepath.Join(d, ".gtms", "guidance.yaml"))
		for _, block := range []string{"init", "create", "automate", "execute"} {
			if !strings.Contains(newGuidance, block+":") {
				t.Fatalf("guidance/refresh: the rewritten guidance file is missing the %q demo block:\n%s", block, newGuidance)
			}
		}
	}
}

// --- Execution record, result contract and completed prime task: three states on the real
// manual flow (plain views pass the record over; a folder execute passes the prime task
// over; a new execute replaces a bad earlier contract). ---

func TestBUG270_Process_ExecutionRecordPlainViews(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(content string) (procResult, string) {
		dir, _ := manualExecuted(t, bin, "pass")
		rec := findOne(t, filepath.Join(dir, "gtms", "execution"), ".results.yaml")
		if content != "" {
			writeFile(t, rec, readFileStr(t, rec)+"\n"+content)
		}
		r := runGTMS(t, bin, dir, "status", "checkout")
		return r, rec
	}
	broken, _ := run(bug270BrokenYAML)
	twoLines, recTL := run(bug270TwoLines)
	good, _ := run("")
	assertBrokenEquivTwoLines(t, "exec-record/plain", broken, twoLines)
	good.assertNoCrash(t, "exec-record/plain/good")
	// Plain views pass the record over in silence: exit 0, and the record file is left on disk.
	if broken.exit != 0 || twoLines.exit != 0 {
		t.Fatalf("exec-record plain views should exit 0: broken=%d two-lines=%d", broken.exit, twoLines.exit)
	}
	if _, err := os.Stat(recTL); err != nil {
		t.Fatalf("the passed-over execution record must be left on disk: %v", err)
	}
}

func TestBUG270_Process_ResultContractReadViews(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(content string) procResult {
		dir, _ := manualExecuted(t, bin, "pass")
		h := findOne(t, filepath.Join(dir, ".gtms", "results"), ".handoff.yaml")
		if content != "" {
			writeFile(t, h, readFileStr(t, h)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "status", "checkout")
	}
	broken := run(bug270BrokenYAML)
	twoLines := run(bug270TwoLines)
	run("").assertNoCrash(t, "result-contract/read/good")
	assertBrokenEquivTwoLines(t, "result-contract/read", broken, twoLines)
	if broken.exit != 0 {
		t.Fatalf("result-contract read views pass the contract over: want exit 0, got %d", broken.exit)
	}
}

func TestBUG270_Process_CompletedPrimeTaskFolderExecute(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	// Three states + disk: a folder gtms execute passes a bad completed prime task over,
	// leaving the task file exactly as it was (the made-bad bytes are expected to differ
	// between states, so each state is compared to what it injected, not to the other).
	run := func(inject bool, content string) procResult {
		dir, _ := manualExecuted(t, bin, "pass")
		task := findOne(t, filepath.Join(dir, "gtms", "tasks", "complete"), "prime")
		injected := readFileStr(t, task)
		if inject {
			injected = injectIntoFrontmatter(injected, content)
			writeFile(t, task, injected)
		}
		r := runGTMS(t, bin, dir, "execute", "checkout", "--adapter", "manual-execute")
		if got := readFileStr(t, task); got != injected {
			t.Fatalf("prime-task: the passed-over task file must be left on disk unchanged; got:\n%s", got)
		}
		return r
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	good := run(false, "")
	assertBrokenEquivTwoLines(t, "prime-task/folder-execute", broken, twoLines)
	good.assertNoCrash(t, "prime-task/folder-execute/good")
}

func TestBUG270_Process_NewExecuteWithBadEarlierContract(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	// Decision 4: a bad earlier result contract must not derail a NEW execute. Three states +
	// what is left on disk: the new execute succeeds and writes a fresh, valid contract.
	run := func(inject bool, content string) (procResult, bool) {
		dir, tc := manualExecuted(t, bin, "pass")
		h := findOne(t, filepath.Join(dir, ".gtms", "results"), ".handoff.yaml")
		if inject {
			writeFile(t, h, readFileStr(t, h)+"\n"+content)
		}
		// A new execute: re-prime under a new run and execute again.
		resetPrimedState(t, dir)
		if r := runGTMS(t, bin, dir, "prime", tc, "--framework", "manual", "--run", "r2"); r.exit != 0 {
			t.Fatalf("re-prime: %d\n%s", r.exit, r.stderr)
		}
		rf := findOne(t, filepath.Join(dir, "gtms", "manual", "records"), "--manual.result.yaml")
		fillManualResultPass(t, rf, "pass")
		r := runGTMS(t, bin, dir, "execute", tc, "--adapter", "manual-execute")
		// A fresh, valid handoff contract exists (one that does not carry the injected bytes).
		freshValid := false
		_ = filepath.Walk(filepath.Join(dir, ".gtms", "results"), func(p string, info os.FileInfo, e error) error {
			if e != nil || info.IsDir() || !strings.Contains(filepath.Base(p), ".handoff.yaml") {
				return nil
			}
			b := readFileStr(t, p)
			if !strings.Contains(b, "[a]: 1") && !strings.Contains(b, "[unclosed") && strings.Contains(b, "result:") {
				freshValid = true
			}
			return nil
		})
		return r, freshValid
	}
	broken, bFresh := run(true, bug270BrokenYAML)
	twoLines, tFresh := run(true, bug270TwoLines)
	good, gFresh := run(false, "")
	assertBrokenEquivTwoLines(t, "new-execute/bad-contract", broken, twoLines)
	good.assertNoCrash(t, "new-execute/bad-contract/good")
	if broken.exit != 0 || twoLines.exit != 0 || good.exit != 0 {
		t.Fatalf("a bad earlier contract must not derail a new execute: broken=%d two-lines=%d good=%d", broken.exit, twoLines.exit, good.exit)
	}
	if !bFresh || !tFresh || !gFresh {
		t.Fatalf("the new execute must leave a fresh valid contract on disk: broken=%v two-lines=%v good=%v", bFresh, tFresh, gFresh)
	}
}

// manualNote builds a manual project with a FAILED, recorded result under run r1 and a
// triage note on it, returning the project dir, the tc, and the note path.
func manualNote(t *testing.T, bin string) (dir, tc, note string) {
	t.Helper()
	dir, tc = manualExecuted(t, bin, "fail")
	if r := runGTMS(t, bin, dir, "triage", tc, "--value", "test-wrong", "--run", "r1"); r.exit != 0 {
		t.Fatalf("gtms triage --value: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	note = findOne(t, filepath.Join(dir, "gtms", "triage"), ".triage.yaml")
	return dir, tc, note
}

// --- Triage note: the commands that read notes stop (item 9); a write is refused before it
// happens and the note's bytes are kept. ---

func TestBUG270_Process_TriageNoteReadAndRefuse(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)

	// gtms triage --list reads the notes: a bad note stops it (Decision 4 triage row).
	runList := func(inject bool, content string) procResult {
		dir, _, note := manualNote(t, bin)
		if inject {
			writeFile(t, note, readFileStr(t, note)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "triage", "--list", "checkout")
	}
	broken := runList(true, bug270BrokenYAML)
	twoLines := runList(true, bug270TwoLines)
	good := runList(false, "")
	assertBrokenEquivTwoLines(t, "triage-note/list", broken, twoLines)
	good.assertNoCrash(t, "triage-note/list/good")
	if broken.exit != 1 {
		t.Fatalf("a bad triage note must stop gtms triage --list (exit 1), got %d\n%s", broken.exit, broken.stderr)
	}

	// A write (resolve) is refused before it happens, and the note's bytes are kept.
	runResolve := func(content string) (procResult, string, string) {
		dir, tc, note := manualNote(t, bin)
		injected := readFileStr(t, note) + "\n" + content
		writeFile(t, note, injected)
		r := runGTMS(t, bin, dir, "triage", tc, "--resolve", "--run", "r1")
		return r, injected, readFileStr(t, note)
	}
	for _, st := range []struct{ name, content string }{{"broken", bug270BrokenYAML}, {"two-lines", bug270TwoLines}} {
		r, injected, after := runResolve(st.content)
		r.assertNoCrash(t, "triage-note/resolve/"+st.name)
		if r.exit != 1 {
			t.Fatalf("triage-note/resolve/%s: a write on a bad note must be refused (exit 1), got %d\n%s", st.name, r.exit, r.stderr)
		}
		if after != injected {
			t.Fatalf("triage-note/resolve/%s: the note's bytes must be kept (refused before the write)", st.name)
		}
	}
}

// --- Execution record read by gtms triage --value --run: a bad record stops it (item 1). ---

func TestBUG270_Process_ExecRecordTriageValueRun(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) procResult {
		dir, tc := manualExecuted(t, bin, "fail")
		rec := findOne(t, filepath.Join(dir, "gtms", "execution"), ".results.yaml")
		if inject {
			writeFile(t, rec, readFileStr(t, rec)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "triage", tc, "--value", "intermittent", "--run", "r1")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	good := run(false, "")
	assertBrokenEquivTwoLines(t, "exec-record/triage-value-run", broken, twoLines)
	good.assertNoCrash(t, "exec-record/triage-value-run/good")
	if broken.exit != 1 {
		t.Fatalf("a bad execution record must stop gtms triage --value --run (exit 1), got %d\n%s", broken.exit, broken.stderr)
	}
}

// configureAlpha adds a Tier-2 "alpha" execute adapter (a POSIX sh script) to a scaffolded
// project. When makeDefault is set, alpha-execute becomes the default execute adapter. The
// script body is written to gtms/adapters/alpha-execute.sh.
func configureAlpha(t *testing.T, dir, scriptBody string, makeDefault bool) {
	t.Helper()
	scriptPath := filepath.Join(dir, "gtms", "adapters", "alpha-execute.sh")
	writeFile(t, scriptPath, scriptBody)
	_ = os.Chmod(scriptPath, 0o755)
	cfgPath := filepath.Join(dir, "gtms.config")
	cfg := readFileStr(t, cfgPath)
	block := "  execute:\n" +
		"    alpha-execute:\n" +
		"      mode: sync\n" +
		"      script: gtms/adapters/alpha-execute.sh\n" +
		"      framework: alpha\n" +
		"    alpha-runner-b:\n" + // a second configured execute adapter (framework alpha), a repoint target
		"      mode: sync\n" +
		"      script: gtms/adapters/alpha-execute.sh\n" +
		"      framework: alpha\n"
	if !strings.Contains(cfg, "  execute:\n") {
		t.Fatalf("manual preset config has no execute adapter block:\n%s", cfg)
	}
	cfg = strings.Replace(cfg, "  execute:\n", block, 1)
	if makeDefault {
		cfg = strings.Replace(cfg, "execute: manual-execute", "execute: alpha-execute", 1)
	}
	writeFile(t, cfgPath, cfg)
}

// linkProject builds a manual project with one tc linked to framework "alpha" (so a wiring
// record exists). makeDefault makes alpha the default execute adapter. The alpha script
// writes a valid passing contract. Returns the dir, tc, wiring path and artefact path.
func linkProject(t *testing.T, bin string, makeDefault bool) (dir, tc, wiring, artefact string) {
	t.Helper()
	dir = gitInitProject(t, bin)
	configureAlpha(t, dir, "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<EOF\nstatus: complete\nresult: pass\nsummary: \"alpha\"\nEOF\n", makeDefault)
	tc = createOneTestCase(t, bin, dir)
	artefact = filepath.Join(dir, "test", "alpha", "t.txt")
	_ = os.MkdirAll(filepath.Dir(artefact), 0o755)
	writeFile(t, artefact, "artefact\n")
	rel := "test/alpha/t.txt"
	if r := runGTMS(t, bin, dir, "link", tc, "--framework", "alpha", "--artefact", rel); r.exit != 0 {
		t.Fatalf("gtms link: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	wiring = findOne(t, filepath.Join(dir, "gtms", "automation", "wiring"), ".wiring.yaml")
	return dir, tc, wiring, artefact
}

// --- Link record: gtms delete refuses while a link record it must read is unreadable, and
// the test case is kept (item 5, delete). ---

func TestBUG270_Process_LinkRecordDelete(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) (procResult, bool) {
		dir, tc, wiring, _ := linkProject(t, bin, false)
		if inject {
			writeFile(t, wiring, readFileStr(t, wiring)+"\n"+content)
		}
		r := runGTMS(t, bin, dir, "delete", tc)
		// the spec (the test case) is kept
		specKept := false
		_ = filepath.Walk(filepath.Join(dir, "gtms", "test", "cases"), func(p string, info os.FileInfo, e error) error {
			if e == nil && !info.IsDir() && strings.Contains(filepath.Base(p), tc) {
				specKept = true
			}
			return nil
		})
		return r, specKept
	}
	broken, bKept := run(true, bug270BrokenYAML)
	twoLines, tKept := run(true, bug270TwoLines)
	good, _ := run(false, "")
	assertBrokenEquivTwoLines(t, "link/delete", broken, twoLines)
	good.assertNoCrash(t, "link/delete/good")
	if !bKept || !tKept {
		t.Fatalf("gtms delete must refuse and keep the test case when a link record is unreadable: broken=%v two-lines=%v", bKept, tKept)
	}
}

// --- Link record: gtms import records nothing when a link record it must read is bad
// (item 5, import). ---

func TestBUG270_Process_LinkRecordImport(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) (procResult, bool) {
		dir, tc, wiring, _ := linkProject(t, bin, false)
		if inject {
			writeFile(t, wiring, readFileStr(t, wiring)+"\n"+content)
		}
		junit := filepath.Join(dir, "results.xml")
		writeFile(t, junit, "<testsuites><testsuite name=\"alpha\"><testcase name=\""+tc+"\"/></testsuite></testsuites>\n")
		r := runGTMS(t, bin, dir, "import", "results.xml", tc, "--framework", "alpha", "--run", "r1")
		recorded := false
		if _, err := os.Stat(filepath.Join(dir, "gtms", "execution")); err == nil {
			_ = filepath.Walk(filepath.Join(dir, "gtms", "execution"), func(p string, info os.FileInfo, e error) error {
				if e == nil && !info.IsDir() && strings.Contains(filepath.Base(p), ".results.yaml") {
					recorded = true
				}
				return nil
			})
		}
		return r, recorded
	}
	broken, bRec := run(true, bug270BrokenYAML)
	twoLines, tRec := run(true, bug270TwoLines)
	good, _ := run(false, "")
	assertBrokenEquivTwoLines(t, "link/import", broken, twoLines)
	good.assertNoCrash(t, "link/import/good")
	if broken.exit != 1 || twoLines.exit != 1 {
		t.Fatalf("gtms import must fail on a bad link record: broken=%d two-lines=%d", broken.exit, twoLines.exit)
	}
	if bRec || tRec {
		t.Fatalf("gtms import must record nothing on a bad link record: broken=%v two-lines=%v", bRec, tRec)
	}
}

// --- Link record: the repoint form of gtms link refuses on an unreadable record (item 5). ---

func TestBUG270_Process_LinkRecordRepoint(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) procResult {
		dir, tc, wiring, _ := linkProject(t, bin, false)
		if inject {
			writeFile(t, wiring, readFileStr(t, wiring)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "link", "--refresh", tc, "--framework", "alpha")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	run(false, "").assertNoCrash(t, "link/repoint/good")
	assertBrokenEquivTwoLines(t, "link/repoint", broken, twoLines)
	if broken.exit != 1 {
		t.Fatalf("gtms link --refresh on an unreadable record must exit 1, got %d\n%s", broken.exit, broken.stderr)
	}
}

// --- Link record: gtms execute given no framework, with a script default execute adapter,
// skips a bad wiring record (item 4). The script is never reached, so this is OS-portable. ---

func TestBUG270_Process_LinkRecordExecuteNoFramework(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	for _, target := range []string{"<tc>", "checkout"} {
		run := func(inject bool, content string) procResult {
			dir, tc, wiring, _ := linkProject(t, bin, true) // alpha is the default execute adapter
			if inject {
				writeFile(t, wiring, readFileStr(t, wiring)+"\n"+content)
			}
			arg := strings.ReplaceAll(target, "<tc>", tc)
			return runGTMS(t, bin, dir, "execute", arg)
		}
		broken := run(true, bug270BrokenYAML)
		twoLines := run(true, bug270TwoLines)
		run(false, "").assertNoCrash(t, "link/execute-no-framework/good/"+target)
		assertBrokenEquivTwoLines(t, "link/execute-no-framework/"+target, broken, twoLines)
	}
}

// --- Result contract left unparseable by a synchronous script adapter: gtms execute does
// not crash; it reports the contract unusable and writes an error contract (item 7). Needs a
// runnable sh, so it is skipped where sh cannot be resolved. ---

func TestBUG270_Process_ResultContractSyncScriptBad(t *testing.T) {
	skipIfShort(t)
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("skipping: a runnable POSIX sh is required for a Tier-2 script adapter")
	}
	bin := gtmsProcBinary(t)
	run := func(scriptBody string) (procResult, string) {
		dir, tc, _, _ := linkProjectWithScript(t, bin, scriptBody)
		r := runGTMS(t, bin, dir, "execute", tc, "--framework", "alpha")
		// Find the EXECUTE handoff contract specifically (there are also create/link ones,
		// whose random task IDs sort unpredictably).
		var contract string
		_ = filepath.Walk(filepath.Join(dir, ".gtms", "results"), func(p string, info os.FileInfo, e error) error {
			if e == nil && !info.IsDir() && strings.Contains(filepath.Base(p), ".handoff.yaml") {
				b := readFileStr(t, p)
				if strings.Contains(b, "command: execute") {
					contract = b
				}
			}
			return nil
		})
		if contract == "" {
			t.Fatalf("no execute handoff contract found")
		}
		return r, contract
	}
	goodScript := "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<EOF\nstatus: complete\nresult: pass\nsummary: \"ok\"\nEOF\n"
	badScript := "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<EOF\n[a]: 1\n<<: {x: 1}\nEOF\n"
	brokenScript := "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<EOF\nstatus: [unclosed\nEOF\n"

	good, _ := run(goodScript)
	good.assertNoCrash(t, "sync-script/good")
	brokenR, brokenC := run(brokenScript)
	twoR, twoC := run(badScript)
	assertBrokenEquivTwoLines(t, "sync-script/bad-contract", brokenR, twoR)
	for _, c := range []string{brokenC, twoC} {
		if !strings.Contains(c, "unusable") && !strings.Contains(c, "status: error") && !strings.Contains(c, "result: error") {
			t.Fatalf("an unusable contract must leave an error contract, got:\n%s", c)
		}
	}
}

// --- Execution record: a folder gtms execute checking what already passes passes a bad
// record over (item 2). A passing script result is recorded, its record made bad, the folder
// run again. Needs a runnable sh. ---

func TestBUG270_Process_FolderExecutePassCheck(t *testing.T) {
	skipIfShort(t)
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("skipping: a runnable POSIX sh is required for a Tier-2 script adapter")
	}
	bin := gtmsProcBinary(t)
	passing := "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<EOF\nstatus: complete\nresult: pass\nsummary: \"ok\"\nEOF\n"
	run := func(inject bool, content string) procResult {
		dir, tc, _, _ := linkProjectWithScript(t, bin, passing)
		if r := runGTMS(t, bin, dir, "execute", tc, "--framework", "alpha"); r.exit != 0 {
			t.Fatalf("first execute (should pass): exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
		}
		rec := findOne(t, filepath.Join(dir, "gtms", "execution"), ".results.yaml")
		if inject {
			writeFile(t, rec, readFileStr(t, rec)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "execute", "checkout", "--framework", "alpha")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	run(false, "").assertNoCrash(t, "folder-execute/pass-check/good")
	assertBrokenEquivTwoLines(t, "folder-execute/pass-check", broken, twoLines)
}

// --- Result contract read by a status poll (item 8): gtms execute status passes a bad
// contract over without crashing. ---

func TestBUG270_Process_ExecuteStatusBadContract(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) procResult {
		dir, _ := manualExecuted(t, bin, "pass")
		h := findOne(t, filepath.Join(dir, ".gtms", "results"), ".handoff.yaml")
		if inject {
			writeFile(t, h, readFileStr(t, h)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "execute", "status")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	run(false, "").assertNoCrash(t, "execute-status/good")
	assertBrokenEquivTwoLines(t, "execute-status/bad-contract", broken, twoLines)
}

// linkProjectWithScript is linkProject with a chosen alpha execute script body (makeDefault).
func linkProjectWithScript(t *testing.T, bin, scriptBody string) (dir, tc, wiring, artefact string) {
	t.Helper()
	dir = gitInitProject(t, bin)
	configureAlpha(t, dir, scriptBody, true)
	tc = createOneTestCase(t, bin, dir)
	artefact = filepath.Join(dir, "test", "alpha", "t.txt")
	_ = os.MkdirAll(filepath.Dir(artefact), 0o755)
	writeFile(t, artefact, "artefact\n")
	if r := runGTMS(t, bin, dir, "link", tc, "--framework", "alpha", "--artefact", "test/alpha/t.txt"); r.exit != 0 {
		t.Fatalf("gtms link: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	wiring = findOne(t, filepath.Join(dir, "gtms", "automation", "wiring"), ".wiring.yaml")
	return dir, tc, wiring, artefact
}

// manualNoteNoRun builds a manual project with a failed result and a NO-RUN triage note.
func manualNoteNoRun(t *testing.T, bin string) (dir, tc, note string) {
	t.Helper()
	dir, tc = manualExecuted(t, bin, "fail")
	if r := runGTMS(t, bin, dir, "triage", tc, "--value", "test-wrong"); r.exit != 0 {
		t.Fatalf("gtms triage --value (no run): exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
	}
	note = findOne(t, filepath.Join(dir, "gtms", "triage"), ".triage.yaml")
	return dir, tc, note
}

// --- Round 2, row 2: triage note read by `show` and by `replace` (a write refused before it
// happens, the note's bytes kept), plus a view under `--no-run`. Each is its own route. ---

func TestBUG270_Process_TriageNoteShowReplaceNoRun(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)

	// show reads the run note: a bad note stops it.
	runShow := func(inject bool, content string) procResult {
		dir, tc, note := manualNote(t, bin)
		if inject {
			writeFile(t, note, readFileStr(t, note)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "triage", tc, "--show", "--run", "r1")
	}
	bShow := runShow(true, bug270BrokenYAML)
	tShow := runShow(true, bug270TwoLines)
	runShow(false, "").assertNoCrash(t, "triage-note/show/good")
	assertBrokenEquivTwoLines(t, "triage-note/show", bShow, tShow)
	if bShow.exit != 1 {
		t.Fatalf("triage --show on a bad note must stop (exit 1), got %d\n%s", bShow.exit, bShow.stderr)
	}

	// replace: re-classifying an existing (bad) note is a write; it is refused before the
	// write and the note's bytes are kept.
	runReplace := func(content string) (procResult, string, string) {
		dir, tc, note := manualNote(t, bin)
		injected := readFileStr(t, note) + "\n" + content
		writeFile(t, note, injected)
		r := runGTMS(t, bin, dir, "triage", tc, "--value", "intermittent", "--run", "r1")
		return r, injected, readFileStr(t, note)
	}
	for _, st := range []struct{ name, content string }{{"broken", bug270BrokenYAML}, {"two-lines", bug270TwoLines}} {
		r, injected, after := runReplace(st.content)
		r.assertNoCrash(t, "triage-note/replace/"+st.name)
		if r.exit != 1 {
			t.Fatalf("triage-note/replace/%s: a re-classify over a bad note must be refused (exit 1), got %d\n%s", st.name, r.exit, r.stderr)
		}
		if after != injected {
			t.Fatalf("triage-note/replace/%s: the note's bytes must be kept (refused before the write)", st.name)
		}
	}

	// a view under --no-run: a bad no-run note read by `gtms triage --show --no-run`.
	runNoRun := func(inject bool, content string) procResult {
		dir, tc, note := manualNoteNoRun(t, bin)
		if inject {
			writeFile(t, note, readFileStr(t, note)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "triage", tc, "--show", "--no-run")
	}
	bNR := runNoRun(true, bug270BrokenYAML)
	tNR := runNoRun(true, bug270TwoLines)
	runNoRun(false, "").assertNoCrash(t, "triage-note/no-run/good")
	assertBrokenEquivTwoLines(t, "triage-note/no-run", bNR, tNR)
}

// --- Round 2, row 3: an execution record made bad UNDER A GOOD triage note of a failing
// result -- gtms triage --list / --show / --resolve carry on, and the note-vs-result
// comparison is reported as not available (Decision 4). The note is good, only the record
// is bad, so these are NOT refused. ---

func TestBUG270_Process_ExecRecordBadUnderGoodNote(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	for _, cmd := range [][]string{
		{"triage", "--list", "checkout"},
		{"triage", "<tc>", "--show", "--run", "r1"},
		{"triage", "<tc>", "--resolve", "--run", "r1"},
	} {
		label := "exec-record/under-good-note/" + cmd[len(cmd)-2]
		run := func(inject bool, content string) procResult {
			dir, tc, _ := manualNote(t, bin) // a GOOD note on a failing result
			rec := findOne(t, filepath.Join(dir, "gtms", "execution"), ".results.yaml")
			if inject {
				writeFile(t, rec, readFileStr(t, rec)+"\n"+content)
			}
			args := append([]string{}, cmd...)
			for i := range args {
				args[i] = strings.ReplaceAll(args[i], "<tc>", tc)
			}
			return runGTMS(t, bin, dir, args...)
		}
		broken := run(true, bug270BrokenYAML)
		twoLines := run(true, bug270TwoLines)
		good := run(false, "")
		assertBrokenEquivTwoLines(t, label, broken, twoLines)
		good.assertNoCrash(t, label+"/good")
		// The commands carry on: the good note is readable, so the bad RECORD only makes the
		// comparison unavailable. They must not crash and must not hard-stop with a parse
		// error about the note.
		for _, r := range []procResult{broken, twoLines} {
			if strings.Contains(r.stderr, "parsing triage record") || strings.Contains(r.stderr, "invalid triage record") {
				t.Fatalf("%s: a bad RECORD under a good note must not be reported as a bad triage record: %s", label, r.stderr)
			}
		}
	}
}

// --- Round 2, row 4: a bad result contract is passed over in silence by a folder
// gtms execute, gtms reset and gtms delete (each its own route). ---

func TestBUG270_Process_ResultContractPassedOverWriteCommands(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	for _, cmd := range [][]string{
		{"execute", "checkout", "--adapter", "manual-execute"},
		{"reset", "checkout"},
		{"delete", "<tc>"},
	} {
		label := "result-contract/passed-over/" + cmd[0]
		run := func(inject bool, content string) procResult {
			dir, tc := manualExecuted(t, bin, "pass")
			h := findOne(t, filepath.Join(dir, ".gtms", "results"), ".handoff.yaml")
			if inject {
				writeFile(t, h, readFileStr(t, h)+"\n"+content)
			}
			args := append([]string{}, cmd...)
			for i := range args {
				args[i] = strings.ReplaceAll(args[i], "<tc>", tc)
			}
			return runGTMS(t, bin, dir, args...)
		}
		broken := run(true, bug270BrokenYAML)
		twoLines := run(true, bug270TwoLines)
		good := run(false, "")
		assertBrokenEquivTwoLines(t, label, broken, twoLines)
		good.assertNoCrash(t, label+"/good")
	}
}

// --- Round 2, row 5: gtms execute <tc> --framework <f> where <f> has NO adapter, in a
// script-default project. With no adapter for <f>, the bad wiring for <f> is skipped with a
// warning (the no-adapter path, distinct from the strict --framework-with-its-adapter row). ---

func TestBUG270_Process_LinkRecordExecuteFrameworkNoAdapter(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) procResult {
		dir, tc, _, _ := linkProject(t, bin, true) // alpha is the default (script) execute adapter
		cfgPath := filepath.Join(dir, "gtms.config")
		// Temporarily configure a beta execute adapter so the wiring can be created (link
		// resolves the framework's adapter), then remove it so beta has NO adapter at execute.
		betaBlock := "    beta-execute:\n      mode: sync\n      script: gtms/adapters/alpha-execute.sh\n      framework: beta\n"
		withBeta := strings.Replace(readFileStr(t, cfgPath), "  execute:\n", "  execute:\n"+betaBlock, 1)
		writeFile(t, cfgPath, withBeta)
		art := filepath.Join(dir, "test", "beta", "t.txt")
		_ = os.MkdirAll(filepath.Dir(art), 0o755)
		writeFile(t, art, "beta\n")
		if r := runGTMS(t, bin, dir, "link", tc, "--framework", "beta", "--artefact", "test/beta/t.txt"); r.exit != 0 {
			t.Fatalf("gtms link --framework beta: exit %d\n%s\n%s", r.exit, r.stdout, r.stderr)
		}
		// Remove the beta adapter: beta now has a wiring but no execute adapter.
		writeFile(t, cfgPath, strings.Replace(withBeta, betaBlock, "", 1))
		betaWiring := ""
		_ = filepath.Walk(filepath.Join(dir, "gtms", "automation", "wiring"), func(p string, info os.FileInfo, e error) error {
			if e == nil && !info.IsDir() && strings.Contains(filepath.Base(p), "beta") {
				betaWiring = p
			}
			return nil
		})
		if betaWiring == "" {
			t.Fatalf("no beta wiring record was created")
		}
		if inject {
			writeFile(t, betaWiring, readFileStr(t, betaWiring)+"\n"+content)
		}
		return runGTMS(t, bin, dir, "execute", tc, "--framework", "beta")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	run(false, "").assertNoCrash(t, "link/execute-framework-no-adapter/good")
	assertBrokenEquivTwoLines(t, "link/execute-framework-no-adapter", broken, twoLines)
}

// --- Round 2, row 6: the repoint form of gtms link, gtms link <tc> --adapter <name>, on an
// unreadable wiring record -- exit 1, parsing wiring record ... (Decision 4 link row). ---

func TestBUG270_Process_LinkRecordRepointAdapter(t *testing.T) {
	skipIfShort(t)
	bin := gtmsProcBinary(t)
	run := func(inject bool, content string) procResult {
		dir, tc, wiring, _ := linkProject(t, bin, false)
		if inject {
			writeFile(t, wiring, readFileStr(t, wiring)+"\n"+content)
		}
		// Repoint to a second CONFIGURED execute adapter (framework alpha), so link proceeds
		// to read the current (bad) wiring rather than rejecting an unknown target first.
		return runGTMS(t, bin, dir, "link", tc, "--adapter", "alpha-runner-b")
	}
	broken := run(true, bug270BrokenYAML)
	twoLines := run(true, bug270TwoLines)
	run(false, "").assertNoCrash(t, "link/repoint-adapter/good")
	assertBrokenEquivTwoLines(t, "link/repoint-adapter", broken, twoLines)
	if broken.exit != 1 || !strings.Contains(broken.stderr, "parsing wiring record") {
		t.Fatalf("gtms link --adapter on a bad wiring must exit 1 with 'parsing wiring record', got %d\n%s", broken.exit, broken.stderr)
	}
}

// addAsyncAdapter configures an async Tier-2 adapter for command (create/automate/execute)
// with a shared worker that leaves the task in-progress and a per-command status-script, and
// makes it the default for that command. The status-script path is returned so the test can
// write its body per state. Needs a runnable sh.
func addAsyncAdapter(t *testing.T, dir, command, framework string) (statusScript string) {
	t.Helper()
	worker := filepath.Join(dir, "gtms", "adapters", "async-worker.sh")
	writeFile(t, worker, "#!/bin/sh\nprintf 'status: in-progress\\n' > \"$GTMS_RESULT_FILE\"\nexit 0\n")
	_ = os.Chmod(worker, 0o755)
	statusScript = filepath.Join(dir, "gtms", "adapters", "async-"+command+"-status.sh")
	writeFile(t, statusScript, "#!/bin/sh\nexit 0\n") // placeholder; the test overwrites per state
	_ = os.Chmod(statusScript, 0o755)

	cfgPath := filepath.Join(dir, "gtms.config")
	cfg := readFileStr(t, cfgPath)
	fw := ""
	if framework != "" {
		fw = "      framework: " + framework + "\n"
	}
	block := "    async-" + command + ":\n" +
		"      mode: async\n" +
		"      script: gtms/adapters/async-worker.sh\n" +
		"      status-script: gtms/adapters/async-" + command + "-status.sh\n" + fw
	marker := "  " + command + ":\n"
	if !strings.Contains(cfg, marker) {
		t.Fatalf("config has no %q block:\n%s", marker, cfg)
	}
	cfg = strings.Replace(cfg, marker, marker+block, 1)
	// Make it the default for this command. The trailing space targets the real default
	// line ("create: manual-create  # built-in"), NOT the commented "manual-create-script"
	// example above it in the preset.
	oldDefault := command + ": manual-" + command + " "
	newDefault := command + ": async-" + command + " "
	if !strings.Contains(cfg, oldDefault) {
		t.Fatalf("could not find the default line %q to flip in config:\n%s", oldDefault, cfg)
	}
	cfg = strings.Replace(cfg, oldDefault, newDefault, 1)
	writeFile(t, cfgPath, cfg)
	return statusScript
}

// statusContract returns a status-script body that writes the given contract body to the
// result file (the good body is a valid terminal contract for the command).
func asyncStatusBody(contract string) string {
	return "#!/bin/sh\ncat > \"$GTMS_RESULT_FILE\" <<'EOF'\n" + contract + "EOF\n"
}

// --- Round 2, row 1: a background (async) adapter whose status-script leaves the contract
// unparseable. gtms create status, gtms automate status and gtms execute status each poll
// and pass the bad contract over (Decision 4: "the poll passes over it"), without crashing.
// Three commands, three states. Needs a runnable sh. ---

func TestBUG270_Process_StatusScriptBadContract(t *testing.T) {
	skipIfShort(t)
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("skipping: a runnable POSIX sh is required for a Tier-2 async adapter")
	}
	bin := gtmsProcBinary(t)

	// Each command gets a fresh in-progress async task, and a good terminal contract shaped
	// for that command.
	type cmdCase struct {
		name      string
		setup     func() (dir, statusScript string)
		statusCmd []string
		goodBody  string
	}
	goodExecute := "status: complete\nresult: pass\nsummary: \"ok\"\n"
	goodWork := "status: complete\nartefact: gtms/x\nsummary: \"ok\"\n"
	cases := []cmdCase{
		{
			name: "create",
			setup: func() (string, string) {
				dir := gitInitProject(t, bin)
				ss := addAsyncAdapter(t, dir, "create", "")
				if r := runGTMS(t, bin, dir, "create", "checkout"); r.exit != 0 {
					t.Fatalf("async create submit: %d\n%s", r.exit, r.stderr)
				}
				return dir, ss
			},
			statusCmd: []string{"create", "status"},
			goodBody:  goodWork,
		},
		{
			name: "automate",
			setup: func() (string, string) {
				dir := gitInitProject(t, bin)
				tc := createOneTestCase(t, bin, dir) // sync manual-create, before the default flips
				ss := addAsyncAdapter(t, dir, "automate", "alpha")
				if r := runGTMS(t, bin, dir, "automate", tc); r.exit != 0 {
					t.Fatalf("async automate submit: %d\n%s", r.exit, r.stderr)
				}
				return dir, ss
			},
			statusCmd: []string{"automate", "status"},
			goodBody:  goodWork,
		},
		{
			name: "execute",
			setup: func() (string, string) {
				dir := gitInitProject(t, bin)
				tc := createOneTestCase(t, bin, dir)
				configureAlpha(t, dir, "#!/bin/sh\nprintf 'status: in-progress\\n' > \"$GTMS_RESULT_FILE\"\n", false)
				if r := runGTMS(t, bin, dir, "link", tc, "--framework", "alpha", "--artefact", "gtms/test/cases"); r.exit != 0 {
					// fall back to a real artefact
				}
				art := filepath.Join(dir, "test", "alpha", "t.txt")
				_ = os.MkdirAll(filepath.Dir(art), 0o755)
				writeFile(t, art, "a\n")
				_ = runGTMS(t, bin, dir, "link", tc, "--framework", "alpha", "--artefact", "test/alpha/t.txt")
				ss := addAsyncAdapter(t, dir, "execute", "alpha")
				if r := runGTMS(t, bin, dir, "execute", tc, "--adapter", "async-execute"); r.exit != 0 {
					t.Fatalf("async execute submit: %d\n%s", r.exit, r.stderr)
				}
				return dir, ss
			},
			statusCmd: []string{"execute", "status"},
			goodBody:  goodExecute,
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			run := func(body string) (procResult, string) {
				dir, ss := c.setup()
				writeFile(t, ss, asyncStatusBody(body))
				_ = os.Chmod(ss, 0o755)
				// Precondition: an in-progress task for this command must exist so the poll
				// runs the status-script.
				hasTask := false
				where := map[string][]string{}
				for _, st := range []string{"pending", "in-progress", "in-review", "complete", "error"} {
					entries, _ := os.ReadDir(filepath.Join(dir, "gtms", "tasks", st))
					for _, e := range entries {
						if strings.Contains(e.Name(), c.name) && strings.HasSuffix(e.Name(), ".md") {
							where[st] = append(where[st], e.Name())
							if st == "pending" || st == "in-progress" {
								hasTask = true
							}
						}
					}
				}
				if !hasTask {
					t.Fatalf("status-script/%s: no pending/in-progress %s task to poll; tasks: %v", c.name, c.name, where)
				}
				r := runGTMS(t, bin, dir, c.statusCmd...)
				// the contract the status-script wrote, left on disk
				var contract string
				_ = filepath.Walk(filepath.Join(dir, ".gtms", "results"), func(p string, info os.FileInfo, e error) error {
					if e == nil && !info.IsDir() && strings.Contains(filepath.Base(p), ".handoff.yaml") {
						b := readFileStr(t, p)
						if strings.Contains(b, "[a]: 1") || strings.Contains(b, "[unclosed") {
							contract = b
						}
					}
					return nil
				})
				return r, contract
			}
			broken, bC := run(bug270BrokenYAML)
			twoLines, tC := run(bug270TwoLines)
			good, _ := run(c.goodBody)
			assertBrokenEquivTwoLines(t, "status-script/"+c.name, broken, twoLines)
			good.assertNoCrash(t, "status-script/"+c.name+"/good")
			// Decision 4: the poll passes over the bad contract -- exit 0, and the contract
			// the status-script wrote is left on disk (not rewritten).
			if broken.exit != 0 || twoLines.exit != 0 {
				t.Fatalf("status-script/%s: the poll must pass a bad contract over (exit 0): broken=%d two-lines=%d\n%s\n%s",
					c.name, broken.exit, twoLines.exit, broken.stderr, twoLines.stderr)
			}
			if bC == "" || tC == "" {
				t.Fatalf("status-script/%s: the bad contract the status-script wrote must be left on disk (passed over, not rewritten)", c.name)
			}
		})
	}
}

// resetPrimedState removes the manual result file and any prime task so a fresh prime does
// not refuse to overwrite.
func resetPrimedState(t *testing.T, dir string) {
	t.Helper()
	_ = os.RemoveAll(filepath.Join(dir, "gtms", "manual", "records"))
	for _, status := range []string{"pending", "in-progress", "in-review", "complete", "error"} {
		d := filepath.Join(dir, "gtms", "tasks", status)
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.Contains(e.Name(), "prime") {
				_ = os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
}
