#!/bin/sh
# Demo automate adapter (cmd) -- generates a .cmd test script from a test case.
# The adapter itself is .sh (Tier 2 requires POSIX shell), but its output is .cmd.

set -e

if [ -z "$GTMS_TESTCASE" ] || [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_TESTCASE and GTMS_OUTPUT_DIR must be set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

SPEC_FILE="$GTMS_OUTPUT_DIR/${GTMS_TESTCASE}-test.cmd"

# Write a Windows batch file
printf '@echo off\r\nREM Auto-generated test script for %s\r\necho PASS: %s\r\nexit /b 0\r\n' "$GTMS_TESTCASE" "$GTMS_TESTCASE" > "$SPEC_FILE"

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: demo-cmd
mode: sync
status: complete
result: pass
artefact: ${SPEC_FILE}
summary: "Generated cmd test script for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Generated test script: ${SPEC_FILE}"
