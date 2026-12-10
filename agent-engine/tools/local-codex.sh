#!/bin/bash
# Start only the host App Server for an installed local KIKO checkout.
set -euo pipefail
umask 077

fail() { printf '%s\n' "$1" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd -P)
checkout=$(cd "$here/../.." && pwd -P)

[[ $# -le 1 ]] || fail 'Usage: local-codex.sh [start|login]'
action=${1:-start}
case "$action" in start|login) ;; *) fail 'Usage: local-codex.sh [start|login]' ;; esac
host_os=$(uname -s)
case "$host_os" in Darwin|Linux) ;; *) fail 'Managed local Codex requires macOS or Linux.' ;; esac
data=$(/bin/sh "$here/local-codex-paths.sh" resolve "$checkout")
export KIKO_LOCAL_CODEX_DATA_ROOT="$data"
command -v codex >/dev/null 2>&1 || { printf '%s\n' 'Install the Codex CLI on this host first.' >&2; exit 21; }
server=$here/start-host-codex-app-server.sh

if [[ "$action" == login ]]; then
    "$server" login
    rmdir "$data/activation/login-required" 2>/dev/null || :
    exit 0
fi

port=${KIKO_LOCAL_CODEX_APP_SERVER_PORT:-4186}
[[ "$port" =~ ^[1-9][0-9]{0,4}$ && "$port" -ge 1024 && "$port" -le 65535 ]] ||
    fail 'The local Codex App Server port must be between 1024 and 65535.'
command -v curl >/dev/null 2>&1 && command -v lsof >/dev/null 2>&1 ||
    fail 'curl and lsof are required to check the host App Server.'

bind=127.0.0.1
if [[ "$host_os" == Linux ]]; then
    bind=$(/bin/sh "$here/local-codex-linux-network.sh" bind "$data") ||
        fail 'The Linux Codex private Docker bridge is unavailable. Start KIKO normally to prepare it.'
fi

run=$data/.host-app-server
if ! mkdir -m 700 "$run" 2>/dev/null; then
    [[ -d "$run" && ! -L "$run" && -O "$run" && -f "$run/pid" && ! -L "$run/pid" ]] ||
        fail 'Local Codex is already starting or its run state needs attention.'
    recover=$data/.host-app-server-recovery
    (
        mkdir -m 700 "$recover" 2>/dev/null || exit 1
        trap 'rmdir "$recover"' EXIT
        [[ -d "$run" && ! -L "$run" && -f "$run/pid" && ! -L "$run/pid" ]] || exit 1
        old=$(cat "$run/pid")
        [[ "$old" =~ ^([2-9][0-9]*|1[0-9]+)$ ]] && ! kill -0 "$old" 2>/dev/null &&
            ! lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1 || exit 1
        rm -f -- "$run/pid"
        rmdir -- "$run" && mkdir -m 700 "$run"
    ) || fail 'Local Codex is already running or its port is in use.'
