---
document-id: ADR-012
title: SemVer Build Versions and Explicit Deletion of Published Build Artifacts
status: Accepted
date: 2026-12-18
deciders: Platform Engineering (image owner approval 2026-12-18)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-012 — SemVer Build Versions and Explicit Deletion of Published Build Artifacts

## Status

**Accepted**

---

## Context

Image repositories move to build versions first and SemVer only by promotion
(ubuntu-2604-base ADR-0004): every build is `<release>-b<NNNNN>`, a SemVer
pre-release such as `1.4.0-b00012`, and a release later reuses the tested build
without rebuilding. Two gaps in ImageBuilder block that flow:

1. Azure Compute Gallery versions must be `Major.Minor.Patch` (32-bit integers).
   ImageBuilder derived the gallery version from the image version and refused
   anything else, so a build version could not be published to a gallery.
2. Published images are immutable and **never deleted** (ADR-010). Deleting a
   `VMImage` only cleaned up build VMs, verify VMs and evidence bundles. Builds
   that are never promoted therefore left Content Library items and Gallery
   versions behind — there was no delete path, against the platform's
   create/update/delete rule.

---

## Decision

1. **Build versions on Azure.** When no gallery version is configured, an image
   version `M.m.p-bNNNNN` (exactly five digits, `N ≥ 1`) maps to the gallery
   version `M.m.(p × 100000 + N)` — `1.4.0-b00012` → `1.4.12`,
   `1.4.1-b00020` → `1.4.100020`. The mapping is deterministic, keeps the order
   of builds and stays within int32 (patch ≤ 21474). Plain `M.m.p` is used as is;
   any other version is still refused. vSphere and the evidence subject accept
   the build version unchanged (it is a valid OCI tag).
2. **Opt-in deletion of published images.** The annotation
   `imagebuilder.io/artifact-deletion-policy` takes `Retain` (default when unset)
   or `Delete`; any other value is refused by the webhook. It is an annotation,
   not spec, so a promotion can switch a build to `Retain` without triggering a
   rebuild. When a `VMImage` with `Delete` is deleted, the core sets
   `delete_published_image` (provider contract field 23) on `CleanupRemoteBuild`;
   build-time cleanups never set it.
3. **Providers delete only what they can prove they created.** vSphere deletes
   the Content Library item only when its description carries the line
   `imagebuilder build <buildID>` (the marker the build wrote); a foreign item
   fails the cleanup and stays. Azure deletes only the gallery version and the
   managed image recorded as `ownedGalleryVersion` / `ownedImage` in the
   operation ref (they did not exist before the build). Other providers ignore
   the field (they keep the images, as before).
4. Evidence in the OCI registry is not deleted by ImageBuilder; the consumer's
   clean-up removes the build's tags (the descriptors are content-addressed and
   may be shared by a promoted release tag).

---

## Rationale

- The promotion flow needs the tested bits to become the release; mapping build
  versions keeps a single artifact per build on every platform.
- Deletion stays opt-in and ownership-checked, so ADR-010's guarantee holds for
  everything that was not explicitly built as a disposable build.

---

## Alternatives Considered

| Alternative | Why not |
| --- | --- |
| `spec.deletionPolicy` field | A spec change on a terminal VMImage requires a new revision, i.e. a rebuild; promotion must not rebuild. |
| Separate gallery image definition for builds | A release would then point to a different definition than the build lineage; consumers resolve the artifact id from the catalog anyway. |
| `M.m.N` (drop the patch) | Loses the patch, and builds of a patch release could collide with earlier releases. |
| Delete evidence in ImageBuilder | Needs registry delete rights in the controller and could remove descriptors a release tag still references. |

---

## Consequences

- Image versions with a `-bNNNNN` suffix publish to Azure; the gallery version
  differs from the image version and is reported in the image ref.
- Deleting a `VMImage` with `Delete` removes its published image; GitOps prunes
  therefore become real deletions — only build requests carry `Delete`.
- Provider contract v1 gains optional field 23; older providers ignore it.

---

## Related Documents

- ADR-007 remote build provider contract, ADR-010 immutable versions,
  ADR-011 controller-published evidence
- ubuntu-2604-base ADR-0004 (build versions and promotion)
