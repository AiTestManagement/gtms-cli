package reader

import (
	"strings"
	"testing"
)

// ENH-249 Decision 7 / AC16: a record whose top-level environment is not text (a list, a
// mapping, a number or a yes/no value) is one the by-run readers cannot read, so the command
// stops with "cannot read execution record ...: its environment is not text". A record with no
// environment, or a quoted-number one, reads as before. This exercises the central validator
// directly; the CLI acceptance spec tc-56a8e191 covers the by-run commands end to end.

const enh249GoodRecord = `schema_version: "0.1"
task_id: task-2649aaaa
framework: shell
adapter: act
run: a
environment: staging
started_at: 2026-12-13T10:00:00Z
completed_at: 2026-12-13T10:00:01Z
artefact: gtms/scripts/tc-2649aaaa.yaml
artefact_hash: aaaabbbbccccdddd
results:
  - tc_id: tc-2649aaaa
    outcome: pass
    result_reported: true
    adapter: act
`

const enh249RecordName = "task-2649aaaa--tc-2649aaaa.results.yaml"

func TestENH249_RecordWithEnvironment_IsReadable(t *testing.T) {
	if _, err := validateExecutionRecordBytes([]byte(enh249GoodRecord), enh249RecordName); err != nil {
		t.Fatalf("a record with a text environment must read; got %v", err)
	}
}

func TestENH249_RecordWithNoEnvironment_IsReadable(t *testing.T) {
	data := strings.Replace(enh249GoodRecord, "environment: staging\n", "", 1)
	if _, err := validateExecutionRecordBytes([]byte(data), enh249RecordName); err != nil {
		t.Fatalf("a record with no environment must read as before; got %v", err)
	}
}

func TestENH249_RecordWithQuotedNumberEnvironment_IsReadable(t *testing.T) {
	data := strings.Replace(enh249GoodRecord, "environment: staging", `environment: "5"`, 1)
	if _, err := validateExecutionRecordBytes([]byte(data), enh249RecordName); err != nil {
		t.Fatalf("a quoted-number environment is text and must read; got %v", err)
	}
}

func TestENH249_NonTextEnvironment_StopsTheReader(t *testing.T) {
	// All four make the record unreadable (the by-run command stops). number/bool reach the
	// node-level check (they would otherwise coerce to a string and be shown as if text, which
	// is the bug this guards), so their reason names the environment; a list/mapping fails the
	// struct decode first ("not valid YAML"). Either way the record is rejected.
	cases := []struct {
		name, replacement string
		namesEnv          bool
	}{
		{"number", "environment: 5", true},
		{"bool", "environment: true", true},
		{"list", "environment: [a, b]", false},
		{"map", "environment: {a: b}", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := strings.Replace(enh249GoodRecord, "environment: staging", c.replacement, 1)
			_, err := validateExecutionRecordBytes([]byte(data), enh249RecordName)
			if err == nil {
				t.Fatalf("%s environment should make the record unreadable, but it validated", c.name)
			}
			if c.namesEnv && !strings.Contains(err.Error(), "environment") {
				t.Fatalf("the reason must name the environment; got %v", err)
			}
		})
	}
}
