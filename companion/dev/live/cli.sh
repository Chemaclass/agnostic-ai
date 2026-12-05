#!/bin/sh
# Runs the agnostic-ai under test with the run's throwaway env.
. "$(dirname "$0")/env.sh" || exit 1
exec "$AGNOSTIC_AI_BIN" "$@"
