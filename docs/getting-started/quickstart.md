# Quickstart

This guide installs VM Image Builder from the published Helm chart and gets the
operator ready in a Kubernetes cluster. It does not require a real cloud
provider account.

## Prerequisites

- Kubernetes 1.29 or newer. Image Builder uses native sidecar containers as
  restartable init containers (`initContainers[].restartPolicy: Always`) for
  OCI provisioners. The `SidecarContainers` feature is enabled by default from
  Kubernetes 1.29 and stable from Kubernetes 1.33. Kubernetes 1.33 or newer is
  recommended for production.
- `kubectl`
- Helm 3.8 or newer with OCI registry support
- cert-manager with its CRDs for the default webhook certificate configuration
- Kyverno with its fail-closed resource validating webhook for the default
  production profile

Optional components:

- Prometheus Operator for `ServiceMonitor` and `PrometheusRule`
- Dedicated build nodes with `/dev/kvm` when KVM acceleration is enabled

## Install

For a production-like install with webhooks, network policies, resource
guardrails, and strict provider admission defaults:

```bash
helm install imagebuilder oci://ghcr.io/anwendt/charts/imagebuilder \
  --version 0.6.16 \
  --namespace imagebuilder-system \
  --create-namespace
```

For a local development cluster, use the development profile from a checkout. It
disables webhooks, cert-manager integration, network policies, namespace quotas,
and strict provider mTLS/digest/signature requirements:

```bash
helm install imagebuilder oci://ghcr.io/anwendt/charts/imagebuilder \
  --version 0.6.16 \
  --namespace imagebuilder-system \
  --create-namespace \
  -f charts/imagebuilder/values-development.yaml
```

The examples pin the verified `v0.6.16` chart. A chart installed from a source
checkout retains the baseline version in `Chart.yaml`; release packaging sets
the actual release version and immutable image digests.

## Verify

```bash
kubectl get pods -n imagebuilder-system
kubectl get crd | grep imagebuilder.io
```

The operator pod should become `Running`. The chart installs CRDs, RBAC,
webhook resources, metrics Service, network policies, and the operator
Deployment with released image tags. The default chart also installs an
enforcing Kyverno image-verification policy and the operator verifies Kyverno's
fail-closed admission webhook before creating provider Deployments. Helm rejects
clusters below Kubernetes 1.29, and the operator performs
the same fail-closed server-version check for static-manifest installations.

## Create A Provider Configuration

Real image builds need credentials and a provider. The repository includes
ArgoCD-ready examples under `examples/argocd/`:

- `azure-tomcat-resources`
- `aws-tomcat-resources`
- `open-telekom-cloud-ubuntu24-resources`
- `vsphere-tomcat-resources`

Start by copying the matching credentials example, fill in your secret values,
and apply the resource set:

```bash
kubectl apply -f examples/argocd/azure-tomcat-resources/
```

## Validate A Sample Manifest

The sample contains placeholder checksums and image digests. Replace them before
running a real build.

```bash
kubectl apply --dry-run=server -f config/samples/vmimage-ubuntu-aws-vsphere.yaml
```

## Use Git-Backed Scripts

Keep image customization scripts in a separate Git repository when multiple
images should share the same provisioning baseline. A common layout is:

```text
image-scripts/
└── scripts/
    └── ubuntu/
        ├── 10-basic-tools.sh
        ├── 20-hardening.sh
        └── 30-monitoring.sh
```

Reference the directory from a `shell` provisioner:

```yaml
provisioners:
  - type: shell
    source:
      git:
        url: https://github.com/yourorg/image-scripts.git
        ref: 7f6e5d4c3b2a190817263544536271809abcdef0
        path: scripts/ubuntu
```

The scripts are executed in lexicographic order. See
[Git-backed provisioner scripts](../user-guide/git-provisioners.md) for a full
public/private repository example.

## Local Development

Use the local chart or Makefile targets when developing from source:

```bash
make generate
make manifests
go test ./...
make helm-lint
make helm-template
make helm-template-dev
```

For a local smoke test with `kind`:

```bash
make test-e2e
```
