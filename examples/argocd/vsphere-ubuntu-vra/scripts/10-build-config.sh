#!/bin/sh
# Non-secret settings are delivered in a file: ordinary vSphere shell steps do
# not receive provisioner env variables through Guest Operations.
set -eu
# shellcheck source=/dev/null
. /etc/imagebuilder/build.env
if [ -n "${APT_PROXY:-}" ]; then
  printf 'Acquire::http::Proxy "%s";\nAcquire::https::Proxy "%s";\n' \
    "$APT_PROXY" "$APT_PROXY" > /etc/apt/apt.conf.d/proxy.conf
fi
install -d -m 0755 /etc/imagebuilder
printf 'name=%s\nversion=%s\nplatform=%s\n' \
  "$IMAGE_NAME" "$IMAGE_VERSION" "$IMAGE_PLATFORM" > /etc/imagebuilder-release
