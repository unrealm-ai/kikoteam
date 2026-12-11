#!/bin/sh
# Compute and check the managed host state for one local KIKO checkout.
set -eu
umask 077

fail() { printf '%s\n' "$1" >&2; exit 2; }

private_mode() {
    [ ! -L "$1" ] || return 1
    meta=$(stat -f '%Lp %u' "$1" 2>/dev/null) ||
        meta=$(stat -c '%a %u' "$1" 2>/dev/null) || return 1
    [ "$meta" = "$2 $(id -u)" ]
}

private_dir() {
    [ -d "$1" ] && private_mode "$1" 700
}

initialize_capability() (
    temp=$(mktemp "$data/.capability.XXXXXXXX")
    trap 'rm -f -- "$temp"' 0
    token=$(LC_ALL=C od -An -v -N 32 -tx1 /dev/urandom | tr -d '[:space:]')
    [ "${#token}" -eq 64 ] || exit 1
    printf '%s\n' "$token" > "$temp"
    # Atomic, no overwrite if another launcher already prepared this checkout.
    ln "$temp" "$capability" 2>/dev/null || :
)

newline='
'
single_line_path() {
    case "$1" in *"$newline"*) return 1 ;; esac
    ! printf '%s' "$1" | LC_ALL=C grep -q '[[:cntrl:]]'
}

physical_path() {
    # Preserve path newlines for validation rather than silently trimming them.
    marked=$(CDPATH= cd -- "$1" && pwd -P && printf '.') || return 1
    path=${marked%"$newline".}
    single_line_path "$path" || return 1
    printf '%s\n' "$path"
}

outside() {
    case "$1/" in "$2/"*) return 1 ;; esac
    case "$2/" in "$1/"*) return 1 ;; esac
}

case "$#:${1:-}" in
    3:prepare|2:resolve|3:resolve) ;;
    *) fail 'Usage: local-codex-paths.sh prepare CHECKOUT STORAGE | resolve CHECKOUT [STORAGE]' ;;
esac
action=$1
case "$2" in /*) ;; *) fail 'The KIKO checkout path must be absolute.' ;; esac
case "${HOME:-}" in /*) ;; *) fail 'The HOME path must be absolute.' ;; esac
checkout=$(physical_path "$2") && home=$(physical_path "$HOME") &&
    [ "$checkout" != / ] && [ "$home" != / ] ||
    fail 'The KIKO checkout and HOME must be ordinary absolute paths.'

if command -v sha256sum >/dev/null 2>&1; then
    hash=$(printf '%s' "$checkout" | sha256sum)
elif command -v openssl >/dev/null 2>&1; then
    hash=$(printf '%s' "$checkout" | openssl dgst -sha256 -r)
elif [ -x /usr/bin/shasum ]; then
    hash=$(printf '%s' "$checkout" | /usr/bin/shasum -a 256)
else
    fail 'A SHA-256 implementation is required to locate managed local Codex state.'
fi
key=${hash%% *}
case "$key" in ''|*[!0123456789abcdef]*) fail 'Invalid checkout key.' ;; esac
[ "${#key}" = 64 ] || fail 'Invalid checkout key.'

base=$home/.kiko-codex
data=$base/checkouts/$key
cwd_root=$base/cwd
outside "$data" "$checkout" || fail 'The Codex data root must be outside the KIKO checkout.'
if [ "$#" = 3 ]; then
    case "$3" in /*) ;; *) fail 'The KIKO storage path must be absolute.' ;; esac
    storage=$(physical_path "$3") || fail 'The KIKO storage directory must be accessible.'
    [ "$storage" != / ] && outside "$data" "$storage" ||
        fail 'The managed Codex data root and KIKO Runner storage must be disjoint.'
fi

for dir in "$base" "$base/checkouts" "$data" "$data/workspaces" "$data/connection" "$data/activation"; do
    if [ "$action" = prepare ] && [ ! -e "$dir" ] && [ ! -L "$dir" ]; then
        mkdir -m 700 "$dir" 2>/dev/null || :
    fi
    private_dir "$dir" ||
        fail 'Managed local Codex directories must be owner-only (0700); run the standard KIKO launcher to prepare them.'
done
if [ "$action" = prepare ]; then
    outside "$cwd_root" "$checkout" && outside "$cwd_root" "$storage" ||
        fail 'The local Codex working directory must be separate from the checkout and Runner storage.'
    if [ ! -e "$cwd_root" ] && [ ! -L "$cwd_root" ]; then
        mkdir -m 700 "$cwd_root" 2>/dev/null || :
    fi
    private_dir "$cwd_root" || fail 'The local Codex working directory must be owner-only (0700).'
fi
capability=$data/app-server.capability
if [ "$action" = prepare ] && [ ! -e "$capability" ] && [ ! -L "$capability" ]; then
    initialize_capability || fail 'Could not prepare the private local Codex capability.'
fi
[ -f "$capability" ] && private_mode "$capability" 600 &&
    [ "$(wc -c < "$capability" | tr -d '[:space:]')" = 65 ] &&
    LC_ALL=C grep -Eq '^[0-9a-f]{64}$' "$capability" ||
    fail 'Managed local Codex capability is missing or invalid; check the private data directory.'
printf '%s\n' "$data"
