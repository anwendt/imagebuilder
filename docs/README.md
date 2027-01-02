---
title: Documentation Index — VM Image Builder
version: 1.1.0
date: 2027-01-02
classification: Internal
purpose: ISAE Audit Navigation
---

# Documentation Index — VM Image Builder

This directory contains the complete controlled documentation for the VM Image Builder system.
Documents support audit traceability; requirements and accepted decisions alone
are not proof of implementation or certification. The current implementation
review is pinned to v0.6.16 / `1b8b357` (2027-01-02).

---

## Architecture

| Document | Description |
|---|---|
| [ARCHITECTURE.md](architecture/ARCHITECTURE.md) | Complete system architecture description (ISAE audit document) |
| [Implementation Audit](architecture/implementation-audit.md) | Code/ADR map, historical errata and implementation limits |
| [Architecture Diagrams](architecture/diagrams.md) | Mermaid workflow and use-case diagrams |

## Getting Started

| Document | Description |
|---|---|
| [Quickstart](getting-started/quickstart.md) | Install, test, and validate the operator in a cluster |
| [Ubuntu through vRA](../examples/argocd/vsphere-ubuntu-vra/README.md) | Production-derived vSphere golden image, Content Library promotion, vRA image mapping and guest checks |

## User Guide

| Document | Description |
|---|---|
| [VMImage Authoring Guide](user-guide/vmimage.md) | Source, guest access, provisioners, targets, and artifact storage |
| [Git-backed Provisioner Scripts](user-guide/git-provisioners.md) | Use Git repositories with ordered shell scripts for image customization |
| [VM Image Evidence](user-guide/evidence.md) | Guest evidence outbox, controller-published and signed VM image descriptors, verify boot (ADR-011) |

## Operations

| Document | Description |
|---|---|
| [Local ARM64 Builds](operations/arm64-builds.md) | Packaged QEMU/UEFI defaults, ISO media and executable boot gate |
| [Operator Operations Guide](operations/operator.md) | Deployment, flags, scheduling, metrics, webhooks, cleanup |
| [Evidence Publisher](operations/evidence-publisher.md) | Chart values, flags, secrets, RBAC, troubleshooting of the ADR-011 publication Job |
| [Production Readiness](operations/production-readiness.md) | Release images, policy flags, CI gates, and rollout checklist |
| [AWS Remote Build](operations/aws-remote-build.md) | AWS remote build configuration, IAM, SSM provisioning, cleanup |
| [vSphere Provider Operations](operations/vsphere-provider.md) | vSphere OVA/OVF import, Content Library publishing, and validation |
| [Azure Provider Operations](operations/azure-provider.md) | Azure Managed Image and Compute Gallery publishing |
| [Azure Provider Runbook](operations/azure-provider-runbook.md) | Azure rollback, quota, throttling, metrics, and troubleshooting |
| [OpenStack Provider Operations](operations/openstack-provider.md) | Glance upload and Nova-backed remote builds |
| [GCP Provider](operations/gcp-provider.md) | Local GCE archive import and remote image/snapshot copies |
| [Automatic Maintenance](operations/automatic-maintenance.md) | Dependabot trust boundaries, release gates and recovery |
| [Namespace-scoped Mode](operations/namespace-scoped-mode.md) | Restricted watch namespace and RBAC |
| [Troubleshooting](operations/troubleshooting.md) | Common failure modes and diagnostics |

## Security

| Document | Description |
|---|---|
| [Security Guide](security/security.md) | Supply chain, runtime hardening, credentials, network policy, TLS |

## Development

| Document | Description |
|---|---|
| [Development Guide](development/development.md) | Tooling, generation, tests, builds, style |
| [Init-container Provisioner Contract](development/provisioner-contract.md) | Current JSON wire format and lifecycle |
| [External Provider SDK](development/provider-sdk.md) | SDK and starter-template guide for external providers |

## Requirements

