---
document-id: ADR-015
title: Idempotent Remote Build Start per Build ID
status: Accepted
date: 2026-12-18
deciders: Platform Engineering (image owner approval 2026-12-18)
supersedes: —
superseded-by: —
classification: Public
---

# ADR-015 — Idempotent Remote Build Start per Build ID

## Status

**Accepted**

---

## Context

A vSphere cloud-image start (OVA import) takes about two minutes. The operator can
call `ReconcileRemoteBuild` for the same build a second time before it stored the
operation ref of the first call (observed: build 1.4.0-b00120). The second call found
the build VM of the first call as a "leftover of an interrupted attempt", destroyed it
and imported again; the operator kept the ref of the destroyed VM and the build failed
with `VirtualMachine ... has already been deleted`.

## Decision

Starting a build is idempotent per build ID inside the provider: calls for the same
build ID are serialized; the first successful start stores its state in memory, and
repeated calls without a stored ref return that state instead of importing again.
A failed start is not remembered. `CleanupRemoteBuild` forgets the entry; entries
expire after two hours. The destruction of a leftover VM stays for provider restarts.

## Consequences

- No second import and no destroyed VM for a repeated start call.
- After a provider restart an interrupted start is still redone from scratch (the
  leftover VM is removed), as before.
