# Documentation and ADR implementation audit

Reviewed on 2027-01-02 against release **v0.6.16**, commit
`1b8b3578b0b97c676298d945ab49c750a7d80578`.

This is the current implementation map. Accepted ADRs and historical release
notes are preserved as decision/release records. Their embedded examples and
version tables are snapshots; use the current code and guides below for wire
formats, runtime defaults and supported scopes. A requirements document states
an intended control; its existence does not prove that the control is enforced.

## Findings and corrections

| Area | Finding | Current documentation |
|---|---|---|
| Installation | Examples called 0.5.0 the latest chart. | Examples pin the verified 0.6.16 chart. Source chart defaults remain a baseline; release packaging sets versions and eight image digests. |
| Build engine | Architecture/context described installed libvirt and diskimage-builder backends. | Local builds use QEMU exec/QMP; remote builds are provider-owned. Neither libvirtd nor diskimage-builder is installed or required. |
| Dependencies | Architecture and license matrix listed old Go/SDK versions. | Aligned with both `go.mod` files and Dockerfiles. |
| Provider API | Older summaries list six RPCs and an incorrect service name/Empty type. | `PlatformProvider` has eight RPCs, including remote reconcile/cleanup; `Empty` is declared in the local proto package. |
| Provisioner API | ADR-003's nested JSON and `artifacts` output differ from the implemented wire format. | [Current provisioner contract](../development/provisioner-contract.md) follows the actual Go JSON tags. |
| Security | Guides omitted PlatformProvider admission and denied the implemented upload-to-provider path. | All three validating webhooks and explicitly scoped upload-Job gRPC ingress are documented. Production Helm requires mTLS. |
| Scheduling | Architecture required libvirtd and obsolete build-node labels. | KVM is optional; dedicated-node selectors/toleration match admission and the pod assembler. |
| Licensing | QEMU was incorrectly labelled Apache-2.0; MPL-2.0 was labelled ASF Category A. | QEMU is GPLv2 with component-specific licenses; ASF lists MPL-2.0 under Category B. Go checks do not inventory OS packages. |
| Navigation | ADR-001 and later ADRs/operations guides were missing from indexes. | The ADR index covers all 17 records; documentation navigation links to current guides and this audit. |
| Contributor context | CLAUDE.md retained the old Unix-socket provider topology. | It points to the shared maintained AGENTS.md context. |

## ADR-to-code map

“Present” below means that the decision has corresponding implementation and
tests/source evidence. It does not certify every historical example, all
deployment environments or a live cloud build.

