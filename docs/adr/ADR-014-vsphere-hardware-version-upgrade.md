---
document-id: ADR-014
title: vSphere Cloud-Image Hardware Version Upgrade
status: Accepted
date: 2026-12-18
deciders: Platform Engineering (image owner approval 2026-12-18)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-014 — vSphere Cloud-Image Hardware Version Upgrade

## Status

**Accepted**

---

## Context

The Ubuntu cloud OVA is authored with virtual hardware version `vmx-10`. The
vSphere provider imported it and never changed the version, so every published
image (and every VM cloned from it) was `vmx-10`. vSphere CSI refuses to attach
volumes to such VMs: `CnsFault ... A minimum version of 'vmx-13' is required`
(officially supported minimum: `vmx-15`).

## Decision

After the OVA import and before sizing, publishing and promotion, the provider
upgrades the powered-off build VM (`UpgradeVM`).

- Default target: the highest hardware version supported by **all** hosts of the
  compute resource that owns the target resource pool (minimum over the hosts,
  from `EnvironmentBrowser.QueryConfigOptionDescriptor`), or by the configured
  `host` when one is set. Images therefore stay deployable on every host.
- Override: ProviderConfig extra `hardwareVersion` (`vmx-19` or `19`).
- The build fails terminally with `HardwareVersionTooLow` when the resulting
  version is below `vmx-15`; the build VM is destroyed.
- The version is carried in the operation ref and reported in the Done message,
  the hygiene check `vsphere-hardware-version-vmx-NN` and the image tag
  `imagebuilder.io/hardware-version`.

## Rationale

The minimum over all hosts avoids images that cannot be cloned on older hosts of
the cluster; an explicit override covers deliberate pinning. A hard floor turns a
silent runtime failure of CSI into a clear build failure.

## Alternatives Considered

- Fixed version in the provider: breaks on clusters with older hosts.
- Upgrade at deploy time in the consumer: every consumer would have to know; the
  image would still be mislabelled.

## Consequences

- Existing images stay `vmx-10` and must be rebuilt.
- Library-source and clone builds inherit the version of their source and are not
  upgraded.

## Related Documents

- ADR-009 vSphere build VM guard and cloud image builds
