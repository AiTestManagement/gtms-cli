#!/bin/sh
# Demo automate adapter (sh) -- generates a .sh test script from a test case.
# This is a working example of a Tier 2 (script) adapter.

set -e

# GTMS provides these environment variables:
#   GTMS_TESTCASE      -- the test case ID (e.g. tc-a3f72b10)
#   GTMS_OUTPUT_DIR    -- where to write the automation script
#   GTMS_RESULT_FILE   -- path to the handoff contract YAML
#                        (e.g. .gtms/results/task-{id}.handoff.yaml)

if [ -z "$GTMS_TESTCASE" ] || [ -z "$GTMS_OUTPUT_DIR" ]; then
  echo "ERROR: GTMS_TESTCASE and GTMS_OUTPUT_DIR must be set" >&2
  exit 1
fi

mkdir -p "$GTMS_OUTPUT_DIR"

SPEC_FILE="$GTMS_OUTPUT_DIR/${GTMS_TESTCASE}-test.sh"

cat > "$SPEC_FILE" <<SPECEOF
#!/bin/sh
# Auto-generated test script for ${GTMS_TESTCASE}
# Run with: sh ${SPEC_FILE}

echo "PASS: ${GTMS_TESTCASE}"
exit 0
SPECEOF

chmod +x "$SPEC_FILE"

# Update handoff contract
if [ -n "$GTMS_RESULT_FILE" ]; then
cat > "$GTMS_RESULT_FILE" <<REOF
task: ${GTMS_TASK_ID}
command: automate
target: ${GTMS_TESTCASE}
adapter: demo-sh
mode: sync
status: complete
result: pass
artefact: ${SPEC_FILE}
summary: "Generated sh test script for ${GTMS_TESTCASE}"
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REOF
fi

echo "Generated test script: ${SPEC_FILE}"