| ADR | Code evidence | Assessment / current qualification |
|---|---|---|
| 001 — no Packer | [Go modules](../../go.mod), [builder image](../../Dockerfile.builder), [engine](../../pkg/builder/engine.go) | No Packer dependency/runtime. QEMU license and diskimage-builder implementation claims in the historical rationale need the errata below. |
| 002 — provider containers | [provider controller](../../pkg/controller/provider/reconciler.go), [gRPC adapter](../../pkg/plugin/grpc/adapter.go), [NetworkPolicies](../../charts/imagebuilder/templates/networkpolicies.yaml) | Present: Deployments, ClusterIP TCP/50051 and optional transport mTLS; production chart requires mTLS. Managed upload Jobs are also authorized clients. |
| 003 — restartable init provisioners | [pod assembler](../../pkg/controller/buildpod/assembler.go), [wire types](../../pkg/provisioner/interface.go) | Present. In-process execution is in the builder. The old nested JSON example is not the current contract. |
| 004 — no linked LGPL | [QMP](../../pkg/builder/qmp.go), [process runner](../../pkg/builder/process.go), [Dockerfile](../../Dockerfile.builder) | Present: direct external QEMU, no libvirt binding/daemon. Process separation does not remove bundled-package license obligations. |
| 005 — versioned protobuf | [proto](../../api/provider/v1/provider.proto), [SDK](../../pkg/provider/sdk/types.go) | v1 contains additive remote-build, evidence, upload-session and promotion fields. Use the actual eight-RPC service, not the historical six-RPC summary. |
| 006 — no Go plugin loader | [registry](../../pkg/plugin/registry.go), [operator](../../cmd/operator/main.go), [Go provider interface](../../pkg/plugin/platform/interface.go) | Present. Built-ins register factories/prototypes; operations use fresh instances. The historical Register/Init snippet is illustrative. |
| 007 — provider-owned remote mode | [reconciler](../../pkg/controller/vmimage/reconciler.go), [remote interfaces](../../pkg/plugin/platform/interface.go), [GCP guide](../operations/gcp-provider.md) | Present. GCP remote mode copies images/snapshots; it does not provision a temporary guest. |
| 008 — evidence policy | [API](../../api/v1alpha1/vmimage_types.go), [core evidence tests](../../pkg/controller/vmimage/evidence_test.go), [Azure implementation](../../plugins/azure/remote_client.go) | Provider-published policy/marker validation exists. Provider capabilities apply; controller publication is the ADR-011 extension, not local-builder evidence support. |
| 009 — vSphere VM guard | [guard](../../plugins/vsphere/guard.go), [guard simulator tests](../../plugins/vsphere/guard_simulator_test.go), [cloud-image deployment](../../plugins/vsphere/cloudimage_deploy.go) | Present. The old vSphere evidence limitation is superseded by ADR-011. |
| 010 — derivation/immutable versions | [vSphere source path](../../plugins/vsphere/remote_client.go), [Git source checkout](../../pkg/provisioner/source/git.go) | Provider-native source reuse exists. Immutable Git-ref enforcement remains an orchestration policy/follow-up, not a core admission guarantee. Universal provider immutability is not established by this documentation review. |
| 011 — controller evidence | [bundle validation](../../pkg/evidence/bundle.go), [publication controller](../../pkg/controller/vmimage/evidence_publication.go), [publisher Job](../../pkg/controller/evidencejob/job.go), [publisher scripts](../../pkg/controller/evidencejob/scripts.go) | Present, opt-in. Azure/vSphere Linux outbox retrieval and verify boot are provider-specific; publication uses separate configured credentials. |
| 012 — build versions/deletion | [Azure version mapping](../../plugins/azure/remote_client.go), [deletion test](../../pkg/controller/vmimage/artifact_deletion_test.go), [vSphere cleanup](../../plugins/vsphere/remote_client.go) | Present. Published-image deletion is explicit, ownership-checked and provider-specific; OCI evidence is not deleted. This qualifies ADR-010's original no-deletion statement. |
| 013 — promoted name | [core](../../pkg/controller/vmimage/promoted_name.go), [vSphere promotion](../../plugins/vsphere/promote.go), [promotion tests](../../pkg/controller/vmimage/promoted_name_test.go) | Present. vSphere renames in place; unsupported providers record a refusal. A promotion does not rebuild or change the artifact ID. |
| 014 — hardware version | [implementation](../../plugins/vsphere/hwversion.go), [tests](../../plugins/vsphere/hwversion_test.go) | Present: highest common create-supported version, optional override, vmx-15 floor. The upgrade belongs to the cloud-image import path. |
| 015 — idempotent starts | [implementation](../../plugins/vsphere/startonce.go), [concurrency tests](../../plugins/vsphere/startonce_test.go) | Present, provider-process-local. The two-hour age is opportunistic eviction of other entries on subsequent starts, not a guaranteed timer or durable restart checkpoint. |
| 016 — shared-address queue | [queue](../../plugins/vsphere/buildqueue.go), [queue tests](../../plugins/vsphere/buildqueue_test.go), [core reconciliation](../../pkg/controller/vmimage/reconciler.go) | Present: Pending/retry, non-FIFO. Failed powered-on build VMs may block the queue. |
| 017 — disk UUID | [implementation](../../plugins/vsphere/diskuuid.go), [simulator tests](../../plugins/vsphere/diskuuid_test.go) | Present: set/read back disk.EnableUUID before publication. Previously built images are not modified. |

## Implementation gaps and limits retained explicitly

1. **Local ARM64 ISO guest runtime — corrected in the combined release.**
   The standard builder now packages `qemu-system-aarch64` and AArch64 UEFI.
   Required CI gates boot a real ARM64 Linux guest on AMD64 and ARM64 container
   hosts, read seed media and verify a guest-written disk marker. This does not
   certify every unattended OS installer or production KVM configuration. See
   [ARM64 validation limits](../operations/arm64-builds.md).
2. **External-provider starter is not yet a turnkey standalone image.** Its
   [module](../../templates/provider/go.mod) replaces the SDK with `../..`, its
   [main](../../templates/provider/cmd/provider/main.go) defaults to :9443 while
   the managed Service targets :50051, and its
   [Dockerfile](../../templates/provider/Dockerfile) copies no go.sum. The
   [SDK guide](../development/provider-sdk.md) lists the required adjustments
   before a standalone container build/deployment. No runtime source is changed
   as part of this documentation audit.
3. **Release baseline versus source defaults.** Source `Chart.yaml` and values
   retain 0.5.0-era baseline references. The release controller packages 0.6.16
   with all eight current core digests. A source install is not equivalent to
   installing the published 0.6.16 chart. The provider template requires the
   explicit release dependency adjustment documented above.
4. **License checks have bounded coverage.** `go-licenses` reports/checks Go
   packages; it does not prove redistribution compliance of Debian, QEMU,
   Python/Ruby provisioner packages or every container layer. Preserve their
   license information and assess package distribution separately.

The original documentation audit did not change runtime behavior. The combined
release additionally includes the ARM64 correction above and the
[security boundary fixes](../security/owasp-review.md). Live cloud E2E remains
separate from the deterministic Linux guest boot gates.

## Primary sources and maintenance

- [QEMU license](https://www.qemu.org/docs/master/about/license.html).
- [ASF third-party license categories](https://www.apache.org/legal/resolved.html)
  (MPL-2.0 is under Category B).
- [Automatic maintenance and verification](../operations/automatic-maintenance.md).

For subsequent reviews, compare both modules, Dockerfiles, proto/Go interfaces,
CRD scopes and JSON tags, command flags, chart policies, workflow inventory and
ADR implementation/tests. Check relative Markdown links and Makefile targets.
Update this dated baseline when implementation changes; preserve accepted ADR
decisions and create a superseding ADR if a decision itself changes.
