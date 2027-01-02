---
title: Architecture Decision Records Index
version: 1.1.0
date: 2027-01-02
classification: Internal
---

# Architecture Decision Records (ADR) Index — VM Image Builder

Architecture Decision Records document significant design decisions made during
the development of the VM Image Builder. Each ADR captures the context, decision,
rationale, alternatives considered, and consequences.

ADRs are immutable once accepted. Superseded decisions create a new ADR that
references the old one.

## Current implementation review

All 17 records were compared with the v0.6.16 code on 2027-01-02. Read the
[implementation map and historical errata](../architecture/implementation-audit.md)
for verified coverage, current contracts and limitations. Accepted decisions
remain unchanged; historical examples are not current wire schemas.

## Records

| ID | Title | Status |
|---|---|---|
| [ADR-001](ADR-001-no-packer.md) | Do Not Use HashiCorp Packer | Accepted |
| [ADR-002](ADR-002-providers-as-separate-containers.md) | Platform Providers as Separate Kubernetes Containers | Accepted |
| [ADR-003](ADR-003-provisioners-as-init-containers.md) | Complex Provisioners as Kubernetes Restartable Init Containers | Accepted |
| [ADR-004](ADR-004-lgpl-as-external-processes.md) | LGPL Dependencies Accessed Only as External Processes | Accepted |
| [ADR-005](ADR-005-protobuf-versioned-contract.md) | Protobuf Schema as Versioned and Immutable Provider Contract | Accepted |
| [ADR-006](ADR-006-no-go-plugin-mechanism.md) | No Go Plugin Mechanism (.so Files) | Accepted |
| [ADR-007](ADR-007-remote-build-provider-contract.md) | Remote Build as Provider-Owned Execution Mode | Accepted |
| [ADR-008](ADR-008-vm-image-evidence-contract.md) | Provider-Neutral VM Image Evidence Contract | Accepted, extended by ADR-011 (publisher=controller) |
| [ADR-009](ADR-009-vsphere-build-vm-guard-and-cloud-image-builds.md) | vSphere Build VM Guard and Cloud-Image Remote Builds | Accepted; evidence limitation superseded by ADR-011 |
| [ADR-010](ADR-010-image-derivation-and-immutable-versions.md) | Image Derivation From Published Base Images and Immutable Versions | Accepted |
| [ADR-011](ADR-011-controller-published-vm-image-evidence.md) | Guest-Collected, Controller-Published VM Image Evidence | Accepted |
| [ADR-012](ADR-012-build-versions-and-published-artifact-deletion.md) | SemVer Build Versions and Explicit Deletion of Published Build Artifacts | Accepted |
| [ADR-013](ADR-013-promoted-name-by-in-place-rename.md) | Promoted Image Name by In-Place Rename of the Published Image | Accepted |
| [ADR-014](ADR-014-vsphere-hardware-version-upgrade.md) | vSphere Cloud-Image Hardware Version Upgrade | Accepted |
| [ADR-015](ADR-015-idempotent-remote-build-start.md) | Idempotent Remote Build Start per Build ID | Accepted |
| [ADR-016](ADR-016-queue-builds-sharing-the-build-address.md) | Queue vSphere Builds That Share the Build Address | Accepted |
| [ADR-017](ADR-017-vsphere-disk-enable-uuid.md) | vSphere Build VMs Carry disk.EnableUUID=TRUE | Accepted |

## ADR Status Values

| Status | Meaning |
|---|---|
| Proposed | Decision is under discussion |
| Accepted | Decision is final; implementation coverage is tracked in the review above |
| Deprecated | Decision is outdated but not yet replaced |
| Superseded | Decision has been replaced by a newer ADR |

## Template

New ADRs follow this structure:

```markdown
# ADR-NNN — Title

## Status
## Context
## Decision
## Rationale
## Alternatives Considered
## Consequences
## Related Documents
```
