#!/bin/sh
# Automation user with passwordless sudo, timezone and keymap. Values come from
# /etc/imagebuilder/build.env (AUTOMATION_USER, IMAGE_TIMEZONE, IMAGE_KEYMAP).
# The automation user is the Guest Operations account of vSphere Service
# Configuration; it is created only when
# AUTOMATION_USER is set (vsphere builds), Azure uses the platform agent instead.
# The account is locked and keyless until cloud-init or the deployment tooling
# injects a key.
set -eu
# Customer values (proxy, automation user, ...) are written to this file by a
# VMImage file provisioner; the vSphere guest operations do not pass provisioner env.
BUILD_ENV=/etc/imagebuilder/build.env
if [ -r "$BUILD_ENV" ]; then
  # shellcheck source=/dev/null
  . "$BUILD_ENV"
fi
TIMEZONE="${IMAGE_TIMEZONE:-UTC}"
KEYMAP="${IMAGE_KEYMAP:-us}"
ADMIN_USER="${AUTOMATION_USER:-}"
if [ -n "$ADMIN_USER" ]; then
  case "$ADMIN_USER" in
    *[!a-z0-9_-]*) echo "invalid AUTOMATION_USER" >&2; exit 1 ;;
  esac
  id "$ADMIN_USER" >/dev/null 2>&1 || useradd --create-home --shell /bin/bash --groups users "$ADMIN_USER"
  passwd -l "$ADMIN_USER" >/dev/null
  echo "${ADMIN_USER} ALL=(ALL) NOPASSWD:ALL" > "/etc/sudoers.d/${ADMIN_USER}"
  chmod 440 "/etc/sudoers.d/${ADMIN_USER}"
  visudo -cf "/etc/sudoers.d/${ADMIN_USER}"
else
  echo "no AUTOMATION_USER configured, skipping the automation user"
fi
timedatectl set-timezone "$TIMEZONE" || ln -sf "/usr/share/zoneinfo/$TIMEZONE" /etc/localtime
localectl set-keymap "$KEYMAP" || echo "WARN: keymap not set"
