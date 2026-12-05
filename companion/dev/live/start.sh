#!/bin/sh
# Starts the harness in the background under the run's throwaway env and
# waits until it answers.
here=$(cd "$(dirname "$0")" && pwd)
. "$here/env.sh" || exit 1
cd "$TMPDIR" || exit 1
"$COMPANION_LIVE_DIR/bin/companion-live" >>"$COMPANION_LIVE_DIR/state/harness.log" 2>&1 &
pid=$!
echo "$pid $COMPANION_LIVE_DIR/bin/companion-live" >>"$E2ELIVE_PIDS"
exec node "$here/wait-ready.mjs" "$pid"
