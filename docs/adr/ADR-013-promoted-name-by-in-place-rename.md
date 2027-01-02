---
document-id: ADR-013
title: Promoted Image Name by In-Place Rename of the Published Image
status: Accepted
date: 2026-12-18
deciders: Platform Engineering (image owner approval 2026-12-18)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-013 — Promoted Image Name by In-Place Rename of the Published Image

## Status

**Accepted**

---

## Context

ADR-012 introduced build versions (`1.4.0-b00088`) that become a SemVer release by
promotion, without a rebuild. On vSphere the Content Library item carries the
VMImage name, for example `ubuntu-2604-base-v1-4-0-b00088-vsphere-fci-c042`.
After promotion the library still shows the build name, so vSphere administrators
cannot tell a promoted (productive) image from a temporary build image.

Rebuilding under the release name is not acceptable: the bits must stay exactly
the tested artifact. A Kubernetes object cannot be renamed either, and a new
`VMImage` would be a new build.

---

## Decision

1. **Declarative request.** The annotation `imagebuilder.io/promoted-name` on a
   finished (`Ready`) remote-build `VMImage` names the published image. It is an
   annotation, not spec: a spec change would raise the generation, and a
   promotion must not look like a rebuild (same reasoning as ADR-012). The webhook
   accepts `^[a-z0-9][a-z0-9._-]{0,127}$`.
2. **No new RPC.** The core calls `ReconcileRemoteBuild` once more on the finished
   build with the optional `RemoteBuildRequest.published_name` (contract v1, field
   24). A provider that renames returns the image with the new name; any other
   provider returns `PublishedNameNotApplicable` (terminal).
3. **vSphere renames in place.** The Content Library item is renamed through the
   vAPI (`PATCH /com/vmware/content/library/item/id:<id>`). Item id, content and
   description (including the `imagebuilder build <buildID>` ownership marker)
   stay. The provider
   - refuses items without the marker of this build,
   - is idempotent (an item that already has the name is a no-op),
   - refuses to overwrite: when another item of the library already has the name,
     it fails with `PublishedNameConflict`,
   - only acts on finished builds (verify boot passed).
4. **Azure and other providers do not rename.** Azure gallery versions are SemVer
   already (`1.4.0-b00012` maps to `1.4.12`, ADR-012) and managed images are not
   consumed by name. They return `PublishedNameNotApplicable`; the condition
   records that, nothing is changed.
5. **Status.** On success `status.promotedName` holds the name and the condition
   `PromotedNameApplied` is `True`. A terminal refusal sets the condition to
   `False` with the reason (`PublishedNameConflict`, `PublishedNameInvalid`,
   `PublishedItemMissing`, `PublishedNameNotApplicable`, `PublishedNameNotApplied`)
   and is not retried until the annotation value changes; transient errors are
   retried. A refused promotion never fails the image. `status.images[].imageRef`
   (the item id) is unchanged.
6. **Deletion keeps working.** ADR-012 deletion addresses the item by id and checks
   the marker in the description, not the name, so a renamed item is still found.

---

## Rationale

- Rename in place keeps the id and the bits: no copy, no rebuild, no second
  artifact whose provenance would need proving.
- Consumers that reference the item by id are unaffected. Consumers that select by
  name (for example a vRA image mapping created after promotion) use the release
  name. vRA discovers library items by data collection; a mapping created before
  the rename must be re-checked after the next collection.
- Reusing `ReconcileRemoteBuild` keeps provider contract v1 additive.

---

## Alternatives Considered

| Alternative | Why not |
| --- | --- |
| Clone the item under the release name | Second copy, doubles storage, the release is not the tested item. |
| Rebuild under the release name | Violates "promotion does not rebuild". |
| `spec.publish.releaseName` | Spec change raises the generation and invites a rebuild. |
| New `PromoteImage` RPC | Larger contract change for one optional string. |

---

## Consequences

- Promotion adds the annotation next to `artifact-deletion-policy: Retain`.
- Provider contract v1 gains optional `published_name` (field 24); older providers
  ignore it and the core records `PublishedNameNotApplied`.
- Between build and promotion the item name is the build name.

---

## Related Documents

- ADR-010 immutable versions, ADR-012 build versions and deletion
- ubuntu-2604-base ADR-0004 (build versions and promotion)
