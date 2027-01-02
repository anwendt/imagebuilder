#!/bin/sh
# cloud-init datasources per platform (IMAGE_PLATFORM from build.env):
#   vsphere: OVF (vApp properties, used by VMware Aria Automation) and VMware
#   azure:   Azure (IMDS / provisioning by walinuxagent)
# Cloud images ship no installer artifacts; their removal is kept for safety.
set -eu
BUILD_ENV=/etc/imagebuilder/build.env
if [ -r "$BUILD_ENV" ]; then
  # shellcheck source=/dev/null
  . "$BUILD_ENV"
fi
echo "configuration of cloud-init"
rm -f /etc/cloud/cloud.cfg.d/99-installer.cfg
rm -f /etc/cloud/cloud.cfg.d/subiquity-disable-cloudinit-networking.cfg
case "${IMAGE_PLATFORM:-}" in
  vsphere) echo "datasource_list: [ OVF, VMware, None ]" > /etc/cloud/cloud.cfg.d/90_dpkg.cfg ;;
  azure)   echo "datasource_list: [ Azure, None ]" > /etc/cloud/cloud.cfg.d/90_dpkg.cfg ;;
  *) echo "IMAGE_PLATFORM must be azure or vsphere" >&2; exit 1 ;;
esac
