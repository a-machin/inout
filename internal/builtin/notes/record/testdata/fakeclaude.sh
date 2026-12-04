#!/bin/bash
# Stands in for claude in the record's tests. It records what it was given in
# $FAKE_DIR (argv NUL-separated, stdin, the environment it cares about and its
# folder), sleeps $FAKE_SLEEP seconds if set, prints $FAKE_REPLY and exits with
# $FAKE_EXIT.
printf '%s\0' "$@" > "$FAKE_DIR/argv"
cat > "$FAKE_DIR/stdin"
{
	printf 'INOUT_TAB_ID=[%s]\n' "${INOUT_TAB_ID-unset}"
	printf 'INOUT_SOCKET=[%s]\n' "${INOUT_SOCKET-unset}"
	printf 'FLOATTERM_TAB_ID=[%s]\n' "${FLOATTERM_TAB_ID-unset}"
	printf 'PWD=[%s]\n' "$(pwd -P)"
} > "$FAKE_DIR/env"
if [ -n "$FAKE_SLEEP" ]; then
	sleep "$FAKE_SLEEP"
fi
printf '%s' "$FAKE_REPLY"
if [ -n "$FAKE_STDERR" ]; then
	printf '%s' "$FAKE_STDERR" >&2
fi
exit "${FAKE_EXIT:-0}"
