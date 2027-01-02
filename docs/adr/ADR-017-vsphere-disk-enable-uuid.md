---
document-id: ADR-017
title: vSphere Build VMs Carry disk.EnableUUID=TRUE
status: Accepted
date: 2026-12-19
deciders: Platform Engineering (image owner approval 2026-12-19)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-017 — vSphere Build VMs Carry disk.EnableUUID=TRUE

## Status

**Accepted**

---

## Context

vSphere CSI locates a disk in the guest by its UUID. vSphere only exposes disk UUIDs
when the VM has `disk.EnableUUID=TRUE`. The Ubuntu cloud OVA does not set it and nothing
in the provider did, so PVC mounts on clusters built from the images failed with
`MountVolume.MountDevice failed ... disk not attached to node`.

## Decision

Before a build VM is published (template, clone and content library paths alike) the
provider sets `disk.EnableUUID=TRUE` in the VM's extraConfig and reads it back; the
build fails if the key is not set afterwards. The step is idempotent and runs on the
powered-off VM, after the guest shutdown and before the build configuration is scrubbed.
Only guestinfo keys are scrubbed, so the key survives into the published item.

## Consequences

- Images built with v0.6.13 or later carry the key; older images must be rebuilt.
- No new configuration option: CSI needs the key, so it is always set.
