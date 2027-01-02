# OWASP implementation review

Date: 2027-01-02. Reviewed baseline: main `1b8b357` (v0.6.16).
REQ-008 currently adopts Top 10 2021 / ASVS 4.0.3; REQ-009 adopts SAMM 2.0.
The current OWASP references checked for this review are
[Top 10:2025](https://top10.owasp.org/2025/) and
[ASVS 5.0.0](https://asvs.owasp.org/downloads/). The implementation review below
preserves existing requirement IDs and adds a 2025 category mapping. It does not
claim ASVS level certification or a completed requirement-by-requirement ASVS 5
migration. The combined release also incorporates documentation PR #45 and
ARM64 runtime PR #46; the findings below refer to the original main baseline.

The review traced manifest input into namespace/Secret lookup, subprocesses,
source clients, Git/filesystem operations and evidence publication. It also
checked pod boundaries, release/dependency workflow separation and redacted
secret scanning. This is a targeted source review by one reviewer; it does not
establish that every code path is free of vulnerabilities.

## Corrected broken controls

| Finding | Impact | Correction and regression evidence |
|---|---|---|
| SSH option injection (High, CWE-88) | A guest username could be interpreted as a local OpenSSH option, crossing the guest execution boundary | `guestidentity` validation at admission and runtime; separate SSH login operand; option terminators before SSH/SCP destinations; tests use OpenSSH's offline `-G` parser |
| Source destination policy bypass (Medium, CWE-918) | Source redirects and vSphere's production loopback exception could reach internal services before checksum failure | Shared guarded public HTTPS client on builder, Git and vSphere paths; every request and redirect checked; direct DNS answers checked and dialed by IP; no loopback exception; caller redirect restrictions and ten-hop limit retained |

The Git adapter is installed once at startup because go-git selects transports
through a process registry. Each session has its own immutable HTTP/proxy
configuration. No request changes a shared transport or process proxy variables.
Explicitly configured proxies are trusted egress gateways and must enforce their
own destination/DNS restrictions. TLS hostname verification remains enabled.

## Additional provider-starter hardening

The broader remediation scan also flagged the external provider starter, which
is excluded from the shipping-runtime gosec target. Its sample upload paths used
request fields and its delete method accepted an arbitrary path. The starter now
uses private unique temporary files, an explicit format allowlist and per-config
ownership tracking for registration/deletion. Tests preserve an unrelated file
and reject cross-config deletion. This is separate from the two runtime findings;
actual exposure depends on deploying the starter and granting gRPC access.

## Current Top 10:2025 mapping

| 2025 category | Relevant implementation and remaining evidence |
|---|---|
| A01 Broken Access Control | Namespace/RBAC boundaries, owned artifact paths, source SSRF correction; verify CNI egress enforcement |
| A02 Security Misconfiguration | Pod hardening, fail-closed webhooks, quota templates; verify deployed settings |
| A03 Software Supply Chain Failures | Dependency maintenance, scanner gates, pinned inputs and signed releases; verify consumers check provenance |
| A04 Cryptographic Failures | Secret handling and verified TLS configuration; external credential lifecycle and encryption-at-rest evidence required |
| A05 Injection | SSH option boundary correction, typed input and quoted remote arguments |
| A06 Insecure Design | Added threat model; explicit runtime/proxy trust assumptions and remaining process reviews |
| A07 Authentication Failures | Kubernetes identity, provider mTLS and generated guest credentials; verify production workload identity |
| A08 Software or Data Integrity Failures | Source checksums, go.sum, enforcing image admission and evidence validation |
| A09 Security Logging and Alerting Failures | Redaction, events, metrics and optional alerts; validate alert routing and retention |
| A10 Mishandling of Exceptional Conditions | Fail-closed DNS/redirect/checksum errors, context deadlines and partial-upload cleanup; exercise platform failure scenarios before production |

ASVS 5 requires a separately scoped verification inventory with versioned IDs and
per-control evidence; legacy AS-xxx project IDs are not ASVS 5 control IDs. Keep
that migration visible rather than relabeling the older requirements as compliant.

## REQ-008 coverage

“Implemented” identifies source controls, not verified cluster configuration.
“Partial” means the stated requirement is broader than demonstrated behavior.
“Operational” requires deployment/process evidence. IDs are preserved so gaps
remain visible instead of silently weakening requirements.

| Requirements | Assessment and evidence |
|---|---|
| AS-001/002/005 | Implemented: VMImage, ProviderConfig and credential lookups retain the VMImage namespace (`pkg/controller/vmimage/reconciler.go`); Kubernetes RBAC is the authority |
| AS-003/004/028 | Implemented: build/upload/provider pod assembly disables ServiceAccount token automount; inspect exceptions for any future API-dependent step |
| AS-006 | Operational: annual RBAC review evidence is not provided by source; scoped roles are available in the Helm chart |
| AS-007/044 | Partial: Secret references, restricted files and provisioner-detail redaction exist; arbitrary tool output and intentionally embedded secrets cannot be guaranteed secret-free. Do not print or inline credentials |
| AS-008 | Implemented for validated provider/source HTTPS paths and SDK TLS defaults; ephemeral guest WinRM bootstrap exceptions remain documented separately. Deployment endpoint/certificate configuration requires review |
| AS-009/036 | Implemented: namespace-local gRPC boundary plus configurable verified mTLS (`pkg/provider/sdk`, provider controller); CNI/transport configuration is operational |
| AS-010 | Implemented: admission checksum requirement and runtime SHA-256/SHA-512 verification; vSphere requires SHA-256 before download/use |
| AS-011 | Operational: signer algorithm/key policy must be checked in cluster admission and release configuration; this review does not assess cryptographic algorithms |
| AS-012 | Operational: etcd EncryptionConfiguration/KMS must be verified on the cluster |
| AS-013/014/016/017 | Implemented at reviewed paths: typed admission, guest-only shell runtime, JSON argument arrays, individually quoted remote arguments, SSH identifier/option boundary correction |
| AS-015/015A | Implemented at reviewed source paths: public HTTPS only, no URL userinfo, Secret references for Git authentication; request/redirect policy now shared |
| AS-018 | Implemented: vet, Staticcheck and gosec in CI/Makefile |
| AS-019 | Partial: `THREAT-MODEL.md` added with trust boundaries and control mapping; independent review and review-on-change remain process obligations |
| AS-020 | Implemented: checksum/transport/signature-policy failures stop the relevant build/provider path |
| AS-021 | Partial: lease-based concurrent build limit defaults to three; concurrency limiting is not a per-author admission request-rate limit |
| AS-022 | Implemented: per-build workspace PVC; explicitly supplied existing claims require administrator-managed isolation |
| AS-023 | Implemented: provisioner config files use mode 0600; shared filesystem access assumes trusted provisioner images |
| AS-024 | Partial: non-root minimal runtimes and no intended default credentials; runtime packages and firmware samples need continued container secret scanning (the combined ARM64 change removes the unused firmware enrollment sample key) |
| AS-025/053/054 | Implemented in reviewed assembly: explicit security contexts, no host network/PID/IPC; `/dev/kvm` is an explicit documented build-only hostPath exception |
| AS-026/052 | Implemented: three validating resource webhooks; chart schema enforces enabled/fail-closed settings |
| AS-027/041 | Partial: typed CRD schemas and cross-field validation exist; map/extension fields are intentionally open. Unknown-field pruning is not equivalent to rejecting every unknown field |
| AS-029/048 | Implemented templates: default deny and scoped component traffic. HTTPS port egress alone allows private destinations; source checks and CNI enforcement are also required |
| AS-030/031 | Partial: Dependabot and automated gated maintenance are configured; scheduled execution does not guarantee every release is processed within exactly 24 hours. Review update failures and base-image alerts |
| AS-032/033 | Implemented: Trivy container and govulncheck gates in CI; existing fixability/severity policy is retained |
| AS-034 | Implemented default: in-cluster rotating ServiceAccount credentials; production must not supply a static kubeconfig |
| AS-035/037 | Operational: workload identity, external Secret leases and credential expiry depend on platform/Secret manager configuration |
| AS-038 | Implemented controls: go.sum verification, pinned Docker/action inputs and source checksums; externally chosen executable content still needs owner policy |
| AS-039 | Implemented reviewed workflow: dependency automation verifies the author/change allowlist, runs trusted base scripts and isolates the App key in the publish job; required checks/branch protection are repository configuration |
| AS-040 | Operational: release provenance/signatures are produced; the consuming deployment pipeline must verify them before deployment |
| AS-042 | Partial: structured events/errors and metrics exist; exact WARN/ERROR coverage for every security event is not established by this review |
| AS-043/046 | Operational: cluster audit policy and 90-day/one-year retention need external evidence |
| AS-045 | Partial: optional PrometheusRule covers failures/provider health; deployment/alert routing and the exact requirement thresholds must be checked |
| AS-047/049A | Corrected for reviewed source clients: admission/runtime source checks, redirects and direct DNS connection checks; unresolved DNS fails closed at runtime |
| AS-049 | Partial: provider endpoint and GCP endpoint override validation exists; third-party SDK resolution/retry paths still require infrastructure egress enforcement |
| AS-049B | Implemented: local Git Secret files or transient remote request auth; runtime auth is not serialized into the manifest |
| AS-050 | Implemented template: namespace PSA labels; enforcement depends on namespace creation/settings and explicit KVM exceptions |
| AS-051 | Implemented template: enabled Helm ResourceQuota/LimitRange; quotas for additional workload namespaces are operational |
| AS-055/059 | Partial/requirement mismatch: operator/providers use distroless, but the builder needs Debian/QEMU and provisioners need their tools. The universal “binary and CA only” wording cannot describe these runtimes; document/approve role-specific policy rather than claim conformance |
| AS-056/058 | Implemented reviewed Dockerfiles: explicit non-root USER and multi-stage builds; newly added runtime images must preserve these controls |
| AS-057 | Partial/requirement mismatch: Dockerfiles do not universally use `COPY --chown`. Root-owned, readable executables in non-root read-only runtimes are intentional; resolve the blanket wording through a reviewed role-specific policy |
| AS-060/061/062/063 | Implemented CI: SAST, daily/PR vulnerability scans, container scans and Gitleaks. Passing scanners supplement source review |
| AS-064 | Partial: deployment/Helm invariant tests exist; they are not a full kube-linter/checkov policy suite |
| AS-065 | Operational: an independent pre-production/annual penetration test is not demonstrated by this source review |

## REQ-009 SAMM gaps and evidence

- The previously missing threat model and root vulnerability disclosure policy
  are supplied with this correction. GitHub private vulnerability reporting was
  enabled when checked on 2027-01-02.
- Secure-build and security-testing evidence includes existing CI gates and the
  regression tests for both corrected controls. Track the correction PR as the
  defect record, including severity, root cause, test results and fix commit.
- Training completion, annual governance/RBAC review, incident exercises,
  independent testing, credential rotation and deployment verification are
  organizational evidence. They are not inferred from Markdown requirements.
- SAMM target levels in REQ-009 are targets, not assessed attained maturity.
  Requirement exceptions need an owner and review date under SAMM-G-PC-03;
  this document does not approve exceptions on behalf of the operating team.

## Verification

Regression coverage lives in `pkg/security/netguard/client_test.go`,
`pkg/provisioner/source/git_transport_test.go`,
`pkg/provisioner/sshutil/sshutil_test.go`,
`api/v1alpha1/webhook_ssh_security_test.go` and the vSphere download tests.
Fixtures use local TLS servers, synthetic public DNS answers and explicit test
routing; production does not gain a loopback or TLS-verification exception.
The correction PR records completed test and static-analysis results.