fi
printf '%s\n' "$$" > "$run/pid"
offer=$data/connection/app-server.env
child=
owned_group=
published=no
cleanup() {
    trap '' INT TERM HUP
    if [[ "$published" == yes ]]; then
        rm -f -- "$offer"
    fi
    if [[ -n "$owned_group" ]]; then
        # npm-style launchers do not necessarily forward signals. Stop the
        # dedicated job, not just its wrapper or any process found by port.
        if kill -TERM -- "-$owned_group" 2>/dev/null; then
            local attempt
            for attempt in 1 2 3 4 5; do
                if ! kill -0 -- "-$owned_group" 2>/dev/null; then
                    owned_group=
                    break
                fi
                sleep 0.2
            done
            if [[ -n "$owned_group" ]]; then
                kill -KILL -- "-$owned_group" 2>/dev/null || :
            fi
        fi
    elif [[ -n "$child" ]]; then
        kill -TERM "$child" 2>/dev/null || :
    fi
    if [[ -n "$child" ]]; then
        wait "$child" 2>/dev/null || :
    fi
    rm -f -- "$run/pid"
    rmdir -- "$run"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# Do not send credentials or publish an offer for an unrelated listener.
if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
    fail 'The local Codex App Server port is in use. Stop the existing listener or choose another port.'
fi
# If the last terminal was forcibly killed, its offer may outlive its server.
# With the selected port free and this launch locked, retire that stale offer
# until this child takes the listener and reports ready again.
rm -f -- "$offer"
capability=$data/app-server.capability

# Give the command and its descendants their own process group even when
# the launcher runs noninteractively. The installed CLI may be an npm shim.
start_job() {
    local pgid
    set -m
    "$server" "$@" >/dev/null 2>&1 &
    child=$!
    set +m
    if pgid=$(ps -p "$child" -o pgid=); then
        [[ "${pgid//[[:space:]]/}" == "$child" ]] || fail 'Could not isolate the host Codex process.'
        owned_group=$child
    fi
}

# A locked keyring or unresponsive CLI must not wedge the watcher or cause
# an interactive login. The explicit login command remains separate.
start_job login-status
login_deadline=$((SECONDS + 4))
while kill -0 "$child" 2>/dev/null; do
    (( SECONDS < login_deadline )) || fail 'The host Codex login check did not respond.'
    sleep 0.2
done
login_result=0
wait "$child" || login_result=$?
child=
owned_group=
case "$login_result" in
    0) ;;
    20) printf '%s\n' 'The host Codex CLI is not signed in. Run codex login in your terminal, then retry.' >&2; exit 20 ;;
    22) printf '%s\n' 'The host Codex CLI is signed in but its login cannot be shared safely. A second login is not needed.' >&2; exit 22 ;;
    *) fail 'The native Codex login check failed; check host CLI configuration.' ;;
esac
start_job start "$port" "$capability"
[[ -n "$owned_group" ]] || fail 'The host App Server exited during startup.'
printf '%s\n' 'Codex login check passed; waiting for the owned App Server listener.' >&2

is_own_listener() {
    local pid=$1 info parent pgid
    # Verify the listener is in the dedicated group and trace its actual
    # parent chain back to our live launch job. Never adopt a listener by port.
    while [[ "$pid" =~ ^[1-9][0-9]*$ && "$pid" != 1 ]]; do
        info=$(ps -p "$pid" -o ppid= -o pgid=) || return 1
        read -r parent pgid <<< "$info" || return 1
        [[ "$pgid" == "$owned_group" ]] || return 1
        if [[ "$pid" == "$child" ]]; then
            [[ "$parent" == "$$" ]]
            return
        fi
        [[ "$parent" != "$pid" ]] || return 1
        pid=$parent
    done
    return 1
}

own_listeners() {
    local listeners row pid= found=no
    listeners=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN -Fpn 2>/dev/null) || return 1
    while IFS= read -r row; do
        case "$row" in
            p*) pid=${row#p} ;;
            n*)
                [[ "$row" == "n$bind:$port" ]] && is_own_listener "$pid" || return 1
                found=yes
                printf '%s\n' "$pid"
                ;;
        esac
    done <<< "$listeners"
    [[ "$found" == yes ]]
}

deadline=$((SECONDS + 15))
stage=owned-listener
reported_listener=no
while (( SECONDS < deadline )) && kill -0 "$child" 2>/dev/null; do
    stage=owned-listener
    if listeners=$(own_listeners) &&
        {
            if [[ "$reported_listener" == no ]]; then
                printf '%s\n' 'Owned App Server listener found; checking readiness.' >&2
                reported_listener=yes
            fi
            stage=readiness
            status=$(curl -q -fsS --max-time 1 --noproxy '*' -o /dev/null -w '%{http_code}' "http://$bind:$port/readyz" 2>/dev/null)
        } &&
        [[ "$status" == 200 || "$status" == 204 ]] &&
        { stage=listener-recheck; listeners_after=$(own_listeners); } && [[ "$listeners_after" == "$listeners" ]]; then
        "$here/publish-local-codex-connection.sh" "$data/connection" "$port" "$capability"
        published=yes
        printf '%s\n' 'Local Codex is ready.'
        status=0
        wait "$child" || status=$?
        exit "$status"
    fi
    sleep 0.2
done
if ! kill -0 "$child" 2>/dev/null; then
    code=0
    wait "$child" || code=$?
    fail "The host App Server exited during startup (exit $code)."
fi
fail "The host App Server did not become ready (stage: $stage). Check the CLI and private listener."
