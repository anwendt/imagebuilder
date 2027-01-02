---
document-id: REQ-003
title: License & Compliance Requirements
version: 1.1.0
status: Draft
date: 2027-01-02
author: Platform Engineering
classification: Internal
---

# REQ-003 — License & Compliance Requirements

## 1. Purpose

This document defines the open-source license and legal compliance requirements for the
**VM Image Builder** system. These requirements are critical for commercial use,
redistribution, and ISAE audit traceability. Non-compliance with these requirements
would constitute a legal risk to the organization.

---

## 2. Core License Constraint

Project code is Apache-2.0. Linked Go dependencies must use compatible
licenses approved for the distribution (including MIT and BSD); the current
inventory is generated in `NOTICE` from the pinned Go module graph.

MPL-2.0 is a file-scoped reciprocal license, not a permissive Category A
license. The [ASF third-party policy](https://www.apache.org/legal/resolved.html)
lists it under **Category B**, with conditions. `filepath-securejoin` remains
identified as MPL-2.0 in NOTICE; its inclusion requires its own notices and
applicable source obligations. A green `go-licenses` run does not establish
ASF Category A status or discharge distribution obligations.

Bundled tools retain their own licenses. In particular,
[QEMU is GPLv2](https://www.qemu.org/docs/master/about/license.html), with
component-specific licenses, and runs as an external process. The Go license
gate does not inspect Debian package licenses or prove that the entire container
is Apache-2.0. Review bundled-package distribution separately.

**Prohibited licenses for static linking**: BSL 1.1, GPL v2, GPL v3, AGPL, LGPL (static only), SSPL, EUPL.

---

## 3. License Requirements

| ID | Requirement | Priority | Rationale |
|---|---|---|---|
| LR-001 | The core operator binary and all Go dependencies used via `import` SHALL use compatible licenses approved for the distribution and recorded in NOTICE. | Must | Apache 2.0 redistribution terms |
| LR-002 | BSL-licensed build tools SHALL NOT be used as dependencies, libraries, or subprocesses. | Must | BSL 1.1 components are not redistributable under Apache-2.0 terms |
| LR-003 | LGPL-licensed libraries (libvirt, libguestfs) SHALL NOT be statically or dynamically linked into any operator binary. | Must | LGPL §4 copyleft on dynamic linking |
| LR-004 | LGPL-licensed libraries MAY be used exclusively as external processes, accessed via Unix sockets, pipes, or child process invocation. | Must | Process boundary = license boundary |
| LR-005 | Go dependency licenses SHALL be checked via `go-licenses check ./...` as part of the build pipeline. | Must | Automated compliance gate |
| LR-006 | A `NOTICE` file SHALL be generated and maintained via `go-licenses report ./... > NOTICE` before each release. | Must | Apache 2.0 §4(d) requirement |
| LR-007 | Platform provider OCI images MAY carry their own licenses independently of the core operator license. | Must | Container boundary = license boundary |
| LR-008 | No source code, data, or asset with unclear or proprietary provenance SHALL be included in the repository. | Must | ISAE audit requirement |

---

## 4. Approved Dependency Matrix

The following table lists selected dependencies and runtime boundaries at the v0.6.16 baseline; `go.mod` and NOTICE provide the full Go inventory with their license status:

| Component | Version | License | Usage | Status |
|---|---|---|---|---|
| sigs.k8s.io/controller-runtime | v0.25.3 | Apache 2.0 | Operator framework | Approved |
| k8s.io/api | v0.37.4 | Apache 2.0 | Kubernetes API types | Approved |
| k8s.io/apimachinery | v0.37.4 | Apache 2.0 | Kubernetes utilities | Approved |
| k8s.io/client-go | v0.37.4 | Apache 2.0 | Kubernetes client | Approved |
| google.golang.org/grpc | v1.85.0 | Apache 2.0 | gRPC provider communication | Approved |
| google.golang.org/protobuf | v1.36.x | BSD-3-Clause | Protobuf serialization | Approved |
| github.com/vmware/govmomi | v0.56.2 | Apache 2.0 | vSphere/VCF SDK | Approved |
| github.com/gophercloud/gophercloud/v2 | v2.16.0 | Apache 2.0 | OpenStack SDK | Approved |
| github.com/aws/aws-sdk-go-v2 | v1.49.1 | Apache 2.0 | AWS SDK | Approved |
| github.com/Azure/azure-sdk-for-go/sdk/azcore | v1.24.1 | MIT | Azure SDK | Approved |
| github.com/go-git/go-git/v5 | v5.19.x | Apache 2.0 | Git-backed provisioner sources | Approved |
| github.com/prometheus/client_golang | v1.25.0 | Apache 2.0 | Prometheus metrics | Approved |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause | Concurrency utilities | Approved |
| github.com/cyphar/filepath-securejoin | v0.6.1 | MPL-2.0 | Secure path joining (indirect via go-git) | Listed; reciprocal-license obligations apply |
| QEMU (external exec + QMP) | Debian 13 packages | GPLv2 / component-specific | VM build backend, not Go-linked | Separate runtime license scope |
| diskimage-builder | Not installed | Apache 2.0 | No implementation in the current engine | Historical design option |

---

## 5. Prohibited Dependencies

| Component | License | Reason |
|---|---|---|
| BSL-licensed build tools | BSL 1.1 | Not Apache-2.0-compatible, not redistributable |
| libvirt (linked — `github.com/libvirt/libvirt-go`) | LGPL 2.1+ | CGo binding; LGPL copyleft applies to linked binaries |
| libguestfs (linked) | LGPL 2.1+ | Same reason |
| Any GPL-licensed library | GPL v2/v3 | GPL copyleft incompatible with Apache 2.0 redistribution |

Note: `github.com/digitalocean/go-libvirt` (Apache 2.0, pure Go) is not prohibited but
is also **not used** — the build engine invokes QEMU directly and uses a custom QMP
client (`pkg/builder/qmp.go`). libvirtd is not required at runtime.

---

## 6. Compliance Process

### 6.1 Pre-Merge Check
Every pull request that modifies `go.mod` or `go.sum` MUST pass the automated license check:

```bash
go-licenses check ./...
```

Use the pinned `make license-check` target in CI. The tool reports license
errors for the Go graph; project policy and non-Go package obligations require
separate review.

### 6.2 Pre-Release Check
Before every tagged release, the following steps MUST be executed:

```bash
go-licenses check ./...
make license-report
git add NOTICE
```

### 6.3 Annual Review
The approved dependency matrix (Section 4) SHALL be reviewed annually or whenever
a major dependency version is upgraded, to account for upstream license changes.

---

## 7. ISAE Audit Evidence

The following artifacts serve as audit evidence for license compliance:

| Evidence | Location | Description |
|---|---|---|
| `LICENSE` | `/LICENSE` | Apache 2.0 full text |
| `NOTICE` | `/NOTICE` | Third-party component attributions (go-licenses generated) |
| `go.mod` | `/go.mod` | Pinned dependency versions |
| `go.sum` | `/go.sum` | Cryptographic dependency verification |
| `Makefile` target `license-check` | `/Makefile` | Automated license gate |
| CI pipeline license step | CI configuration | Automated enforcement |

---

## 8. Traceability Matrix

| Requirement | ADR Reference | Evidence |
|---|---|---|
| LR-001 – LR-006 | ADR-001, ADR-004 (LGPL) | `NOTICE`, `go-licenses check` |
| LR-007 | ADR-002 (Containers) | OCI image manifests |
| LR-008 | — | Git history, code review |
