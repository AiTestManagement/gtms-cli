#!/bin/sh
# bats-runner.sh -- Tier 2 sync execute adapter for local BATS runs.
#
# ENH-127: Replaces the Tier 1 `command: bats {artefact_file}` default.
# The adapter classifies skip status itself via the shared TAP helper
# instead of relying on core GTMS (classifyBATSSkip was removed).
#
# Receives: GTMS_ARTEFACT_FILE, GTMS_RESULT_FILE, GTMS_TASK_ID (plus others via Tier 2 env)
# GTMS_RESULT_FILE points at .gtms/results/{task-id}.handoff.yaml -- the
# adapter writes its outcome there as YAML (status/summary/log/completed).

set -e

# --- Source shared TAP classifier ---
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
. "$SCRIPT_DIR/lib/bats-tap.sh"

# --- Scrub leaked BATS_* env from any enclosing bats run ---
# When `gtms execute` is invoked from inside a bats test (common during
# dogfood / acceptance suites), the parent bats prepends its internal
# $BATS_LIBEXEC to PATH and exports BATS_* vars. PATH lookup then resolves
# `bats` to the libexec entry script, which expects helpers that only the
# user-facing wrapper sources -- invoking it directly fails with errors like
# "bats_readlinkf: command not found". Strip libexec entries from PATH and
# unset BATS_* before running our own bats so we always go through the
# wrapper.
unset BATS_LIBEXEC BATS_ROOT BATS_CWD BATS_TMPDIR BATS_ROOT_PID BATS_VERSION
PATH=$(printf '%s' "$PATH" | tr ':' '\n' | grep -vE '/libexec/bats-core/?$' | tr '\n' ':' | sed 's/:$//')
export PATH

# --- Run BATS locally ---
set +e
OUTPUT=$(bats "$GTMS_ARTEFACT_FILE" 2>&1)
EXIT_CODE=$?
set -e

# --- Classify result ---
# Check for a TAP plan line to detect whether bats ran at all.
HAS_PLAN=0
if echo "${OUTPUT}" | grep -Eq '^1\.\.[0-9]+$'; then
    HAS_PLAN=1
fi

if [ "${HAS_PLAN}" = "0" ]; then
    # No TAP plan line -- bats itself couldn't run or produced garbage
    STATUS="error"
    RESULT=""
    SUMMARY="Malformed or missing TAP output (exit ${EXIT_CODE})"
else
    # Valid TAP -- classify via shared helper
    CLASSIFIED=$(echo "${OUTPUT}" | classify_bats_status)
    case "$CLASSIFIED" in
        pass)
            STATUS="complete"
            RESULT="pass"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SUMMARY="All ${PASS_COUNT} tests passed"
            ;;
        fail)
            STATUS="complete"
            RESULT="fail"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            FAIL_COUNT=$(echo "${OUTPUT}" | grep -Ec '^not ok ' || true)
            SUMMARY="${PASS_COUNT} passed, ${FAIL_COUNT} failed"
            ;;
        skipped)
            STATUS="complete"
            RESULT="skip"
            PASS_COUNT=$(echo "${OUTPUT}" | grep -Ec '^ok ' || true)
            SKIP_COUNT=$(echo "${OUTPUT}" | grep -Eci '^ok .* # skip' || true)
            PASS_ONLY=$((PASS_COUNT - SKIP_COUNT))
            if [ "$PASS_ONLY" -eq 0 ]; then
                SUMMARY="All ${SKIP_COUNT} tests skipped"
            else
                SUMMARY="${PASS_ONLY} passed, ${SKIP_COUNT} skipped"
            fi
            ;;
        error)
            STATUS="error"
            RESULT=""
            SUMMARY="No test results found in TAP output (exit ${EXIT_CODE})"
            ;;
    esac
fi

# --- Update result contract ---
# ENH-130: orthogonal contract -- status carries adapter state, result carries test outcome.
# Only include result: field when RESULT is non-empty (omit for error/no-outcome cases).
if [ -n "${RESULT}" ]; then
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
result: ${RESULT}
summary: "${SUMMARY}"
log: |2
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
else
cat > "${GTMS_RESULT_FILE}" <<EOF
task: ${GTMS_TASK_ID}
command: execute
target: ${GTMS_ARTEFACT_FILE}
adapter: bats-runner
mode: sync
status: ${STATUS}
summary: "${SUMMARY}"
log: |2
$(echo "${OUTPUT}" | sed 's/^/  /')
completed: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
fi

# Echo summary to stdout for GTMS CLI output
echo "${OUTPUT}"

# Exit 0 for complete (adapter ran successfully), 1 for error (adapter broke)
if [ "${STATUS}" = "complete" ]; then
    exit 0
else
    exit 1
fi
