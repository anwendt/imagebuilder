#!/bin/sh
# Apply all pending package updates.
# The upgrade runs as a transient systemd unit: it can restart VMware Tools,
# which ends the Guest Operations process that runs this script. The unit
# keeps going, and the provider starts this script again, which then only waits
# for the unit (re-run safe).
set -eu
UNIT=imagebuilder-update
RC=/var/lib/imagebuilder-update.rc
if [ ! -f "$RC" ] && ! systemctl is-active --quiet "$UNIT"; then
  cat > /usr/local/sbin/imagebuilder-update <<'UPDEOF'
#!/bin/sh
set -eu
export DEBIAN_FRONTEND=noninteractive
dpkg --configure -a
apt-get update -y -o APT::Update::Error-Mode=any
# Update evidence: what was pending at the start; the evidence step
# adds what is still pending at the end.
install -d -m 0755 /var/lib/imagebuilder
apt-get -s dist-upgrade | awk '/^Inst / {print $2 " " $3 ">" $4}' | tr -d '[]()' | sort > /var/lib/imagebuilder/updates-pending-start.txt
apt-get upgrade -y -o Dpkg::Options::=--force-confold
apt-get full-upgrade -y -o Dpkg::Options::=--force-confold
apt-get autoremove -y
UPDEOF
  chmod 0755 /usr/local/sbin/imagebuilder-update
  rm -f "$RC"
  systemd-run --unit="$UNIT" --collect --no-block \
    --property=StandardOutput=append:/var/log/imagebuilder-update.log \
    --property=StandardError=append:/var/log/imagebuilder-update.log \
    /bin/sh -c '/usr/local/sbin/imagebuilder-update; echo $? > /var/lib/imagebuilder-update.rc'
fi
echo "waiting for the package upgrade unit"
attempt=0
while [ ! -f "$RC" ]; do
  attempt=$((attempt + 1))
  if [ "$attempt" -gt 540 ]; then
    echo "package upgrade did not finish within 45 minutes" >&2
    exit 1
  fi
  sleep 5
done
rc=$(cat "$RC")
tail -n 30 /var/log/imagebuilder-update.log || true
rm -f "$RC" /usr/local/sbin/imagebuilder-update
[ "$rc" = "0" ] || { echo "package upgrade failed with code $rc"; exit 1; }
echo "System update and upgrade completed successfully."
