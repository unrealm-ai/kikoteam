#!/bin/sh
# Local-only host adapter. The bind-mounted mailbox carries fixed empty
# markers; never interpret their contents as arguments or commands.
set -eu
umask 077
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
state=$root/.kiko-local
mail=$state/xhs-activation
lock=$state/xhs-watcher.lock

private_dir() {
    [ -d "$1" ] && [ ! -L "$1" ] || return 1
    meta=$(stat -f '%Lp %u' "$1" 2>/dev/null) ||
        meta=$(stat -c '%a %u' "$1" 2>/dev/null) || return 1
    [ "$meta" = "700 $(id -u)" ]
}
regular() { [ -f "$1" ] && [ ! -L "$1" ]; }
# mkdir/rmdir never follow a symlink in the last path component.
mark() { mkdir -m 700 "$mail/$1" 2>/dev/null; }
clear_mark() { rmdir "$mail/$1" 2>/dev/null || :; }
fresh_request() {
    regular "$mail/requested" && [ ! -s "$mail/requested" ] || return 1
    mtime=$(stat -f %m "$mail/requested" 2>/dev/null) ||
        mtime=$(stat -c %Y "$mail/requested" 2>/dev/null) || return 1
    case $mtime in ''|*[!0123456789]*) return 1 ;; esac
    age=$(($(date +%s) - mtime))
    [ "$age" -ge 0 ] && [ "$age" -le 120 ]
}

private_dir "$state" && private_dir "$mail" && private_dir "$mail/enabled" || exit 0
if ! mkdir -m 700 "$lock" 2>/dev/null; then
    private_dir "$lock" && regular "$lock/pid" || exit 0
    old=$(cat "$lock/pid")
    case $old in ''|0|1|*[!0123456789]*) exit 0 ;; esac
    if kill -0 "$old" 2>/dev/null; then exit 0; fi
    rm -f "$lock/pid"
    rmdir "$lock" 2>/dev/null || exit 0
    mkdir -m 700 "$lock" 2>/dev/null || exit 0
fi
cleanup() {
    clear_mark starting
    rm -f "$lock/pid"
    rmdir "$lock" || :
}
trap cleanup 0
trap 'exit 0' TERM INT
printf '%s\n' "$$" > "$lock/pid"
clear_mark starting

while private_dir "$mail/enabled"; do
    if fresh_request && mark starting; then
        rm -f "$mail/requested"
        clear_mark failed
        if ! "$root/start.sh" xhs > "$state/xhs-last-start.log" 2>&1; then
            mark failed || :
        fi
        clear_mark starting
    elif regular "$mail/requested" && ! fresh_request; then
        rm -f "$mail/requested"
    fi
    sleep 1
done
