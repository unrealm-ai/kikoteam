#!/usr/bin/env bash
# Image acceptance only: no Docker socket, externally reachable ports or social accounts.
set -euo pipefail
[[ "${XHS_IMAGE_ID:-}" =~ ^sha256:[0-9a-f]{64}$ ]]
token=kiko-acceptance-only-xhs-token-not-a-secret
container=$(docker run --detach --network none \
    -e "KIKO_XHS_RUNTIME_TOKEN=$token" \
    -e KIKO_XHS_RUNTIME_LISTEN=127.0.0.1:18160 "$XHS_IMAGE_ID")
cleanup() {
    local status=$?
    trap - EXIT
    if (( status != 0 )); then docker logs --tail 100 "$container" >&2 || true; fi
    docker rm -f "$container" >/dev/null || true
    exit "$status"
}
trap cleanup EXIT

base=http://127.0.0.1:18160
ready=false
for _ in {1..20}; do
    if docker exec "$container" wget -q -T 2 -O /dev/null "$base/healthz"; then
        ready=true
        break
    fi
    sleep 1
done
test "$ready" = true
expect_status() {
    local expected=$1 headers
    shift
    headers=$(docker exec "$container" wget -S -T 2 -O /dev/null "$@" "$base/v1/employees/invalid/account" 2>&1 || true)
    grep -Eq "^[[:space:]]*HTTP/1\\.[01] $expected " <<< "$headers"
}
expect_status 401
expect_status 400 --header "Authorization: Bearer $token"
echo 'Xiaohongshu runtime started from the pinned image; health and API authentication verified.'
