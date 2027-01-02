# Ubuntu 26.04 golden image consumed by vRA

This example adapts an existing Ubuntu 26.04 (amd64) image workflow used with
vSphere and VMware Aria Automation / vRealize Automation (vRA). ImageBuilder
builds the image on vSphere and publishes a Content Library item. vRA consumes
that item through an image mapping; **vRA is not an ImageBuilder provider**.

The provider build uses Guest Operations rather than SSH or local KVM. Its
`remote.verifyBoot` gate boots the published item, verifies cloud-init hostname,
marker and VMware Tools, then removes that temporary verification VM. This is
distinct from the subsequent deployment through vRA.

## Origin and scope

The vRA-specific scripts are adapted from the existing `ubuntu-2604-base`
workflow: `00-base/30-cloud-init-datasource.sh`,
`00-base/40-system-update.sh`, `50-product/10-automation-user.sh` and
`99-cleanup/10-generalize.sh`. The OVA URL and SHA-256 come from its pinned
vSphere delivery contract. No new download/signature verification of that OVA
is claimed by this example; the provider checks its SHA-256 at build time.

The renderer reuses the repository's existing
[Ubuntu hardening role](../vsphere-ubuntu2604-hardened/ansible/roles/system)
and [evidence collector](../../evidence/ubuntu-evidence.sh). It embeds their
contents, so the resulting VMImage requires no private Git repository or
runtime Git credentials. Keep this directory in the repository when rendering;
the generated manifest is self-contained.

The adaptation retains the real first-boot fixes:

- cloud-init datasources `OVF, VMware, None` for vRA-supplied configuration;
- updates in a transient systemd unit, because upgrading VMware Tools may
  interrupt the Guest Operations process; failures propagate and waiting is bounded;
- a locked, initially keyless automation account, activated with a public SSH
  key by deployment-time cloud-init;
- `preserve_hostname: false`, clean machine-id/host keys/network seed, and
  loopback entries retained in `/etc/hosts`;
- credentials revoked by the provider after the last provisioner, so the
  cleanup script does not break its own Guest Operations session.

Internal CAs, private endpoints, inventory names, monitoring agents, bespoke
disk-layout tools and customer CIS exception lists are not included. The shared
hardening role is an example baseline, not a CIS compliance certification. The
automation account has passwordless sudo; choose privileges appropriate to your
deployment policy before using it as a production image.

## Files

| File | Purpose |
|---|---|
| `10-providerconfig.yaml` | vCenter inventory placeholders, guarded build folder, Content Library, verify boot |
| `20-platformprovider.yaml` | Optional external provider installation, verified v0.6.16 digest and required mTLS Secret references |
| `generate.py`, `scripts/` | Non-secret guest settings and production-derived provisioning/generalization |
| `40-vmimage.yaml` | Generated, self-contained ImageBuilder build request |
| `50-vra-cloud-template.yaml` | Aria Automation Assembler template consuming the image mapping |
| `verify-vra-guest.sh` | Read-only checks inside a disposable vRA-deployed guest |

## 1. Prepare vSphere and ImageBuilder

Install the published ImageBuilder chart and its production prerequisites as in
the [quickstart](../../../docs/getting-started/quickstart.md). Use v0.6.16 or
newer for hardware-version and disk UUID handling. The
[vSphere guide](../../../docs/operations/vsphere-provider.md) describes required
vCenter privileges, networking and Guest Operations access.

Configure these environment-owned resources:

- vCenter credentials Secret `vsphere-credentials` in `imagebuilder-system`,
  with `username` and `password`, supplied through your secret manager;
- trusted vCenter/ESXi certificates and the appropriate `spec.networkAccess`
  allow-list for private inventory endpoints;
- existing datacenter, cluster/resource pool, datastore, build network and
  Content Library;
- a dedicated build folder whose name starts with `imagebuilder`, and a separate
  published-template folder outside that build folder;
- DHCP and outbound package/tool access for build/verify VMs, or a reserved
  build address plus `buildIPv4`, `buildGateway`, `buildDNS`;
