# Local ARM64 ISO builds

Set `spec.os.arch: arm64` for an AArch64 guest. The standard builder image ships
`qemu-system-aarch64`, `qemu-system-x86_64`, `qemu-img`, `genisoimage` and the
Debian `qemu-efi-aarch64` firmware. It uses
`/usr/share/qemu-efi-aarch64/QEMU_EFI.fd` by default; no manual firmware path is
needed. Vendor Secure Boot enrollment example private keys are removed from
the image; this path does not configure or claim Secure Boot.

ARM64 ISO boot uses QEMU's `virt` machine, `cpu max` and software emulation
(`accel=tcg`) by default. Its target disk is an explicit MMIO VirtIO block
device. Installer and supplementary cloud-init/autounattend/kickstart/preseed
CD-ROMs use VirtIO SCSI rather than implicit IDE. Only the installer is assigned
the first boot index; writable disk follows it. AMD64 keeps its existing
machine/media path.

Both Linux/AMD64 and Linux/ARM64 container hosts can emulate an ARM64 guest.
An ARM64 container manifest alone does not establish that the guest boots.
KVM remains opt-in through `spec.build.security.enableKVM` and requires suitable
host architecture, `/dev/kvm` and the existing dedicated-node admission rules.
The automated gate below deliberately uses TCG, not KVM.

## Authoring

The following is a fragment of a VMImage, not a complete install request:

```yaml
spec:
  os:
    family: linux
    distribution: ubuntu
    version: "24.04"
    arch: arm64
  source:
    type: iso
    # Supply the ARM64 installer URL/checksum and unattended installer data.
  build:
    mode: local
    artifactStorage:
      type: pvc
```

Use the OS vendor's ARM64 installer and firmware-compatible bootloader. Configure
installer automation, guest readiness, provisioners and targets as described in
the [VMImage guide](../user-guide/vmimage.md). An AMD64 ISO is not converted into
an ARM64 installer by changing `os.arch`.

Custom images may override `QEMU_SYSTEM_PATH_ARM64` and
`QEMU_EFI_CODE_PATH_ARM64`. The override must point to a readable firmware
image compatible with `qemu-system-aarch64 -bios`; a flash-variable store is not
used or shared between builds in this configuration.

## Required executable boot gate

CI builds the actual runtime image on native AMD64 and ARM64 runners. In each
candidate, `TestQEMUARM64ISORealGuest` calls the production `QEMUISOBackend`
with its default binary/firmware and storage arguments. A hash-pinned
[Alpine 3.23.8 AArch64 live ISO](https://dl-cdn.alpinelinux.org/alpine/v3.23/releases/aarch64/)
is used only as a test fixture:

1. UEFI boots the ARM64 Linux kernel and reaches its disposable local console.
2. Linux reports `aarch64`, mounts the additional seed CD-ROM and checks its data.
3. The guest writes a marker to the VirtIO target disk and powers off.
4. The backend converts the disk to raw; the test reads the marker from the
   resulting artifact.

The test adds serial-console observation and disables the guest NIC; firmware,
boot and storage arguments come from production code. The container runs as the
image's non-root user, read-only, with all capabilities dropped, no KVM and no
network. The ISO download is verified by SHA-256 both in the host helper and
the test. The complete gate is part of `Required CI Gate`.

To reproduce from the repository root (Go toolchain, Docker, curl and shasum
required):

```bash
docker build -f Dockerfile.builder -t imagebuilder-arm64:dev .
sh hack/test-arm64-builder.sh imagebuilder-arm64:dev
```

For an explicitly selected container platform, build with `--platform
linux/amd64` or `linux/arm64`, then set `BUILDER_TEST_ARCH` to that architecture
when running the helper. Normal Go tests skip the live boot unless
`ARM64_SMOKE_ISO` is explicitly supplied; the required CI job always runs it.

This verifies a real Linux live boot, both media paths, guest block I/O and
conversion. It does not perform an unattended Ubuntu/Windows installation,
certify every installer/firmware combination, or validate KVM on production
nodes. Those remain OS/environment-specific E2E tests.
