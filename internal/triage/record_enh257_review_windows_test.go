//go:build windows

package triage

import (
	"testing"
)

// REV-334 CODEX-002 (Windows): a run named with a reserved device name must be
// writable -- the encoded directory name is not a reserved name, so the directory
// creates and the note round-trips on Windows, where a raw "con"/"com1"/... would
// fail.
func TestREV334_ReservedDeviceNameDirCreatable_Windows(t *testing.T) {
	for _, run := range []string{"con", "nul", "aux", "prn", "com1", "com9", "lpt1", "lpt9", "con.2"} {
		t.Run(run, func(t *testing.T) {
			root := t.TempDir()
			path, err := Write(root, reviewRunRecord(run))
			if err != nil {
				t.Fatalf("write reserved run %q on Windows: %v", run, err)
			}
			got, err := Read(root, path)
			if err != nil {
				t.Fatalf("read reserved run %q on Windows: %v", run, err)
			}
			if got.Run != run {
				t.Fatalf("got run %q want %q", got.Run, run)
			}
		})
	}
}