- if installing `20-platformprovider.yaml`, the mTLS CA/client/server Secrets
  from the [transport guide](../../../docs/operations/operator.md#provider-transport-boundary).
  Its server certificate must cover `provider-vsphere.imagebuilder-system.svc`.

Use the existing healthy `PlatformProvider/vsphere` when one is already
installed. Otherwise customize and install `20-platformprovider.yaml`; provider
installations are cluster-scoped and shared. Replace inventory placeholders in
`10-providerconfig.yaml`, then apply that file explicitly:

```bash
kubectl apply -f examples/argocd/vsphere-ubuntu-vra/10-providerconfig.yaml
```

Do not apply the entire directory to Kubernetes: `50-vra-cloud-template.yaml`
belongs to Aria Automation, not to the Kubernetes API.

## 2. Render and request the image build

From the repository root:

```bash
python3 examples/argocd/vsphere-ubuntu-vra/generate.py --check
python3 examples/argocd/vsphere-ubuntu-vra/generate.py \
  --name ubuntu-2604-vra-v1-0-0-b00001 \
  --version 1.0.0-b00001 \
  --automation-user imageadmin
kubectl apply --dry-run=server -f examples/argocd/vsphere-ubuntu-vra/40-vmimage.yaml
kubectl apply -f examples/argocd/vsphere-ubuntu-vra/40-vmimage.yaml
kubectl -n imagebuilder-system wait \
  --for=jsonpath='{.status.phase}'=Ready \
  vmimage/ubuntu-2604-vra-v1-0-0-b00001 --timeout=3h
```

`--apt-proxy http://proxy.example.org:3128`, `--timezone` and `--keymap` are
optional. Settings go into a quoted `/etc/imagebuilder/build.env` file, because
ordinary vSphere shell provisioners do not receive arbitrary environment
variables. Cleanup removes both the file and apt proxy configuration. Use no
proxy credentials in these settings. The default checked-in manifest has no
proxy and contains no credentials.

For signed SBOM, vulnerability report and provenance, first configure the
[controller evidence publisher](../../../docs/operations/evidence-publisher.md),
then render with your own registry repository:

```bash
python3 examples/argocd/vsphere-ubuntu-vra/generate.py \
  --name ubuntu-2604-vra-v1-0-1-b00001 --version 1.0.1-b00001 \
  --evidence-repository oci://ghcr.io/your-org/vmimages
```

This inserts exactly one controller-mode evidence step before generalization
and enables the fixable HIGH/CRITICAL gate. The basic checked-in request has no
evidence requirement; enable this mode for deployments that require signed
promotion evidence. Tool and scanner DB access must be available to the guest.
The production-derived report compaction retains every vulnerability and all
severity/fix fields, while removing repeated descriptive text. The package SBOM
is retained separately; the provider still enforces the 900 KiB compressed
outbox limit and fails closed if it is exceeded.

Record the resulting Content Library item ID and hygiene result:

```bash
kubectl -n imagebuilder-system get vmimage ubuntu-2604-vra-v1-0-0-b00001 \
  -o jsonpath='{.status.images} {"\n"}'
kubectl -n imagebuilder-system get vmimage ubuntu-2604-vra-v1-0-0-b00001 -o yaml
```

A script change is a new image build/version. Promotion of a tested image can
rename the same published item without rebuilding:

```bash
kubectl -n imagebuilder-system annotate vmimage ubuntu-2604-vra-v1-0-0-b00001 \
  imagebuilder.io/promoted-name=ubuntu-2604-v1.0.0 \
  imagebuilder.io/artifact-deletion-policy=Retain --overwrite
```

Wait for `PromotedNameApplied=True`; verify that the Content Library item ID is
unchanged. Retention is explicit: the example uses `Retain`, so deleting the
VMImage does not delete the published item. See ADR-012/013 for opt-in deletion
of unpromoted builds and promotion semantics.

## 3. Expose the image to vRA

In your vRA project/cloud zone, refresh vSphere inventory/data collection. Create
or update image mapping **ubuntu-2604** to select the promoted Content Library
item for the correct vCenter/region. Resolve the item by its recorded ID; a
rename does not automatically update an existing mapping or prove that inventory
has refreshed. ImageBuilder does not configure vRA mappings.

Ensure a flavor mapping (the example uses `small`) and an existing network with
the configured `networkTag` are available to the project. Import
`50-vra-cloud-template.yaml` into Assembler, validate it there and deploy one
disposable VM. Supply a public OpenSSH key and a hostname. If you changed the
build's automation username, update the template's `users` entry accordingly.

The template is a public Assembler equivalent of the original consumer's
image-mapping plus cloud-init boot configuration; it requires no private
PlatformFactory/Crossplane CRDs. Its `Cloud.vSphere.Machine` inputs follow the
[Aria Automation 8.18 resource schema](https://developer.broadcom.com/xapis/aria-automation-8.18-resource-type-schema/latest/data-structures/Cloud.vSphere.Machine/).
Validate against the schema/version of your own vRA installation. The sample
uses dynamic network assignment; static IP customization requires a separate
test of your network profile and cloud-init/customization interaction.

## 4. Validate the deployed guest

Copy `verify-vra-guest.sh` to the disposable VM and run:

```bash
sudo sh verify-vra-guest.sh ubuntu-vra-example
```

It checks cloud-init completion, the requested hostname, regenerated host keys,
machine-id, loopback resolution, the deployment marker and VMware Tools. With
two test VMs, compare their machine IDs and SSH host-key fingerprints; both must
differ. Verify SSH key access for `imageadmin` and the absence of the temporary
build login. Destroy the disposable deployments through vRA after validation.

The adapted example is locally checked for generation, admission validity,
shell syntax and static analysis. It has not been newly deployed into a real
vCenter/vRA environment by this change; the original operational workflow is
the source of its provisioning fixes, not a claim that every target environment
is already validated.
