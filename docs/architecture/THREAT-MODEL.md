# Imagebuilder threat model

Reviewed: 2027-01-02. Baseline: main `1b8b357`, with the SSH and source-client
corrections described in the [OWASP review](../security/owasp-review.md).
Review this model when adding API fields, provider operations, provisioner types
or credentials paths (REQ-009 SAMM-D-TA-01/02).

## Assets and authority

Protect operator/provider execution, Kubernetes Secrets, platform credentials,
ephemeral guest credentials, published images and evidence signing credentials.
Kubernetes RBAC authenticates manifest authors. ProviderConfig and its credential
Secret are resolved in the VMImage namespace. Cluster-scoped PlatformProvider
installation and cluster admission policies require administrator authority.

A VMImage author can choose a source and guest provisioning content. A source
server or Git repository can also be hostile. Guest command execution is intended;
local command execution caused by guest identifiers or downloaded content is not.
Provider/provisioner images, cluster administrators and explicitly configured
egress proxies are trusted. A compromised trusted component remains a separate
deployment risk.

## Boundaries and controls

| STRIDE threat | Boundary and mitigation | Requirement |
|---|---|---|
| Spoofing | Kubernetes API authentication/RBAC; provider mTLS for traffic crossing the local namespace/network boundary; cluster-local Services and NetworkPolicy | AS-001/002/009/034/036 |
| Tampering | Source checksums before image use, go.sum, digest-pinned images, enforcing signature admission, signed release provenance | AS-010/020/038/040 |
| Repudiation | Structured build status/events and metrics; cluster audit logging and retention must be configured by the operator | AS-042/043/046 |
| Information disclosure | Namespace-local Secret lookup, read-only Secret mounts, restrictive generated credential files, guest cleanup and output redaction | AS-005/007/023/044 |
| Denial of service | Build-slot leases, Job deadlines, container limits, Helm ResourceQuota/LimitRange and bounded evidence/Git file reads | AS-021/022/051 |
| Elevation of privilege | Validate SSH identifiers and terminate CLI options before operands; guest shell is separate from builder execution; disable pod tokens, drop capabilities, non-root/read-only root filesystem | AS-003/004/013/014/017/025/028 |
| SSRF | Admission plus request/redirect validation, checked DNS addresses for direct source connections; configured proxies must enforce their own destination policy | AS-015/047/048/049/049A |
| File traversal | Repository-relative descriptor-based Git reads, bounded allowlisted evidence archive entries, and self-contained QEMU source image checks | AS-013/020/022/041 |

## Explicit residual risks

- NetworkPolicy must be implemented by the CNI and installed in every namespace
  where build/upload pods run. A port-only HTTPS egress rule does not distinguish
  public services from private services.
- Source-client direct connections pin checked addresses. A proxy resolves its
  CONNECT destination itself; application preflight cannot certify that DNS
  result. Restrict destinations and private/metadata ranges at the proxy.
- Third-party cloud SDKs own API retries, DNS resolution and some redirects.
  Provider endpoint validation does not replace infrastructure egress controls.
- KVM access is an explicit exception requiring dedicated build nodes. QEMU and
  kernel vulnerabilities require patched hosts/runtime packages and isolation.
- Cluster encryption at rest, token/credential lifetime, audit retention, incident
  response and security training cannot be established from repository source.
- Executable custom provisioner images and Ansible playbooks can run local tool
  plugins. Apply image allowlists/signature policy and restrict manifest-author
  privileges accordingly; do not treat a namespace alone as a sandbox for
  arbitrary trusted-tool extensions.

This is a source-based threat model, not an independent penetration test or a
certification of a deployed cluster. Pending feature PRs need their own review.
