#!/bin/sh

# Entrypoint for the loom container. Runs as PID 1 so it can reap the child
# processes agents spawn, and forwards shutdown signals to loom.

cleanup() {
    echo "[entrypoint] Shutting down..."
    if [ -n "$LOOM_PID" ]; then
        kill "$LOOM_PID" 2>/dev/null
        wait "$LOOM_PID" 2>/dev/null
    fi
    exit 0
}

trap cleanup TERM INT QUIT

# Start loom in background (not exec) so this shell stays PID 1 and reaps children
cd /app
/app/loom "$@" &
LOOM_PID=$!
echo "[entrypoint] Loom started (PID $LOOM_PID)"

wait "$LOOM_PID"
LOOM_EXIT=$?
echo "[entrypoint] Loom exited with code $LOOM_EXIT"
exit $LOOM_EXIT