| Document | Title |
|---|---|
| [REQ-001](requirements/REQ-001-functional-requirements.md) | Functional Requirements |
| [REQ-002](requirements/REQ-002-non-functional-requirements.md) | Non-Functional Requirements |
| [REQ-003](requirements/REQ-003-license-compliance-requirements.md) | License & Compliance Requirements |
| [REQ-004](requirements/REQ-004-security-requirements.md) | Security Requirements (Baseline) |
| [REQ-005](requirements/REQ-005-operational-requirements.md) | Operational Requirements |
| [REQ-006](requirements/REQ-006-development-standards.md) | Development Standards — TDD & Twelve-Factor App |
| [REQ-007](requirements/REQ-007-supply-chain-security.md) | Supply Chain Security — SLSA Build Level 1 & 2 |
| [REQ-008](requirements/REQ-008-application-security-owasp.md) | Application Security — OWASP Top 10 & ASVS |
| [REQ-009](requirements/REQ-009-owasp-samm.md) | Software Assurance Maturity — OWASP SAMM v2.0 |
| [REQ-010](requirements/REQ-010-secure-coding-openssf.md) | Secure Coding Standards (SEI CERT) & OpenSSF Best Practices |

## Architecture Decision Records

| ID | Title | Status |
|---|---|---|
| [ADR-001](adr/ADR-001-no-packer.md) | Do Not Use HashiCorp Packer | Accepted |
| [ADR-002](adr/ADR-002-providers-as-separate-containers.md) | Platform Providers as Separate Kubernetes Containers | Accepted |
| [ADR-003](adr/ADR-003-provisioners-as-init-containers.md) | Complex Provisioners as Kubernetes Restartable Init Containers | Accepted |
| [ADR-004](adr/ADR-004-lgpl-as-external-processes.md) | LGPL Dependencies Accessed Only as External Processes | Accepted |
| [ADR-005](adr/ADR-005-protobuf-versioned-contract.md) | Protobuf Schema as Versioned and Immutable Provider Contract | Accepted |
| [ADR-006](adr/ADR-006-no-go-plugin-mechanism.md) | No Go Plugin Mechanism (.so Files) | Accepted |
| [ADR-007](adr/ADR-007-remote-build-provider-contract.md) | Remote Build as Provider-Owned Execution Mode | Accepted |
| [ADR-008](adr/ADR-008-vm-image-evidence-contract.md) | Provider-Neutral VM Image Evidence Contract | Accepted, extended by ADR-011 (publisher=controller) |
| [ADR-009](adr/ADR-009-vsphere-build-vm-guard-and-cloud-image-builds.md) | vSphere Build VM Guard and Cloud-Image Remote Builds | Accepted; evidence limitation superseded by ADR-011 |
| [ADR-010](adr/ADR-010-image-derivation-and-immutable-versions.md) | Image Derivation From Published Base Images and Immutable Versions | Accepted |
| [ADR-011](adr/ADR-011-controller-published-vm-image-evidence.md) | Guest-Collected, Controller-Published VM Image Evidence | Accepted |
| [ADR-012](adr/ADR-012-build-versions-and-published-artifact-deletion.md) | SemVer Build Versions and Explicit Deletion of Published Build Artifacts | Accepted |
| [ADR-013](adr/ADR-013-promoted-name-by-in-place-rename.md) | Promoted Image Name by In-Place Rename of the Published Image | Accepted |
| [ADR-014](adr/ADR-014-vsphere-hardware-version-upgrade.md) | vSphere Cloud-Image Hardware Version Upgrade | Accepted |
| [ADR-015](adr/ADR-015-idempotent-remote-build-start.md) | Idempotent Remote Build Start per Build ID | Accepted |
| [ADR-016](adr/ADR-016-queue-builds-sharing-the-build-address.md) | Queue vSphere Builds That Share the Build Address | Accepted |
| [ADR-017](adr/ADR-017-vsphere-disk-enable-uuid.md) | vSphere Build VMs Carry disk.EnableUUID=TRUE | Accepted |

---

## Document Classification

Classification is recorded in each document's front matter. Several later ADRs
are classified Public; a single Internal label does not describe the whole set.

## Change Control

All documentation changes are version-controlled in Git. Changes to `Accepted` ADRs are not
permitted; a new superseding ADR must be created instead.
