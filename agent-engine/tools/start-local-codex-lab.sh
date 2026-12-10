#!/bin/bash
set -euo pipefail
umask 077
d="$1"; repo="$2"
pg="${KIKO_LAB_PG_BIN:-$(dirname "$(command -v pg_ctl)")}"
hub="${KIKO_LAB_HUB_BINARY:-$d/hub}"
web="${KIKO_LAB_WEB_DIR:-$repo/web/dist}"
codex="${KIKO_LAB_CODEX_BINARY:-/usr/local/bin/codex}"
case "$d" in /private/tmp/kiko-engine-codex-lab.*|/tmp/kiko-engine-codex-lab.*) ;; *) echo "Expected private disposable lab directory in /tmp" >&2;exit 1;;esac
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN CODEX_API_KEY KIKO_MODEL_KEY
cd "$repo"
mkdir -p "$d"/{local-storage/codex,work,home,ctx,temp} sandbox-runner/bin
ln -sf "$d/runner" sandbox-runner/bin/sandbox-runner
export KIKO_AUTH_SECRET="$(openssl rand -hex 32)" KIKO_HUB_TOKEN="$(openssl rand -hex 32)" KIKO_ENGINE_TOKEN="$(openssl rand -hex 32)"
array=($(python3 - <<'PY'
import socket
socks=[]
for i in range(6):
 s=socket.socket();s.bind(('127.0.0.1',0));socks.append(s)
print(' '.join(str(s.getsockname()[1]) for s in socks))
PY
))
export DATABASE_URL="postgres://postgres@127.0.0.1:${array[0]}/postgres?sslmode=disable"
export KIKO_PUBLIC_ORIGIN="http://localhost:${array[1]}" KIKO_HTTP_ADDRESS="127.0.0.1:${array[1]}" KIKO_WEB_DIR="$web" KIKO_MODEL_PROXY_ORIGIN="http://localhost:${array[1]}"
export KIKO_HUB_CONTROL_URL="http://127.0.0.1:${array[3]}" KIKO_BACKEND_URL="$KIKO_PUBLIC_ORIGIN" KIKO_REPO_ROOT="$repo" KIKO_STORAGE_LOCAL_ROOT="$d/storage"
export KIKO_LOCAL_CODEX_DATA_ROOT="$d/local-storage"
export KIKO_CONTEXT_ROOT="$d/ctx" KIKO_RUNTIME_TEMP_ROOT="$d/temp" KIKO_ENGINE_IDLE_TIMEOUT=25s KIKO_ENGINE_ADDRESS=127.0.0.1:0
export KIKO_LOCAL_CODEX_WS_URL="ws://127.0.0.1:${array[4]}/"
export KIKO_LOCAL_CODEX_WS_TOKEN="$(openssl rand -hex 32)"
export KIKO_LOCAL_CODEX_CONNECTION_DIR="$d/codex-connection"
mkdir -p "$KIKO_LOCAL_CODEX_CONNECTION_DIR"
printf 'KIKO_LOCAL_CODEX_WS_URL=%s\nKIKO_LOCAL_CODEX_WS_TOKEN=%s\n' "$KIKO_LOCAL_CODEX_WS_URL" "$KIKO_LOCAL_CODEX_WS_TOKEN" > "$KIKO_LOCAL_CODEX_CONNECTION_DIR/app-server.env"
export KIKO_CODEX_MCP_BRIDGE_LISTEN="127.0.0.1:${array[5]}"
export KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN="http://$KIKO_CODEX_MCP_BRIDGE_LISTEN"
printf '%s\n' "$KIKO_LOCAL_CODEX_WS_TOKEN" > "$d/capability"
printf '%s\n' "$KIKO_PUBLIC_ORIGIN" > "$d/base"
printf '%s\n' "$DATABASE_URL" > "$d/dsn"
pids=()
cleanup(){
 for p in "${pids[@]}";do kill "$p" 2>/dev/null || true;done
 for p in "${pids[@]}";do wait "$p" 2>/dev/null || true;done
 "$pg/pg_ctl" -D "$d/pg" -w -m fast stop >/dev/null 2>&1 || true
 rm -f "$d/local-storage/codex/auth.json" "$d/capability"
 rm -rf "$KIKO_LOCAL_CODEX_CONNECTION_DIR"
}
trap cleanup EXIT
trap 'exit 0' TERM INT
cp "$HOME/.codex/auth.json" "$d/local-storage/codex/auth.json"
chmod 600 "$d/local-storage/codex/auth.json"
install -m 600 "$repo/agent-engine/scripts/codex-app-server.toml" "$d/local-storage/codex/config.toml"
(cd "$d/work"; exec env -i HOME="$d/home" CODEX_HOME="$d/local-storage/codex" PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin "$codex" app-server --strict-config --listen "ws://127.0.0.1:${array[4]}" --ws-auth capability-token --ws-token-file "$d/capability") >"$d/codex.log" 2>&1 & pids+=("$!")
if [ ! -f "$d/pg/PG_VERSION" ];then "$pg/initdb" -D "$d/pg" -U postgres -A trust --no-locale > "$d/pg-init.log";fi
"$pg/pg_ctl" -D "$d/pg" -l "$d/pg.log" -o "-h 127.0.0.1 -p ${array[0]} -k $d" -w start
"$d/backend" >"$d/backend.log" 2>&1 & pids+=("$!")
for i in $(seq 1 35);do curl -fsS --max-time 2 "$KIKO_PUBLIC_ORIGIN/healthz" >/dev/null 2>&1 && break;sleep .3;done
EVENT_HUB_DATABASE_URL="$DATABASE_URL" EVENT_HUB_HEALTH_ADDR="127.0.0.1:${array[2]}" EVENT_HUB_BACKEND_URL="$KIKO_PUBLIC_ORIGIN" EVENT_HUB_CONTROL_ADDR="127.0.0.1:${array[3]}" "$hub" >"$d/hub.log" 2>&1 & pids+=("$!")
for i in $(seq 1 100);do if curl -fsS --max-time 2 "http://127.0.0.1:${array[2]}/readyz" >/dev/null 2>&1;then break;fi;sleep .3;done
curl -fsS --max-time 3 "http://127.0.0.1:${array[2]}/readyz"
"$d/engine" >"$d/engine.log" 2>&1 & pids+=("$!")
printf "%s\n" "${pids[3]}" > "$d/engine.pid"
touch "$d/ready"
echo "KIKO LAB READY $KIKO_PUBLIC_ORIGIN"
deadline=$((SECONDS + 1200))
while [ ! -f "$d/stop" ] && [ "$SECONDS" -lt "$deadline" ];do
 if [ -f "$d/restart-engine" ]; then
  rm "$d/restart-engine"
  j=3
  kill "${pids[$j]}" 2>/dev/null || true
  wait "${pids[$j]}" 2>/dev/null || true
  "$d/engine" >>"$d/engine.log" 2>&1 &
  pids[$j]=$!
  printf "%s\n" "${pids[$j]}" > "$d/engine.pid"
 fi
 sleep 1
done
