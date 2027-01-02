# Development Guide

## Toolchain

- Go version from `go.mod` (currently 1.27.5 in both Go modules)
- GNU tar for GCE sparse archives; macOS BSD tar does not support `--sparse`
- controller-gen
- protoc for provider protobuf generation
- Docker for image builds
- kind and kubectl for smoke tests
- Helm for chart rendering/linting

## Common Commands

```bash
make generate
make manifests
go test ./...
make build
make build-builder
make build-uploader
```

Security and release gates:

```bash
make test-manifests
make test-core-e2e
make security-check
make helm-lint
make helm-template
```

## Code Generation

Run after changing `api/v1alpha1` Go types:

```bash
make generate
make manifests
```

Run after changing `api/provider/v1/provider.proto`:

```bash
make proto
```

Do not edit generated files manually.

## Tests

Unit tests:

```bash
go test ./...
```

Race-enabled suite:

```bash
make test
```

Kind smoke test:

```bash
make test-e2e
```

## CI Gates

GitHub Actions treats `Required CI Gate` as the branch-protection check. It
depends on:

- full Go tests plus deterministic core E2E and manifest tests
- binary builds
- generated-code freshness
- `go vet`
- `staticcheck`
- `gosec`
- `govulncheck`
- `go-licenses`
- gitleaks secret scanning
- Helm chart lint/render
- Trivy container image scan
- real ARM64 Linux ISO boot in both AMD64 and ARM64 builder images, including
  supplementary media and target-disk I/O (see [ARM64 builds](../operations/arm64-builds.md))

Branch protection also requires `Analyze (go)`, `Analyze (python)` and
`Analyze (actions)` from CodeQL. All four checks must pass. The CI image
matrix covers all 13 runtime roles, including the five provisioners and GCP.
Live cloud E2E tests are opt-in and are not implied by a green regular CI run.

See [automatic maintenance](../operations/automatic-maintenance.md) for
normalization, auto-merge eligibility and the verified release lifecycle.

## Build Images

```bash
make docker-build
make docker-build-builder
make docker-build-uploader
```

## Style

- Use `fmt.Errorf("context: %w", err)` for errors.
- Pass `context.Context` into I/O functions.
- Keep interfaces small.
- Prefer table-driven tests.
- Use `log/slog` with structured fields.
- Keep generated credentials out of environment variables and logs.

## License Rules

- Do not link LGPL libraries into core binaries.
- Use LGPL components only through external processes or sockets.
- Keep statically linked dependencies Apache-2.0 or MIT compatible.
