---
document-id: ADR-016
title: Queue vSphere Builds That Share the Build Address
status: Accepted
date: 2026-12-18
deciders: Platform Engineering (image owner approval 2026-12-18)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-016 — Queue vSphere Builds That Share the Build Address

## Status

**Accepted**

---

## Context

With `buildIPv4` every build VM gets the same static build address. A second build
that started while another one was running failed with `IMAGEBUILDER_ADDRESS_IN_USE`
(1.5.0-b00122 next to 1.4.0-b00121).

## Decision

Before the import, a vSphere cloud-image build checks the build folder for a powered-on
build VM of another build (only when a build network is configured). If there is one,
the provider answers phase `Pending` with a message naming the VM and imports nothing;
`startOnce` does not remember such a state, so the next reconcile asks again. The
operator maps `Pending` to the step `Build` = Pending and the condition
`Queued=True` (reason `RemoteBuildQueued`), clears the condition once the build runs and
never fails the image for it. The build timeout still counts from the start of the
VMImage.

## Consequences

- Builds run one at a time on the shared address; the queue order is the order of the
  operator's retries, not strictly FIFO.
- A build VM left powered on by a failed build (`keepFailedBuild`) blocks the queue until
  it is removed.
