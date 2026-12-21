#!/bin/sh
# bats-tap.sh -- shared TAP classifier for BATS execute adapters.
#
# ENH-127: Moved from internal/adapter/invoker.go (classifyBATSSkip) into a
# sourced shell helper so every BATS adapter classifies skip status itself
# instead of relying on core GTMS.
#
# Usage:
#   . "$(dirname "$0")/lib/bats-tap.sh"
#   STATUS=$(echo "$TAP_OUTPUT" | classify_bats_status)
#
# classify_bats_status reads TAP output from stdin and prints one of:
#   pass     -- at least one result line, not all skips, no failures
#   fail     -- at least one "not ok" result line
#   skipped  -- every TAP result line is a skip (>=1 skip, zero passes, zero fails)
#   error    -- no TAP result lines found at all
#
# Semantic parity with the deleted Go function classifyBATSSkip (ENH-094):
#   - any "not ok" line                          -> fail
#   - every result line is "ok N # skip ..." (>=1) -> skipped  (all-skip rule)
#   - all-pass with no skips                     -> pass
#   - mixed pass+skip (>=1 pass, >=1 skip)       -> skipped   (ENH-126: any skip demotes)
#   - no result lines at all                     -> error

classify_bats_status() {
    local result_lines=0
    local skip_lines=0
    local fail_lines=0

    while IFS= read -r line; do
        # Check for "not ok" first (fail).
        case "$line" in
            "not ok "*)
                result_lines=$((result_lines + 1))
                fail_lines=$((fail_lines + 1))
                ;;
            "ok "*)
                # Check for skip directive: "# skip" (case-insensitive).
                if echo "$line" | grep -qi '# skip'; then
                    result_lines=$((result_lines + 1))
                    skip_lines=$((skip_lines + 1))
                else
                    result_lines=$((result_lines + 1))
                fi
                ;;
        esac
    done

    if [ "$result_lines" -eq 0 ]; then
        echo "error"
    elif [ "$fail_lines" -gt 0 ]; then
        echo "fail"
    elif [ "$skip_lines" -gt 0 ]; then
        # ENH-126: any skip without fail demotes to skipped (mixed pass+skip)
        echo "skipped"
    else
        echo "pass"
    fi
}
