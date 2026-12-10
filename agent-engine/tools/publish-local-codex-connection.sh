#!/usr/bin/env bash
# Register an operator-started Mac App Server with the managed Compose mode.
# Use the same private capability token file supplied to App Server.
set -euo pipefail
umask 077
if [[ $# != 3 ]]; then
  echo "Usage: $0 /absolute/private-connection-dir PORT /absolute/private-app-server-token-file" >&2
  exit 2
fi
dir=$1
port=$2
file=$3
if [[ $dir != /* || $file != /* || ! $port =~ ^[1-9][0-9]{0,4}$ || $port -gt 65535 || ! -O $file || ! -f $file || -L $file ]]; then
  echo "Invalid local Codex deployment source" >&2
  exit 2
fi
mkdir -p "$dir"
if [[ ! -O $dir || -L $dir || $(stat -f '%Lp' "$dir") != 700 || $(stat -f '%Lp' "$file") != 600 || $(wc -c < "$file") -gt 4097 ]]; then
  echo "Use an owner-only connection directory (0700) and token file (0600)" >&2
  exit 2
fi
token=$(< "$file")
if [[ ! $token =~ ^[a-zA-Z0-9_.+/=-]+$ || ${#token} -gt 4096 ]]; then
  echo "Invalid local Codex token format" >&2
  exit 2
fi
tmp=$(mktemp "$dir/.offer.XXXXXXXX")
trap 'rm -f "$tmp"' EXIT
printf 'KIKO_LOCAL_CODEX_WS_URL=ws://host.docker.internal:%s/\nKIKO_LOCAL_CODEX_WS_TOKEN=%s\n' "$port" "$token" > "$tmp"
/bin/mv -f -h "$tmp" "$dir/app-server.env"
