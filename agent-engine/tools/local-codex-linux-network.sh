#!/bin/sh
# Linux native Docker: a private bridge is the only socket address the host CX binds.
set -eu
umask 077

[ "$#" = 2 ] || [ "$#" = 3 ] || exit 2
mode=$1
data=$2
key=${data##*/}
case "$key" in ''|*[!0-9a-f]*) exit 2 ;; esac
[ "${#key}" = 64 ] || exit 2
short=$(printf '%s' "$key" | cut -c1-12)
network=kikoteam-local-cx-$short
bridge=kcx$short
record=$data/linux-bind.ip

private_ipv4() {
    # Do not accept a wildcard, DNS, or an address on a public interface.
    printf '%s\n' "$1" | LC_ALL=C awk -F. '
        NF != 4 { exit 1 }
        { for(i=1;i<=4;i++) if ($i !~ /^[0-9]+$/ || $i > 255) exit 1
          if (!($1==10 || ($1==172 && $2>=16 && $2<=31) || ($1==192 && $2==168))) exit 1
          n++ }
        END { if (n != 1) exit 1 }'
}

own_gateway() {
    private_ipv4 "$1" &&
        ip -4 -o addr show dev "$bridge" | LC_ALL=C awk -v address="$1" '
            $3 == "inet" { split($4, parts,"/"); if (parts[1]==address) found=1 }
            END { exit !found }'
}

case "$mode" in
    prepare)
        [ "$#" = 3 ] || exit 2
        docker=$3
        if [ -n "${DOCKER_CONTEXT:-}" ] || [ -z "${DOCKER_HOST:-}" ]; then
            endpoint=$("$docker" context inspect --format '{{.Endpoints.docker.Host}}') || exit 1
        else
            endpoint=$DOCKER_HOST
        fi
        case "$endpoint" in unix:///*) ;; *) exit 1 ;; esac
        # Preserve a stable network across normal up/down and version updates.
        # An existing name is not enough: verify its owner, driver, and interface.
        created=no
        pending=
        cleanup() {
            if [ -n "$pending" ]; then rm -f -- "$pending"; fi
            if [ "$created" = yes ]; then
                "$docker" network rm "$network" >/dev/null 2>&1 || :
            fi
        }
        trap cleanup 0
        if ! "$docker" network inspect "$network" >/dev/null 2>&1; then
            "$docker" network create --internal --driver bridge \
                --label "io.kiko.local-codex.checkout=$key" \
                --opt "com.docker.network.bridge.name=$bridge" "$network" >/dev/null
            created=yes
        fi
        format='{{.Driver}} {{.Internal}} {{index .Labels "io.kiko.local-codex.checkout"}} {{index .Options "com.docker.network.bridge.name"}}{{range .IPAM.Config}} {{.Gateway}}{{end}}'
        value=$("$docker" network inspect --format "$format" "$network")
        prefix="bridge true $key $bridge "
        case "$value" in "$prefix"*) address=${value#"$prefix"} ;; *) exit 1 ;; esac
        own_gateway "$address" || exit 1
        if [ ! -L "$record" ] && [ -f "$record" ] &&
            [ "$(stat -c '%a %u' "$record")" = "600 $(id -u)" ] && [ "$(cat "$record")" = "$address" ]; then
            :
        else
            pending=$(mktemp "$data/.linux-bind.XXXXXXXX")
            printf '%s\n' "$address" > "$pending"
            mv -f -T -- "$pending" "$record"
        fi
        created=no
        printf '%s %s\n' "$network" "$address"
        ;;
    bind)
        [ "$#" = 2 ] && [ ! -L "$record" ] && [ -f "$record" ] &&
            [ "$(stat -c '%a %u' "$record")" = "600 $(id -u)" ] || exit 1
        address=$(cat "$record")
        own_gateway "$address" || exit 1
        printf '%s\n' "$address"
        ;;
    *) exit 2 ;;
esac
