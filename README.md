# Metalhost SDK

Public Go SDK and versioned API contract snapshots for Metalhost.

The module is `github.com/AES-Services/metalhost-sdk`. Its first stable release is `v1.0.0`; consumers should select a concrete `v1` version in `go.mod`.

## Coming from v1.8.5 or older

The API is REST now, and those versions stop working when the old addresses are gone. Your code stays the same except for the imports: `gen/go/aes/…` is now `gen/go/metalhost/…`.

The HTTP client has to use `Config.RoundTripper`, as below. It turns each call into its REST request. Existing API keys keep working.

## What is included

```text
proto/metalhost/  Released protobuf API snapshot
gen/go/           Generated messages and clients
gen/openapi/      OpenAPI document of the REST API
metalhost/        HTTP configuration, and the transport that calls the REST API
docs/             API surface, consumer, and release notes
scripts/          API snapshot synchronization
```

The checked-in proto files are the source contract for a release. `buf generate` derives the Go code from that snapshot. The OpenAPI document and the table of REST paths come from the same revision of the API. See [API surface](docs/API_SURFACE.md) for packages and a minimal client example.

## Go client setup

`metalhost.Config` contains the endpoint, API key, optional HTTP client, and user agent. `BaseURL` trims whitespace and a trailing slash. `Client` returns the supplied HTTP client or a new client with a 100-second timeout.

Authentication is installed explicitly as an HTTP transport:

```go
package main

import (
	"context"
	"net/http"

	"connectrpc.com/connect"
	healthv1 "github.com/AES-Services/metalhost-sdk/gen/go/metalhost/health/v1"
	"github.com/AES-Services/metalhost-sdk/gen/go/metalhost/health/v1/healthv1connect"
	"github.com/AES-Services/metalhost-sdk/metalhost"
)

func check(ctx context.Context) error {
	cfg := metalhost.Config{
		Endpoint: "https://api.metalhost.com",
		APIKey:   "mh_...",
		UserAgent: "my-integration/1.0",
	}
	cfg.HTTPClient = &http.Client{Transport: cfg.RoundTripper(http.DefaultTransport)}

	client := healthv1connect.NewHealthServiceClient(cfg.Client(), cfg.BaseURL())
	_, err := client.Check(ctx, connect.NewRequest(&healthv1.CheckRequest{}))
	return err
}
```

`RoundTripper` sends each call of a generated client as its REST request (`GET /v1/projects/web/vms`), sets `Authorization: Bearer <API key>` when a key is present, and supplies the configured user agent only when the request does not already have one. `Config.Client()` does **not** install that transport automatically, and without it a generated client cannot reach the API.

Generated service constructors and request/response types remain the primary SDK surface; the helper does not hide authorization, validation, pagination, operations, or billing behavior.

For the coordinated, unreleased September APIs, see [Observability](docs/OBSERVABILITY.md):
scoped automation/GitHub identity, monitoring endpoints, Grafana, alerts, and
timestamped webhook verification with overlapping rotation.

Read-only and receiver examples are in [examples/monitoring](examples/monitoring/main.go)
and [examples/webhookreceiver](examples/webhookreceiver/receiver.go). Compile/check
them without making API requests with `go test ./metalhost ./examples/...`.
Managed GitHub runners are not part of the workflow identity integration.

## Keep the API snapshot synchronized

Install pinned generation tools once:

```sh
make tools
```

To replace the public snapshot from the API source repository:

```sh
METALHOST_API_SOURCE="/path/to/api/source" ./scripts/sync-api-snapshot.sh
```

The script copies the allowlisted public `proto/metalhost` packages, regenerates the Go code, copies the OpenAPI document and the REST paths, runs `go mod tidy`, and tests the module. It requires `yq`.

For an existing snapshot, `make ci` runs proto lint, generation, and Go tests. CI also fails if regeneration changes `gen/`.

## Consumers and releases

- The public `metalhost` CLI uses the generated clients and `metalhost.Config`.
- A Terraform provider is planned but is not published from this repository.
- Release and compatibility rules are in [Release process](docs/RELEASE_PROCESS.md).
- CLI and Terraform boundaries are in [CLI and Terraform consumers](docs/CLI_AND_TERRAFORM.md).
