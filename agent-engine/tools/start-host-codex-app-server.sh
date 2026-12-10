#!/bin/bash
# Start KIKO's dedicated host App Server without moving a personal Codex home.
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd -P)
root=${KIKO_LOCAL_CODEX_DATA_ROOT:-"$HOME/.kiko-codex"}
host_os=$(uname -s)
case "$host_os" in
  Darwin) marker='# KIKO managed Mac Codex App Server config' ;;
  Linux) marker='# KIKO managed Linux Codex App Server config' ;;
  *) echo 'Managed local Codex requires macOS or Linux' >&2; exit 2 ;;
esac
# Use the same saved login as an ordinary terminal invocation, not an
# injected API key and not the KIKO-specific configuration/home.
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN CODEX_API_KEY CODEX_ACCESS_TOKEN KIKO_MODEL_KEY
native_home=${CODEX_HOME:-"$HOME/.codex"}
case "$native_home" in
  '~') native_home=$HOME ;;
  '~/'*) native_home=$HOME/${native_home#\~/} ;;
esac

auth_unavailable() { printf '%s\n' "$1" >&2; exit 22; }
native_auth_file() {
  # Codex 0.174 resolves auth.json symlinks for atomic writes and shares
  # the target's auth.json.lock; older implementations can split identity.
  local version info home source
  version=$(codex --version) || auth_unavailable 'Could not determine the host Codex version.'
  [[ "$version" =~ ^codex-cli\ ([0-9]{1,3})\.([0-9]{1,4})\.[0-9]{1,4}$ ]] ||
    auth_unavailable 'Use Codex CLI 0.174 or newer to reuse the native login.'
  (( 10#${BASH_REMATCH[1]} > 0 || 10#${BASH_REMATCH[2]} >= 174 )) ||
    auth_unavailable 'Use Codex CLI 0.174 or newer to reuse the native login.'
  [[ "$native_home" == /* ]] && home=$(cd -- "$native_home" && pwd -P) &&
    [[ "$home" != / && -O "$home" ]] ||
    auth_unavailable 'The native Codex home is not an owner-controlled absolute directory.'
  # Do not pick an old file if the native configuration prefers a keyring.
  if [[ -e "$home/config.toml" ]]; then
    LC_ALL=C awk '
      /^[[:space:]]*#/ { next }
      /^[[:space:]]*["\047]?cli_auth_credentials_store["\047]?[[:space:]]*=/ {
        if ($0 !~ /= *("file"|\047file\047)[[:space:]]*(#.*)?$/) exit 1
      }' "$home/config.toml" ||
      auth_unavailable 'The native Codex credential store is not an explicit or default file store.'
  fi
  source=$home/auth.json
  [[ ! -L "$source" && -f "$source" && -O "$source" ]] ||
    auth_unavailable 'No reusable native Codex credential file; do not log in a second time.'
  case "$host_os" in
    Darwin) info=$(stat -f '%u:%Lp:%l' "$source") ;;
    Linux) info=$(stat -c '%u:%a:%h' "$source") ;;
  esac
  [[ "$info" == "$(id -u):600:1" ]] ||
    auth_unavailable 'The native Codex credential file must be owner-only and not hard-linked.'
  printf '%s\n' "$source"
}

case "${1:-}" in
  login)
    [[ $# == 1 ]] || exit 2
    exec codex login
    ;;
  login-status)
    [[ $# == 1 ]] || exit 2
    result=0
    status=$(codex login status 2>&1) || result=$?
    if (( result != 0 )); then
      [[ "$status" == 'Not logged in' ]] && exit 20
      echo 'The native Codex login status could not be verified.' >&2
      exit 2
    fi
    native_auth_file >/dev/null
    exit 0
    ;;
  start)
    shift
    if [[ $# != 2 || ! "$1" =~ ^[0-9]{1,5}$ || ! -f "$2" || ! -r "$2" || -L "$2" ]]; then
      echo "Usage: $0 start PORT CAPABILITY_TOKEN_FILE" >&2
      exit 2
    fi
    ;;
  *) echo "Usage: $0 login | login-status | start PORT CAPABILITY_TOKEN_FILE" >&2; exit 2 ;;
esac

auth_source=$(native_auth_file)
token_file="$(cd "$(dirname "$2")" && pwd -P)/$(basename "$2")"
case "$root" in
  '~') root=$HOME ;;
  '~/'*) root=$HOME/${root#\~/} ;;
esac
[[ "$root" == /* && "$root" != / ]] || { echo "Set an absolute KIKO_LOCAL_CODEX_DATA_ROOT" >&2; exit 2; }
mkdir -p "$root"
root=${root%/}
[[ ! -L "$root" ]] || { echo "KIKO data root must not be a symlink" >&2; exit 2; }
private_dir() {
  [[ -d "$1" && ! -L "$1" && -O "$1" && -n "$(find "$1" -prune -perm 700 -print)" ]]
}
private_dir "$root" || { echo "Host Codex data root must be a private directory" >&2; exit 2; }
for dir in "$root/workspaces" "$root/codex" "$root/codex/process-home"; do
  mkdir -m 700 "$dir" 2>/dev/null || private_dir "$dir" || { echo "Unsafe Codex state directory" >&2; exit 2; }
done
export CODEX_HOME="$root/codex"
managed_home=$(cd "$CODEX_HOME" && pwd -P)
[[ "${auth_source%/*}" != "$managed_home" ]] ||
  auth_unavailable 'Native and managed Codex homes cannot be the same directory.'
config="$CODEX_HOME/config.toml"
auth_link="$CODEX_HOME/auth.json"
[[ ! -L "$config" ]] || { echo "Unsafe Codex state file" >&2; exit 2; }
if [[ -e "$config" ]]; then
  [[ -f "$config" && -O "$config" && "$(head -n 1 "$config")" == "$marker" ]] ||
    { echo "Refusing to replace a non-KIKO Codex config" >&2; exit 2; }
fi
# Only this one file is shared. The managed Codex home is not mounted in
# Backend, Engine or Runner. The native CLI handles refresh and locking.
if [[ -L "$auth_link" ]]; then
  [[ "$(readlink "$auth_link")" == "$auth_source" ]] ||
    auth_unavailable 'The KIKO auth link points to a different Codex home.'
elif [[ -e "$auth_link" ]]; then
  auth_unavailable 'Refusing to overwrite a separate KIKO credential file.'
else
  ln -s -- "$auth_source" "$auth_link"
fi
pending=$(mktemp "$CODEX_HOME/.kiko-config.XXXXXXXX")
trap 'rm -f "$pending"' EXIT
{
  printf '%s\n' "$marker"
  sed -e '1d' "$here/../scripts/codex-app-server.toml"
} > "$pending"
mv -f "$pending" "$config"
export HOME="$CODEX_HOME/process-home"
if [[ "$host_os" == Linux ]]; then
  unset XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME
fi
bind=127.0.0.1
if [[ "$host_os" == Linux ]]; then
  bind=$(/bin/sh "$here/local-codex-linux-network.sh" bind "$root") || exit 2
fi
cd "$HOME"
exec codex app-server --strict-config --listen "ws://$bind:$1" --ws-auth capability-token --ws-token-file "$token_file"
