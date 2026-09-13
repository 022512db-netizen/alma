#!/bin/sh
# Test-only receiver: verifies env survived the actual RTK child process.
[ "${TASK_LABEL:-}" = 'self-fixture' ] || exit 91
[ -n "${ALMA_RTK_TEST_RECEIPT:-}" ] || exit 92
printf '%s\n' "$TASK_LABEL" > "$ALMA_RTK_TEST_RECEIPT"
exec /usr/bin/git "$@"
