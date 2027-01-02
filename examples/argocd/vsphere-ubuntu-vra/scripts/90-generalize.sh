#!/bin/sh
# Generalize the image: logs, SSH host keys, machine-id, cloud-init state.
# The provider revokes and verifies the temporary login after this step.
set -eu
systemctl stop rsyslog 2>/dev/null || true
apt-get clean

logrotate -f /etc/logrotate.conf || true
rm -f /var/log/*.gz /var/log/dmesg.old
[ -d /var/log/audit ] && : > /var/log/audit/audit.log
: > /var/log/wtmp
: > /var/log/lastlog

rm -rf /etc/ssh/ssh_host_*

rm -fr /var/log/aide/* /var/log/audit/* /var/log/chrony/* /var/log/pluto/* /var/log/private/*
journalctl --rotate >/dev/null 2>&1 || true
journalctl --vacuum-time=1s >/dev/null 2>&1 || true
rm -rf /var/log/journal/*

rm -f /etc/udev/rules.d/70-persistent-net.rules

rm -f /etc/apt/apt.conf.d/proxy.conf
rm -rf /etc/imagebuilder
rm -rf /var/lib/apt/lists/*
rm -rf /tmp/* /var/tmp/*

: > /etc/machine-id
rm -f /var/lib/dbus/machine-id
ln -s /etc/machine-id /var/lib/dbus/machine-id

unset HISTFILE
: > /root/.bash_history
rm -f /root/.bash_history

# Deployed VMs take their hostname from the platform (Azure computerName,
# vRA user-data / OVF properties), so cloud-init must set it on first boot.
# preserve_hostname: true (inherited from the old Packer build) kept every
# clone at "localhost"; the ImageBuilder verify boot caught it in 1.2.0.
sed -i 's/^preserve_hostname: true/preserve_hostname: false/' /etc/cloud/cloud.cfg
rm -f /etc/cloud/cloud.cfg.d/99-preserve-hostname.cfg
printf 'preserve_hostname: false\n' > /etc/cloud/cloud.cfg.d/99-imagebuilder-hostname.cfg
: > /etc/hostname
# Keep only the loopback lines: an empty /etc/hosts left clones without
# "localhost" (VMware customization writes only the node line), which broke
# first-boot network consumers in the original deployment.
printf '127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost ip6-loopback\n' > /etc/hosts
: > /etc/resolv.conf 2>/dev/null || true
hostnamectl set-hostname localhost 2>/dev/null || true

# 26.04: besides seed and logs, drop the rendered network config so the next
# boot renders it for the new instance (the old netplan matches the build NIC).
cloud-init clean --seed --logs --configs network

# The provider locks and verifies the temporary build login after the final
# provisioner (revokeBuildCredential=true). Do not revoke Guest Operations here.
rm -f /var/log/imagebuilder-provision.log
sync
