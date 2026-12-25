#!/usr/bin/env bash

set +x
set -euo pipefail

umask 077

cd "$(dirname "${BASH_SOURCE[0]}")/.."

image="ghcr.io/openbao/openbao:2.7.4@sha256:6e7c059d654591ae0bc342e9d86d7f8e8c63ecc3353d1b7ea9087da302969908"

runtime="${SWELLFIN_TEST_CONTAINER_RUNTIME:-}"
key="swellfin-integration"
policy="swellfin-integration"

if [[ -z "$runtime" ]]; then
    if command -v podman >/dev/null 2>&1; then
        runtime="podman"
    elif command -v docker >/dev/null 2>&1; then
        runtime="docker"
    else
        echo "Docker or Podman is required" >&2
        exit 1
    fi
fi

case "$runtime" in
    docker|podman) ;;
    *)
        echo "Unsupported container runtime" >&2
        exit 1
        ;;
esac

for dependency in "$runtime" openssl curl go; do
    if ! command -v "$dependency" >/dev/null 2>&1; then
        echo "Missing dependency: $dependency" >&2
        exit 1
    fi
done

workdir="$(mktemp -d)"
container_id=""

cleanup() {
    if [[ -n "$container_id" ]]; then
        "$runtime" rm -f "$container_id" \
            >/dev/null 2>&1 || true
    fi

    rm -rf -- "$workdir"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

fail() {
    echo "$1" >&2
    exit 1
}

export BAO_DEV_ROOT_TOKEN_ID
BAO_DEV_ROOT_TOKEN_ID="$(openssl rand -hex 32)"

export BAO_TOKEN="$BAO_DEV_ROOT_TOKEN_ID"

echo "Starting isolated OpenBao TLS test instance"

container_id="$(
    "$runtime" run \
        --detach \
        --rm \
        --publish 127.0.0.1::8200 \
        --env BAO_DEV_ROOT_TOKEN_ID \
        --entrypoint /usr/bin/bao \
        "$image" \
        server \
        -dev \
        -dev-tls \
        -dev-no-store-token \
        -dev-tls-cert-dir=/tmp \
        -dev-listen-address=0.0.0.0:8200
)"

container_ca=""
ready=false

admin_bao() {
    "$runtime" exec \
        -i \
        --env BAO_ADDR=https://127.0.0.1:8200 \
        --env "BAO_CACERT=$container_ca" \
        --env BAO_TOKEN \
        "$container_id" \
        /usr/bin/bao "$@"
}

echo "Waiting for OpenBao"

for ((attempt=1; attempt<=60; attempt++)); do
    container_ca="$(
        "$runtime" exec "$container_id" sh -c '
            for file in /tmp/*ca*.pem /tmp/*ca*.crt; do
                if [ -f "$file" ]; then
                    printf "%s\n" "$file"
                fi
            done
        ' 2>/dev/null || true
    )"

    if [[ -n "$container_ca" &&
          "$container_ca" != *$'\n'* ]]; then
        if admin_bao status >/dev/null 2>&1; then
            ready=true
            break
        fi
    fi

    sleep 1
done

if [[ "$ready" != true ]]; then
    fail "OpenBao TLS instance did not become ready"
fi

"$runtime" exec "$container_id" \
    cat "$container_ca" > "$workdir/ca.pem"

openssl x509 \
    -in "$workdir/ca.pem" \
    -noout >/dev/null

endpoint="$(
    "$runtime" port "$container_id" 8200/tcp
)"

if [[ ! "$endpoint" =~ ^127\.0\.0\.1:[0-9]+$ ]]; then
    fail "Unexpected OpenBao host endpoint"
fi

echo "Enabling Transit secrets engine"

admin_bao secrets enable \
    -path=transit transit >/dev/null 2>&1 ||
    fail "Could not enable Transit"

echo "Creating dedicated encryption key"

if ! admin_bao write "transit/keys/$key" - \
    >/dev/null 2>&1 <<'JSON'
{
    "type": "aes256-gcm96",
    "derived": true,
    "convergent_encryption": false,
    "exportable": false,
    "allow_plaintext_backup": false
}
JSON
then
    fail "Could not create Transit key"
fi

echo "Creating restricted application policy"

if ! admin_bao policy write "$policy" - \
    >/dev/null 2>&1 <<'HCL'
path "transit/keys/swellfin-integration" {
    capabilities = ["read"]
}

path "transit/encrypt/swellfin-integration" {
    capabilities = ["update"]
}

path "transit/decrypt/swellfin-integration" {
    capabilities = ["update"]
}

path "transit/rewrap/swellfin-integration" {
    capabilities = ["update"]
}
HCL
then
    fail "Could not create Transit policy"
fi

echo "Creating short-lived application token"

admin_bao token create \
    -field=token \
    -policy="$policy" \
    -no-default-policy \
    -renewable=false \
    -ttl=15m \
    > "$workdir/token" 2>/dev/null ||
    fail "Could not create application token"

chmod 600 "$workdir/token"

if [[ ! -s "$workdir/token" ]]; then
    fail "Application token is empty"
fi

unset BAO_TOKEN BAO_DEV_ROOT_TOKEN_ID

export SWELLFIN_TEST_OPENBAO_ADDRESS="https://$endpoint"
export SWELLFIN_TEST_OPENBAO_MOUNT="transit"
export SWELLFIN_TEST_OPENBAO_KEY="$key"
export SWELLFIN_TEST_OPENBAO_NAMESPACE=""
export SWELLFIN_TEST_OPENBAO_TOKEN_FILE="$workdir/token"
export SWELLFIN_TEST_OPENBAO_CA_FILE="$workdir/ca.pem"

echo "Checking OpenBao TLS connectivity"

if ! health_status="$(
    curl -q \
        --noproxy '*' \
        --cacert "$workdir/ca.pem" \
        --tlsv1.3 \
        --connect-timeout 5 \
        --max-time 10 \
        --silent \
        --show-error \
        --output /dev/null \
        --write-out '%{http_code}' \
        "$SWELLFIN_TEST_OPENBAO_ADDRESS/v1/sys/health"
)"; then
    fail "OpenBao TLS connectivity check failed"
fi

echo "Health HTTP status: $health_status"

if [[ "$health_status" != "200" ]]; then
    fail "OpenBao health check failed"
fi

echo "Checking Transit key access"

printf 'X-Vault-Token: %s\n' \
    "$(<"$workdir/token")" > "$workdir/token.header"

if ! transit_status="$(
    curl -q \
        --noproxy '*' \
        --cacert "$workdir/ca.pem" \
        --tlsv1.3 \
        --connect-timeout 5 \
        --max-time 10 \
        --silent \
        --show-error \
        --header "@$workdir/token.header" \
        --output /dev/null \
        --write-out '%{http_code}' \
        "$SWELLFIN_TEST_OPENBAO_ADDRESS/v1/transit/keys/$key"
)"; then
    fail "Transit connectivity check failed"
fi

rm -f "$workdir/token.header"

echo "Transit HTTP status: $transit_status"

if [[ "$transit_status" != "200" ]]; then
    fail "Transit key access check failed"
fi

echo "Running live OpenBao integration test"

go test \
    -count=1 \
    -v \
    -timeout=90s \
    ./internal/platform/security/encryption \
    -run '^TestOpenBaoIntegration$' |
    tee "$workdir/test.log"

if ! grep -q '^--- PASS: TestOpenBaoIntegration ' \
    "$workdir/test.log"; then
    fail "Live OpenBao integration test was not executed successfully"
fi

echo "OpenBao integration test passed"
