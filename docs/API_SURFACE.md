# API surface

The SDK's public Go surface has two layers:

- `metalhost.Config` normalizes an endpoint, selects an HTTP client, and creates an authentication/user-agent `http.RoundTripper`.
- `gen/go/aes/<service>/v1` contains protobuf messages; the adjacent `<service>v1connect` package contains generated Connect client interfaces, constructors, and procedure constants.

## Generated services

This checkout's snapshot includes the services below. The September entries
remain coordinated-release previews; this list is not a claim that every
published SDK version or production endpoint exposes them.

- agreements
- audit
- bare metal
- catalog
- compute and SSH keys
- health
- IAM
- invoicing
- scoped automation credentials, project service accounts, and GitHub workload identity
- monitoring metrics, alert rules, verified destinations, incidents, and delivery tests
- network
- operations
- projects and organizations
- quota
- storage
- support
- wallet and billing
- webhooks

Use the generated constructor for the service you need:

```go
cfg := metalhost.Config{
	Endpoint: "https://api.metalhost.com",
	APIKey:   os.Getenv("METALHOST_API_KEY"),
	UserAgent: "example/1.0",
}
cfg.HTTPClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: cfg.RoundTripper(http.DefaultTransport),
}

client := computev1connect.NewComputeServiceClient(cfg.Client(), cfg.BaseURL())
response, err := client.ListVirtualMachines(
	ctx,
	connect.NewRequest(&computev1.ListVirtualMachinesRequest{
		ProjectName: "projects/example",
	}),
)
```

Imports for that example are `connectrpc.com/connect`, `github.com/AES-Services/metalhost-sdk/gen/go/aes/compute/v1`, `github.com/AES-Services/metalhost-sdk/gen/go/aes/compute/v1/computev1connect`, and `github.com/AES-Services/metalhost-sdk/metalhost`, plus the standard library.

## Transport behavior

`Config.RoundTripper(base)` wraps `base`, or `http.DefaultTransport` when `base` is nil. It clones outgoing requests, overwrites `Authorization` with a Bearer API key when configured, and sets a user agent only if the request has none. The default user agent is `metalhost-sdk-go`.

`Config.Client()` returns `Config.HTTPClient` unchanged when supplied. Otherwise it creates an `http.Client` with a 30-second timeout; it does not attach `RoundTripper`. Callers therefore must install the wrapper as shown above when they need authentication.

## Other representations

- `proto/aes/**` is the source API snapshot.
- `gen/openapi/metalhost.openapi.yaml` is the generated HTTP/OpenAPI representation of the same public RPCs.

Generated code is part of each tagged release but should not be edited by hand.

## Backups (v1.1.0)

Compute exposes whole-VM backup capture and restore, including captured disk
manifests and consistency. Storage exposes single-disk backup CRUD, disk restore
via `from_snapshot`, and automatic backup schedules with keep-N retention.
See [Backups API](BACKUPS.md) for retry, billing, timing, and restore semantics.

## September observability (unreleased)

The new `AutomationService`, `MonitoringService`, and `AlertService` contracts
require the coordinated September backend release with automation and monitoring
enabled. Existing IAM keys and sessions are unchanged.

Creation/rotation requests accept a client UUID `request_id`. Retain the exact
request on an ambiguous retry. Credential retries return the same credential's
current metadata with `secret_unavailable=true`; no secret is stored for replay.
Revoke a recovered key whose original secret was lost before creating another.

Rule, destination, and incident mutations also carry a stable request ID and
optimistic revision where applicable. A successful save is not confirmation that
the native evaluator has applied it; inspect desired/applied revision and health.
Queued delivery is not provider acceptance, and provider acceptance is not proof
that a recipient read a notification. Missing data is never healthy zero usage.

Hosted PromQL and Prometheus scrape endpoints are ordinary authenticated HTTP
interfaces, not Connect RPCs. Use a project-scoped `monitoring.read` credential;
the server derives immutable tenant identity and does not trust tenant headers.

See [Observability](OBSERVABILITY.md) for runnable examples and explicit CLI/API
boundaries. Workflow identity does not provision GitHub runners.

## October networking and error contract (v1.3.0)

`NetworkService` adds VPCs and VPC subnets (with per-datacenter membership),
reserved public IPs (reserve, attach, detach, release), managed load balancers,
and per-VM internet policy, network interfaces and IPv4 aliases. Storage adds
`GetFileShare`. All additions are compatible with `v1.1.x`.

Every API error carries a `google.rpc.ErrorInfo` detail with domain
`metalhost.net`. Its `reason` is one of the `aes.errors.v1.ErrorReason` values
without the `ERROR_REASON_` prefix (for example `QUOTA_EXCEEDED`), and its
metadata `request_id` identifies the request for support. Branch on the reason,
not on message text. Failed operations expose `Operation.failure_reason` with
the same values. `CreateTicketRequest.error_reference` attaches an error a
customer hit to a support ticket.

## November VM public IPv4 contract (v1.4.0)

A VM can hold several public IPv4 addresses. `NetworkService` adds
`GetVmPublicAccess` (a VM's public IPv4 addresses, IPv6 prefix, Internet
switches and firewall rule count), `AddVmPublicIpv4` (a new address or a
reserved IP), `RemoveVmPublicIpv4` (release, keep as reserved, or release a
reserved IP) and `UpdateVmPublicIpv4` (make main, or switch between
`VM_PUBLIC_IPV4_MODE_SHARED` and `VM_PUBLIC_IPV4_MODE_DEDICATED`). A dedicated
address reports its guest configuration in `VmPublicIpv4.guest_status` and,
when the guest still needs it, a `guest_command`.

`PublicIp.reserved` says whether an address is kept when removed from its VM,
and `PublicIpBinding.mode` reports how a bound address reaches the VM.
`VMNetworkSpec.allow_ssh` (unset means true) controls the default inbound SSH
firewall rule on VM create. `VirtualMachineSpec.cloud_init` is now kept as
supplied and `users` with keys or a password are added alongside it, rather
than ignored. All additions are compatible with `v1.3.0`.

Clients decoding JSON responses should ignore unknown fields so that later
additive fields do not break them.

## December bare metal, invoicing and terms contract (v1.8.0)

The version now follows the Metalhost API release, so v1.8.0 comes after v1.4.0. All
additions are compatible with `v1.4.0`.

- **Bare metal.** `BareMetalCatalogService` lists the servers on offer, their stock and the parts
  of servers built to order. `BareMetalOrderService` previews, places and cancels orders and
  handles quotes. `BareMetalHandoverService` covers a delivered server's handover, and
  `BareMetalContractService` its term, payment schedule and end. Ordering answers
  `NOT_IMPLEMENTED` in an environment that has not opened it.
- **Invoicing.** `InvoicingService` lists invoices and their PDFs, keeps the billing profile, and
  pays an invoice from the wallet, a saved card or bank account, or by wire.
- **Agreements.** `AgreementService` returns the current service terms and an organization's order
  forms and agreements.
- **Terms of Service.** Once a version is published, requests with a user's API key fail with
  `PLATFORM_TERMS_REQUIRED` until that user accepts it in the dashboard. Service accounts are not
  affected. `IamService` reports the current terms and whether the caller still has to accept them.
- **Consoles.** `GetBareMetalConsoleURLResponse.viewer_url` is set instead of `console_url` for
  servers whose console is a page of its own. Open it in a browser window.
- **Also new:** project traffic analytics, releasing a VM's public IPv4 addresses when it stops,
  and bank accounts as a payment method.

`BareMetalInstance.redfish_endpoint` is deprecated and always empty.
