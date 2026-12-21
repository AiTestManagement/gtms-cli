#!/bin/sh
# manual-execute-script.sh -- Tier 2 sync adapter for manual test result execution.
# Reads parsed values from GTMS env vars (Go-side YAML parsing handles
# validation and field extraction), computes drift diagnostics, and writes
# the handoff contract.
#
# Receives: GTMS_TASK_ID, GTMS_TESTCASE, GTMS_TESTCASE_HASH,
#           GTMS_RESULT_TEMPLATE, GTMS_RESULT_VALUE,
#           GTMS_RESULT_TESTCASE_HASH, GTMS_RESULT_FILE

set -e

# Validate required env vars
for var in GTMS_TASK_ID GTMS_TESTCASE GTMS_TESTCASE_HASH GTMS_RESULT_TEMPLATE GTMS_RESULT_VALUE GTMS_RESULT_FILE; do
  eval "val=\$$var"
  if [ -z "$val" ]; then
    echo "ERROR: $var not set" >&2
    exit 1
  fi
done

# --- Drift detection ---
# Compare current testcase hash (GTMS_TESTCASE_HASH) with prime-time hash
# from the result file (GTMS_RESULT_TESTCASE_HASH).
if [ -n "$GTMS_RESULT_TESTCASE_HASH" ] && [ "$GTMS_TESTCASE_HASH" != "$GTMS_RESULT_TESTCASE_HASH" ]; then
  DRIFT_TIMESTAMP=$(date -u +%Y-%m-%dT%H:%M:%SZ)

  # Idempotent: remove existing drift lines before appending fresh ones.
  # Use grep -v to filter, write to temp, then move back.
  TMPFILE="${GTMS_RESULT_TEMPLATE}.tmp"
  grep -v '^drift-detected:' "$GTMS_RESULT_TEMPLATE" | \
    grep -v '^drift-detected-at:' | \
    grep -v '^test_case_hash_at_execute:' > "$TMPFILE" || true
  mv "$TMPFILE" "$GTMS_RESULT_TEMPLATE"

  # Append drift diagnostic fields
  printf '\ndrift-detected: true\n' >> "$GTMS_RESULT_TEMPLATE"
  printf 'drift-detected-at: %s\n' "$DRIFT_TIMESTAMP" >> "$GTMS_RESULT_TEMPLATE"
  printf 'test_case_hash_at_execute: %s\n' "$GTMS_TESTCASE_HASH" >> "$GTMS_RESULT_TEMPLATE"

  echo "WARN: test case has changed since prime -- drift diagnostics recorded" >&2
fi

# --- Write handoff contract ---
cat > "$GTMS_RESULT_FILE" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_TESTCASE}
adapter: manual-execute-script
mode: sync
status: complete
result: ${GTMS_RESULT_VALUE}
artefact: ${GTMS_RESULT_TEMPLATE}
summary: "Manual execute result for ${GTMS_TESTCASE}: ${GTMS_RESULT_VALUE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Manual execute recorded: ${GTMS_TESTCASE} -> ${GTMS_RESULT_VALUE}"
