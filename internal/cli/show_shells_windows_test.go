package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enh286GitBash finds the bash.exe of Git for Windows (not the WSL launcher in
// System32), or "".
func enh286GitBash() string {
	var candidates []string
	if git, err := exec.LookPath("git"); err == nil {
		// <Git>\cmd\git.exe or <Git>\bin\git.exe or <Git>\mingw64\bin\git.exe
		dir := filepath.Dir(git)
		for i := 0; i < 3; i++ {
			candidates = append(candidates, filepath.Join(dir, "bin", "bash.exe"))
			dir = filepath.Dir(dir)
		}
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if pf := os.Getenv(env); pf != "" {
			candidates = append(candidates, filepath.Join(pf, "Git", "bin", "bash.exe"))
		}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

// TestENH286Show_SameBytesFromPowerShellAndGitBash is ENH-286 AC8: the same
// command on the same file, started from Windows PowerShell and from Git Bash in
// the same directory, writes the same bytes to stdout and to stderr. Each shell
// sends the program's streams straight to files: Start-Process hands the file
// handles to the program, so PowerShell does not re-encode what it writes.
func TestENH286Show_SameBytesFromPowerShellAndGitBash(t *testing.T) {
	skipIfShort(t)
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("Windows PowerShell is not available")
	}
	bash := enh286GitBash()
	if bash == "" {
		t.Skip("Git Bash (Git for Windows bash.exe) is not available")
	}
	bin := gtmsProcBinary(t)
	file := enh286Spec("tc-11111111", "", "\n## Test Objective\n\nesc \x1b[31mred\nbidi \xe2\x80\xaetxt\ncaf\xc3\xa9\n")
	root := enh286Project(t, map[string]string{"demo/tc-11111111-case.md": file})
	outDir := t.TempDir()

	for _, flags := range [][]string{nil, {"--raw"}, {"--path"}, {"--json"}, {"--bogus-not-a-flag"}} {
		name := "plain"
		if len(flags) > 0 {
			name = strings.TrimPrefix(flags[0], "--")
		}
		t.Run(name, func(t *testing.T) {
			args := append([]string{"show", "tc-11111111"}, flags...)

			psOut := filepath.Join(outDir, name+".ps.out")
			psErr := filepath.Join(outDir, name+".ps.err")
			quoted := make([]string, len(args))
			for i, a := range args {
				quoted[i] = "'" + a + "'"
			}
			script := "Set-Location -LiteralPath '" + root + "'; " +
				"$p = Start-Process -FilePath '" + bin + "' -ArgumentList @(" + strings.Join(quoted, ",") + ") " +
				"-WorkingDirectory '" + root + "' -NoNewWindow -Wait -PassThru " +
				"-RedirectStandardOutput '" + psOut + "' -RedirectStandardError '" + psErr + "'; exit $p.ExitCode"
			psCmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script)
			psRun, _ := psCmd.CombinedOutput()
			psCode := psCmd.ProcessState.ExitCode()

			shOut := filepath.Join(outDir, name+".sh.out")
			shErr := filepath.Join(outDir, name+".sh.err")
			shCmd := exec.Command(bash, "-c", `cd "$1" && shift && out="$1" && err="$2" && shift 2 && "$@" >"$out" 2>"$err"`,
				"_", filepath.ToSlash(root), filepath.ToSlash(shOut), filepath.ToSlash(shErr), filepath.ToSlash(bin))
			shCmd.Args = append(shCmd.Args, args...)
			shRun, _ := shCmd.CombinedOutput()
			shCode := shCmd.ProcessState.ExitCode()

			assert.Equal(t, shCode, psCode, "exit code\npowershell: %s\nbash: %s", psRun, shRun)
			gotPSOut, err := os.ReadFile(psOut)
			require.NoError(t, err, "powershell: %s", psRun)
			gotPSErr, err := os.ReadFile(psErr)
			require.NoError(t, err)
			gotSHOut, err := os.ReadFile(shOut)
			require.NoError(t, err, "bash: %s", shRun)
			gotSHErr, err := os.ReadFile(shErr)
			require.NoError(t, err)
			assert.Equal(t, gotSHOut, gotPSOut, "stdout bytes")
			assert.Equal(t, gotSHErr, gotPSErr, "stderr bytes")

			// Controls: the captures hold what the command writes.
			switch name {
			case "plain":
				assert.Contains(t, string(gotPSErr), "--raw")
				assert.Contains(t, string(gotPSOut), "esc ?[31mred")
			case "raw":
				assert.Equal(t, file, string(gotPSOut))
			case "bogus-not-a-flag":
				assert.NotEqual(t, 0, psCode)
				assert.NotEmpty(t, gotPSErr)
			}
		})
	}
}
