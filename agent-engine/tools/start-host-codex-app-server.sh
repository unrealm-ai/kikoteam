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
# Host history is not mounted in Engine. Use an OS credential store on both
# hosts, never another Codex Home or a file containing account credentials.
for file in "$CODEX_HOME/auth.json" "$CODEX_HOME/config.toml"; do
  [[ ! -L "$file" ]] || { echo "Unsafe Codex state file" >&2; exit 2; }
done
[[ ! -e "$CODEX_HOME/auth.json" ]] ||
  { echo 'File-based credentials are not allowed in the managed Codex data root' >&2; exit 2; }
config="$CODEX_HOME/config.toml"
if [[ -e "$config" ]]; then
  [[ -f "$config" && -O "$config" && "$(head -n 1 "$config")" == "$marker" ]] ||
    { echo "Refusing to replace a non-KIKO Codex config" >&2; exit 2; }
fi
pending=$(mktemp "$CODEX_HOME/.kiko-config.XXXXXXXX")
trap 'rm -f "$pending"' EXIT
{
  printf '%s\n' "$marker"
  sed -e '1d' -e 's/^cli_auth_credentials_store = "file"$/cli_auth_credentials_store = "keyring"/' "$here/../scripts/codex-app-server.toml"
} > "$pending"
mv -f "$pending" "$config"
export HOME="$CODEX_HOME/process-home"
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN CODEX_API_KEY KIKO_MODEL_KEY
if [[ "$host_os" == Linux ]]; then
  unset XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME
fi
case "${1:-}" in
  login)
    shift
    [[ $# == 0 ]] || exit 2
    exec codex login
    ;;
  login-status)
    shift
    [[ $# == 0 ]] || exit 2
    exec codex login status
    ;;
  start)
    shift
    if [[ $# != 2 || ! "$1" =~ ^[0-9]{1,5}$ || ! -f "$2" || ! -r "$2" || -L "$2" ]]; then
      echo "Usage: $0 start PORT CAPABILITY_TOKEN_FILE" >&2
      exit 2
    fi
    token_file="$(cd "$(dirname "$2")" && pwd -P)/$(basename "$2")"
    bind=127.0.0.1
    if [[ "$host_os" == Linux ]]; then
      bind=$(/bin/sh "$here/local-codex-linux-network.sh" bind "$root") || exit 2
    fi
    cd "$HOME"
    exec codex app-server --strict-config --listen "ws://$bind:$1" --ws-auth capability-token --ws-token-file "$token_file"
    ;;
  *) echo "Usage: $0 login | login-status | start PORT CAPABILITY_TOKEN_FILE" >&2; exit 2 ;;
esac
