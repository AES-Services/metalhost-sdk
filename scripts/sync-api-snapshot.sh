#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export PATH="$(go env GOPATH)/bin:${PATH}"

API_SOURCE="${METALHOST_API_SOURCE:-}"

if [[ -z "${API_SOURCE}" ]]; then
  echo "METALHOST_API_SOURCE is required" >&2
  exit 2
fi

if [[ ! -d "${API_SOURCE}/proto/metalhost" ]]; then
  echo "missing proto tree: ${API_SOURCE}/proto/metalhost" >&2
  exit 2
fi

command -v yq >/dev/null 2>&1 || {
  echo "yq is required (brew install yq or https://github.com/mikefarah/yq)" >&2
  exit 1
}

rm -rf "${ROOT}/proto" "${ROOT}/gen/go" "${ROOT}/gen/openapi" "${ROOT}/metalhost/restclient"
mkdir -p "${ROOT}/proto/metalhost" "${ROOT}/gen/openapi" "${ROOT}/metalhost/restclient"

for pkg in \
  agreements \
  audit \
  baremetal \
  catalog \
  compute \
  errors \
  health \
  iam \
  invoicing \
  monitoring \
  network \
  ops \
  project \
  quota \
  storage \
  support \
  wallet \
  webhooks
do
  if [[ -d "${API_SOURCE}/proto/metalhost/${pkg}" ]]; then
    cp -R "${API_SOURCE}/proto/metalhost/${pkg}" "${ROOT}/proto/metalhost/${pkg}"
  fi
done

# Files in public packages that the API does not serve yet. StatusService
# (metalhost.network.v1.SubscribeStatus) is defined but not mounted by any backend
# binary; publish it only once the API serves it.
for file in \
  network/v1/status.proto
do
  rm -f "${ROOT}/proto/metalhost/${file}"
done

# The paths of the REST API, the client that turns calls into them, and the API's reference.
cp "${API_SOURCE}/pkg/restapi/restclient/restclient.go" "${ROOT}/metalhost/restclient/restclient.go"
mkdir -p "${ROOT}/metalhost/restclient/resttest"
sed 's#github.com/AES-Services/Metalhost/pkg/restapi/restclient#github.com/AES-Services/metalhost-sdk/metalhost/restclient#' \
  "${API_SOURCE}/pkg/restapi/restclient/resttest/resttest.go" > "${ROOT}/metalhost/restclient/resttest/resttest.go"
cp "${API_SOURCE}/gen/rest/routes.json" "${ROOT}/metalhost/restclient/routes.json"
yq -p json -o yaml '.' "${API_SOURCE}/gen/openapi/metalhost.json" > "${ROOT}/gen/openapi/metalhost.openapi.yaml"

cd "${ROOT}"
buf lint
buf generate
go mod tidy
go test ./...
