#!/bin/bash
# Local Compose overlay only. The Responses App Server has its own state and
# starts without a login or API key; KIKO supplies each selected API key.
set -euo pipefail
umask 077
scratch=$(mktemp -d)
codex_pid=
engine_pid=
cleanup() {
  trap - TERM INT
  if [ -n "$engine_pid" ]; then kill "$engine_pid" 2>/dev/null || true; fi
  if [ -n "$engine_pid" ]; then wait "$engine_pid" 2>/dev/null || true; fi
  if [ -n "$codex_pid" ]; then kill "$codex_pid" 2>/dev/null || true; fi
  if [ -n "$codex_pid" ]; then wait "$codex_pid" 2>/dev/null || true; fi
  rm -f "$scratch/capability"
  rmdir "$scratch"
}
trap cleanup EXIT
trap 'exit 0' TERM INT
printf '%s\n' "${KIKO_RESPONSES_CODEX_WS_TOKEN:?required}" >"$scratch/capability"
env -u OPENAI_API_KEY -u CODEX_API_KEY -u OPENAI_ACCESS_TOKEN codex \
  -c 'features.apps=false' -c 'features.plugins=false' -c 'features.shell_tool=false' \
  -c 'features.unified_exec=false' -c 'features.hooks=false' \
  -c 'mcp_servers={}' -c 'web_search="disabled"' \
  app-server --listen ws://127.0.0.1:4187 --ws-auth capability-token --ws-token-file "$scratch/capability" &
codex_pid=$!
for attempt in $(seq 1 50); do
  kill -0 "$codex_pid" 2>/dev/null || { echo 'Responses Codex App Server exited' >&2; exit 1; }
  if node -e "fetch('http://127.0.0.1:4187/readyz').then(r=>process.exit(r.ok?0:1),()=>process.exit(1))"; then break; fi
  test "$attempt" != 50 || { echo 'Responses Codex App Server is not ready' >&2; exit 1; }
  sleep .2
done
/opt/kikoteam/agent-engine/bin/agent-engine &
engine_pid=$!
wait "$engine_pid"
