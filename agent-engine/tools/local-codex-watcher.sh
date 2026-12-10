#!/bin/sh
# Shared host launcher adapter. Start only the fixed host App Server job.
set -eu
umask 077
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
checkout=$(CDPATH= cd -- "$here/../.." && pwd -P)
data=$(/bin/sh "$here/local-codex-paths.sh" resolve "$checkout")
mail=$data/activation
lock=$data/.activation-watcher
child=
ready=no

case "$(uname -s)" in
    Darwin)
        ownership() { stat -f '%Lp %u' "$1"; }
        modified() { stat -f %m "$1"; }
        ;;
    Linux)
        ownership() { stat -c '%a %u' "$1"; }
        modified() { stat -c %Y "$1"; }
        ;;
    *) exit 0 ;;
esac
private_dir() {
    [ -d "$1" ] && [ ! -L "$1" ] && [ "$(ownership "$1")" = "700 $(id -u)" ]
}
regular() { [ -f "$1" ] && [ ! -L "$1" ]; }
clear() { rmdir "$mail/$1" 2>/dev/null || :; }
mark() { mkdir -m 700 "$mail/$1" 2>/dev/null || :; }
fresh_request() {
    regular "$mail/requested" && [ ! -s "$mail/requested" ] || return 1
    mtime=$(modified "$mail/requested" 2>/dev/null) || return 1
    case $mtime in ''|*[!0123456789]*) return 1 ;; esac
    age=$(($(date +%s) - mtime))
    [ "$age" -ge 0 ] && [ "$age" -le 25 ]
}

private_dir "$mail/enabled" || exit 0
if ! mkdir -m 700 "$lock" 2>/dev/null; then
    recover=$data/.activation-watcher-recovery
    (
        mkdir -m 700 "$recover" 2>/dev/null || exit 1
        trap 'rmdir "$recover"' 0
        private_dir "$lock" && regular "$lock/pid" || exit 1
        old=$(cat "$lock/pid")
        case $old in ''|0|1|*[!0123456789]*) exit 1 ;; esac
        if kill -0 "$old" 2>/dev/null; then exit 1; fi
        rm -f "$lock/pid"
        rmdir "$lock" && mkdir -m 700 "$lock"
    ) || exit 0
fi

cleanup() {
    if [ -n "$child" ]; then
        kill -TERM "$child" 2>/dev/null || :
        wait "$child" 2>/dev/null || :
    fi
    clear starting
    rm -f -- "$lock/pid"
    rmdir -- "$lock" || :
}
trap cleanup 0
trap 'exit 0' TERM INT
printf '%s\n' "$$" > "$lock/pid"
clear starting

while private_dir "$mail/enabled"; do
    if [ -n "$child" ] && ! kill -0 "$child" 2>/dev/null; then
        status=0
        wait "$child" || status=$?
        child=
        if [ "$ready" = no ]; then
            case $status in 20) mark login-required ;; 21) mark cli-missing ;; 22) mark auth-not-shareable ;; *) mark failed ;; esac
        fi
        clear starting
    fi
    if [ -n "$child" ]; then
        if regular "$data/connection/app-server.env"; then ready=yes; clear starting; fi
    elif fresh_request; then
        mark starting
        rm -f -- "$mail/requested"
        clear login-required
        clear cli-missing
        clear auth-not-shareable
        clear failed
        ready=no
        /bin/bash "$here/local-codex.sh" start > "$data/last-auto-start.log" 2>&1 &
        child=$!
    elif regular "$mail/requested"; then
        rm -f -- "$mail/requested"
    fi
    sleep 0.2
done
