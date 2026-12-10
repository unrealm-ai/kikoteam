#!/usr/bin/env bash
# Register an operator-started host App Server with the managed Compose mode.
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
case "$(uname -s)" in
  Darwin) host=host.docker.internal; mode() { stat -f '%Lp' "$1"; } ;;
  Linux) host=kiko-local-codex.invalid; mode() { stat -c '%a' "$1"; } ;;
  *) exit 2 ;;
esac
mkdir -p "$dir"
if [[ ! -O $dir || -L $dir || $(mode "$dir") != 700 || $(mode "$file") != 600 || $(wc -c < "$file") -gt 4097 ]]; then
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
printf 'KIKO_LOCAL_CODEX_WS_URL=ws://%s:%s/\nKIKO_LOCAL_CODEX_WS_TOKEN=%s\n' "$host" "$port" "$token" > "$tmp"
case "$(uname -s)" in
  Darwin) /bin/mv -f -h "$tmp" "$dir/app-server.env" ;;
  Linux) /bin/mv -f -T -- "$tmp" "$dir/app-server.env" ;;
  *) exit 2 ;;
esac
