# External Provider Starter

This template is a minimal external `PlatformProvider` implementation for VM
Image Builder. It runs a gRPC server that implements `api/provider/v1/provider.proto`
through the Go SDK in `pkg/provider/sdk`.

## Run Locally

```bash
go run ./cmd/provider --listen :9443
```

## Standalone extraction

This template uses a repository-local SDK replacement (`../..`). Before copying
it into a separate repository, follow the
[SDK extraction steps](../../docs/development/provider-sdk.md#starter-template):
remove that replacement, require the released SDK, tidy, copy go.sum into the
container, and configure the image to listen on :50051 (the managed provider
Service port). The untouched template defaults to :9443 for local runs.

## Container

After those standalone adjustments:


```bash
docker build -t ghcr.io/yourorg/imagebuilder-provider-example:dev .
```

## Implement

Replace the placeholder logic in `internal/provider/provider.go`:

The example upload store uses unique private temporary files and tracks ownership
by ProviderConfig in memory. It never uses request fields as filesystem paths or
deletes untracked files. This is a process-lifetime demonstration, not persistent
storage: after a restart it cannot register/delete previous uploads. A real
provider must persist ownership and operation state in its platform storage and
validate ownership before registration or deletion.

- `ValidateConfig`: validate credentials and endpoint.
- `UploadArtifact`: stream the artifact to object/block storage.
- `RegisterImage`: register the uploaded artifact as a platform image.
- `DeleteArtifact`: remove temporary upload artifacts idempotently.
- `HealthCheck`: verify API reachability.
- `ReconcileRemoteBuild`: implement only when the provider can build directly
  on the target platform.

By default the template advertises only local upload/register support:

```go
BuildModes: []string{"local"}
```

Add `"remote"` only after `ReconcileRemoteBuild` is implemented and tested for
your platform.

Keep image references digest-pinned and signed when using
`PlatformProvider.spec.security.verifySignature`.

## mTLS

The template starts the SDK server with `sdk.ServerOptionsFromEnv()`. For local
development, leave TLS variables unset. In production, set
`PlatformProvider.spec.transport.tls.mode: Mutual`; the core operator injects:

```bash
PROVIDER_GRPC_TLS_MODE=Mutual
PROVIDER_GRPC_TLS_CERT_FILE=/var/run/imagebuilder/provider-tls/tls.crt
PROVIDER_GRPC_TLS_KEY_FILE=/var/run/imagebuilder/provider-tls/tls.key
PROVIDER_GRPC_TLS_CLIENT_CA_FILE=/var/run/imagebuilder/provider-client-ca/ca.crt
```

The SDK then requires and verifies the operator client certificate.
