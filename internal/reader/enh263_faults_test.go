package reader

import (
	"strings"
	"testing"
)

// ENH-263 Decision 14: a record whose new field holds a value it cannot hold is one
// the by-run readers cannot read, so the command stops. This Go test exercises the
// central validator directly; the CLI acceptance spec tc-07d942d4 covers the three
// by-run commands end to end.

const enh263GoodRecord = `schema_version: "0.1"
task_id: task-2639aaaa
framework: shell
adapter: act
run: a
started_at: 2026-12-12T10:00:00Z
completed_at: 2026-12-12T10:00:01Z
artefact: gtms/scripts/tc-2639aaaa.yaml
artefact_hash: aaaabbbbccccdddd
git_commit: deadbeefdeadbeefdeadbeefdeadbeefdeadbeef
git_dirty: false
results:
  - tc_id: tc-2639aaaa
    outcome: fail
    result_reported: true
    adapter: act
`

const enh263RecordName = "task-2639aaaa--tc-2639aaaa.results.yaml"

func TestENH263_GoodRecord_IsReadable(t *testing.T) {
	if _, err := validateExecutionRecordBytes([]byte(enh263GoodRecord), enh263RecordName); err != nil {
		t.Fatalf("a sound record with the new fields must read; got %v", err)
	}
}

func TestENH263_FaultyNewFields_StopTheReader(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"F1 result_reported not bool",
			strings.Replace(enh263GoodRecord, "result_reported: true", "result_reported: maybe", 1)},
		{"F2 artefact_hash not 16 hex",
			strings.Replace(enh263GoodRecord, "artefact_hash: aaaabbbbccccdddd", "artefact_hash: xyz", 1)},
		{"F3 both hashes",
			strings.Replace(enh263GoodRecord, "artefact_hash: aaaabbbbccccdddd",
				"artefact_hash: aaaabbbbccccdddd\ntest_case_hash: 0123456789abcdef", 1)},
		{"F4 git_commit empty",
			strings.Replace(enh263GoodRecord, "git_commit: deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", `git_commit: ""`, 1)},
		{"F5 git_dirty with no git_commit",
			strings.Replace(enh263GoodRecord, "git_commit: deadbeefdeadbeefdeadbeefdeadbeefdeadbeef\n", "", 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := validateExecutionRecordBytes([]byte(c.data), enh263RecordName); err == nil {
				t.Fatalf("%s should make the record unreadable, but it validated", c.name)
			}
		})
	}
}

// A record with none of the new keys is not a fault (read as before ENH-263).
func TestENH263_NoNewKeys_IsReadable(t *testing.T) {
	stripped := enh263GoodRecord
	for _, line := range []string{
		"artefact_hash: aaaabbbbccccdddd\n",
		"git_commit: deadbeefdeadbeefdeadbeefdeadbeefdeadbeef\n",
		"git_dirty: false\n",
		"    result_reported: true\n",
	} {
		stripped = strings.Replace(stripped, line, "", 1)
	}
	if _, err := validateExecutionRecordBytes([]byte(stripped), enh263RecordName); err != nil {
		t.Fatalf("a record with none of the new keys must read as before; got %v", err)
	}
}
