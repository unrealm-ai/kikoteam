#!/bin/bash
# Container supervisor: Pi shares neither credentials nor readiness with API Codex.
set -euo pipefail
umask 077
scratch=
codex_pid=
engine_pid=

cleanup() {
  trap - TERM INT
  # Let Engine drain its current turns before closing their App Server.
  if [ -n "$engine_pid" ]; then kill "$engine_pid" 2>/dev/null || true; fi
  if [ -n "$engine_pid" ]; then wait "$engine_pid" 2>/dev/null || true; fi
  if [ -n "$codex_pid" ]; then kill "$codex_pid" 2>/dev/null || true; fi
  if [ -n "$codex_pid" ]; then wait "$codex_pid" 2>/dev/null || true; fi
  if [ -n "$scratch" ]; then
    rm -f -- "$scratch/capability"
    rmdir -- "$scratch" || true
  fi
}
trap cleanup EXIT
trap 'exit 0' TERM INT

private_dir() {
  [ -d "$1" ] && [ ! -L "$1" ] && [ -O "$1" ] &&
    [ "$(stat -c '%a' -- "$1" 2>/dev/null)" = 700 ]
}

install_managed_config() {
  local config="$1/config.toml" pending
  # Never accept or overwrite an operator's arbitrary Codex config. History
  # lives in this persistent home, but its managed config is reproducible.
  if [ -e "$config" ] || [ -L "$config" ]; then
    [ -f "$config" ] && [ ! -L "$config" ] && [ -O "$config" ] &&
      [ "$(stat -c '%a' -- "$config" 2>/dev/null)" = 600 ] &&
      [ "$(head -n 1 -- "$config")" = '# KIKO managed Codex App Server config' ] || return 1
  fi
  pending=$(mktemp -- "$1/.kiko-config.XXXXXXXX") || return 1
  if ! cat /opt/kikoteam/agent-engine/scripts/codex-app-server.toml >"$pending" || ! mv -fT -- "$pending" "$config"; then
    rm -f -- "$pending"
    return 1
  fi
}

start_managed_codex() {
  # The supplied URL is operator-managed. Never start a second App Server
  # or replace credentials for that connection, even if config is incomplete.
  if [ "${KIKO_CODEX_API_AUTOSTART:-1}" != 1 ] || [ -n "${KIKO_RESPONSES_CODEX_WS_URL:-}" ]; then return 0; fi
  if [ -n "${KIKO_RESPONSES_CODEX_WS_TOKEN:-}${KIKO_RESPONSES_CODEX_WS_TOKEN_FILE:-}" ]; then return 1; fi
  command -v codex >/dev/null || return 1
  local root=${KIKO_CODEX_API_STATE_ROOT:-/var/lib/kiko/codex-api}
  [[ "$root" == /* && -d "$root" && ! -L "$root" ]] || return 1
  local state="$root"
  if ! private_dir "$root"; then
    [ "$(stat -c '%a:%u' -- "$root" 2>/dev/null)" = 1777:0 ] || return 1
    state="$root/$(id -u)"
    mkdir -m 700 -- "$state" 2>/dev/null || private_dir "$state" || return 1
  fi
  # The sticky volume root allows arbitrary Compose UIDs without making
  # their respective Codex homes world-readable or sharing login state.
  private_dir "$state" || return 1
  local home="$state/process-home"
  mkdir -m 700 -- "$home" 2>/dev/null || private_dir "$home" || return 1
  private_dir "$home" || return 1
  [ ! -e "$state/auth.json" ] && [ ! -L "$state/auth.json" ] || return 1
  install_managed_config "$state" || return 1

  scratch=$(mktemp -d -- "${TMPDIR:-/tmp}/kiko-codex-api.XXXXXXXX") || return 1
  node -e 'process.stdout.write(require("node:crypto").randomBytes(32).toString("hex") + "\n")' >"$scratch/capability" || return 1

  (
    cd -- "$home" || exit 1
    # App Server sees neither container service secrets nor user provider
    # credentials through the environment. Engine supplies authorized model
    # access on each actual CX call.
    env -i HOME="$home" CODEX_HOME="$state" PATH="$PATH" \
      "${codex_ca_env[@]}" codex app-server --strict-config --listen ws://127.0.0.1:4187 \
      --ws-auth capability-token --ws-token-file "$scratch/capability" >/dev/null 2>&1 &
    child=$!
    trap 'kill "$child" 2>/dev/null || true; wait "$child" 2>/dev/null || true; exit 0' TERM INT
    if wait "$child"; then status=0; else status=$?; fi
    printf 'Optional Responses Codex App Server exited (status %s); Engine remains available\n' "$status" >&2
  ) &
  codex_pid=$!
  export KIKO_RESPONSES_CODEX_WS_URL=ws://127.0.0.1:4187/
  # Pass the path, not the generated capability, in the Engine environment.
  export KIKO_RESPONSES_CODEX_WS_TOKEN_FILE="$scratch/capability"
}

codex_ca_env=()
for key in SSL_CERT_FILE SSL_CERT_DIR NODE_EXTRA_CA_CERTS; do
  if [ -n "${!key:-}" ]; then codex_ca_env+=("$key=${!key}"); fi
done
if ! start_managed_codex; then
  printf 'Optional Responses Codex App Server could not be configured; Engine remains available\n' >&2
fi
if [ -n "${KIKO_RESPONSES_CODEX_WS_URL:-}" ]; then
  export KIKO_CODEX_MCP_BRIDGE_LISTEN=${KIKO_CODEX_MCP_BRIDGE_LISTEN:-127.0.0.1:4188}
  export KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN=${KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN:-http://127.0.0.1:4188}
fi

/opt/kikoteam/agent-engine/bin/agent-engine "$@" &
engine_pid=$!
wait "$engine_pid"
