#!/bin/sh
set -eu
umask 077
mkdir -p "$XDG_RUNTIME_DIR"
if [ -z "${KIKO_SANDBOX_IMAGE:-}" ]; then
    ref=localhost/kikoteam/sandbox:$(cat /opt/kikoteam/sandbox.digest)
    if ! podman image exists "$ref"; then
        podman import --change 'ENV NODE_PATH=/opt/kikoteam/agent-engine/node_modules' /opt/kikoteam/sandbox.tar.gz "$ref" >/dev/null
    fi
    export KIKO_SANDBOX_IMAGE="$ref"
fi
exec /opt/kikoteam/agent-engine/bin/agent-engine "$@"
