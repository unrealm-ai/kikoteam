#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
if [ "${1:-}" = codex ]; then
    shift
    exec /bin/bash "$root/agent-engine/tools/local-codex.sh" "$@"
fi
exec /bin/sh "$root/tools/local-launcher.sh" "$@"
