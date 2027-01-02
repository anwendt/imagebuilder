#!/bin/sh
# Run inside a disposable vRA-deployed VM; no platform credentials are required.
set -eu
expected_hostname=${1:?usage: verify-vra-guest.sh EXPECTED_HOSTNAME}
cloud-init status --wait
test "$(hostname -s)" = "$expected_hostname"
test -s /etc/machine-id
test -s /etc/ssh/ssh_host_ed25519_key.pub
test -f /var/lib/imagebuilder-vra-example
test -f /etc/imagebuilder-release
getent hosts localhost >/dev/null
systemctl is-active --quiet open-vm-tools
printf 'vRA guest checks passed for %s\n' "$expected_hostname"
